package render

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/pretty"
	"github.com/gusfcarvalho/rvw/internal/review"
)

// Options control the geometry of rendered rows.
type Options struct {
	// Width is the total row width. 0 means unlimited: rows are neither
	// padded nor wrapped.
	Width int
	// Wrap soft-wraps long lines; otherwise they are truncated.
	Wrap bool
	// XOffset scrolls unwrapped lines horizontally.
	XOffset          int
	Raw, Interactive bool
}

// Highlight is the cursor state of a row.
type Highlight int

// Highlight states.
const (
	HLNone Highlight = iota
	HLCursor
	HLSelected
)

// Renderer renders diff rows with a theme.
type Renderer struct {
	Theme    Theme
	TabWidth int
	Blob     func(string) []byte
}

// New returns a renderer.
func New(t Theme, tabWidth int) *Renderer {
	if tabWidth <= 0 {
		tabWidth = 4
	}
	return &Renderer{Theme: t, TabWidth: tabWidth}
}

// Style describes an SGR style. Nil colors use the terminal defaults.
type Style struct {
	Fg, Bg                         color.Color
	Bold, Faint, Italic, Underline bool
}

// SGR returns the escape sequence that resets attributes and applies s.
func (s Style) SGR() string {
	st := ansi.Style{}.Reset()
	if s.Bold {
		st = st.Bold()
	}
	if s.Faint {
		st = st.Faint()
	}
	if s.Italic {
		st = st.Italic(true)
	}
	if s.Underline {
		st = st.Underline(true)
	}
	if s.Fg != nil {
		st = st.ForegroundColor(s.Fg)
	}
	if s.Bg != nil {
		st = st.BackgroundColor(s.Bg)
	}
	return st.String()
}

// Render prefixes text with the style's escape sequence. Callers end rows
// with a reset.
func (s Style) Render(text string) string { return s.SGR() + text }

// NumWidth is the width of the line-number columns for a file.
func NumWidth(f *diff.File) int {
	return max(3, len(strconv.Itoa(f.MaxLineNo())))
}

// GutterWidth is the width of the gutter preceding line content.
func GutterWidth(numW int) int { return 2*numW + 7 }

// LineView is a diff line to render.
type LineView struct {
	Line       *diff.Line
	NumWidth   int
	Highlight  Highlight
	Format     *pretty.Line
	Block      *pretty.Block
	WithSource bool // also render the anchored source line below a preview
	// Thread is the color of the thread indicator; nil when the line has no
	// comment.
	Thread color.Color
	// Staged marks a line staged on its own (shown when it has no thread).
	Staged bool
}

type lineStyles struct {
	base, emph, gutter, sign Style
	signText                 string
}

func (r *Renderer) lineStyles(kind diff.LineKind, hl Highlight) lineStyles {
	t := r.Theme
	var ls lineStyles
	switch kind {
	case diff.Added:
		ls.base = Style{Bg: t.AddBg}
		ls.emph = Style{Fg: t.AddEmphFg, Bg: t.AddEmphBg, Bold: true, Underline: true}
		ls.gutter = Style{Fg: t.Dim, Bg: t.AddGutterBg}
		ls.sign = Style{Fg: t.AddSign, Bg: t.AddGutterBg, Bold: true}
		ls.signText = "+"
		if hl != HLNone {
			ls.base.Bg = t.AddCursorBg
		}
	case diff.Removed:
		ls.base = Style{Bg: t.DelBg}
		ls.emph = Style{Fg: t.DelEmphFg, Bg: t.DelEmphBg, Bold: true, Underline: true}
		ls.gutter = Style{Fg: t.Dim, Bg: t.DelGutterBg}
		ls.sign = Style{Fg: t.DelSign, Bg: t.DelGutterBg, Bold: true}
		ls.signText = "-"
		if hl != HLNone {
			ls.base.Bg = t.DelCursorBg
		}
	default:
		ls.gutter = Style{Fg: t.Dim}
		ls.sign = ls.gutter
		ls.signText = " "
		if hl != HLNone {
			ls.base.Bg = t.CtxCursorBg
			ls.gutter.Bg = t.CtxCursorBg
			ls.sign.Bg = t.CtxCursorBg
		}
	}
	if hl != HLNone {
		ls.gutter.Fg = t.Accent
		ls.gutter.Bold = true
	}
	return ls
}

// Mark renders the leftmost column, which shows the cursor or selection.
func (r *Renderer) Mark(hl Highlight) string {
	switch hl {
	case HLCursor:
		return Style{Fg: r.Theme.Accent, Bold: true}.Render("▌")
	case HLSelected:
		return Style{Fg: r.Theme.Accent}.Render("▎")
	default:
		return ansi.ResetStyle + " "
	}
}

func (r *Renderer) writeGutter(b *strings.Builder, v LineView, ls lineStyles, first bool) {
	l := v.Line
	num := func(n int) string {
		if n == 0 {
			return strings.Repeat(" ", v.NumWidth)
		}
		return fmt.Sprintf("%*d", v.NumWidth, n)
	}
	b.WriteString(r.Mark(v.Highlight))
	if first {
		b.WriteString(ls.gutter.Render(" " + num(l.OldNo) + " " + num(l.NewNo) + " "))
		if v.Thread != nil {
			ind := ls.gutter
			ind.Fg, ind.Bold = v.Thread, true
			b.WriteString(ind.Render("●"))
		} else if v.Staged {
			ind := ls.gutter
			ind.Fg, ind.Bold = r.Theme.Ok, true
			b.WriteString(ind.Render("✓"))
		} else {
			b.WriteString(ls.gutter.Render(" "))
		}
		b.WriteString(ls.sign.Render(ls.signText))
	} else {
		b.WriteString(ls.gutter.Render(strings.Repeat(" ", GutterWidth(v.NumWidth)-2)))
	}
	b.WriteString(ls.base.Render(" "))
}

// Line renders a diff line as one or more rows.
func (r *Renderer) Line(v LineView, o Options) []string {
	var preview []string
	if v.Block != nil && !o.Raw {
		preview = r.diagramRows(v, o)
		if !v.WithSource {
			return preview
		}
	}
	l := v.Line
	ls := r.lineStyles(l.Kind, v.Highlight)
	segs := l.Segments
	if segs == nil {
		segs = []diff.Segment{{Text: l.Content}}
	}
	styles := r.palette(ls)
	var runs []pretty.Run
	var rail string
	if v.Format != nil && !o.Raw {
		runs, rail = v.Format.Runs, v.Format.Rail
		if v.Format.Table != nil {
			if rows := r.tableRows(v, o, segs, ls, styles); rows != nil {
				return rows
			}
		}
		if v.Format.Fence != "" && l.Segments == nil && !l.NoNewline {
			segs = []diff.Segment{{Text: v.Format.Fence}}
		}
	}
	text, cells := r.cells(segs, l.NoNewline, runs, nil)

	gw := GutterWidth(v.NumWidth)
	cw := 0
	if o.Width > 0 {
		cw = max(o.Width-gw-ansi.StringWidth(rail), 1)
	}
	ranges := layoutCells(text, cells, cw, o)

	rows := make([]string, 0, len(ranges))
	for i, rg := range ranges {
		var b strings.Builder
		r.writeGutter(&b, v, ls, i == 0)
		if rail != "" {
			b.WriteString(styles[headingStyle].Render(rail))
		}
		used := writeCells(&b, text, cells[rg.from:rg.to], styles[:])
		if rg.truncated {
			b.WriteString(Style{Fg: r.Theme.Dim, Bg: ls.base.Bg}.Render("›"))
			used++
		}
		if cw > 0 && used < cw {
			b.WriteString(ls.base.Render(strings.Repeat(" ", cw-used)))
		}
		b.WriteString(ansi.ResetStyle)
		rows = append(rows, b.String())
	}
	if len(preview) == 0 {
		return rows
	}
	return append(preview, rows...)
}

// cell is a grapheme of expanded line content.
type cell struct {
	start, end int32
	w, st      uint8
}

// cells expands tabs and control characters of the segments and splits the
// result into styled grapheme cells. Style 0 is the line base, 1 the
// emphasis of changed words, 2 an annotation.
func (r *Renderer) cells(segs []diff.Segment, noNewline bool, runs []pretty.Run, part *pretty.TableCell) (string, []cell) {
	var b strings.Builder
	var cells []cell
	col := 0
	add := func(s string, w int, st uint8) {
		start := b.Len()
		b.WriteString(s)
		cells = append(cells, cell{int32(start), int32(b.Len()), uint8(w), st})
		col += w
	}
	offset := 0
	for _, seg := range segs {
		s := seg.Text
		start := offset
		offset += len(s)
		// Keep syntax and word-diff offsets relative to the full source line.
		if part != nil {
			if offset <= part.Start {
				continue
			}
			if start >= part.End {
				break
			}
			if offset > part.End {
				s = s[:part.End-start]
				offset = part.End
			}
			if start < part.Start {
				s = s[part.Start-start:]
			}
		}
		for len(s) > 0 {
			for len(runs) > 0 && runs[0].End <= offset-len(s) {
				runs = runs[1:]
			}
			var st uint8
			if seg.Changed {
				st = wordStyle
			} else if len(runs) > 0 {
				st = syntaxStyle(runs[0].Token)
			}
			c := s[0]
			switch {
			case part != nil && strings.HasPrefix(s, `\|`):
				s = s[1:]
			case c == '\t':
				n := r.TabWidth - col%r.TabWidth
				for range n {
					add(" ", 1, st)
				}
				s = s[1:]
			case c < 0x20 || c == 0x7f:
				pic := '␡' // ␡
				if c < 0x20 {
					pic = rune(0x2400 + int(c))
				}
				add(string(pic), 1, st)
				s = s[1:]
			case c < utf8.RuneSelf:
				add(s[:1], 1, st)
				s = s[1:]
			default:
				g, w := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
				if g == "" {
					g, w = s[:1], 1
				}
				add(g, w, st)
				s = s[len(g):]
			}
		}
	}
	if noNewline {
		for _, ch := range " ⏎ no newline at end of file" {
			add(string(ch), 1, 2)
		}
	}
	return b.String(), cells
}

type cellRange struct {
	from, to  int
	truncated bool
}

// layoutCells splits cells into rows of at most cw columns. Wrapping prefers
// breaking after whitespace.
func layoutCells(text string, cells []cell, cw int, o Options) []cellRange {
	n := len(cells)
	if cw <= 0 {
		return []cellRange{{0, n, false}}
	}
	if !o.Wrap {
		from, skipped := 0, 0
		for from < n && skipped < o.XOffset {
			skipped += int(cells[from].w)
			from++
		}
		to, w := from, 0
		for to < n && w+int(cells[to].w) <= cw {
			w += int(cells[to].w)
			to++
		}
		if to < n {
			for to > from && w+1 > cw {
				to--
				w -= int(cells[to].w)
			}
			return []cellRange{{from, to, true}}
		}
		return []cellRange{{from, to, false}}
	}
	return wrapCells(text, cells, cw, false)
}

// A table may wrap at any word boundary and consume padding at the break.
// Source lines preserve all whitespace and only break near the right edge.
func wrapCells(text string, cells []cell, cw int, column bool) []cellRange {
	n := len(cells)
	var out []cellRange
	for i := 0; i < n || len(out) == 0; {
		start, w, lastBreak := i, 0, -1
		for i < n && w+int(cells[i].w) <= cw {
			if text[cells[i].start] == ' ' {
				lastBreak = i + 1
			}
			w += int(cells[i].w)
			i++
		}
		if i < n && lastBreak > start {
			if column && text[cells[i].start] != ' ' || !column && i-lastBreak < cw/3 {
				i = lastBreak
			}
		}
		if i == start && i < n {
			i++ // a single cell wider than the row
		}
		end := i
		if column {
			for end > start && text[cells[end-1].start] == ' ' {
				end--
			}
			for i < n && text[cells[i].start] == ' ' {
				i++
			}
		}
		out = append(out, cellRange{start, end, false})
		if i >= n {
			break
		}
	}
	return out
}

func writeCells(b *strings.Builder, text string, cells []cell, styles []Style) int {
	used := 0
	for i := 0; i < len(cells); {
		j := i
		for j < len(cells) && cells[j].st == cells[i].st {
			used += int(cells[j].w)
			j++
		}
		b.WriteString(styles[cells[i].st].SGR())
		b.WriteString(text[cells[i].start:cells[j-1].end])
		i = j
	}
	return used
}

// Span is a piece of styled text.
type Span struct {
	Text  string
	Style Style
}

// bar renders left and right parts on a filled background row.
func bar(width int, bg color.Color, prefix string, left, right []Span) string {
	var b strings.Builder
	b.WriteString(prefix)
	lw, rw := 0, 0
	for _, p := range left {
		lw += ansi.StringWidth(p.Text)
	}
	for _, p := range right {
		rw += ansi.StringWidth(p.Text)
	}
	avail := width - 1 // the prefix (mark column)
	if width > 0 && lw+rw > avail {
		right = nil
		rw = 0
	}
	used := 0
	for _, p := range left {
		t := p.Text
		if width > 0 {
			if room := avail - used; ansi.StringWidth(t) > room {
				t = ansi.Truncate(t, max(room, 0), "…")
			}
		}
		p.Style.Bg = bg
		b.WriteString(p.Style.Render(t))
		used += ansi.StringWidth(t)
	}
	switch {
	case width > 0 && avail-used-rw > 0:
		b.WriteString(Style{Bg: bg}.Render(strings.Repeat(" ", avail-used-rw)))
	case width <= 0 && rw > 0:
		b.WriteString(Style{Bg: bg}.Render("    "))
	}
	for _, p := range right {
		p.Style.Bg = bg
		b.WriteString(p.Style.Render(p.Text))
	}
	b.WriteString(ansi.ResetStyle)
	return b.String()
}

// FileHeaderView is a file header row to render.
type FileHeaderView struct {
	File      *diff.File
	Collapsed bool
	Viewed    bool
	Staged    bool
	// StagedLines counts lines staged on their own, when not Staged.
	StagedLines int
	Focused     bool
	Threads     int
	Pending     int
}

// FileHeader renders the header row of a file.
func (r *Renderer) FileHeader(v FileHeaderView, o Options) string {
	t := r.Theme
	f := v.File
	bg := t.FileBg
	hl := HLNone
	if v.Focused {
		bg, hl = t.FileCursorBg, HLCursor
	}
	fold := "▾"
	if v.Collapsed {
		fold = "▸"
	}
	statusColor := map[diff.Status]color.Color{
		diff.StatusAdded:   t.AddSign,
		diff.StatusDeleted: t.DelSign,
		diff.StatusRenamed: t.KindColor(review.KindQuestion),
		diff.StatusCopied:  t.KindColor(review.KindQuestion),
	}[f.Status]
	if statusColor == nil {
		statusColor = t.Pending
	}
	status := string(f.Status)
	if f.Unmerged {
		status, statusColor = "U", t.Warning
	}
	left := []Span{
		{" " + fold + " ", Style{Fg: t.Dim}},
		{status, Style{Fg: statusColor, Bold: true}},
		{"  " + f.DisplayPath(), Style{Fg: t.FileFg, Bold: true}},
	}
	if f.Similarity > 0 && f.Status != diff.StatusModified {
		left = append(left, Span{fmt.Sprintf(" (%d%%)", f.Similarity), Style{Fg: t.Dim}})
	}
	var right []Span
	if f.Binary {
		right = append(right, Span{"binary  ", Style{Fg: t.Dim}})
	}
	if f.OldMode != "" && f.NewMode != "" && f.OldMode != f.NewMode {
		right = append(right, Span{fmt.Sprintf("mode %s→%s  ", f.OldMode, f.NewMode), Style{Fg: t.Dim}})
	}
	if f.Added > 0 || f.Removed > 0 {
		right = append(right,
			Span{fmt.Sprintf("+%d", f.Added), Style{Fg: t.AddSign, Bold: true}},
			Span{fmt.Sprintf(" -%d  ", f.Removed), Style{Fg: t.DelSign, Bold: true}},
		)
	}
	if v.Threads > 0 {
		c := t.Accent
		if v.Pending > 0 {
			c = t.Pending
		}
		right = append(right, Span{fmt.Sprintf("● %d  ", v.Threads), Style{Fg: c, Bold: true}})
	}
	if v.Staged {
		right = append(right, Span{"✓ staged  ", Style{Fg: t.Ok, Bold: true}})
	} else if v.StagedLines > 0 {
		right = append(right, Span{fmt.Sprintf("✓ %d staged  ", v.StagedLines), Style{Fg: t.Ok}})
	}
	if v.Viewed {
		right = append(right, Span{"✓ viewed  ", Style{Fg: t.Ok}})
	}
	return bar(o.Width, bg, r.Mark(hl), left, right)
}

// HunkHeader renders the @@ row introducing a hunk.
func (r *Renderer) HunkHeader(h *diff.Hunk, numW int, o Options) string {
	t := r.Theme
	ranges := fmt.Sprintf("@@ -%d,%d +%d,%d @@", h.OldStart, h.OldCount, h.NewStart, h.NewCount)
	left := []Span{
		{strings.Repeat(" ", GutterWidth(numW)-1), Style{}},
		{ranges, Style{Fg: t.HunkFg}},
	}
	if h.Section != "" {
		left = append(left, Span{" " + h.Section, Style{Fg: t.Fg, Italic: true}})
	}
	return bar(o.Width, t.HunkBg, r.Mark(HLNone), left, nil)
}

// Note renders an informational row (binary file, mode change, ...).
func (r *Renderer) Note(text string, numW int, o Options) string {
	left := []Span{
		{strings.Repeat(" ", GutterWidth(numW)-1), Style{}},
		{text, Style{Fg: r.Theme.Dim, Italic: true}},
	}
	return bar(o.Width, nil, r.Mark(HLNone), left, nil)
}

// FoldView is a folded run of removed lines that have no counterpart in the
// new text.
type FoldView struct {
	Lines     []*diff.Line
	NumWidth  int
	Highlight Highlight
}

// Fold renders the single row standing for a folded run of removed lines.
func (r *Renderer) Fold(v FoldView, o Options) string {
	t := r.Theme
	ls := r.lineStyles(diff.Removed, v.Highlight)
	first, last := v.Lines[0].OldNo, v.Lines[len(v.Lines)-1].OldNo
	nums := fmt.Sprintf(" %*d %*s ", v.NumWidth, first, v.NumWidth, "")
	text := fmt.Sprintf("⋯ %d removed lines with no counterpart in the new text (%d–%d) · o to show", len(v.Lines), first, last)
	left := []Span{
		{nums + " ", ls.gutter},
		{ls.signText, ls.sign},
		{" " + text, Style{Fg: t.DelSign, Italic: true}},
	}
	return bar(o.Width, ls.base.Bg, r.Mark(v.Highlight), left, nil)
}
