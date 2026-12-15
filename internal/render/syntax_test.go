package render

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/pretty"
	"github.com/gusfcarvalho/rvw/internal/worddiff"
)

func TestLanguageAndDiffColors(t *testing.T) {
	files := diff.Parse("diff --git a/x.go b/x.go\n--- a/x.go\n+++ b/x.go\n@@ -1 +1 @@\n-const version = 123\n+const version = 456\n")
	worddiff.AnnotateFiles(files)
	format := pretty.Format(files[0], nil)
	for _, theme := range []Theme{DarkTheme(), LightTheme()} {
		r := New(theme, 4)
		for _, l := range files[0].Hunks[0].Lines {
			for _, hl := range []Highlight{HLNone, HLCursor, HLSelected} {
				v := LineView{Line: l, Format: format[l], Highlight: hl, NumWidth: 3}
				row := r.Line(v, Options{})[0]
				raw := r.Line(v, Options{Raw: true})[0]
				ls := r.lineStyles(l.Kind, hl)
				keyword := Style{Fg: theme.SyntaxKeyword, Bg: ls.base.Bg, Bold: true}.Render("const")
				if !strings.Contains(row, keyword) || strings.Contains(raw, keyword) || ansi.Strip(row) != ansi.Strip(raw) || !strings.Contains(row, ls.emph.Render(l.Content[len(l.Content)-3:])) {
					t.Fatalf("lost syntax or word highlight on %q: %q", l.Content, row)
				}
			}
		}
	}
}

func TestFencesAndFallback(t *testing.T) {
	files := diff.Parse("diff --git a/doc.md b/doc.md\n--- /dev/null\n+++ b/doc.md\n@@ -0,0 +1,7 @@\n+# Intro\n+```go\n+const msg = \"hello\"\n+```\n+~~~excalidraw\n+{missing JSON}\n+~~~\n")
	f := files[0]
	format := pretty.Format(f, nil)
	r := New(DarkTheme(), 4)
	var rows []string
	for _, l := range f.Hunks[0].Lines {
		lv := LineView{Line: l, Format: format[l], NumWidth: 3}
		if lv.Format != nil && lv.Format.Block != nil {
			t.Fatal("invalid scene hid source")
		}
		rows = append(rows, r.Line(lv, Options{Width: 60})...)
	}
	if len(rows) != 7 || !strings.Contains(ansi.Strip(rows[1]), "╭─ go") || !strings.Contains(rows[2], r.palette(r.lineStyles(diff.Added, HLNone))[stringStyle].Render("\"hello\"")) || !strings.Contains(ansi.Strip(rows[5]), "{missing JSON}") {
		t.Fatal(strings.Join(rows, "\n"))
	}
	for _, row := range rows {
		if ansi.StringWidth(row) != 60 {
			t.Errorf("bad width %d", ansi.StringWidth(row))
		}
	}
}
