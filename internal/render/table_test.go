package render

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/pretty"
	"github.com/gusfcarvalho/rvw/internal/worddiff"
)

func TestTableAlignmentAndHighlights(t *testing.T) {
	files := diff.Parse("--- a/readme.md\n+++ b/readme.md\n@@ -1,4 +1,4 @@\n Name | State | Count\n :--- | :---: | ---:\n | 東京 | OK | 4 |\n-| Oslo | Pending | 120 |\n+| Oslo | Ready | 120 |\n")
	worddiff.AnnotateFiles(files)
	f := files[0]
	format := pretty.Format(f, nil)
	for _, theme := range []Theme{DarkTheme(), LightTheme()} {
		r := New(theme, 4)
		var out []string
		for _, l := range f.Hunks[0].Lines {
			v := LineView{Line: l, NumWidth: 3, Format: format[l], Highlight: HLCursor}
			rows := r.Line(v, Options{Width: 70, Wrap: true})
			for _, row := range rows {
				if ansi.StringWidth(row) != 70 {
					t.Errorf("bad width %q", ansi.Strip(row))
				}
				out = append(out, ansi.Strip(row))
			}
			if l.Kind != diff.Context {
				ls := r.lineStyles(l.Kind, HLCursor)
				want := map[diff.LineKind]string{diff.Removed: "Pending", diff.Added: "Ready"}[l.Kind]
				if !strings.Contains(rows[0], ls.emph.Render(want)) || !strings.Contains(rows[0], ls.base.Render("Oslo")) {
					t.Fatalf("lost word or cursor style in %q", rows[0])
				}
			}
			raw := r.Line(v, Options{Raw: true})
			if len(raw) != 1 || !strings.Contains(ansi.Strip(raw[0]), l.Content) {
				t.Fatalf("raw %q", raw)
			}
		}
		text := strings.Join(out, "\n")
		for _, want := range []string{"╭──────┬─────────┬───────╮", "│ Name │  State  │ Count │", "├──────┼─────────┼───────┤", "│ 東京 │   OK    │     4 │", "- │ Oslo │ Pending │   120 │", "+ │ Oslo │  Ready  │   120 │", "╰──────┴─────────┴───────╯"} {
			if !strings.Contains(text, want) {
				t.Errorf("missing %q in\n%s", want, text)
			}
		}
	}
}

func TestTableWrapAndScroll(t *testing.T) {
	f := diff.Parse("--- /dev/null\n+++ b/doc.md\n@@ -0,0 +1,3 @@\n+Key | Description\n+--- | ---\n+foo | café \\| tea and `a|b` and more text here\n")[0]
	l := f.Hunks[0].Lines[2]
	v := LineView{Line: l, NumWidth: 3, Format: pretty.Format(f, nil)[l]}
	r := New(DarkTheme(), 4)
	wrapped := r.Line(v, Options{Width: 38, Wrap: true})
	if len(wrapped) < 4 {
		t.Fatal("long cell did not wrap")
	}
	for _, row := range wrapped {
		if ansi.StringWidth(row) != 38 {
			t.Fatalf("bad width %q", ansi.Strip(row))
		}
	}
	text := ansi.Strip(strings.Join(wrapped, "\n"))
	if !strings.Contains(text, "café | tea") || !strings.Contains(text, "`a|b`") || strings.Count(text, "foo") != 1 || strings.Count(text, "+") != 1 {
		t.Fatal(text)
	}
	right := r.Line(v, Options{Width: 38, XOffset: 25})
	if got := ansi.Strip(right[0]); !strings.Contains(got, "more text here") || strings.Contains(got, "foo") {
		t.Fatal(got)
	}
	narrow := r.Line(v, Options{Width: 23, Wrap: true})
	if !strings.Contains(ansi.Strip(narrow[0]), "foo |") {
		t.Fatal("expected source when columns cannot fit")
	}
}
