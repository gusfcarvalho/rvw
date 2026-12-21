package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/render"
	"github.com/gusfcarvalho/rvw/internal/review"
)

const cardHeight = 4

func (m *Model) summaryView() []string {
	t := m.r.Theme
	s := m.summary
	c := m.rev.Comments[s.index]
	title := " Review summary"
	right := fmt.Sprintf(" %d/%d comments ", s.index+1, len(m.rev.Comments))
	var body []string
	if d := s.detail; d != nil {
		title = fmt.Sprintf(" %s · %s · %s", c.ID, c.Status, c.Location())
		right = " Conversation "
		if !d.thread {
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
	s.offset = max(0, min(s.offset, len(m.rev.Comments)-count, s.index))
	s.offset = max(s.offset, s.index-count+1)
	for i := s.offset; i < min(s.offset+count, len(m.rev.Comments)); i++ {
		c := m.rev.Comments[i]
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
	var staged []render.Span
	width := m.width
	if m.stagedChanges[ch.key] {
		staged = []render.Span{span("✓ staged ", render.Style{Fg: t.Ok, Bold: true})}
		width -= ansi.StringWidth("✓ staged ")
	}
	for _, line := range strings.Split(ansi.Hardwrap(" "+ch.path+"  "+ch.hunk.Header, width, true), "\n") {
		rows = append(rows, m.bar([]render.Span{span(line, render.Style{Fg: t.HunkFg, Bold: true})}, staged))
		staged = nil
	}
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
