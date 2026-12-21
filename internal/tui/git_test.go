package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/gitx"
	"github.com/gusfcarvalho/rvw/internal/review"
	"github.com/gusfcarvalho/rvw/internal/worddiff"
)

// The stacked replies of TestStageReplyChanges, against a real repository:
// stage from the summary, then submit to snapshot the round.
func TestStageAndSubmitWithGit(t *testing.T) {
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
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile("doc.md", []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	write("p1\np2\np3\n")
	git("add", "doc.md")
	git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-qm", "initial")
	write("p1\np2 mine +c2 +c4\np3 +c3\n")

	h, _ := stackedHarness(t)
	cfg := h.m.cfg
	reviewPath := filepath.Join(root, ".rvw", "review.json")
	cfg.ReviewPath, cfg.Save = reviewPath, review.Save
	cfg.Git = gitx.NewWorktree(root, nil, true, reviewPath)
	patch, err := gitx.DiffWithUntracked(nil, reviewPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Files = diff.Parse(patch)
	worddiff.AnnotateFiles(cfg.Files)
	cfg.Now = func() time.Time { return time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC) }
	h.m = New(cfg)
	h.send(tea.WindowSizeMsg{Width: 100, Height: 30})

	h.keys("j", "j", "enter", "A", "enter")
	if got := git("show", ":doc.md"); got != "p1\np2 mine +c2 +c4\np3\n" {
		t.Fatalf("index %q\n%s", got, h.screen())
	}
	if !strings.Contains(h.screen(), "resolved c2, c4") {
		t.Fatal(h.screen())
	}

	h.keys("S", "ctrl+s")
	if !h.m.result.Submitted || h.m.result.Round == nil {
		t.Fatal(h.screen())
	}
	round := h.m.result.Round
	if got := strings.TrimSpace(git("rev-parse", gitx.RoundsRef)); got != round.Commit {
		t.Fatalf("ref %s, round %s", got, round.Commit)
	}
	archived, err := review.Decode([]byte(git("show", round.Commit+":"+gitx.SnapshotReview)))
	if err != nil || archived.Find("c2") == nil || archived.Find("c4").Status != review.CommentResolved {
		t.Fatalf("archived review: %v", err)
	}
	if got := git("show", round.Commit+":doc.md"); got != "p1\np2 mine +c2 +c4\np3 +c3\n" {
		t.Fatalf("snapshot %q", got)
	}
	saved, err := review.Load(reviewPath)
	if err != nil || len(saved.Comments) != 1 || saved.Comments[0].ID != "c3" || len(saved.Rounds) != 1 {
		t.Fatalf("saved %+v %v", saved, err)
	}
	if got := git("status", "--porcelain"); got != "MM doc.md\n" {
		t.Fatalf("status %q", got)
	}
}
