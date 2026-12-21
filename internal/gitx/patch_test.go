package gitx

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/worddiff"
)

type testRepo struct {
	t    *testing.T
	root string
}

func newTestRepo(t *testing.T) *testRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	r := &testRepo{t: t, root: t.TempDir()}
	t.Chdir(r.root)
	r.git("init", "-q")
	return r
}

func (r *testRepo) git(args ...string) string {
	r.t.Helper()
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %s (%v)", args, out, err)
	}
	return string(out)
}

func (r *testRepo) write(name, content string) {
	r.t.Helper()
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *testRepo) commit(name, content string) {
	r.t.Helper()
	r.write(name, content)
	r.git("add", name)
	r.git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", name)
}

// stage stages the lines of a fresh diff that fall in region, as rvw does
// for selections and reply changes.
func stage(t *testing.T, w *Worktree, path string, region diff.Region) {
	t.Helper()
	patch, err := w.Diff(path)
	if err != nil {
		t.Fatal(err)
	}
	files := diff.Parse(patch)
	if len(files) != 1 {
		t.Fatalf("diff of %s: %q", path, patch)
	}
	worddiff.AnnotateFiles(files)
	picked := region.Pick(files[0])
	p, n, err := diff.Patch(files[0], func(l *diff.Line) bool { return picked[l] })
	if err != nil || n == 0 {
		t.Fatalf("%s: %d %v", path, n, err)
	}
	if err := w.Apply(p); err != nil {
		t.Fatalf("%v\n%s", err, p)
	}
}

func locate(t *testing.T, w *Worktree, path, block string) (diff.Region, bool) {
	t.Helper()
	current, err := w.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	return diff.Locate(diff.ParseBlock(block, path)[0].Hunks[0], current)
}

// Replies stacked on one paragraph: the first reply's diff no longer
// matches, the second one stages the paragraph with both fixes.
func TestStageStackedReplies(t *testing.T) {
	r := newTestRepo(t)
	r.commit("doc.md", "p1\np2\np3\n")
	r.write("doc.md", "p1\np2 mine +c2 +c4\np3 +c3\n")
	w := NewWorktree(r.root, nil, true)

	c2 := "@@ -1,3 +1,3 @@\n p1\n-p2 mine\n+p2 mine +c2\n p3\n"
	c4 := "@@ -1,3 +1,3 @@\n p1\n-p2 mine +c2\n+p2 mine +c2 +c4\n p3\n"
	c3 := "@@ -2,2 +2,2 @@\n p2 mine +c2 +c4\n-p3\n+p3 +c3\n"
	if _, ok := locate(t, w, "doc.md", c2); ok {
		t.Fatal("located a superseded change")
	}
	region, ok := locate(t, w, "doc.md", c3)
	if !ok {
		t.Fatal("c3 not located")
	}
	stage(t, w, "doc.md", region)
	if got := r.git("show", ":doc.md"); got != "p1\np2\np3 +c3\n" {
		t.Fatalf("after c3 %q", got)
	}
	if region, ok = locate(t, w, "doc.md", c4); !ok {
		t.Fatal("c4 not located")
	}
	stage(t, w, "doc.md", region)
	if got := r.git("show", ":doc.md"); got != "p1\np2 mine +c2 +c4\np3 +c3\n" {
		t.Fatalf("after c4 %q", got)
	}
	if patch, _ := w.Diff("doc.md"); patch != "" {
		t.Fatalf("left %q", patch)
	}
}

func TestStageRegions(t *testing.T) {
	r := newTestRepo(t)
	r.commit("doc.md", "intro\nthe first sentence of the old text\nthe second sentence of the old text\nend\n")
	r.write("doc.md", "intro\nthe first sentence of the new text\nthe second sentence of the new text\nend\n")
	r.write("new file.txt", "one\ntwo\n")
	if NewWorktree(r.root, []string{"--cached"}, true) != nil {
		t.Error("staging enabled for --cached")
	}

	// A selection made on a diff against HEAD stages from the index.
	w := NewWorktree(r.root, []string{"HEAD"}, true)
	stage(t, w, "doc.md", diff.Region{Lines: map[int]bool{3: true}})
	if got := r.git("show", ":doc.md"); got != "intro\nthe first sentence of the old text\nthe second sentence of the new text\nend\n" {
		t.Fatalf("first pick %q", got)
	}
	stage(t, w, "doc.md", diff.Region{Lines: map[int]bool{2: true}})
	stage(t, w, "new file.txt", diff.Region{Lines: map[int]bool{2: true}})
	stage(t, w, "new file.txt", diff.Region{Lines: map[int]bool{1: true}})
	if got := r.git("show", ":new file.txt"); got != "one\ntwo\n" {
		t.Fatalf("untracked %q", got)
	}
	// Staging a region that is already staged finds nothing to stage.
	if patch, _ := w.Diff("doc.md"); patch != "" {
		t.Fatalf("left %q", patch)
	}

	// Removed lines go with their gap.
	r.write("doc.md", "intro\nthe second sentence of the new text\nend\n")
	stage(t, w, "doc.md", diff.Region{Gaps: map[int]bool{2: true}})
	if got := r.git("show", ":doc.md"); got != "intro\nthe second sentence of the new text\nend\n" {
		t.Fatalf("deletion %q", got)
	}

	// Zero-context hunks in the middle of a file apply by line number.
	r.write("doc.md", "intro\nchanged\nend\nlast\n")
	w = NewWorktree(r.root, []string{"-U0"}, true)
	stage(t, w, "doc.md", diff.Region{Lines: map[int]bool{2: true}})
	if got := r.git("show", ":doc.md"); got != "intro\nchanged\nend\n" {
		t.Fatalf("-U0 %q", got)
	}

	// Paths relative to a subdirectory.
	if err := os.Mkdir("sub", 0o755); err != nil {
		t.Fatal(err)
	}
	r.commit("sub/x", "first\nold value\n")
	r.write("sub/x", "FIRST\nnew value\n")
	t.Chdir("sub")
	w = NewWorktree(r.root, []string{"--relative"}, true)
	if lines, _ := w.Read("x"); strings.Join(lines, "|") != "FIRST|new value" {
		t.Fatalf("read %q", lines)
	}
	stage(t, w, "x", diff.Region{Lines: map[int]bool{2: true}})
	if got := r.git("show", ":sub/x"); got != "first\nnew value\n" {
		t.Fatalf("relative %q", got)
	}
	if _, err := w.Diff("../../outside"); err == nil {
		t.Error("read outside the review's directory")
	}
}

func TestSnapshot(t *testing.T) {
	r := newTestRepo(t)
	r.commit("a", "committed\n")
	r.write("a", "edited\n")
	r.write("untracked", "new\n")
	if err := os.MkdirAll(".rvw", 0o755); err != nil {
		t.Fatal(err)
	}
	r.write(".rvw/other.json", "{}")
	w := NewWorktree(r.root, nil, true)
	first, err := w.Snapshot([]byte(`{"round":1}`), "rvw round 1")
	if err != nil {
		t.Fatal(err)
	}
	if got := r.git("ls-tree", "-r", "--name-only", first); got != ".rvw/review.json\na\nuntracked\n" {
		t.Fatalf("tree %q", got)
	}
	if got := r.git("show", first+":a"); got != "edited\n" {
		t.Fatalf("a %q", got)
	}
	if got := r.git("show", first+":"+SnapshotReview); got != `{"round":1}` {
		t.Fatalf("review %q", got)
	}
	if got := r.git("status", "--porcelain"); got != " M a\n?? .rvw/\n?? untracked\n" {
		t.Fatalf("index or worktree changed: %q", got)
	}
	second, err := w.Snapshot([]byte(`{"round":2}`), "rvw round 2")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(r.git("rev-parse", RoundsRef, RoundsRef+"^")); got != second+"\n"+first {
		t.Fatalf("rounds %q", got)
	}
}
