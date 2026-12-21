package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/gusfcarvalho/rvw/internal/diff"
)

func TestStager(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	t.Chdir(root)
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s (%v)", args, out, err)
		}
		return string(out)
	}
	git("init", "-q")
	if err := os.Mkdir("sub", 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"old", "sub/:[ab] file", "sub/a file", "sub/other"} {
		if err := os.WriteFile(name, []byte("initial\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "old")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "initial")
	for _, args := range [][]string{{"--staged"}, {"--cached"}, {"--no-index"}, {"-R"}, {"HEAD", "HEAD"}, {"HEAD...HEAD"}, {"HEAD..HEAD"}} {
		if NewWorktree(root, args, true) != nil {
			t.Errorf("staging enabled for %v", args)
		}
	}
	t.Chdir(filepath.Join(root, "sub"))
	w := NewWorktree(root, []string{"--relative", "HEAD", "--", "."}, true)
	if w == nil {
		t.Fatal("staging disabled")
	}
	stage := w.StageFile
	if err := stage(&diff.File{NewPath: ":[ab] file", Status: diff.StatusAdded}); err != nil {
		t.Fatal(err)
	}
	if got := git("diff", "--cached", "--name-only"); got != "sub/:[ab] file\n" {
		t.Errorf("staged %q", got)
	}
	t.Chdir(root)
	stage = NewWorktree(root, nil, true).StageFile
	for _, path := range []string{".", "sub", "../other", "missing"} {
		if stage(&diff.File{NewPath: path}) == nil {
			t.Errorf("accepted %q", path)
		}
	}
	if err := os.Remove("old"); err != nil {
		t.Fatal(err)
	}
	if err := stage(&diff.File{OldPath: "old", Status: diff.StatusDeleted}); err != nil {
		t.Fatal(err)
	}
	if got := git("diff", "--cached", "--name-only", "--no-renames"); got != "old\nsub/:[ab] file\n" {
		t.Errorf("staged %q", got)
	}

	// Stage both sides of a detected rename, then restage a subsequent
	// edit with the original path already absent from the index.
	if err := os.Rename("sub/:[ab] file", "new"); err != nil {
		t.Fatal(err)
	}
	renamed := &diff.File{Status: diff.StatusRenamed, OldPath: "sub/:[ab] file", NewPath: "new"}
	if err := stage(renamed); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("new", []byte("updated\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := stage(renamed); err != nil {
		t.Fatal(err)
	}
	if got := git("ls-files"); got != "new\n" {
		t.Fatalf("rename staged %q", got)
	}
	if got := git("show", ":new"); got != "updated\n" {
		t.Fatal(got)
	}
}
