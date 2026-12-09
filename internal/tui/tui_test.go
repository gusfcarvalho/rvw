package tui

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/review"
	"github.com/gusfcarvalho/rvw/internal/worddiff"
)

const patch = `diff --git a/docs/VALIDATION.md b/docs/VALIDATION.md
--- a/docs/VALIDATION.md
+++ b/docs/VALIDATION.md
@@ -1,3 +1,3 @@ Rules
 | kind | rule |
-| every generator spec type | inline fields listed |
+| every generator spec type | inline fields listed; a default counts as unset |
 | end |
diff --git a/main.go b/main.go
--- a/main.go
+++ b/main.go
@@ -1,4 +1,4 @@
 package main
-var a = 1
-var b = 2
+var a = 10
+var b = 20
 var c = 3
`

type harness struct {
	m     *Model
	saves int
}

func newHarness(t *testing.T) *harness {
	files := diff.Parse(patch)
	worddiff.AnnotateFiles(files)
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	h := &harness{}
	h.m = New(Config{
		Files:      files,
		Review:     review.New("Reviewer", now),
		ReviewPath: "/tmp/review.json",
		Theme:      "dark",
		Wrap:       true,
		Now:        func() time.Time { return now },
		Save:       func(string, *review.Review) error { h.saves++; return nil },
	})
	h.send(tea.WindowSizeMsg{Width: 100, Height: 30})
	return h
}

func (h *harness) send(msg tea.Msg) tea.Cmd {
	_, cmd := h.m.Update(msg)
	return cmd
}

func (h *harness) keys(keys ...string) {
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab}
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "ctrl+s":
			msg = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
		default:
			r := []rune(k)[0]
			msg = tea.KeyPressMsg{Code: r, Text: k}
		}
		h.send(msg)
	}
}

func (h *harness) typeText(s string) {
	for _, r := range s {
		h.send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func (h *harness) screen() string {
	return ansi.Strip(h.m.View().Content)
}

func TestCommentLifecycle(t *testing.T) {
	h := newHarness(t)
	m := h.m

	// Cursor starts on the first diff line; move to the added line.
	h.keys("j", "j")
	if l := m.lineAt(m.curPos()); l == nil || l.Kind != diff.Added {
		t.Fatalf("cursor on %+v, want the added line", m.curPos())
	}

	h.keys("c")
	if m.editor == nil {
		t.Fatal("editor did not open")
	}
	h.typeText("Why does a default count as unset?")
	h.keys("tab") // comment → question
	if !strings.Contains(h.screen(), "✎ new comment") {
		t.Errorf("editor not rendered inline:\n%s", h.screen())
	}
	h.keys("ctrl+s")
	if m.editor != nil {
		t.Fatal("editor still open after save")
	}
	if len(m.rev.Comments) != 1 || h.saves != 1 {
		t.Fatalf("comments=%d saves=%d", len(m.rev.Comments), h.saves)
	}
	c := m.rev.Comments[0]
	if c.File != "docs/VALIDATION.md" || c.Side != review.SideNew || c.Line != 2 ||
		c.Kind != review.KindQuestion || c.Status != review.CommentPending {
		t.Errorf("comment = %+v", c)
	}
	if len(c.Code) != 1 || !strings.HasPrefix(c.Code[0], "+| every generator") {
		t.Errorf("code = %q", c.Code)
	}
	screen := h.screen()
	for _, want := range []string{"question · pending", "Why does a default count as unset?", "c1"} {
		if !strings.Contains(screen, want) {
			t.Errorf("thread missing %q:\n%s", want, screen)
		}
	}

	// c on a line with a thread replies to it.
	h.keys("c")
	if m.editor == nil || m.editor.mode != edReply {
		t.Fatal("expected reply editor")
	}
	h.typeText("Answer in the JSON please")
	h.keys("ctrl+s")
	if len(c.Thread) != 2 {
		t.Fatalf("thread has %d messages", len(c.Thread))
	}

	// Resolve and reopen.
	h.keys("x")
	if c.Status != review.CommentResolved {
		t.Errorf("status = %s, want resolved", c.Status)
	}
	h.keys("x")
	if c.Status != review.CommentPending {
		t.Errorf("status = %s, want pending", c.Status)
	}
}

func TestRangeCommentAndSubmit(t *testing.T) {
	h := newHarness(t)
	m := h.m
	h.keys("]") // main.go header
	h.keys("j", "j", "v", "j", "j", "j")
	h.keys("c")
	h.typeText("use constants")
	h.keys("tab", "tab") // comment → question → issue
	h.keys("ctrl+s")
	c := m.rev.Comments[0]
	if c.File != "main.go" || c.StartSide != review.SideOld || c.StartLine != 2 || c.Side != review.SideNew || c.Line != 3 {
		t.Fatalf("range comment = %+v", c)
	}
	if len(c.Code) != 4 || c.Kind != review.KindIssue {
		t.Errorf("code=%q kind=%s", c.Code, c.Kind)
	}

	// File-level comment on the header.
	h.keys("[")
	if !m.curPos().IsHeader() {
		t.Fatalf("cursor at %+v, want a header", m.curPos())
	}
	h.keys("c")
	h.typeText("split this file")
	h.keys("ctrl+s")
	if fc := m.rev.Comments[1]; fc.Side != review.SideFile {
		t.Errorf("file comment side = %s", fc.Side)
	}

	// q with pending comments asks first; s goes to submit.
	h.keys("q")
	if m.overlay != ovQuit || m.done {
		t.Fatal("expected quit confirmation")
	}
	h.keys("s")
	if m.overlay != ovSubmit {
		t.Fatal("expected submit dialog")
	}
	if !strings.Contains(h.screen(), "2 pending will be confirmed") {
		t.Errorf("submit dialog:\n%s", h.screen())
	}
	if m.submit.verdict != 1 {
		t.Errorf("verdict = %d, want request changes preselected for issues", m.submit.verdict)
	}
	h.typeText("Needs work")
	h.keys("ctrl+s")
	if !m.done || !m.result.Submitted {
		t.Fatal("submit should confirm and quit")
	}
	if m.rev.Status != review.StatusSubmitted || len(m.rev.Pending()) != 0 || m.rev.Summary != "Needs work" ||
		m.rev.Verdict != review.VerdictRequestChanges {
		t.Errorf("review = %+v", m.rev)
	}
}

func TestEscDiscardsAfterConfirmation(t *testing.T) {
	h := newHarness(t)
	h.keys("c")
	h.typeText("draft")
	h.keys("esc")
	if h.m.editor == nil {
		t.Fatal("first esc should ask before discarding")
	}
	h.keys("esc")
	if h.m.editor != nil || len(h.m.rev.Comments) != 0 {
		t.Fatal("second esc should discard")
	}
}

func TestFoldAndViewed(t *testing.T) {
	h := newHarness(t)
	m := h.m
	n := len(m.targets)
	h.keys("m")
	if !m.collapsed[0] || !m.rev.IsViewed("docs/VALIDATION.md") {
		t.Fatal("m should mark viewed and fold")
	}
	if len(m.targets) >= n {
		t.Errorf("folding should hide lines: %d → %d", n, len(m.targets))
	}
	if p := m.curPos(); p.File != 1 || !p.IsHeader() {
		t.Errorf("cursor should move to next file, at %+v", p)
	}
	h.keys("Z")
	if !m.collapsed[1] {
		t.Error("Z should fold all")
	}
	h.keys("Z")
	if m.collapsed[0] || m.collapsed[1] {
		t.Error("Z should unfold all")
	}
}

func TestDeleteThread(t *testing.T) {
	h := newHarness(t)
	h.keys("c")
	h.typeText("remove me")
	h.keys("ctrl+s", "d")
	if h.m.overlay != ovDelete {
		t.Fatal("expected delete confirmation")
	}
	h.keys("y")
	if len(h.m.rev.Comments) != 0 {
		t.Fatal("thread not deleted")
	}
}

func TestEditorGrowsWithContent(t *testing.T) {
	h := newHarness(t)
	h.keys("c")
	start := h.m.editor.rowCount
	h.typeText("first")
	for range 6 {
		h.keys("enter")
	}
	h.typeText("last line")
	if h.m.editor.rowCount <= start {
		t.Fatalf("editor rows %d → %d, want growth", start, h.m.editor.rowCount)
	}
	screen := h.screen()
	for _, want := range []string{"first", "last line", "ctrl+s save"} {
		if !strings.Contains(screen, want) {
			t.Errorf("editor missing %q:\n%s", want, screen)
		}
	}
	h.keys("ctrl+s")
	if body := h.m.rev.Comments[0].Thread[0].Body; !strings.HasPrefix(body, "first\n") || !strings.HasSuffix(body, "last line") {
		t.Errorf("body = %q", body)
	}
}

func TestLayoutFitsWidth(t *testing.T) {
	h := newHarness(t)
	h.keys("c")
	h.typeText(strings.Repeat("long text ", 30))
	for i, line := range strings.Split(h.m.View().Content, "\n") {
		if w := ansi.StringWidth(line); w > 100 {
			t.Errorf("line %d is %d wide: %q", i, w, ansi.Strip(line))
		}
	}
}

func TestSnapshotRestoresScreen(t *testing.T) {
	h := newHarness(t)
	var saved *review.Review
	var savedPath string
	h.m.save = func(p string, r *review.Review) error {
		// Round-trip through JSON like a real file.
		data, err := json.Marshal(r)
		if err != nil {
			return err
		}
		saved, savedPath = &review.Review{}, p
		return json.Unmarshal(data, saved)
	}
	h.m.cfg.Patch = patch
	h.m.cfg.ReviewPath = "/tmp/x/.rvw/review.json"

	h.keys("c")
	h.typeText("first comment")
	h.keys("ctrl+s", "]", "j", "v", "j", "j", "c")
	h.typeText("half-typed range comment")
	before := h.m.View().Content

	h.send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	if saved == nil || !strings.HasPrefix(savedPath, "/tmp/x/.rvw/snapshot-") {
		t.Fatalf("snapshot not saved (path %q)", savedPath)
	}
	if saved.Patch != patch || saved.View == nil || saved.View.Editor == nil {
		t.Fatalf("snapshot incomplete: patch=%d view=%+v", len(saved.Patch), saved.View)
	}
	if e := saved.View.Editor; e.Text != "half-typed range comment" || e.Start == nil || e.Mode != "new" {
		t.Errorf("editor state = %+v", e)
	}

	files := diff.Parse(saved.Patch)
	worddiff.AnnotateFiles(files)
	after := Screen(Config{
		Files: files, Review: saved, ReviewPath: savedPath, Theme: "auto", Wrap: false,
		View: saved.View, Now: h.m.now,
	}, saved.View.Width, saved.View.Height)
	if after != before {
		t.Errorf("restored screen differs.\nbefore:\n%s\nafter:\n%s", ansi.Strip(before), ansi.Strip(after))
	}
}

func TestSnapshotRestoresDialogs(t *testing.T) {
	h := newHarness(t)
	var saved *review.Review
	h.m.save = func(_ string, r *review.Review) error { c := *r; saved = &c; return nil }
	h.keys("c")
	h.typeText("x")
	h.keys("ctrl+s", "f")
	h.typeText("main")
	before := h.m.View().Content
	h.send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	if saved.View.Overlay != "files" || saved.View.Filter != "main" {
		t.Fatalf("view = %+v", saved.View)
	}
	after := Screen(Config{Files: h.m.files, Review: saved, Theme: "dark", View: saved.View, Now: h.m.now},
		saved.View.Width, saved.View.Height)
	if after != before {
		t.Errorf("restored dialog differs.\nbefore:\n%s\nafter:\n%s", ansi.Strip(before), ansi.Strip(after))
	}
}
