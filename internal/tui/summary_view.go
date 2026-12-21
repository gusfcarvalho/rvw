package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/pretty"
	"github.com/gusfcarvalho/rvw/internal/render"
	"github.com/gusfcarvalho/rvw/internal/review"
)

const cardHeight = 4

func (m *Model) summaryView() []string {
	t := m.r.Theme
	s := m.summary
	c := m.comments[s.index]
	title := " Review summary"
	right := fmt.Sprintf(" %d/%d comments ", s.index+1, len(m.comments))
	if n := m.hiddenResolved(); n > 0 {
		right += fmt.Sprintf("· %d resolved hidden ", n)
	}
	var body []string
	if d := s.detail; d != nil {
		title = fmt.Sprintf(" %s · %s · %s", c.ID, c.Status, c.Location())
		right = " Conversation "
		switch {
		case d.all:
			right = " All changes "
		case !d.thread:
			right = fmt.Sprintf(" Reply %d/%d · Change %d/%d ", d.reply+1, len(d.messages), d.block+1, len(d.changes))
			if m.width < 45 {
				right = fmt.Sprintf(" ↳ %d/%d · Δ %d/%d ", d.reply+1, len(d.messages), d.block+1, len(d.changes))
			}
		}
		title = ansi.Truncate(title, max(8, m.width-5-ansi.StringWidth(right)), "…")
		body = m.detailRows(c, d)
		d.top = max(0, min(d.top, len(body)-m.viewHeight()))
		body = body[d.top:]
	} else {
		body = m.cardRows()
	}
	lines := []string{m.bar([]render.Span{
		span(" rvw ", render.Style{Fg: t.PanelBg, Bg: t.Accent, Bold: true}),
		span(title, render.Style{Fg: t.Fg, Bold: true}),
	}, []render.Span{span(right, render.Style{Fg: t.Accent})})}
	for i := range m.viewHeight() {
		line := ""
		if i < len(body) {
			line = ansi.Truncate(body[i], m.width, "…")
		}
		lines = append(lines, line)
	}
	return append(lines, m.statusBar())
}

func (m *Model) summaryIntro() int {
	if m.rev.Summary != "" && m.viewHeight() > cardHeight {
		return 1
	}
	return 0
}

func (m *Model) visibleCards() int {
	return max(1, (m.viewHeight()-m.summaryIntro())/cardHeight)
}

func preview(s string) string {
	line, _, more := strings.Cut(strings.TrimSpace(s), "\n")
	if more {
		line += "…"
	}
	return line
}

func (m *Model) cardRows() []string {
	s, t := m.summary, m.r.Theme
	var rows []string
	if m.summaryIntro() > 0 {
		rows = append(rows, render.Style{Fg: t.Fg}.Render(" "+preview(m.rev.Summary))+ansi.ResetStyle)
	}
	count := m.visibleCards()
	s.offset = max(0, min(s.offset, len(m.comments)-count, s.index))
	s.offset = max(s.offset, s.index-count+1)
	for i := s.offset; i < min(s.offset+count, len(m.comments)); i++ {
		c := m.comments[i]
		selected := s.index == i
		border := t.Dim
		mark := "  "
		if selected {
			border, mark = t.Accent, "▸ "
		}
		b := m.r.NewPanel(max(m.width, 12), border, border, selected)
		status := string(c.Status)
		color := t.Pending
		switch c.Status {
		case review.CommentResolved:
			status, color = "✓ resolved", t.Ok
		case review.CommentSubmitted:
			color = t.Dim
		}
		if c.Outdated {
			status += " · outdated"
		}
		b.Top([]render.Span{
			span(mark+c.ID+" ", render.Style{Fg: border, Bold: selected}),
			span(string(c.Kind), render.Style{Fg: t.KindColor(c.Kind), Bold: true}),
			span(" · "+status, render.Style{Fg: color}),
			span(" · "+c.Location(), render.Style{Fg: t.Fg}),
		}, nil)
		var question, answer string
		var blocks int
		for j, msg := range c.Thread {
			body, patches := msg.Content()
			blocks += len(patches)
			if j == 0 {
				question = preview(body)
			} else {
				author := msg.Author
				if author == "" {
					author = msg.Role
				}
				answer = "↳ " + author + "  " + preview(body)
			}
		}
		b.Spans(span(question, render.Style{Bold: selected}))
		b.Spans(span(answer, render.Style{Fg: t.Dim}))
		var hints []render.Span
		if blocks > 0 {
			hints = append(hints, span(plural(blocks, "diff block"), render.Style{Fg: t.Accent, Bold: true}))
			hints = append(hints, m.countSpans(m.changeCounts(c))...)
		}
		b.Bottom(hints)
		rows = append(rows, b.Rows()...)
	}
	return rows
}

func (m *Model) detailRows(c *review.Comment, d *replyView) []string {
	o := render.Options{Width: m.width, Wrap: true, Raw: m.raw}
	if d.thread {
		return m.r.Thread(render.ThreadView{Comment: c, Expanded: true, Now: m.now()}, 1, o)
	}
	t := m.r.Theme
	msg := c.Thread[d.messages[d.reply]]
	body, _ := msg.Content()
	author := msg.Author
	if author == "" {
		author = msg.Role
	}
	ch := d.changes[d.block]
	rows := []string{
		render.Style{Fg: t.Fg, Bold: true}.Render(" "+preview(c.Thread[0].Body)) + ansi.ResetStyle,
		render.Style{Fg: t.Accent}.Render(" ↳ "+author+"  "+preview(body)) + ansi.ResetStyle,
	}
	if d.all {
		return append(rows[:1], m.allChangesRows(c, o)...)
	}
	if ch.hunk == nil {
		rows = append(rows, render.Style{Fg: t.Warning}.Render(" Diff block · original text")+ansi.ResetStyle)
		for line := range strings.Lines(ch.raw) {
			l := &diff.Line{Content: strings.TrimSuffix(line, "\n")}
			switch {
			case strings.HasPrefix(line, "+"):
				l.Kind, l.Content = diff.Added, l.Content[1:]
			case strings.HasPrefix(line, "-"):
				l.Kind, l.Content = diff.Removed, l.Content[1:]
			}
			rows = append(rows, m.r.Line(render.LineView{Line: l, NumWidth: 1}, o)...)
		}
		return rows
	}
	rows = append(rows, m.hunkBar(ch.path+"  "+ch.hunk.Header, m.stateBadge(m.state(ch)))...)
	numW := render.NumWidth(&diff.File{Hunks: []*diff.Hunk{ch.hunk}})
	for i, l := range ch.hunk.Lines {
		lv := render.LineView{Line: l, NumWidth: numW, Format: ch.format[l]}
		if !m.raw && lv.Format != nil && lv.Format.Block != nil {
			lv.Block = lv.Format.Block
			if lv.Block.Start != i {
				continue
			}
		}
		rows = append(rows, m.r.Line(lv, o)...)
	}
	return rows
}

// hunkBar renders a wrapped hunk title with a badge on its first row.
func (m *Model) hunkBar(title string, badge []render.Span) []string {
	width := m.width
	for _, b := range badge {
		width -= ansi.StringWidth(b.Text)
	}
	var rows []string
	for _, line := range strings.Split(ansi.Hardwrap(" "+title, max(width, 8), true), "\n") {
		rows = append(rows, m.bar([]render.Span{span(line, render.Style{Fg: m.r.Theme.HunkFg, Bold: true})}, badge))
		badge = nil
	}
	return rows
}

func (m *Model) stateBadge(s changeState) []render.Span {
	t := m.r.Theme
	switch s.kind {
	case chPending:
		return []render.Span{span("not staged ", render.Style{Fg: t.Pending})}
	case chStaged:
		return []render.Span{span("✓ staged ", render.Style{Fg: t.Ok, Bold: true})}
	case chSuperseded:
		return []render.Span{span("superseded by "+s.by+" ", render.Style{Fg: t.Warning})}
	case chMissing:
		return []render.Span{span("not in the working tree ", render.Style{Fg: t.Warning})}
	}
	return nil
}

// countSpans summarises change states on a summary card.
func (m *Model) countSpans(counts map[changeKind]int) []render.Span {
	t := m.r.Theme
	var spans []render.Span
	for _, k := range []struct {
		kind  changeKind
		label string
		style render.Style
	}{
		{chPending, "to stage", render.Style{Fg: t.Pending}},
		{chStaged, "staged", render.Style{Fg: t.Ok}},
		{chSuperseded, "superseded", render.Style{Fg: t.Warning}},
		{chMissing, "not in the working tree", render.Style{Fg: t.Warning}},
	} {
		if n := counts[k.kind]; n > 0 {
			spans = append(spans, span(fmt.Sprintf(" · %d %s", n, k.label), k.style))
		}
	}
	return spans
}

// allChangesRows shows the current diff where the comment's changes are,
// with the lines A stages highlighted.
func (m *Model) allChangesRows(c *review.Comment, o render.Options) []string {
	t := m.r.Theme
	counts := m.changeCounts(c)
	line := []render.Span{span(" All changes of "+c.ID+" in the working tree", render.Style{Fg: t.Accent})}
	rows := []string{spansLine(append(line, m.countSpans(counts)...))}
	if m.cfg.Git == nil {
		return append(rows, render.Style{Fg: t.Dim}.Render(" Only live working tree reviews compare replies with the files.")+ansi.ResetStyle)
	}
	regions := m.commentRegions(c, false)
	if len(regions) == 0 {
		msg := " None of the replies' changes are in the working tree."
		if by := m.supersedersOf(c); len(by) > 0 {
			msg = " Later changes of " + strings.Join(by, ", ") + " rewrote these lines: stage them there."
		}
		return append(rows, render.Style{Fg: t.Warning}.Render(msg)+ansi.ResetStyle)
	}
	for _, path := range slices.Sorted(maps.Keys(regions)) {
		f := m.freshFile(path)
		var picked map[*diff.Line]bool
		if f.diff != nil {
			picked = regions[path].Pick(f.diff)
		}
		if len(picked) == 0 {
			rows = append(rows, m.hunkBar(path, []render.Span{span("✓ staged ", render.Style{Fg: t.Ok, Bold: true})})...)
			continue
		}
		numW := render.NumWidth(f.diff)
		format := pretty.Format(f.diff, nil)
		for _, h := range f.diff.Hunks {
			if !slices.ContainsFunc(h.Lines, func(l *diff.Line) bool { return picked[l] }) {
				continue
			}
			rows = append(rows, m.hunkBar(path+"  "+h.Header, nil)...)
			for _, l := range h.Lines {
				lv := render.LineView{Line: l, NumWidth: numW, Format: format[l]}
				if picked[l] {
					lv.Highlight = render.HLSelected
				}
				rows = append(rows, m.r.Line(lv, o)...)
			}
		}
	}
	return rows
}

func spansLine(spans []render.Span) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.Style.Render(s.Text))
	}
	return b.String() + ansi.ResetStyle
}
