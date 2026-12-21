package gitx

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/worddiff"
)

func TestPatchStager(t *testing.T) {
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
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	write("doc.md", "intro\nthe first sentence of the old text\nthe second sentence of the old text\nend\n")
	git("add", "doc.md")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "initial")
	write("doc.md", "intro\nthe first sentence of the new text\nthe second sentence of the new text\nend\n")
	write("new file.txt", "one\ntwo\n")

	stage := PatchStager(root, nil)
	if stage == nil {
		t.Fatal("staging disabled")
	}
	if PatchStager(root, []string{"--cached"}) != nil {
		t.Error("staging enabled for --cached")
	}
	patch, err := DiffWithUntracked(nil)
	if err != nil {
		t.Fatal(err)
	}
	files := diff.Parse(patch)
	worddiff.AnnotateFiles(files)
	staged := map[*diff.Line]bool{}
	// Stage two picks from the same hunk one after the other: the second
	// patch applies on top of the first.
	pick := func(f *diff.File, match string) {
		t.Helper()
		picked := map[*diff.Line]bool{}
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				picked[l] = l.Kind != diff.Context && strings.Contains(l.Content, match)
			}
		}
		p, n, err := diff.Patch(f, func(l *diff.Line) diff.Pick {
			switch {
			case staged[l]:
				return diff.Done
			case picked[l]:
				return diff.Take
			}
			return diff.Skip
		})
		if err != nil || n == 0 {
			t.Fatalf("%s: %d %v", match, n, err)
		}
		if err := stage(p, false); err != nil {
			t.Fatalf("%s: %v\n%s", match, err, p)
		}
		for l, ok := range picked {
			staged[l] = staged[l] || ok
		}
	}
	doc, added := files[0], files[1]
	if doc.Path() != "doc.md" || added.Path() != "new file.txt" {
		t.Fatalf("files %s %s", doc.Path(), added.Path())
	}
	pick(doc, "second")
	if got := git("show", ":doc.md"); got != "intro\nthe first sentence of the old text\nthe second sentence of the new text\nend\n" {
		t.Fatalf("first pick %q", got)
	}
	pick(doc, "first")
	if got := git("show", ":doc.md"); got != "intro\nthe first sentence of the new text\nthe second sentence of the new text\nend\n" {
		t.Fatalf("second pick %q", got)
	}
	pick(added, "two")
	pick(added, "one")
	if got := git("show", ":new file.txt"); got != "one\ntwo\n" {
		t.Fatalf("untracked %q", got)
	}

	// A reply's change is staged only when the working tree has it.
	write("doc.md", "intro\nthe first sentence of the new text\nthe second sentence of the new text\nend\nreply\n")
	reply := diff.ParseBlock("@@ -4,1 +4,2 @@\n end\n+not what the reply wrote\n", "doc.md")[0]
	p, _, _ := diff.Patch(reply, func(*diff.Line) diff.Pick { return diff.Take })
	if err := stage(p, true); err == nil || !strings.Contains(err.Error(), "working tree") {
		t.Fatalf("staged a change missing from the working tree: %v", err)
	}
	reply = diff.ParseBlock("@@ -4,1 +4,2 @@\n end\n+reply\n", "doc.md")[0]
	p, _, _ = diff.Patch(reply, func(*diff.Line) diff.Pick { return diff.Take })
	if err := stage(p, true); err != nil {
		t.Fatal(err)
	}
	if err := stage(p, true); err == nil || !strings.Contains(err.Error(), "index") {
		t.Fatalf("staged twice: %v", err)
	}
	if got := git("diff", "--name-only"); got != "" {
		t.Fatalf("left unstaged %q", got)
	}

	// Zero-context hunks in the middle of a file apply by line number.
	write("doc.md", "intro\nthe first sentence of the new text\nchanged\nend\nreply\nlast\n")
	patch, err = Diff([]string{"-U0"})
	if err != nil {
		t.Fatal(err)
	}
	stage = PatchStager(root, []string{"-U0"})
	files = diff.Parse(patch)
	worddiff.AnnotateFiles(files)
	pick(files[0], "changed")
	if got := git("diff", "--cached", "-U0", "--", "doc.md"); !strings.Contains(got, "+changed") || strings.Contains(got, "+last") {
		t.Fatalf("-U0 staged %q", got)
	}

	// Paths relative to a subdirectory.
	if err := os.Mkdir("sub", 0o755); err != nil {
		t.Fatal(err)
	}
	write("sub/x", "first\nold value\n")
	git("add", "sub/x")
	write("sub/x", "FIRST\nnew value\n")
	t.Chdir("sub")
	patch, err = Diff([]string{"--relative"})
	if err != nil {
		t.Fatal(err)
	}
	stage = PatchStager(root, []string{"--relative"})
	files = diff.Parse(patch)
	worddiff.AnnotateFiles(files)
	if files[0].Path() != "x" {
		t.Fatalf("path %q", files[0].Path())
	}
	pick(files[0], "value")
	if got := git("show", ":sub/x"); got != "first\nnew value\n" {
		t.Fatalf("relative %q", got)
	}
}
