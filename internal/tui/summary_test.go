package tui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gusfcarvalho/rvw/internal/review"
)

func replyHarness(t *testing.T, detached bool) *harness {
	t.Helper()
	h := newHarness(t)
	cfg := h.m.cfg
	if detached {
		cfg.Files = nil
	}
	for _, id := range []string{"c1", "c2"} {
		cfg.Review.Comments = append(cfg.Review.Comments, &review.Comment{
			ID: id, File: "docs/VALIDATION.md", Side: review.SideNew, Line: 1, Kind: review.KindIssue,
			Status: review.CommentSubmitted, Code: []string{" | kind | rule |"},
			Thread: []review.Message{
				{Role: review.RoleReviewer, Body: "Fix " + id},
				{Role: review.RoleAssistant, Body: "First pass\n```diff\n-old\n+early " + id + "\n```"},
				{Role: review.RoleReviewer, Body: "Please also add tests"},
				{Role: review.RoleAssistant, Body: "Second pass\nFull explanation", Diffs: []string{
					"--- a/app.go\n+++ b/app.go\n@@ -10 +10 @@\n-before\n+latest " + id + "\n@@ -23 +23 @@\n-more\n+later " + id + "\n",
					"--- /dev/null\n+++ b/app_test.go\n@@ -0,0 +1 @@\n+test " + id,
				}},
			},
		})
	}
	h.m = New(cfg)
	h.send(tea.WindowSizeMsg{Width: 95, Height: 24})
	return h
}

func TestSummaryReviewByReply(t *testing.T) {
	h := replyHarness(t, false)
	m := h.m
	pos, top := m.curPos(), m.top
	if got := h.screen(); !strings.Contains(got, "Review summary") || !strings.Contains(got, "3 diff blocks") || !strings.Contains(got, "Fix c2") {
		t.Fatal(got)
	}
	check := func(want, exclude string) {
		t.Helper()
		if got := h.screen(); !strings.Contains(got, want) || strings.Contains(got, exclude) {
			t.Fatalf("want %q without %q:\n%s", want, exclude, got)
		}
	}
	h.keys("j", "enter")
	check("latest c2", "latest c1")
	check("Reply 2/2 · Change 1/3", "later c2")
	h.keys("n")
	check("later c2", "latest c2")
	h.keys("right", "right")
	check("app_test.go", "later c2")
	check("test c2", "test c1")
	h.keys("tab")
	check("early c2", "test c2")
	h.keys("n")
	check("Reply 1/2 · Change 1/1", "early c1")
	h.keys("tab", "t")
	check("Full explanation", "early c2")
	h.keys("D", "x")
	c1, c2 := m.rev.Comments[0], m.rev.Comments[1]
	if c1.Status != review.CommentSubmitted || c2.Status != review.CommentResolved || h.saves != 1 {
		t.Fatalf("resolved wrong thread: %s %s saves=%d", c1.Status, c2.Status, h.saves)
	}
	// The resolved thread leaves the summary until H shows it.
	check("1 resolved hidden", "Fix c2")
	h.keys("H", "j")
	check("✓ resolved", "latest c2")
	h.keys("x", "H", "esc")
	if c2.Status != review.CommentPending || m.summary != nil || pos != m.curPos() || top != m.top {
		t.Fatalf("status %v summary %v pos %v → %v top %v → %v", c2.Status, m.summary, pos, m.curPos(), top, m.top)
	}
	check("D  2 diff blocks", "latest c2")
	h.keys("D")
	check("latest c2", "latest c1")
	h.keys("esc", "C", "tab")
	check("latest c1", "latest c2")
}

func TestSummaryDetachedReplyAndSnapshot(t *testing.T) {
	h := replyHarness(t, true)
	m := h.m
	m.cfg.ReviewPath = filepath.Join(t.TempDir(), "review.json")
	m.save = review.Save
	h.keys("j", "enter", "n", "r")
	h.typeText("follow up")
	before := m.View().Content
	if !strings.Contains(ansi.Strip(before), "follow up") {
		t.Fatal(ansi.Strip(before))
	}
	h.send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	saved, err := review.Load(m.result.Snapshots[0])
	if err != nil {
		t.Fatal(err)
	}
	if got := Screen(Config{Review: saved, View: saved.View, Now: m.now}, m.width, m.height); got != before {
		t.Fatalf("snapshot mismatch:\n%s\n%s", ansi.Strip(before), ansi.Strip(got))
	}
	h.keys("ctrl+s", "x")
	stored, err := review.Load(m.cfg.ReviewPath)
	if err != nil {
		t.Fatal(err)
	}
	c := stored.Comments[1]
	if c.Status != review.CommentResolved || c.Thread[4].Body != "follow up" || len(c.Thread[3].Diffs) != 2 || len(stored.Comments[0].Thread) != 4 {
		t.Fatalf("lost reply or changed wrong comment: %+v", c)
	}
	h.keys("H", "esc", "esc", "d", "y", "d", "y", "c", "q")
	if !m.done || len(m.rev.Comments) != 0 {
		t.Fatal("failed to exit empty review")
	}
}

func TestSummaryMouseAndScroll(t *testing.T) {
	h := replyHarness(t, false)
	h.m.rev.Summary = "Overall feedback"
	c := h.m.rev.Comments[1]
	c.Thread[3].Diffs = []string{"+first\n" + strings.Repeat("+padding\n", 30) + "+last"}
	h.send(tea.MouseClickMsg{Button: tea.MouseLeft, Y: 7})
	if got := h.screen(); !strings.Contains(got, "first") || !strings.Contains(got, "Fix c2") || strings.Contains(got, "last") {
		t.Fatal(got)
	}
	h.keys("G")
	if got := h.screen(); !strings.Contains(got, "last") {
		t.Fatal(got)
	}
	h.send(tea.WindowSizeMsg{Width: 40, Height: 7})
	h.keys("esc", "g", "j")
	if got := h.screen(); !strings.Contains(got, "Fix c2") {
		t.Fatal(got)
	}
	for _, line := range strings.Split(h.m.View().Content, "\n") {
		if ansi.StringWidth(line) > 40 {
			t.Fatalf("overflow: %q", ansi.Strip(line))
		}
	}
}

func TestSummaryTextOnlyConversation(t *testing.T) {
	h := replyHarness(t, false)
	c := h.m.rev.Comments[0]
	c.Thread = []review.Message{{Body: "Question"}, {Role: review.RoleAssistant, Body: "A plain answer"}}
	c.Status = review.CommentResolved
	h.keys("enter", "tab", "n", "t")
	if got := h.screen(); !strings.Contains(got, "A plain answer") || !strings.Contains(got, "| kind | rule |") {
		t.Fatal(got)
	}
}
