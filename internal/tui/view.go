package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gusfcarvalho/rvw/internal/render"
	"github.com/gusfcarvalho/rvw/internal/review"
)

// View implements tea.Model.
func (m *Model) View() tea.View {
	var v tea.View
	v.AltScreen = true
	v.WindowTitle = "rvw"
	if m.cfg.Mouse {
		v.MouseMode = tea.MouseModeCellMotion
	}
	if m.width == 0 || m.height == 0 {
		return v
	}
	if m.needLayout && m.summary == nil {
		m.layout()
	}
	var lines []string
	if m.summary != nil {
		lines = m.summaryView()
	} else {
		lines = m.diffView()
	}
	content := strings.Join(lines, "\n")
	if m.summary != nil && m.editor != nil {
		content = m.composite(content, m.editorView())
	}

	var box []string
	switch m.overlay {
	case ovHelp:
		box = m.helpView()
	case ovFiles, ovComments:
		box = m.listView()
	case ovSubmit:
		box = m.submitView()
	case ovQuit:
		box = m.quitView()
	case ovStage:
		box = m.stageView()
	case ovDelete:
		box = m.deleteView()
	}
	if box != nil {
		content = m.composite(content, box)
	}
	v.SetContent(content)
	return v
}

func (m *Model) diffView() []string {
	lines := make([]string, 0, m.height)
	lines = append(lines, m.topBar())
	cache := map[cacheKey][]string{}
	vh := m.viewHeight()
	for i := range vh {
		if ri := m.top + i; ri < len(m.rows) {
			lines = append(lines, m.rowText(ri, cache))
		} else {
			lines = append(lines, "")
		}
	}
	lines = append(lines, m.statusBar())
	return lines
}

// composite draws a centered box over the base content.
func (m *Model) composite(base string, box []string) string {
	bw := 0
	for _, l := range box {
		bw = max(bw, ansi.StringWidth(l))
	}
	x := max((m.width-bw)/2, 0)
	y := max((m.height-len(box))/3, 1)
	comp := lipgloss.NewCompositor(
		lipgloss.NewLayer(base),
		lipgloss.NewLayer(strings.Join(box, "\n")).X(x).Y(y).Z(1),
	)
	return lipgloss.NewCanvas(m.width, m.height).Compose(comp).Render()
}

type cacheKey struct {
	pos    review.Position
	thread *review.Comment
	hl     render.Highlight
}

// rowText returns a row's text, re-rendering rows whose look depends on the
// cursor (highlighted lines, focused threads, the editor).
func (m *Model) rowText(i int, cache map[cacheKey][]string) string {
	rw := m.rows[i]
	get := func(k cacheKey, render func() []string) string {
		rows, ok := cache[k]
		if !ok {
			rows = render()
			cache[k] = rows
		}
		if rw.part < len(rows) {
			return rows[rw.part]
		}
		return rw.text
	}
	switch rw.kind {
	case rkLine, rkFileHeader, rkFold:
		t, ok := m.tindex[rw.pos]
		if !ok {
			return rw.text
		}
		hl := m.highlight(t)
		if hl == render.HLNone {
			return rw.text
		}
		return get(cacheKey{pos: rw.pos, hl: hl}, func() []string { return m.renderTarget(rw.pos, hl) })
	case rkThread:
		if rw.pos != m.curPos() {
			return rw.text
		}
		gw := render.GutterWidth(render.NumWidth(m.files[rw.pos.File]))
		return get(cacheKey{thread: rw.thread}, func() []string {
			return m.r.Thread(render.ThreadView{Comment: rw.thread, Focused: true, Now: m.now()}, gw, m.opts())
		})
	case rkEditor:
		if m.editor == nil {
			return ""
		}
		return get(cacheKey{pos: rw.pos, hl: -1}, m.editorView)
	}
	return rw.text
}

func (m *Model) renderTarget(p review.Position, hl render.Highlight) []string {
	f := m.files[p.File]
	if p.IsHeader() {
		threads, pending := m.anchors.FileThreads(p.File)
		return []string{m.r.FileHeader(render.FileHeaderView{
			File: f, Staged: m.staged[p.File], Collapsed: m.collapsed[p.File], Viewed: m.rev.IsViewed(f.Path()),
			Focused: true, Threads: threads, Pending: pending,
		}, m.opts())}
	}
	if end, folded := m.foldedRun(p); folded {
		h := f.Hunks[p.Hunk]
		return []string{m.r.Fold(render.FoldView{Lines: h.Lines[p.Line:end], NumWidth: render.NumWidth(f), Highlight: hl}, m.opts())}
	}
	lv := render.LineView{Line: m.lineAt(p), NumWidth: render.NumWidth(f), Highlight: hl, Format: m.format(p.File)[m.lineAt(p)]}
	lv.Block, lv.WithSource = m.preview(p)
	if cs := m.anchors.At[p]; len(cs) > 0 {
		lv.Thread = m.r.Theme.KindColor(cs[0].Kind)
	}
	return m.r.Line(lv, m.opts())
}

func (m *Model) bar(left, right []render.Span) string {
	t := m.r.Theme
	lw, rw := 0, 0
	for _, s := range left {
		lw += ansi.StringWidth(s.Text)
	}
	for _, s := range right {
		rw += ansi.StringWidth(s.Text)
	}
	if lw+rw > m.width {
		right, rw = nil, 0
	}
	var b strings.Builder
	used := 0
	for _, s := range left {
		if s.Style.Bg == nil {
			s.Style.Bg = t.PanelBg
		}
		text := s.Text
		if w := ansi.StringWidth(text); used+w > m.width {
			text = ansi.Truncate(text, max(m.width-used, 0), "…")
		}
		b.WriteString(s.Style.Render(text))
		used += ansi.StringWidth(text)
	}
	if pad := m.width - used - rw; pad > 0 {
		b.WriteString(render.Style{Bg: t.PanelBg}.Render(strings.Repeat(" ", pad)))
	}
	for _, s := range right {
		if s.Style.Bg == nil {
			s.Style.Bg = t.PanelBg
		}
		b.WriteString(s.Style.Render(s.Text))
	}
	b.WriteString(ansi.ResetStyle)
	return b.String()
}

func (m *Model) topBar() string {
	t := m.r.Theme
	left := []render.Span{
		span(" rvw ", render.Style{Fg: t.PanelBg, Bg: t.Accent, Bold: true}),
		span(" "+m.cfg.Title, render.Style{Fg: t.Fg}),
	}
	if p := m.curPos(); p.File >= 0 {
		left = append(left, span(fmt.Sprintf("  %d/%d ", p.File+1, len(m.files)), render.Style{Fg: t.Dim}),
			span(m.files[p.File].DisplayPath(), render.Style{Fg: t.Fg, Bold: true}))
	}
	total, pending := len(m.comments), len(m.rev.Pending())
	var right []render.Span
	switch {
	case pending > 0:
		right = append(right, span(fmt.Sprintf(" ● %d pending", pending), render.Style{Fg: t.Pending, Bold: true}),
			span(fmt.Sprintf(" / %s ", plural(total, "comment")), render.Style{Fg: t.Dim}))
	case total > 0:
		right = append(right, span(" "+plural(total, "comment")+" ", render.Style{Fg: t.Dim}))
	}
	if n := m.hiddenResolved(); n > 0 {
		right = append(right, span(fmt.Sprintf("%d resolved hidden ", n), render.Style{Fg: t.Dim}))
	}
	if m.rev.Status == review.StatusSubmitted && pending == 0 {
		right = append(right, span("✓ submitted ", render.Style{Fg: t.Ok}))
	}
	return m.bar(left, right)
}

func (m *Model) statusBar() string {
	t := m.r.Theme
	var left []render.Span
	key := func(k, desc string) {
		left = append(left, span(" "+k, render.Style{Fg: t.Accent, Bold: true}), span(" "+desc+" ", render.Style{Fg: t.Dim}))
	}
	switch {
	case m.status != "":
		st := render.Style{Fg: t.Fg}
		if m.statusErr {
			st = render.Style{Fg: t.DelSign, Bold: true}
		}
		left = append(left, span(" "+m.status, st))
	case m.editor != nil:
		key("ctrl+s", "save")
		key("tab", "kind")
		key("esc", "cancel")
	case m.summary != nil:
		if d := m.summary.detail; d == nil {
			key("↑↓", "card")
			key("enter", "inspect")
		} else {
			if len(d.changes) > 0 {
				key("←→", "change")
				if len(d.messages) > 1 {
					key("tab", "reply")
				}
				if d.thread {
					key("t", "diff")
				} else {
					key("t", "thread")
					if d.all {
						key("a", "this reply")
					} else {
						key("a", "all changes")
					}
					if m.cfg.Git != nil {
						key("A", "stage")
					}
				}
			}
			key("↑↓", "scroll")
		}
		if m.comments[m.summary.index].Status == review.CommentResolved {
			key("x", "reopen")
		} else {
			key("x", "resolve")
		}
		key("r", "reply")
		if len(m.files) > 0 || m.summary.detail != nil {
			key("esc", "back")
		}
		key("?", "help")
		key("q", "quit")
	case m.selStart >= 0:
		left = append(left, span(" VISUAL ", render.Style{Fg: t.PanelBg, Bg: t.Accent, Bold: true}))
		key("c 1-5", "comment on range")
		if m.cfg.Git != nil {
			key("A", "stage lines")
		}
		key("⇧↑↓", "extend")
		key("esc", "cancel")
	default:
		if m.cfg.Git != nil {
			key("A", "stage")
		}
		key("c", "comment")
		key("1-5", "kind")
		key("v/⇧↑↓", "select")
		key("←/→", "file")
		if len(m.comments) > 0 {
			key("R", "summary")
		}
		if m.raw {
			key("P", "pretty")
		} else {
			key("P", "source")
		}
		key("S", "submit")
		key("?", "help")
		key("q", "quit")
	}
	var right []render.Span
	if p := m.curPos(); m.summary == nil && p.File >= 0 {
		loc := "header"
		if l := m.lineAt(p); l != nil {
			side, no := review.LineSide(l)
			loc = fmt.Sprintf("%s L%d", side, no)
		}
		pct := 100
		if n := len(m.rows) - m.viewHeight(); n > 0 {
			pct = m.top * 100 / n
		}
		right = append(right, span(fmt.Sprintf(" %s · %d%% ", loc, pct), render.Style{Fg: t.Dim}))
	}
	return m.bar(left, right)
}
