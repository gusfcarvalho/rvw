package render

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/gusfcarvalho/rvw/internal/review"
)

// ThreadView is a comment thread to render below its anchor line.
type ThreadView struct {
	Comment *review.Comment
	// Focused threads (cursor on their anchor) get a highlighted border.
	Focused bool
	// Expanded shows the original selection and the full conversation, even when resolved.
	Expanded bool
	// Print includes the attached diffs instead of a navigation hint.
	Print bool
	Now   time.Time
}

// BoxWidth is the width of a thread box drawn after indent columns.
func BoxWidth(indent int, o Options) int {
	if o.Width <= 0 {
		return 88
	}
	return max(min(o.Width-indent-2, 110), 24)
}

// Box draws bordered panels with a title in the top border.
type Box struct {
	r      *Renderer
	indent string
	width  int
	border Style
	accent Style // left edge
	fill   Style
	rows   []string
}

// NewBox starts a box at the given indentation (in columns).
func (r *Renderer) NewBox(indent int, o Options, borderColor, accentColor color.Color, focused bool) *Box {
	b := r.NewPanel(BoxWidth(indent, o), borderColor, accentColor, focused)
	b.indent = r.Mark(HLNone) + strings.Repeat(" ", max(indent-1, 0))
	return b
}

// NewPanel starts a free-standing box of the given total width.
func (r *Renderer) NewPanel(width int, borderColor, accentColor color.Color, focused bool) *Box {
	t := r.Theme
	b := &Box{
		r:      r,
		width:  width,
		border: Style{Fg: borderColor, Bg: t.PanelBg},
		accent: Style{Fg: accentColor, Bg: t.PanelBg, Bold: true},
		fill:   Style{Fg: t.Fg, Bg: t.PanelBg},
	}
	if focused {
		b.border = Style{Fg: accentColor, Bg: t.PanelBg, Bold: true}
	}
	return b
}

// Inner is the usable text width inside the box.
func (b *Box) Inner() int { return b.width - 4 }

// Top draws the top border with left and right titles.
func (b *Box) Top(left, right []Span) {
	b.rule("╭", "╮", left, right)
}

// Separator draws a horizontal rule inside the box with a title.
func (b *Box) Separator(left, right []Span) {
	b.rule("├", "┤", left, right)
}

// Bottom closes the box, with an optional hint in the border.
func (b *Box) Bottom(right []Span) {
	b.rule("╰", "╯", nil, right)
}

func (b *Box) rule(l, r string, left, right []Span) {
	var sb strings.Builder
	sb.WriteString(b.indent)
	sb.WriteString(b.accent.Render(l))
	used := 1
	write := func(ps []Span) {
		for _, p := range ps {
			p.Style.Bg = b.fill.Bg
			sb.WriteString(p.Style.Render(p.Text))
			used += ansi.StringWidth(p.Text)
		}
	}
	if len(left) > 0 {
		sb.WriteString(b.border.Render("─ "))
		used += 2
		left = fitParts(left, b.width-used-6)
		write(left)
		sb.WriteString(b.border.Render(" "))
		used++
	}
	rw := 0
	for _, p := range right {
		rw += ansi.StringWidth(p.Text)
	}
	if rw > 0 && used+rw+4 > b.width {
		right, rw = nil, 0
	}
	fill := b.width - used - 1 - rw
	if rw > 0 {
		fill -= 3
	}
	sb.WriteString(b.border.Render(strings.Repeat("─", max(fill, 0))))
	if rw > 0 {
		sb.WriteString(b.border.Render(" "))
		write(right)
		sb.WriteString(b.border.Render(" ─"))
	}
	sb.WriteString(b.border.Render(r))
	sb.WriteString(ansi.ResetStyle)
	b.rows = append(b.rows, sb.String())
}

// Text adds word-wrapped text lines.
func (b *Box) Text(text string, s Style) {
	if s.Bg == nil {
		s.Bg = b.fill.Bg
	}
	if s.Fg == nil {
		s.Fg = b.fill.Fg
	}
	wrapped := ansi.Wrap(strings.ReplaceAll(text, "\t", "    "), b.Inner(), "")
	for _, line := range strings.Split(wrapped, "\n") {
		b.Raw(s.Render(line), ansi.StringWidth(line))
	}
}

// Raw adds a pre-styled line of the given display width.
func (b *Box) Raw(styled string, w int) {
	var sb strings.Builder
	sb.WriteString(b.indent)
	sb.WriteString(b.accent.Render("│"))
	sb.WriteString(b.fill.Render(" "))
	sb.WriteString(styled)
	if pad := b.Inner() - w; pad > 0 {
		sb.WriteString(b.fill.Render(strings.Repeat(" ", pad)))
	}
	sb.WriteString(b.fill.Render(" "))
	sb.WriteString(b.border.Render("│"))
	sb.WriteString(ansi.ResetStyle)
	b.rows = append(b.rows, sb.String())
}

// Rows returns the rendered rows.
func (b *Box) Rows() []string { return b.rows }

func fitParts(ps []Span, width int) []Span {
	out := make([]Span, 0, len(ps))
	used := 0
	for _, p := range ps {
		w := ansi.StringWidth(p.Text)
		if used+w > width {
			p.Text = ansi.Truncate(p.Text, max(width-used, 0), "…")
			out = append(out, p)
			break
		}
		used += w
		out = append(out, p)
	}
	return out
}

// RelTime formats a timestamp relative to now.
func RelTime(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return t.Local().Format("2006-01-02")
	}
}

func (r *Renderer) authorStyle(m review.Message) Style {
	if m.Role == review.RoleAssistant {
		return Style{Fg: r.Theme.KindColor(review.KindQuestion), Bold: true}
	}
	return Style{Fg: r.Theme.Fg, Bold: true}
}

func authorName(m review.Message) string {
	if m.Author != "" {
		return m.Author
	}
	if m.Role != "" {
		return m.Role
	}
	return "reviewer"
}

// Thread renders a comment thread as a box indented by indent columns.
func (r *Renderer) Thread(v ThreadView, indent int, o Options) []string {
	t := r.Theme
	c := v.Comment
	kc := t.KindColor(c.Kind)

	if c.Status == review.CommentResolved && !v.Expanded {
		first := ""
		if len(c.Thread) > 0 {
			first, _, _ = strings.Cut(strings.TrimSpace(c.Thread[0].Body), "\n")
		}
		label := fmt.Sprintf("✓ resolved %s · %s: %s", c.ID, c.Kind, first)
		label = ansi.Truncate(label, BoxWidth(indent, o)-2, "…")
		s := Style{Fg: t.Dim, Italic: true}
		if v.Focused {
			s = Style{Fg: t.Ok}
			label += " (x to reopen)"
		}
		row := r.Mark(HLNone) + strings.Repeat(" ", max(indent-1, 0)) +
			Style{Fg: t.Ok}.Render("╶ ") + s.Render(label) + ansi.ResetStyle
		return []string{row}
	}

	b := r.NewBox(indent, o, t.Dim, kc, v.Focused)
	title := []Span{{"● ", Style{Fg: kc, Bold: true}}, {string(c.Kind), Style{Fg: kc, Bold: true}}}
	if c.IsRange() {
		title = append(title, Span{" · lines " + c.LineRange(), Style{Fg: t.Dim}})
	} else if c.Side == review.SideFile {
		title = append(title, Span{" · file", Style{Fg: t.Dim}})
	}
	switch c.Status {
	case review.CommentPending:
		title = append(title, Span{" · pending", Style{Fg: t.Pending, Bold: true}})
	case review.CommentResolved:
		title = append(title, Span{" · resolved", Style{Fg: t.Ok}})
	case review.CommentSubmitted:
		title = append(title, Span{" · submitted", Style{Fg: t.Ok}})
	}
	if c.Outdated {
		title = append(title, Span{" · outdated", Style{Fg: t.Warning, Bold: true}})
	}
	b.Top(title, []Span{{c.ID, Style{Fg: t.Dim}}})

	if (v.Expanded || c.Outdated) && len(c.Code) > 0 {
		b.Text("Original selection · "+c.Location(), Style{Fg: t.Dim, Italic: true})
		for _, l := range c.Code {
			s := Style{Fg: t.Dim}
			switch {
			case strings.HasPrefix(l, "+"):
				s.Fg = t.AddSign
			case strings.HasPrefix(l, "-"):
				s.Fg = t.DelSign
			}
			if v.Expanded {
				b.Text(l, s)
				continue
			}
			l = ansi.Truncate(strings.ReplaceAll(l, "\t", "    "), b.Inner(), "…")
			b.Raw(s.Render(l), ansi.StringWidth(l))
		}
		b.Separator(nil, nil)
	}

	replyNumber := 0
	for i, m := range c.Thread {
		meta := []Span{{authorName(m), r.authorStyle(m)}}
		if rt := RelTime(m.CreatedAt, v.Now); rt != "" {
			meta = append(meta, Span{" · " + rt, Style{Fg: t.Dim}})
		}
		if !m.UpdatedAt.IsZero() && m.UpdatedAt.After(m.CreatedAt) {
			meta = append(meta, Span{" · edited", Style{Fg: t.Dim}})
		}
		if i > 0 {
			b.Separator(meta, nil)
		} else {
			w := 0
			for _, p := range meta {
				w += ansi.StringWidth(p.Text)
			}
			var sb strings.Builder
			for _, p := range meta {
				p.Style.Bg = t.PanelBg
				sb.WriteString(p.Style.Render(p.Text))
			}
			b.Raw(sb.String(), w)
		}
		body, blocks := m.Content()
		if body != "" {
			b.Text(strings.TrimRight(body, "\n "), Style{})
		}
		if v.Print {
			for _, block := range blocks {
				b.Text(block, Style{Fg: t.HunkFg})
			}
		} else if n := len(blocks); n > 0 {
			label := "1 diff block"
			if n > 1 {
				label = fmt.Sprintf("%d diff blocks", n)
			}
			replyNumber++
			if v.Expanded {
				label = fmt.Sprintf("Reply %d · %s", replyNumber, label)
			} else {
				label = "D  " + label
			}
			b.Spans(Span{label, Style{Fg: t.Accent, Bold: true}})
		}
	}
	var hint []Span
	if v.Focused && !v.Expanded {
		hint = []Span{{"r reply · e edit · d delete · x resolve", Style{Fg: t.Dim}}}
	}
	b.Bottom(hint)
	return b.Rows()
}

// Spans adds a line made of styled spans, truncated to the box width. Spans
// without a background get the box's.
func (b *Box) Spans(spans ...Span) {
	var sb strings.Builder
	w := 0
	for _, s := range fitParts(spans, b.Inner()) {
		if s.Style.Bg == nil {
			s.Style.Bg = b.fill.Bg
		}
		if s.Style.Fg == nil {
			s.Style.Fg = b.fill.Fg
		}
		sb.WriteString(s.Style.Render(s.Text))
		w += ansi.StringWidth(s.Text)
	}
	b.Raw(sb.String(), w)
}

// Blank adds an empty line.
func (b *Box) Blank() { b.Raw("", 0) }

// Width is the total width of the box.
func (b *Box) Width() int { return b.width }

// Background is the box fill color.
func (b *Box) Background() color.Color { return b.fill.Bg }
