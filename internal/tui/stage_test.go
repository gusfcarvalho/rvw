package tui

import (
	"errors"
	"strings"
	"testing"
)

func TestStageSelection(t *testing.T) {
	h := newHarness(t)
	var patches []string
	stage := func(patch string, inWorktree bool) error {
		if inWorktree {
			t.Error("selection checked against the working tree")
		}
		patches = append(patches, patch)
		return nil
	}
	h.keys("right", "j", "j", "v", "j", "A")
	if h.m.overlay != ovNone || !strings.Contains(h.screen(), "live working tree") {
		t.Fatal(h.screen())
	}
	h.m.cfg.StagePatch = stage
	h.keys("A")
	if got := h.screen(); !strings.Contains(got, "Stage selected lines?") || !strings.Contains(got, "2 changed lines") || len(patches) != 0 {
		t.Fatal(got)
	}
	h.keys("enter")
	want := "diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1,4 +1,4 @@\n package main\n-var a = 1\n+var a = 10\n var b = 2\n var c = 3\n"
	if len(patches) != 1 || patches[0] != want {
		t.Fatalf("patches %q", patches)
	}
	if got := h.screen(); !strings.Contains(got, "Staged 2 lines of main.go") || !strings.Contains(got, "✓ 2 staged") || h.m.selStart >= 0 {
		t.Fatal(got)
	}

	// Lines staged before are part of the base the next patch applies to.
	h.keys("v", "k", "A")
	if !strings.Contains(h.screen(), "no unstaged changes") {
		t.Fatal(h.screen())
	}
	h.keys("esc", "j", "j", "v", "j", "A", "y")
	want = "diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1,4 +1,4 @@\n package main\n var a = 10\n-var b = 2\n+var b = 20\n var c = 3\n"
	if len(patches) != 2 || patches[1] != want {
		t.Fatalf("patches %q", patches)
	}

	h.m.cfg.StagePatch = func(string, bool) error { return errors.New("does not apply to the index: patch failed") }
	h.keys("left", "j", "v", "j", "A", "enter")
	if !h.m.statusErr || !strings.Contains(h.screen(), "patch failed") || h.m.stagedCount(0) != 0 {
		t.Fatal(h.screen())
	}
}

func TestStageReplyChange(t *testing.T) {
	h := replyHarness(t, false)
	var patches []string
	h.m.cfg.StagePatch = func(patch string, inWorktree bool) error {
		if !inWorktree {
			t.Error("reply change not checked against the working tree")
		}
		patches = append(patches, patch)
		return nil
	}
	h.keys("A")
	if !strings.Contains(h.screen(), "open a reply's changes") {
		t.Fatal(h.screen())
	}
	h.keys("j", "enter")
	if !strings.Contains(h.screen(), "A stage") {
		t.Fatal(h.screen())
	}
	h.keys("A")
	if got := h.screen(); !strings.Contains(got, "Stage this change?") || !strings.Contains(got, "app.go") {
		t.Fatal(got)
	}
	h.keys("enter")
	want := "diff --git a/app.go b/app.go\n--- a/app.go\n+++ b/app.go\n@@ -10,1 +10,1 @@\n-before\n+latest c2\n"
	if len(patches) != 1 || patches[0] != want {
		t.Fatalf("patches %q", patches)
	}
	if got := h.screen(); !strings.Contains(got, "✓ staged") || !strings.Contains(got, "Staged the change to app.go") {
		t.Fatal(got)
	}
	// The mark survives switching replies, and a change stages once.
	h.keys("tab", "tab", "A")
	if !strings.Contains(h.screen(), "already staged") || len(patches) != 1 {
		t.Fatal(h.screen())
	}
	h.keys("right", "right", "A", "enter")
	if len(patches) != 2 || !strings.Contains(patches[1], "new file mode 100644\n--- /dev/null\n+++ b/app_test.go\n@@ -0,0 +1,1 @@\n+test c2\n") {
		t.Fatalf("patches %q", patches)
	}
	// A block that is not a patch is shown as text and cannot be staged.
	h.keys("tab", "A")
	if !strings.Contains(h.screen(), "could not be read as a patch") {
		t.Fatal(h.screen())
	}
}
