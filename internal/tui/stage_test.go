package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/review"
)

// fakeGit serves fixed file contents and index diffs. onApply lets a test
// update them the way git apply --cached would.
type fakeGit struct {
	files       map[string][]string
	diffs       map[string]string
	applied     []string
	stagedFiles []*diff.File
	snapshots   [][]byte
	onApply     func(patch string)
	err         error
}

func (g *fakeGit) StageFile(f *diff.File) error {
	if g.err != nil {
		return g.err
	}
	g.stagedFiles = append(g.stagedFiles, f)
	return nil
}

func (g *fakeGit) Apply(patch string) error {
	if g.err != nil {
		return g.err
	}
	g.applied = append(g.applied, patch)
	if g.onApply != nil {
		g.onApply(patch)
	}
	return nil
}

func (g *fakeGit) Diff(path string) (string, error) { return g.diffs[path], nil }

func (g *fakeGit) Read(path string) ([]string, error) { return g.files[path], nil }

func (g *fakeGit) Snapshot(data []byte, _ string) (string, error) {
	if g.err != nil {
		return "", g.err
	}
	g.snapshots = append(g.snapshots, data)
	return "abc123", nil
}

const mainDiff = "diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1,4 +1,4 @@\n package main\n-var a = 1\n-var b = 2\n+var a = 10\n+var b = 20\n var c = 3\n"

func TestStageSelection(t *testing.T) {
	h := newHarness(t)
	h.keys("right", "j", "j", "v", "j", "A")
	if h.m.overlay != ovNone || !strings.Contains(h.screen(), "live working tree") {
		t.Fatal(h.screen())
	}
	g := &fakeGit{
		files: map[string][]string{"main.go": {"package main", "var a = 10", "var b = 20", "var c = 3"}},
		diffs: map[string]string{"main.go": mainDiff},
	}
	h.m.cfg.Git = g
	h.keys("A")
	if got := h.screen(); !strings.Contains(got, "Stage selected lines?") || !strings.Contains(got, "2 changed lines") || len(g.applied) != 0 {
		t.Fatal(got)
	}
	g.onApply = func(string) {
		g.diffs["main.go"] = "diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1,4 +1,4 @@\n package main\n var a = 10\n-var b = 2\n+var b = 20\n var c = 3\n"
	}
	h.keys("enter")
	want := "diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1,4 +1,4 @@\n package main\n-var a = 1\n+var a = 10\n var b = 2\n var c = 3\n"
	if len(g.applied) != 1 || g.applied[0] != want {
		t.Fatalf("patches %q", g.applied)
	}
	if got := h.screen(); !strings.Contains(got, "Staged 2 lines") || !strings.Contains(got, "✓ 2 staged") || h.m.selStart >= 0 {
		t.Fatal(got)
	}

	// The next patch comes from the index as it is now.
	h.keys("v", "k", "A")
	if !strings.Contains(h.screen(), "nothing left to stage") {
		t.Fatal(h.screen())
	}
	h.keys("esc", "j", "j", "v", "j", "A", "y")
	want = "diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1,4 +1,4 @@\n package main\n var a = 10\n-var b = 2\n+var b = 20\n var c = 3\n"
	if len(g.applied) != 2 || g.applied[1] != want {
		t.Fatalf("patches %q", g.applied)
	}

	// Git refuses the patch: the selection stays for another try.
	h.m.refresh()
	g.diffs["main.go"], g.err = mainDiff, errors.New("does not apply to the index: patch failed")
	h.keys("k", "k", "k", "v", "j", "A", "enter")
	if !h.m.statusErr || !strings.Contains(h.screen(), "patch failed") || h.m.selStart < 0 {
		t.Fatal(h.screen())
	}

	// The working tree changed after rvw opened.
	h.m.refresh()
	g.err = nil
	g.files["main.go"][1] = "var a = 11"
	h.keys("A")
	if !strings.Contains(h.screen(), "changed since rvw opened") || len(g.applied) != 2 {
		t.Fatal(h.screen())
	}
}

// stackedHarness is the review of three paragraphs from the reply review
// discussion: c2 and c4 both rewrote p2, c3 rewrote p3.
func stackedHarness(t *testing.T) (*harness, *fakeGit) {
	t.Helper()
	h := newHarness(t)
	cfg := h.m.cfg
	reply := func(id, block string) *review.Comment {
		return &review.Comment{
			ID: id, File: "doc.md", Side: review.SideNew, Line: 2, Kind: review.KindIssue, Status: review.CommentSubmitted,
			Thread: []review.Message{
				{Role: review.RoleReviewer, Body: "Fix " + id},
				{Role: review.RoleAssistant, Body: "Done", Diffs: []string{block}},
			},
		}
	}
	cfg.Review.Comments = []*review.Comment{
		reply("c2", "@@ -1,3 +1,3 @@\n p1\n-p2 mine\n+p2 mine +c2\n p3\n"),
		reply("c3", "@@ -2,2 +2,2 @@\n p2 mine +c2 +c4\n-p3\n+p3 +c3\n"),
		reply("c4", "@@ -1,3 +1,3 @@\n p1\n-p2 mine +c2\n+p2 mine +c2 +c4\n p3\n"),
	}
	g := &fakeGit{
		files: map[string][]string{"doc.md": {"p1", "p2 mine +c2 +c4", "p3 +c3"}},
		diffs: map[string]string{"doc.md": "diff --git a/doc.md b/doc.md\n--- a/doc.md\n+++ b/doc.md\n@@ -1,3 +1,3 @@\n p1\n-p2\n-p3\n+p2 mine +c2 +c4\n+p3 +c3\n"},
	}
	cfg.Git = g
	h.m = New(cfg)
	h.send(tea.WindowSizeMsg{Width: 100, Height: 30})
	return h, g
}

func TestStageReplyChanges(t *testing.T) {
	h, g := stackedHarness(t)
	c := func(id string) *review.Comment { return h.m.rev.Find(id) }
	if got := h.screen(); !strings.Contains(got, "1 superseded") || !strings.Contains(got, "1 to stage") {
		t.Fatal(got)
	}
	// c2's diff no longer matches: c4 rewrote its line.
	h.keys("enter")
	if got := h.screen(); !strings.Contains(got, "superseded by c4") {
		t.Fatal(got)
	}
	h.keys("A")
	if !strings.Contains(h.screen(), "superseded by c4") || len(g.applied) != 0 {
		t.Fatal(h.screen())
	}
	h.keys("a")
	if got := h.screen(); !strings.Contains(got, "Later changes of c4 rewrote these lines") {
		t.Fatal(got)
	}

	// Staging c4 stages the paragraph with both fixes, and says so.
	h.keys("esc", "j", "j", "enter", "A")
	if got := h.screen(); !strings.Contains(got, "Stage this change?") || !strings.Contains(got, "changes of c2") {
		t.Fatal(got)
	}
	g.onApply = func(string) {
		g.diffs["doc.md"] = "diff --git a/doc.md b/doc.md\n--- a/doc.md\n+++ b/doc.md\n@@ -1,3 +1,3 @@\n p1\n p2 mine +c2 +c4\n-p3\n+p3 +c3\n"
	}
	h.keys("enter")
	want := "diff --git a/doc.md b/doc.md\n--- a/doc.md\n+++ b/doc.md\n@@ -1,3 +1,3 @@\n p1\n-p2\n+p2 mine +c2 +c4\n p3\n"
	if len(g.applied) != 1 || g.applied[0] != want {
		t.Fatalf("patches %q", g.applied)
	}
	// c2 and c4 are fully staged: resolved and hidden.
	if c("c2").Status != review.CommentResolved || c("c4").Status != review.CommentResolved || c("c3").Status == review.CommentResolved {
		t.Fatal(h.screen())
	}
	if got := h.screen(); !strings.Contains(got, "resolved c2, c4") || slices.Contains(h.m.comments, c("c4")) {
		t.Fatal(got)
	}

	// The all changes view highlights what A stages.
	h.keys("enter", "a")
	if got := h.screen(); !strings.Contains(got, "All changes of c3") || !strings.Contains(got, "p3 +c3") {
		t.Fatal(got)
	}
	g.onApply = func(string) { g.diffs["doc.md"] = "" }
	h.keys("A", "enter")
	if len(g.applied) != 2 || c("c3").Status != review.CommentResolved || h.m.summary != nil {
		t.Fatalf("%q\n%s", g.applied, h.screen())
	}
	if got := h.screen(); !strings.Contains(got, "3 resolved hidden") {
		t.Fatal(got)
	}
	h.keys("H")
	if len(h.m.comments) != 3 || !strings.Contains(h.screen(), "showing resolved") {
		t.Fatal(h.screen())
	}
}

// Threads whose changes were staged outside rvw are resolved when it opens.
func TestAutoResolveOnOpen(t *testing.T) {
	h, g := stackedHarness(t)
	if len(h.m.comments) != 3 {
		t.Fatal("resolved too early")
	}
	g.diffs["doc.md"] = ""
	h.m = New(h.m.cfg)
	if len(h.m.comments) != 0 || h.m.rev.Find("c3").Status != review.CommentResolved {
		t.Fatalf("%d comments", len(h.m.comments))
	}
}

func TestSubmitArchivesResolved(t *testing.T) {
	h, g := stackedHarness(t)
	h.m.rev.Find("c3").Status = review.CommentResolved
	h.m.reindex(-1)
	h.keys("S", "ctrl+s")
	if len(g.snapshots) != 1 || !strings.Contains(string(g.snapshots[0]), `"id": "c3"`) {
		t.Fatalf("snapshot %q", g.snapshots)
	}
	rev := h.m.rev
	if rev.Find("c3") != nil || len(rev.Comments) != 2 || len(rev.Rounds) != 1 || rev.Rounds[0].Commit != "abc123" || !slices.Equal(rev.Rounds[0].Archived, []string{"c3"}) {
		t.Fatalf("%+v", rev.Rounds)
	}
	if rev.NextID() != "c5" || h.m.result.Round == nil {
		t.Fatal(rev.NextID())
	}

	// Without a snapshot the resolved comments stay.
	h, g = stackedHarness(t)
	g.err = errors.New("snapshot: git add: failed")
	h.m.rev.Find("c3").Status = review.CommentResolved
	h.keys("S", "ctrl+s")
	if h.m.rev.Find("c3") == nil || len(h.m.rev.Rounds) != 0 || !h.m.result.Submitted {
		t.Fatal(h.screen())
	}
}
