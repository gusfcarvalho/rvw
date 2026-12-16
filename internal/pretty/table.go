package pretty

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/gusfcarvalho/rvw/internal/diff"
)

type Alignment uint8

const (
	Left Alignment = iota
	Center
	Right
)

// TableCell indexes the original Markdown bytes, excluding cell padding.
type TableCell struct{ Start, End int }

// TableRow stays attached to a single patch line. Widths are shared by
// the visible rows of both versions, even in a hunk without the header.
type TableRow struct {
	Cells           []TableCell
	Align           []Alignment
	Widths          []int
	Header, Divider bool
	Top, Bottom     bool
}

var delimiter = regexp.MustCompile(`^:?-+:?$`)

// tableCells accepts optional outer pipes, escaped pipes and inline code.
func tableCells(s string) []TableCell {
	if !strings.Contains(s, "|") || len(s) > 64<<10 {
		return nil
	}
	var cells []TableCell
	start := 0
	add := func(end int) {
		for start < end && (s[start] == ' ' || s[start] == '\t') {
			start++
		}
		for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\r') {
			end--
		}
		cells = append(cells, TableCell{start, end})
	}
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '`':
			n := 1
			for i+n < len(s) && s[i+n] == '`' {
				n++
			}
			if end := strings.Index(s[i+n:], s[i:i+n]); end >= 0 {
				i += 2*n + end - 1
			} else {
				i += n - 1
			}
		case '|':
			add(i)
			if len(cells) > 65 {
				return nil
			}
			start = i + 1
		}
	}
	if len(cells) == 0 {
		return nil
	}
	add(len(s))
	if cells[0].Start == cells[0].End {
		cells = cells[1:]
	}
	if c := cells[len(cells)-1]; c.Start == c.End {
		cells = cells[:len(cells)-1]
	}
	return cells
}

// table consumes a header, its alignment rule and the following data rows.
// The Markdown scanner calls this only outside fenced code.
func (f File) table(lines []*diff.Line, old bool) int {
	if len(lines) < 2 || !strings.Contains(lines[1].Content, "-") {
		return 0
	}
	header := tableCells(lines[0].Content)
	if len(header) == 0 {
		return 0
	}
	rule := tableCells(lines[1].Content)
	if len(rule) != len(header) {
		return 0
	}
	align := make([]Alignment, len(rule))
	for i, c := range rule {
		s := lines[1].Content[c.Start:c.End]
		if !delimiter.MatchString(s) {
			return 0
		}
		if strings.HasSuffix(s, ":") {
			align[i] = Right
			if strings.HasPrefix(s, ":") {
				align[i] = Center
			}
		}
	}
	for i, l := range lines {
		var cells []TableCell
		switch i {
		case 0:
			cells = header
		case 1:
			cells = rule
		default:
			if fenceRE.MatchString(l.Content) {
				return i
			}
			cells = tableCells(l.Content)
			if len(cells) == 0 || len(cells) > len(align) {
				return i
			}
		}
		if old && l.Kind == diff.Context || l.OldNo == 0 && l.NewNo == 0 {
			continue
		}
		if i != 1 {
			f.prose(l)
		}
		f.line(l).Table = &TableRow{Cells: cells, Align: align, Header: i == 0, Divider: i == 1}
	}
	return len(lines)
}

func (f File) groupTables(lines []*diff.Line) {
	var prev *TableRow
	for _, l := range lines {
		p := f[l]
		if p == nil || p.Table == nil {
			prev = nil
			continue
		}
		row := p.Table
		if prev == nil || len(prev.Align) != len(row.Align) || row.Header && !prev.Header {
			row.Top = true
			row.Widths = make([]int, len(row.Align))
		} else {
			row.Widths = prev.Widths
			prev.Bottom = false
		}
		row.Bottom = true
		prev = row
		if row.Divider {
			continue
		}
		for i, c := range row.Cells {
			s := strings.ReplaceAll(l.Content[c.Start:c.End], `\|`, "|")
			row.Widths[i] = max(row.Widths[i], ansi.StringWidth(s))
		}
	}
}
