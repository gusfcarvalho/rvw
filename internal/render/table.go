package render

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/pretty"
)

// Fit long columns into the space left by shorter ones. Widths exclude
// padding and vertical borders. Fall back to source if even minimal cells
// would not fit, or if unbounded padding could produce excessive output.
func tableWidths(natural []int, available int, wrap bool) []int {
	widths := make([]int, len(natural))
	room := available - 1 - 3*len(widths)
	if !wrap {
		room = 4096
	}
	if room < 3*len(widths) {
		return nil
	}
	remaining := len(widths)
	for remaining > 0 {
		share := room / remaining
		fitted := false
		for i, n := range natural {
			if widths[i] == 0 && max(3, n) <= share {
				widths[i] = max(3, n)
				room -= widths[i]
				remaining--
				fitted = true
			}
		}
		if fitted {
			continue
		}
		if !wrap {
			return nil
		}
		for i, w := range widths {
			if w == 0 {
				widths[i] = room / remaining
				room -= widths[i]
				remaining--
			}
		}
	}
	return widths
}

func (r *Renderer) tableRows(v LineView, o Options, segs []diff.Segment, ls lineStyles, styles [styleCount]Style) []string {
	row := v.Format.Table
	available := o.Width - GutterWidth(v.NumWidth)
	widths := tableWidths(row.Widths, available, o.Width > 0 && o.Wrap)
	if widths == nil {
		return nil
	}
	border := Style{Fg: r.Theme.Dim, Bg: ls.base.Bg}
	if row.Header {
		styles[baseStyle] = styles[headingStyle]
	}
	var rows []string
	emit := func(body string, first bool) {
		var b strings.Builder
		r.writeGutter(&b, v, ls, first)
		if o.Width > 0 {
			if !o.Wrap && o.XOffset > 0 {
				body = ansi.TruncateLeft(body, o.XOffset, "")
			}
			body = ansi.Truncate(body, max(available, 0), "›")
		}
		b.WriteString(body)
		if pad := available - ansi.StringWidth(body); pad > 0 {
			b.WriteString(ls.base.Render(strings.Repeat(" ", pad)))
		}
		b.WriteString(ansi.ResetStyle)
		rows = append(rows, b.String())
	}
	rule := func(left, join, right string, divider bool) {
		var b strings.Builder
		b.WriteString(border.Render(left))
		for i, w := range widths {
			if i != 0 {
				b.WriteString(border.Render(join))
			}
			line := strings.Repeat("─", w+2)
			if divider && len(v.Line.Segments) > 0 {
				// Keep edits to the alignment markers visible in the diff.
				c := row.Cells[i]
				s := v.Line.Content[c.Start:c.End]
				if strings.HasPrefix(s, ":") {
					line = ":" + strings.Repeat("─", w+1)
				}
				if strings.HasSuffix(s, ":") {
					line = strings.TrimSuffix(line, "─") + ":"
				}
			}
			b.WriteString(border.Render(line))
		}
		b.WriteString(border.Render(right))
		emit(b.String(), divider)
	}
	if row.Top {
		rule("╭", "┬", "╮", false)
	}
	if row.Divider {
		rule("├", "┼", "┤", true)
	} else {
		type column struct {
			text  string
			cells []cell
			parts []cellRange
		}
		columns := make([]column, len(widths))
		height := 1
		for i, c := range row.Cells {
			col := &columns[i]
			col.text, col.cells = r.cells(segs, false, v.Format.Runs, &c)
			col.parts = wrapCells(col.text, col.cells, widths[i], true)
			height = max(height, len(col.parts))
		}
		for y := range height {
			var b strings.Builder
			b.WriteString(border.Render("│"))
			for i, col := range columns {
				var part []cell
				if y < len(col.parts) {
					rg := col.parts[y]
					part = col.cells[rg.from:rg.to]
				}
				pad := widths[i]
				for _, c := range part {
					pad -= int(c.w)
				}
				pad = max(pad, 0)
				left := 0
				switch row.Align[i] {
				case pretty.Right:
					left = pad
				case pretty.Center:
					left = pad / 2
				}
				b.WriteString(ls.base.Render(strings.Repeat(" ", 1+left)))
				writeCells(&b, col.text, part, styles[:])
				b.WriteString(ls.base.Render(strings.Repeat(" ", 1+pad-left)))
				b.WriteString(border.Render("│"))
			}
			emit(b.String(), y == 0)
		}
	}
	if row.Bottom {
		rule("╰", "┴", "╯", false)
	}
	if v.Line.NoNewline {
		emit(styles[noteStyle].Render("⏎ no newline at end of file"), false)
	}
	return rows
}
