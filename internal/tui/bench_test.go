package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/review"
	"github.com/gusfcarvalho/rvw/internal/worddiff"
)

// largePatch builds a diff of files×lines changed line pairs.
func largePatch(files, lines int) string {
	var b strings.Builder
	for f := range files {
		fmt.Fprintf(&b, "diff --git a/f%d.go b/f%d.go\n--- a/f%d.go\n+++ b/f%d.go\n@@ -1,%d +1,%d @@\n", f, f, f, f, lines*2, lines*2)
		for l := range lines {
			fmt.Fprintf(&b, " \tctx := computeSomething(%d, \"some context line\")\n", l)
			fmt.Fprintf(&b, "-\tvalue%d := oldFunction(arg, %d) // a comment here\n", l, l)
			fmt.Fprintf(&b, "+\tvalue%d := newFunction(arg, %d, extra) // a comment here\n", l, l)
		}
	}
	return b.String()
}

func BenchmarkLargeDiff(b *testing.B) {
	patch := largePatch(100, 200) // 60k diff lines
	for b.Loop() {
		files := diff.Parse(patch)
		worddiff.AnnotateFiles(files)
		m := New(Config{Files: files, Review: review.New("r", time.Now()), Theme: "dark", Wrap: true,
			Save: func(string, *review.Review) error { return nil }})
		m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
		m.View()
	}
}

func BenchmarkEditorKeystroke(b *testing.B) {
	files := diff.Parse(largePatch(100, 200))
	worddiff.AnnotateFiles(files)
	m := New(Config{Files: files, Review: review.New("r", time.Now()), Theme: "dark", Wrap: true,
		Save: func(string, *review.Review) error { return nil }})
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
	m.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	for b.Loop() {
		m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
		m.View()
	}
}
