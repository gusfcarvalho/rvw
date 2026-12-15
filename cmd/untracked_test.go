package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/review"
)

func writeFile(t *testing.T, name, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func printReview(t *testing.T, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	cmd := newRootCmd()
	cmd.SetArgs(append([]string{"--print", "--no-color"}, args...))
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("rvw %q: %v\n%s", args, err, out.String())
	}
	return out.String()
}

func TestUntrackedWorkingTree(t *testing.T) {
	gitRepo(t)
	if err := exec.Command("git", "add", "doc.md").Run(); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "doc.md", "intro\nthe kind's inline fields listed; a default counts as unset |\nend\nunstaged addition\n")
	writeFile(t, ".git/info/exclude", "*.ignore\n")
	writeFile(t, "hidden.ignore", "secret")
	writeFile(t, ".rvw/private.json", "private review data")
	writeFile(t, "one [draft].md", "new first line\nnew second line")
	writeFile(t, "src/other.go", "another addition\n")
	index, err := os.ReadFile(".git/index")
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		args       []string
		want, omit []string
	}{
		{nil, []string{"unstaged addition", "one [draft].md", "new second line", "another addition"}, nil},
		{[]string{"-U0"}, []string{"unstaged addition", "another addition"}, []string{"a default counts as unset"}},
		{[]string{"HEAD"}, []string{"new first line", "unstaged addition", "another addition"}, nil},
		{[]string{"--", "src/"}, []string{"another addition"}, []string{"one [draft].md", "doc.md"}},
		{[]string{"--", "*.md", ":(exclude)doc.md"}, []string{"new first line"}, []string{"another addition", "doc.md"}},
		{[]string{"src/other.go"}, []string{"another addition"}, []string{"doc.md", "one [draft].md"}},
		{[]string{"--diff-filter=M"}, []string{"unstaged addition"}, []string{"new first line", "another addition"}},
		{[]string{"--no-untracked"}, []string{"unstaged addition"}, []string{"new first line", "another addition"}},
		{[]string{"--cached"}, []string{"a default counts as unset"}, []string{"unstaged addition", "new first line", "another addition"}},
		{[]string{"--staged"}, []string{"a default counts as unset"}, []string{"unstaged addition", "another addition"}},
		{[]string{"HEAD", "HEAD"}, nil, []string{"doc.md", "new first line", "another addition"}},
		{[]string{"HEAD...HEAD"}, nil, []string{"doc.md", "new first line", "another addition"}},
		{[]string{"--no-index", "doc.md", "src/other.go"}, []string{"another addition"}, []string{"one [draft].md"}},
	} {
		out := printReview(t, tc.args...)
		for _, want := range tc.want {
			if !strings.Contains(out, want) {
				t.Errorf("%v: missing %q in\n%s", tc.args, want, out)
			}
		}
		for _, omit := range append(tc.omit, "hidden.ignore", "private review data") {
			if strings.Contains(out, omit) {
				t.Errorf("%v: unexpected %q in\n%s", tc.args, omit, out)
			}
		}
	}
	after, err := os.ReadFile(".git/index")
	if err != nil || !bytes.Equal(after, index) {
		t.Fatalf("real index changed: %v", err)
	}

	t.Chdir("src")
	if out := printReview(t); !strings.Contains(out, "src/other.go") || !strings.Contains(out, "one [draft].md") {
		t.Fatal(out)
	}
	if out := printReview(t, "--relative", "--", "."); !strings.Contains(out, "other.go") || strings.Contains(out, "one [draft].md") || strings.Contains(out, "src/other.go") {
		t.Fatal(out)
	}
}

func TestUntrackedExportAndReopen(t *testing.T) {
	gitRepo(t)
	writeFile(t, "new file.txt", "first\nsecond\n")
	writeFile(t, "empty.txt", "")
	writeFile(t, "binary.dat", "a\x00b")
	writeFile(t, "existing.json", "prior export")
	r := review.New("reviewer", time.Now())
	r.Comments = []*review.Comment{{
		ID: "c1", File: "new file.txt", Side: review.SideNew, Line: 2, Code: []string{"+second"},
		Kind: review.KindIssue, Status: review.CommentPending, Thread: []review.Message{{Body: "please expand"}},
	}}
	if err := review.Save("custom.json", r); err != nil {
		t.Fatal(err)
	}
	if err := run(&options{reviewFile: "custom.json", export: "existing.json"}, nil, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	saved, err := review.Load("existing.json")
	if err != nil {
		t.Fatal(err)
	}
	files := diff.Parse(saved.Patch)
	var names []string
	for _, f := range files {
		names = append(names, f.Path())
		if f.Path() != "doc.md" && f.Status != diff.StatusAdded {
			t.Errorf("expected added file: %+v", f)
		}
		if f.Path() == "binary.dat" && !f.Binary {
			t.Error("binary file appeared as text")
		}
	}
	if !slices.Equal(names, []string{"binary.dat", "doc.md", "empty.txt", "new file.txt"}) {
		t.Fatalf("exported paths: %q", names)
	}
	writeFile(t, "new file.txt", "changed after export\n")
	out := printReview(t, "--open", "existing.json")
	if !strings.Contains(out, "please expand") || !strings.Contains(out, "second") || strings.Contains(out, "outdated") || strings.Contains(out, "changed after export") {
		t.Fatal(out)
	}
}

func TestUntrackedWithoutIndex(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Chdir(t.TempDir())
	if err := exec.Command("git", "init", "-q").Run(); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "--cached", "first ever file\n")
	if out := printReview(t, "--", "--cached"); !strings.Contains(out, "first ever file") {
		t.Fatal(out)
	}
	if _, err := os.Stat(".git/index"); !os.IsNotExist(err) {
		t.Fatalf("unexpected real index: %v", err)
	}
}

func TestUntrackedReplacesTrackedPath(t *testing.T) {
	gitRepo(t)
	if err := os.Rename("doc.md", "moved.md"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, "doc.md/nested", "new nested file\n")
	for _, args := range [][]string{nil, {"HEAD"}} {
		out := printReview(t, args...)
		if !strings.Contains(out, "new nested file") || strings.Count(out, "D  doc.md") != 1 {
			t.Errorf("expected both the addition and one deletion with %v:\n%s", args, out)
		}
	}
}
