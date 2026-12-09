package review

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gusfcarvalho/rvw/internal/diff"
)

const patch = `diff --git a/a.go b/a.go
--- a/a.go
+++ b/a.go
@@ -1,4 +1,4 @@
 package a
-var x = 1
+var x = 2
 var y = 3
 var z = 4
`

func comment(side Side, line int, code ...string) *Comment {
	return &Comment{ID: "c1", File: "a.go", Side: side, Line: line, Code: code, Kind: KindIssue, Status: CommentPending}
}

func TestLocateExact(t *testing.T) {
	files := diff.Parse(patch)
	pos, ok := Locate(files, comment(SideNew, 2, "+var x = 2"))
	if !ok || pos != (Position{0, 0, 2}) {
		t.Fatalf("Locate = %+v, %v", pos, ok)
	}
	pos, ok = Locate(files, comment(SideOld, 2, "-var x = 1"))
	if !ok || pos != (Position{0, 0, 1}) {
		t.Fatalf("Locate old = %+v, %v", pos, ok)
	}
}

func TestLocateFollowsMovedLine(t *testing.T) {
	files := diff.Parse(patch)
	c := comment(SideNew, 7, " var z = 4")
	c.StartSide, c.StartLine = SideNew, 6
	pos, ok := Locate(files, c)
	if !ok || pos != (Position{0, 0, 4}) {
		t.Fatalf("Locate = %+v, %v", pos, ok)
	}
	if c.Line != 4 || c.StartLine != 3 {
		t.Errorf("lines not updated: start=%d line=%d", c.StartLine, c.Line)
	}
}

func TestIndexMarksOutdatedAndDetached(t *testing.T) {
	files := diff.Parse(patch)
	gone := comment(SideNew, 2, "+var x = 42")
	other := comment(SideNew, 1, "+x")
	other.File = "elsewhere.go"
	file := &Comment{ID: "c3", File: "a.go", Side: SideFile}
	a := Index(files, []*Comment{gone, other, file})
	if !gone.Outdated || other.Outdated == false && len(a.Detached) != 1 {
		t.Fatalf("outdated=%v detached=%d", gone.Outdated, len(a.Detached))
	}
	header := Position{0, -1, -1}
	if got := a.At[header]; len(got) != 2 {
		t.Fatalf("header threads = %d, want outdated + file comment", len(got))
	}
	if n, p := a.FileThreads(0); n != 2 || p != 1 {
		t.Errorf("FileThreads = %d, %d", n, p)
	}
}

func TestSaveLoadSubmit(t *testing.T) {
	dir := t.TempDir()
	path := DefaultPath(dir)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	r := New("me", now)
	c := comment(SideNew, 2, "+var x = <2>")
	c.ID = r.NextID()
	r.Comments = append(r.Comments, c)
	if r.NextID() != "c2" {
		t.Errorf("NextID = %s", r.NextID())
	}
	r.Submit(VerdictRequestChanges, "  fix it  ", now)
	if c.Status != CommentSubmitted || r.Status != StatusSubmitted || r.Summary != "fix it" {
		t.Fatalf("submit did not confirm: %+v %+v", c, r)
	}
	if err := Save(path, r); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `+var x = <2>`) {
		t.Errorf("review should not HTML-escape code:\n%s", data)
	}
	if ig, err := os.ReadFile(filepath.Join(dir, ".rvw", ".gitignore")); err != nil || string(ig) != "*\n" {
		t.Errorf(".gitignore = %q, %v", ig, err)
	}
	got, err := Load(path)
	if err != nil || got == nil {
		t.Fatalf("Load = %v, %v", got, err)
	}
	if got.Instructions == "" || got.Verdict != VerdictRequestChanges || len(got.Comments) != 1 {
		t.Errorf("round trip lost data: %+v", got)
	}

	missing, err := Load(filepath.Join(dir, "nope.json"))
	if missing != nil || err != nil {
		t.Errorf("Load(missing) = %v, %v", missing, err)
	}
}

func TestTouchReopens(t *testing.T) {
	now := time.Now()
	r := New("me", now)
	r.Submit(VerdictApprove, "", now)
	r.Comments = append(r.Comments, comment(SideNew, 1))
	r.Touch(now)
	if r.Status != StatusInProgress {
		t.Errorf("status = %s, want in_progress after new pending comment", r.Status)
	}
}

func TestLineRange(t *testing.T) {
	c := &Comment{File: "f", Side: SideNew, Line: 8, StartSide: SideOld, StartLine: 6}
	if got := c.Location(); got != "f:-6..+8" {
		t.Errorf("Location = %q", got)
	}
	c.StartSide = SideNew
	if got := c.Location(); got != "f:6-8" {
		t.Errorf("Location = %q", got)
	}
}

func TestMarkdown(t *testing.T) {
	r := New("me", time.Now())
	c := comment(SideNew, 2, "+var x = 2")
	c.Thread = []Message{{Author: "me", Role: RoleReviewer, Body: "why?\nreally"}, {Author: "bot", Role: RoleAssistant, Body: "because"}}
	r.Comments = append(r.Comments, c)
	md := Markdown(r)
	for _, want := range []string{"## c1 · issue · `a.go:2`", "+var x = 2", "> **me**\n> why?\n> really", "> **bot**\n> because"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown missing %q:\n%s", want, md)
		}
	}
}
