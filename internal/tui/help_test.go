package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestReplyHelp(t *testing.T) {
	h := replyHarness(t, false)
	h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	check := func() {
		t.Helper()
		before := h.screen()
		h.keys("?")
		screen := strings.Join(strings.Fields(h.screen()), " ")
		for _, want := range []string{"t switch between the conversation and the diff", "←/→ or p/n", "tab/shift+tab"} {
			if !strings.Contains(screen, want) {
				t.Fatalf("help missing %q:\n%s", want, h.screen())
			}
		}
		h.keys("esc")
		if h.screen() != before {
			t.Fatal("closing help changed the review")
		}
	}
	check() // summary cards
	h.keys("enter", "n")
	check() // reply diff
	h.keys("t")
	if !strings.Contains(h.screen(), "t diff") {
		t.Fatal(h.screen())
	}
	check() // conversation
	h.keys("t", "R")
	check() // main diff
}

func TestScrollableHelp(t *testing.T) {
	h := newHarness(t)
	h.send(tea.WindowSizeMsg{Width: 46, Height: 12})
	before := h.screen()
	h.keys("?")
	first := h.screen()
	if !strings.Contains(first, "↑↓ scroll") || !strings.Contains(first, "esc close") {
		t.Fatal(first)
	}
	h.keys("j")
	if h.screen() == first || h.m.overlay != ovHelp {
		t.Fatal("help did not scroll")
	}
	h.keys("G")
	last := h.screen()
	if !strings.Contains(last, "discard a draft") || !strings.Contains(last, "Drafts are saved") {
		t.Fatal(last)
	}
	for _, line := range h.m.helpView() {
		if ansi.StringWidth(line) > h.m.width {
			t.Fatalf("help overflows: %q", ansi.Strip(line))
		}
	}
	cfg := h.m.cfg
	cfg.View = h.m.captureView()
	if Screen(cfg, 46, 12) != h.m.View().Content {
		t.Fatal("snapshot lost the help scroll position")
	}
	h.keys("g")
	if h.screen() != first {
		t.Fatal("home did not return to the start of help")
	}
	h.keys("esc")
	if h.screen() != before {
		t.Fatal("scrolling help moved the underlying diff")
	}
}
