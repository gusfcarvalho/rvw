// Package render turns parsed diffs and review threads into styled terminal
// rows. It is shared by the interactive TUI and the non-interactive printer.
package render

import (
	"image/color"

	"charm.land/lipgloss/v2"

	"github.com/gusfcarvalho/rvw/internal/review"
)

// Theme is the color palette used for rendering.
type Theme struct {
	Dark bool

	Fg     color.Color // primary text on panels (nil: terminal default)
	Dim    color.Color
	Accent color.Color

	CtxCursorBg color.Color

	AddBg, AddEmphBg, AddEmphFg, AddSign, AddGutterBg, AddCursorBg color.Color
	DelBg, DelEmphBg, DelEmphFg, DelSign, DelGutterBg, DelCursorBg color.Color

	HunkFg, HunkBg       color.Color
	FileFg, FileBg       color.Color
	FileCursorBg         color.Color
	PanelBg              color.Color
	Pending, Ok, Warning color.Color

	SyntaxKeyword, SyntaxString, SyntaxNumber, SyntaxFunction, SyntaxComment color.Color
	Kinds                                                                    map[review.Kind]color.Color
}

var hex = lipgloss.Color

// DarkTheme is tuned for dark terminal backgrounds.
func DarkTheme() Theme {
	return Theme{
		Dark:          true,
		SyntaxKeyword: hex("#d2a8ff"), SyntaxString: hex("#a5d6ff"), SyntaxNumber: hex("#ffc680"),
		SyntaxFunction: hex("#68dfcd"), SyntaxComment: hex("#9caabd"),
		Fg:          hex("#e6edf3"),
		Dim:         hex("#8b949e"),
		Accent:      hex("#58a6ff"),
		CtxCursorBg: hex("#262c36"),

		AddBg:       hex("#13271c"),
		AddEmphBg:   hex("#226b3a"),
		AddEmphFg:   hex("#d2ffd9"),
		AddSign:     hex("#3fb950"),
		AddGutterBg: hex("#1a3826"),
		AddCursorBg: hex("#1d3d29"),

		DelBg:       hex("#2b1519"),
		DelEmphBg:   hex("#7d2730"),
		DelEmphFg:   hex("#ffe0dc"),
		DelSign:     hex("#f85149"),
		DelGutterBg: hex("#3d1d22"),
		DelCursorBg: hex("#46212a"),

		HunkFg:       hex("#79c0ff"),
		HunkBg:       hex("#121d2f"),
		FileFg:       hex("#f0f6fc"),
		FileBg:       hex("#2d333b"),
		FileCursorBg: hex("#3b4452"),
		PanelBg:      hex("#161b22"),
		Pending:      hex("#e3b341"),
		Ok:           hex("#3fb950"),
		Warning:      hex("#f0883e"),

		Kinds: map[review.Kind]color.Color{
			review.KindComment:    hex("#58a6ff"),
			review.KindQuestion:   hex("#d2a8ff"),
			review.KindIssue:      hex("#ff7b72"),
			review.KindSuggestion: hex("#e3b341"),
			review.KindNit:        hex("#8b949e"),
		},
	}
}

// LightTheme is tuned for light terminal backgrounds.
func LightTheme() Theme {
	return Theme{
		SyntaxKeyword: hex("#8250df"), SyntaxString: hex("#0a4f86"), SyntaxNumber: hex("#974203"),
		SyntaxFunction: hex("#00675d"), SyntaxComment: hex("#52616d"),
		Fg:          hex("#1f2328"),
		Dim:         hex("#656d76"),
		Accent:      hex("#0969da"),
		CtxCursorBg: hex("#eaeef2"),

		AddBg:       hex("#e6ffec"),
		AddEmphBg:   hex("#9be9a8"),
		AddEmphFg:   hex("#033a16"),
		AddSign:     hex("#1a7f37"),
		AddGutterBg: hex("#ccffd8"),
		AddCursorBg: hex("#c6f6d0"),

		DelBg:       hex("#ffebe9"),
		DelEmphBg:   hex("#ffb3ad"),
		DelEmphFg:   hex("#67060c"),
		DelSign:     hex("#cf222e"),
		DelGutterBg: hex("#ffd7d5"),
		DelCursorBg: hex("#ffd2cc"),

		HunkFg:       hex("#0550ae"),
		HunkBg:       hex("#ddf4ff"),
		FileFg:       hex("#1f2328"),
		FileBg:       hex("#d0d7de"),
		FileCursorBg: hex("#afb8c1"),
		PanelBg:      hex("#f6f8fa"),
		Pending:      hex("#9a6700"),
		Ok:           hex("#1a7f37"),
		Warning:      hex("#bc4c00"),

		Kinds: map[review.Kind]color.Color{
			review.KindComment:    hex("#0969da"),
			review.KindQuestion:   hex("#8250df"),
			review.KindIssue:      hex("#cf222e"),
			review.KindSuggestion: hex("#9a6700"),
			review.KindNit:        hex("#656d76"),
		},
	}
}

// KindColor returns the color associated with a comment kind.
func (t Theme) KindColor(k review.Kind) color.Color {
	if c, ok := t.Kinds[k]; ok {
		return c
	}
	return t.Accent
}
