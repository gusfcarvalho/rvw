package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/review"
)

// underlined returns the text rendered with the underline attribute.
func underlined(s string) []string {
	var out []string
	var cur strings.Builder
	on := false
	p := ansi.NewParser()
	state := byte(0)
	for len(s) > 0 {
		seq, _, n, newState := ansi.DecodeSequence(s, state, p)
		state = newState
		if ansi.HasCsiPrefix(seq) && strings.HasSuffix(seq, "m") {
			params := strings.Split(strings.TrimSuffix(seq[2:], "m"), ";")
			if on && cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
			on = false
			for _, prm := range params {
				if prm == "4" {
					on = true
				}
			}
		} else if on && !strings.HasPrefix(seq, "\x1b") {
			cur.WriteString(seq)
		}
		s = s[n:]
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func TestLineUnderlinesChangedWords(t *testing.T) {
	r := New(DarkTheme(), 4)
	l := &diff.Line{Kind: diff.Added, NewNo: 5, Content: "with the inline fields listed; a default counts as unset |", Segments: []diff.Segment{
		{Text: "with the inline fields listed"},
		{Text: "; a default counts as unset", Changed: true},
		{Text: " |"},
	}}
	rows := r.Line(LineView{Line: l, NumWidth: 3}, Options{})
	if len(rows) != 1 {
		t.Fatalf("got %d rows", len(rows))
	}
	if got := underlined(rows[0]); len(got) != 1 || got[0] != "; a default counts as unset" {
		t.Errorf("underlined = %q", got)
	}
	if plain := ansi.Strip(rows[0]); !strings.Contains(plain, "  5  + with") {
		t.Errorf("gutter missing in %q", plain)
	}
}

func TestLineWrapsToWidth(t *testing.T) {
	r := New(DarkTheme(), 4)
	l := &diff.Line{Kind: diff.Context, OldNo: 1, NewNo: 1, Content: strings.Repeat("word ", 40)}
	o := Options{Width: 60, Wrap: true}
	rows := r.Line(LineView{Line: l, NumWidth: 3}, o)
	if len(rows) < 3 {
		t.Fatalf("expected wrapping, got %d rows", len(rows))
	}
	for _, row := range rows {
		if w := ansi.StringWidth(row); w != 60 {
			t.Errorf("row width = %d, want 60: %q", w, ansi.Strip(row))
		}
	}
	o.Wrap = false
	rows = r.Line(LineView{Line: l, NumWidth: 3}, o)
	if len(rows) != 1 || !strings.HasSuffix(strings.TrimRight(ansi.Strip(rows[0]), " "), "›") {
		t.Errorf("expected one truncated row, got %q", rows)
	}
}

func TestTabsAndControlChars(t *testing.T) {
	r := New(DarkTheme(), 4)
	l := &diff.Line{Kind: diff.Context, Content: "\tx\r"}
	plain := ansi.Strip(r.Line(LineView{Line: l, NumWidth: 3}, Options{})[0])
	if !strings.HasSuffix(plain, "    x␍") {
		t.Errorf("got %q", plain)
	}
}

func TestPrintIncludesThreads(t *testing.T) {
	files := diff.Parse("diff --git a/a b/a\n--- a/a\n+++ b/a\n@@ -1 +1 @@\n-old\n+new\n")
	c := &review.Comment{ID: "c1", File: "a", Side: review.SideNew, Line: 1, Code: []string{"+new"},
		Kind: review.KindQuestion, Status: review.CommentPending,
		Thread: []review.Message{{Author: "me", Body: "why new?"}}}
	var buf bytes.Buffer
	r := New(LightTheme(), 4)
	if err := r.Print(&buf, files, review.Index(files, []*review.Comment{c}), Options{Width: 80, Wrap: true}, true); err != nil {
		t.Fatal(err)
	}
	out := ansi.Strip(buf.String())
	for _, want := range []string{"M  a", "- old", "+ new", "question", "why new?", "c1"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}
