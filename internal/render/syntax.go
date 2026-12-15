package render

import (
	"fmt"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gusfcarvalho/rvw/internal/diagram"
	"github.com/gusfcarvalho/rvw/internal/diff"
)

// Only foreground and font attributes come from the language. The
// background belongs to the diff, selection and cursor. Word emphasis
// takes precedence over every syntax style.
const (
	baseStyle = iota
	wordStyle
	noteStyle
	keywordStyle
	typeStyle
	stringStyle
	numberStyle
	commentStyle
	functionStyle
	headingStyle
	strongStyle
	emphasisStyle
	styleCount
)

func syntaxStyle(t chroma.TokenType) uint8 {
	switch t {
	case chroma.GenericHeading, chroma.GenericSubheading:
		return headingStyle
	case chroma.GenericStrong:
		return strongStyle
	case chroma.GenericEmph:
		return emphasisStyle
	case chroma.KeywordType, chroma.NameClass, chroma.NameNamespace, chroma.NameTag, chroma.NameBuiltin:
		return typeStyle
	case chroma.NameAttribute, chroma.NameDecorator, chroma.NameFunction, chroma.NameProperty:
		return functionStyle
	case chroma.NameConstant, chroma.KeywordConstant:
		return numberStyle
	}
	switch t.Category() {
	case chroma.Keyword, chroma.Operator:
		return keywordStyle
	case chroma.Comment:
		return commentStyle
	case chroma.Literal:
		if t.InSubCategory(chroma.Number) {
			return numberStyle
		}
		return stringStyle
	}
	return baseStyle
}

func (r *Renderer) palette(ls lineStyles) [styleCount]Style {
	t := r.Theme
	p := [styleCount]Style{
		baseStyle: ls.base, wordStyle: ls.emph,
		noteStyle:     {Fg: t.Dim, Italic: true},
		keywordStyle:  {Fg: t.SyntaxKeyword, Bold: true},
		typeStyle:     {Fg: t.Accent},
		stringStyle:   {Fg: t.SyntaxString},
		numberStyle:   {Fg: t.SyntaxNumber},
		commentStyle:  {Fg: t.SyntaxComment, Italic: true},
		functionStyle: {Fg: t.SyntaxFunction},
		headingStyle:  {Fg: t.Accent, Bold: true},
		strongStyle:   {Fg: t.Fg, Bold: true},
		emphasisStyle: {Fg: t.Fg, Italic: true},
	}
	for i := noteStyle; i < len(p); i++ {
		p[i].Bg = ls.base.Bg
	}
	return p
}

func (r *Renderer) diagramRows(v LineView, o Options) []string {
	b := v.Block
	width := o.Width
	if width <= 0 {
		width = 112
	}
	gw := GutterWidth(v.NumWidth)
	var rows []string
	draw := func(s *diagram.Scene, kind diff.LineKind, version string) {
		if s == nil {
			return
		}
		ls := r.lineStyles(kind, v.Highlight)
		ink := Style{Fg: r.Theme.HunkFg, Bg: ls.base.Bg}
		heading := fmt.Sprintf("╭─ %s · %s", s.Kind, version)
		if o.Interactive {
			heading += "   P source"
			if kind != diff.Removed || b.After == nil {
				heading += " · Y save .excalidraw"
			}
		}
		body := s.Draw(max(8, width-gw-2))
		for i, line := range append(append([]string{heading}, body...), "╰────") {
			gutter := strings.Repeat(" ", gw-2)
			st := ink
			if i == 0 {
				oldNo, newNo := "", ""
				if kind != diff.Added {
					oldNo = fmt.Sprint(b.OldNo)
				}
				if kind != diff.Removed {
					newNo = fmt.Sprint(b.NewNo)
				}
				gutter = fmt.Sprintf(" %*s %*s  %s", v.NumWidth, oldNo, v.NumWidth, newNo, ls.signText)
				st.Bold = true
			} else if i <= len(body) {
				line = "│ " + line
			}
			line = ansi.Truncate(line, max(0, width-gw), "…")
			text := r.Mark(v.Highlight) + ls.sign.Render(gutter) + st.Render(" "+line+strings.Repeat(" ", max(0, width-gw-ansi.StringWidth(line)))) + ansi.ResetStyle
			rows = append(rows, text)
		}
	}
	if b.Context {
		draw(b.After, diff.Context, "context")
		return rows
	}
	draw(b.Before, diff.Removed, "before")
	draw(b.After, diff.Added, "after")
	return rows
}
