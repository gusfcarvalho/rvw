package tui

import (
	"fmt"
	"math"
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gusfcarvalho/rvw/internal/render"
	"github.com/gusfcarvalho/rvw/internal/review"
)

// listState drives the file and comment pickers.
type listState struct {
	cursor int
	filter string
	items  []int
	offset int
}

func (m *Model) openList(kind overlay) {
	if kind == ovComments && len(m.comments) == 0 {
		msg := "no comments yet: press c on a line to add one"
		if m.hiddenResolved() > 0 {
			msg = m.noComments()
		}
		m.setStatus(msg, false)
		return
	}
	m.overlay = kind
	m.list = listState{}
	m.filterList()
	// Preselect the current file / thread.
	cur := m.curPos()
	for i, it := range m.list.items {
		if (kind == ovFiles && it == cur.File) ||
			(kind == ovComments && m.fileOf(m.comments[it]) == cur.File) {
			m.list.cursor = i
			break
		}
	}
}

func (m *Model) listLabel(kind overlay, i int) string {
	if kind == ovFiles {
		return m.files[i].DisplayPath()
	}
	c := m.comments[i]
	body := ""
	if len(c.Thread) > 0 {
		body = c.Thread[0].Body
	}
	return c.ID + " " + string(c.Kind) + " " + c.Location() + " " + body
}

func (m *Model) filterList() {
	n := len(m.files)
	if m.overlay == ovComments {
		n = len(m.comments)
	}
	f := strings.ToLower(m.list.filter)
	m.list.items = m.list.items[:0]
	for i := range n {
		if f == "" || strings.Contains(strings.ToLower(m.listLabel(m.overlay, i)), f) {
			m.list.items = append(m.list.items, i)
		}
	}
	m.list.cursor = min(m.list.cursor, max(len(m.list.items)-1, 0))
}

func (m *Model) updateList(k tea.KeyPressMsg) tea.Cmd {
	l := &m.list
	switch key := k.String(); key {
	case "esc", "q":
		if key == "q" && l.filter != "" {
			break
		}
		m.overlay = ovNone
		return nil
	case "up", "ctrl+p", "k":
		if key != "k" || l.filter == "" {
			l.cursor = max(l.cursor-1, 0)
			return nil
		}
	case "down", "ctrl+n", "j":
		if key != "j" || l.filter == "" {
			l.cursor = min(l.cursor+1, max(len(l.items)-1, 0))
			return nil
		}
	case "backspace":
		if l.filter != "" {
			_, size := lastRune(l.filter)
			l.filter = l.filter[:len(l.filter)-size]
			m.filterList()
		}
		return nil
	case "tab":
		if m.overlay == ovComments && len(l.items) > 0 {
			m.overlay = ovNone
			m.inspect(m.comments[l.items[l.cursor]], true)
		}
		return nil
	case "enter":
		if len(l.items) == 0 {
			return nil
		}
		it := l.items[l.cursor]
		kind := m.overlay
		m.overlay = ovNone
		if kind == ovFiles {
			if m.collapsed[it] {
				m.collapsed[it] = false
				m.buildTargets()
				m.dirty(it)
			}
			m.moveTo(m.tindex[review.Position{File: it, Hunk: -1, Line: -1}])
			m.top = max(m.tFirst[m.cursor], 0)
			m.clampTop()
			return nil
		}
		m.jumpToComment(m.comments[it])
		return nil
	}
	if k.Text != "" {
		l.filter += k.Text
		m.filterList()
	}
	return nil
}

func lastRune(s string) (rune, int) {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i]&0xc0 != 0x80 {
			return []rune(s[i:])[0], len(s) - i
		}
	}
	return 0, 1
}

func (m *Model) jumpToComment(c *review.Comment) {
	pos, _ := review.Locate(m.files, c)
	if pos.File < 0 {
		m.setStatus(c.ID+" is on "+c.File+", which is not part of this diff", false)
		return
	}
	if m.collapsed[pos.File] && !pos.IsHeader() {
		m.collapsed[pos.File] = false
		m.buildTargets()
		m.dirty(pos.File)
	}
	if t, ok := m.tindex[pos]; ok {
		m.moveTo(t)
	}
}

// submitState is the review submission dialog.
type submitState struct {
	verdict int
	ta      textarea.Model
}

func (m *Model) submitWidth() int { return max(min(m.width-6, 90), 40) }

func (m *Model) openSubmit() tea.Cmd {
	s := &submitState{ta: newTextarea(m.r.Theme, m.submitWidth()-4, "Overall summary (optional)")}
	s.ta.MinHeight, s.ta.MaxHeight = 3, 6
	s.ta.SetValue(m.rev.Summary)
	for i, v := range review.Verdicts {
		if v == m.rev.Verdict {
			s.verdict = i
		}
	}
	if m.rev.Verdict == "" {
		for _, c := range m.rev.Pending() {
			if c.Kind == review.KindIssue {
				s.verdict = 1 // request changes
			}
		}
	}
	m.submit = s
	m.overlay = ovSubmit
	return s.ta.Focus()
}

func (m *Model) updateSubmit(k tea.KeyPressMsg) tea.Cmd {
	s := m.submit
	switch k.String() {
	case "esc":
		m.overlay, m.submit = ovNone, nil
		return nil
	case "tab":
		s.verdict = (s.verdict + 1) % len(review.Verdicts)
		return nil
	case "shift+tab":
		s.verdict = (s.verdict + len(review.Verdicts) - 1) % len(review.Verdicts)
		return nil
	case "ctrl+s", "ctrl+enter", "alt+enter":
		pending := len(m.rev.Pending())
		m.rev.Submit(review.Verdicts[s.verdict], s.ta.Value(), m.now())
		status := fmt.Sprintf("review submitted: %d comments confirmed", pending)
		if round, err := m.snapshotRound(); err != nil {
			status += " · " + firstLine(err.Error())
		} else if round != nil {
			m.result.Round = round
			status += fmt.Sprintf(" · round %d saved, %s archived", round.Number, plural(len(round.Archived), "resolved comment"))
		}
		m.persist()
		if m.result.SaveErr != nil {
			return nil
		}
		m.result.Submitted = true
		m.overlay, m.submit = ovNone, nil
		m.setStatus(status, false)
		m.dirtyAll()
		m.quit()
		return nil
	}
	var cmd tea.Cmd
	s.ta, cmd = s.ta.Update(k)
	return cmd
}

// panelSpans is shorthand for a line of spans in a dialog.
func span(text string, s render.Style) render.Span { return render.Span{Text: text, Style: s} }

func (m *Model) submitView() []string {
	t := m.r.Theme
	s := m.submit
	b := m.r.NewPanel(m.submitWidth(), t.Accent, t.Accent, true)
	b.Top([]render.Span{span("Submit review", render.Style{Fg: t.Accent, Bold: true})}, nil)
	pending := m.rev.Pending()
	if len(pending) > 0 {
		b.Spans(
			span(plural(len(m.rev.Comments), "comment"), render.Style{Bold: true}),
			span(fmt.Sprintf(" · %d pending will be confirmed", len(pending)), render.Style{Fg: t.Pending}),
		)
	} else {
		b.Spans(span(plural(len(m.rev.Comments), "comment"), render.Style{Bold: true}),
			span(" · nothing pending: this updates the verdict and summary", render.Style{Fg: t.Dim}))
	}
	const maxShown = 8
	for i, c := range pending {
		if i == maxShown {
			b.Spans(span(fmt.Sprintf("  … and %d more", len(pending)-maxShown), render.Style{Fg: t.Dim}))
			break
		}
		body := ""
		if len(c.Thread) > 0 {
			body = firstLine(c.Thread[len(c.Thread)-1].Body)
		}
		b.Spans(
			span("  "+c.ID+" ", render.Style{Fg: t.Dim}),
			span(fmt.Sprintf("%-10s ", c.Kind), render.Style{Fg: t.KindColor(c.Kind), Bold: true}),
			span(c.Location()+"  ", render.Style{Fg: t.Accent}),
			span(body, render.Style{}),
		)
	}
	b.Blank()
	spans := []render.Span{span("Verdict  ", render.Style{Bold: true})}
	for i, v := range review.Verdicts {
		mark, st := "○ ", render.Style{Fg: t.Dim}
		if i == s.verdict {
			mark, st = "● ", render.Style{Fg: t.Accent, Bold: true}
			switch v {
			case review.VerdictRequestChanges:
				st.Fg = t.DelSign
			case review.VerdictApprove:
				st.Fg = t.Ok
			}
		}
		spans = append(spans, span(mark+v.Label()+"   ", st))
	}
	b.Spans(spans...)
	b.Blank()
	b.Spans(span("Summary", render.Style{Bold: true}), span(" (optional)", render.Style{Fg: t.Dim}))
	for _, l := range strings.Split(s.ta.View(), "\n") {
		l = ansi.Truncate(l, b.Inner(), "")
		b.Raw(l, ansi.StringWidth(l))
	}
	b.Bottom([]render.Span{span("tab verdict · ctrl+s submit & quit · esc cancel", render.Style{Fg: t.Dim})})
	return b.Rows()
}

func (m *Model) quitView() []string {
	t := m.r.Theme
	b := m.r.NewPanel(min(m.width-4, 64), t.Pending, t.Pending, true)
	n := len(m.rev.Pending())
	b.Top([]render.Span{span("Unsubmitted comments", render.Style{Fg: t.Pending, Bold: true})}, nil)
	b.Text(fmt.Sprintf("%s not submitted yet. They are saved as drafts in %s.", plural(n, "comment is"), m.cfg.ReviewPath), render.Style{})
	b.Blank()
	b.Spans(span("s", render.Style{Fg: t.Accent, Bold: true}), span(" submit now   ", render.Style{}),
		span("q", render.Style{Fg: t.Accent, Bold: true}), span(" quit, keep drafts   ", render.Style{}),
		span("esc", render.Style{Fg: t.Accent, Bold: true}), span(" back", render.Style{}))
	b.Bottom(nil)
	return b.Rows()
}

func (m *Model) deleteView() []string {
	t := m.r.Theme
	c := m.pendingDelete
	b := m.r.NewPanel(min(m.width-4, 64), t.DelSign, t.DelSign, true)
	b.Top([]render.Span{span("Delete thread "+c.ID+"?", render.Style{Fg: t.DelSign, Bold: true})}, nil)
	if len(c.Thread) > 0 {
		b.Text(firstLine(c.Thread[0].Body), render.Style{Fg: t.Dim, Italic: true})
	}
	b.Text(plural(len(c.Thread), "message")+" will be removed.", render.Style{})
	b.Blank()
	b.Spans(span("y", render.Style{Fg: t.Accent, Bold: true}), span(" delete   ", render.Style{}),
		span("n", render.Style{Fg: t.Accent, Bold: true}), span(" keep", render.Style{}))
	b.Bottom(nil)
	return b.Rows()
}

func (m *Model) listView() []string {
	t := m.r.Theme
	l := &m.list
	w := max(min(m.width-6, 110), 40)
	b := m.r.NewPanel(w, t.Accent, t.Accent, true)
	title := "Files"
	total := len(m.files)
	if m.overlay == ovComments {
		title, total = "Comments", len(m.comments)
	}
	b.Top([]render.Span{span(fmt.Sprintf("%s (%d)", title, total), render.Style{Fg: t.Accent, Bold: true})}, nil)
	filter := l.filter
	if filter == "" {
		filter = "type to filter"
	}
	b.Spans(span("/ ", render.Style{Fg: t.Accent}), span(filter, render.Style{Fg: t.Dim}))

	height := max(min(len(l.items), m.height-8), 1)
	if l.cursor < l.offset {
		l.offset = l.cursor
	}
	if l.cursor >= l.offset+height {
		l.offset = l.cursor - height + 1
	}
	l.offset = max(min(l.offset, len(l.items)-height), 0)
	if len(l.items) == 0 {
		b.Spans(span("no matches", render.Style{Fg: t.Dim, Italic: true}))
	}
	for i := l.offset; i < min(l.offset+height, len(l.items)); i++ {
		it := l.items[i]
		var spans []render.Span
		if i == l.cursor {
			spans = append(spans, span("▌", render.Style{Fg: t.Accent, Bold: true}))
		} else {
			spans = append(spans, span(" ", render.Style{}))
		}
		if m.overlay == ovFiles {
			spans = append(spans, m.fileItem(it, b.Inner()-1)...)
		} else {
			spans = append(spans, m.commentItem(it)...)
		}
		if i == l.cursor {
			for j := range spans {
				spans[j].Style.Bg = t.CtxCursorBg
			}
		}
		b.Spans(spans...)
	}
	hint := "↑/↓ move · enter go · esc close"
	if m.overlay == ovComments {
		hint = "↑/↓ move · enter go · tab inspect · esc close"
	}
	b.Bottom([]render.Span{span(hint, render.Style{Fg: t.Dim})})
	return b.Rows()
}

func (m *Model) fileItem(fi, width int) []render.Span {
	t := m.r.Theme
	f := m.files[fi]
	threads, pending := m.anchors.FileThreads(fi)
	right := fmt.Sprintf(" +%d -%d", f.Added, f.Removed)
	if threads > 0 {
		right += fmt.Sprintf("  ● %d", threads)
	}
	if m.rev.IsViewed(f.Path()) {
		right += "  ✓"
	}
	right += " "
	status := string(f.Status)
	p := ansi.Truncate(f.DisplayPath(), max(width-len(status)-2-ansi.StringWidth(right), 4), "…")
	pad := max(width-len(status)-2-ansi.StringWidth(p)-ansi.StringWidth(right), 0)
	countColor := t.Dim
	if pending > 0 {
		countColor = t.Pending
	}
	return []render.Span{
		span(status+" ", render.Style{Fg: t.Pending, Bold: true}),
		span(" "+p+strings.Repeat(" ", pad), render.Style{}),
		span(right, render.Style{Fg: countColor}),
	}
}

func (m *Model) commentItem(ci int) []render.Span {
	t := m.r.Theme
	c := m.comments[ci]
	body := ""
	if len(c.Thread) > 0 {
		body = firstLine(c.Thread[0].Body)
	}
	status := string(c.Status)
	statusColor := t.Ok
	if c.Status == review.CommentPending {
		statusColor = t.Pending
	}
	if c.Outdated {
		status += ",outdated"
		statusColor = t.Warning
	}
	if m.fileOf(c) < 0 {
		status = "not in diff"
		statusColor = t.Dim
	}
	replies := ""
	if n := len(c.Thread) - 1; n > 0 {
		replies = fmt.Sprintf(" (+%d)", n)
	}
	return []render.Span{
		span(fmt.Sprintf("%-4s", c.ID), render.Style{Fg: t.Dim}),
		span(fmt.Sprintf(" %-10s", c.Kind), render.Style{Fg: t.KindColor(c.Kind), Bold: true}),
		span(fmt.Sprintf(" %-18s", status), render.Style{Fg: statusColor}),
		span(" "+c.Location(), render.Style{Fg: t.Accent}),
		span(replies+"  ", render.Style{Fg: t.Dim}),
		span(body, render.Style{}),
	}
}

type helpSection struct {
	title string
	keys  [][2]string
}

var replyKeys = helpSection{"Inside a reply with diffs", [][2]string{
	{"t", "switch between the conversation and the diff"},
	{"←/→ or p/n", "previous / next change in this reply"},
	{"tab/shift+tab", "next / previous reply with diffs"},
	{"enter or D", "same as t"},
	{"a", "this reply's diff / all changes of the comment in the working tree"},
	{"A", "stage the change shown (all changes: everything highlighted)"},
}}

var summaryHelp = []helpSection{
	{"Summary cards", [][2]string{
		{"↑/↓ or k/j", "select a card (tab and shift+tab also work)"},
		{"enter, D, →", "open the selected comment and its latest reply diff"},
	}},
	replyKeys,
	{"Review", [][2]string{
		{"↑/↓ or k/j", "scroll an open comment"},
		{"space/b", "page down / up"},
		{"g/G", "top / bottom"},
		{"{ / }", "previous / next comment"},
		{"x", "resolve or reopen the selected thread"},
		{"H", "show or hide resolved threads"},
		{"r / e / d", "reply / edit your message / delete thread"},
		{"f", "go to the original file and line if available"},
		{"P", "pretty view (tables and diagrams) / original source"},
		{"esc / R", "back / return to the main diff"},
		{"E or ctrl+x", "save a snapshot"},
		{"S / q", "submit / quit"},
	}},
}

var helpSections = []helpSection{
	{"Review replies", [][2]string{
		{"R", "open the summary, then press enter on a card"},
		{"D", "inspect the thread and reply diffs on this line"},
	}},
	replyKeys,
	{"Navigate", [][2]string{
		{"j/k or ↓/↑", "next / previous line"},
		{"ctrl+d/u", "half page down / up"},
		{"space/b", "page down / up"},
		{"g/G", "top / bottom"},
		{"n/p", "next / previous hunk"},
		{"←/→", "previous / next file"},
		{"tab/shift+tab", "next / previous file"},
		{"]/[", "next / previous file header"},
		{"}/{", "next / previous comment"},
		{"f", "file list"},
		{"C", "comment list (tab inspects the selected thread)"},
	}},
	{"Review", [][2]string{
		{"c", "comment on a line or file header, or reply to a thread"},
		{"enter", "comment or reply, fold a header, or reveal diagram source"},
		{"1 … 5", "new comment, question, issue, suggestion or nit"},
		{"v / esc", "toggle / cancel a range selection"},
		{"⇧↑/⇧↓ or K/J", "extend selection, then press c or 1–5 to comment"},
		{"ctrl/cmd/alt", "with ↑/↓ also extends selection where supported"},
		{"r / e / d", "reply / edit your message / delete thread"},
		{"x", "resolve or reopen the thread (resolved threads are hidden)"},
		{"H", "show or hide resolved threads"},
		{"m", "toggle viewed status (marking viewed folds and advances)"},
		{"A", "stage the whole file, even when folded, or only the selected lines (enter confirms)"},
		{"S", "submit the review and confirm pending comments"},
		{"E or ctrl+x", "save a snapshot (ctrl+x works anywhere)"},
	}},
	{"View", [][2]string{
		{"a", "one file at a time / all files"},
		{"z / Z", "fold or unfold the current file / all files"},
		{"o / O", "toggle unpaired removed lines here / everywhere"},
		{"P", "pretty view (tables and diagrams) / original source"},
		{"Y", "save the selected diagram as an editable .excalidraw file"},
		{"w", "toggle line wrapping"},
		{"h/l", "scroll horizontally with wrapping off"},
		{"q", "quit"},
	}},
	{"Editor", [][2]string{
		{"ctrl+s", "save comment (also ctrl+enter or alt+enter)"},
		{"tab", "change the kind of a new or original comment"},
		{"esc", "cancel (press again to discard a draft)"},
	}},
}

func (m *Model) helpHeight() int { return max(1, m.height-4) }

func (m *Model) updateHelp(key string) {
	switch key {
	case "j", "down":
		m.helpTop++
	case "k", "up":
		m.helpTop--
	case "space", "pgdown", "ctrl+d":
		m.helpTop += m.helpHeight()
	case "b", "pgup", "ctrl+u":
		m.helpTop -= m.helpHeight()
	case "g", "home":
		m.helpTop = 0
	case "G", "end":
		m.helpTop = math.MaxInt
	default:
		m.overlay = ovNone
	}
}

func (m *Model) helpView() []string {
	t := m.r.Theme
	b := m.r.NewPanel(max(12, min(m.width-2, 86)), t.Accent, t.Accent, true)
	b.Top([]render.Span{span("rvw keys", render.Style{Fg: t.Accent, Bold: true})}, nil)
	sections := helpSections
	if m.summary != nil {
		sections = summaryHelp
	}
	for i, section := range sections {
		if i > 0 {
			b.Blank()
		}
		b.Spans(span(section.title, render.Style{Bold: true, Fg: t.Accent}))
		for _, k := range section.keys {
			key := render.Style{Fg: t.Pending, Bold: true}
			const col = 15
			if b.Inner() < col+14 || ansi.StringWidth(k[0]) >= col {
				b.Text(k[0], key)
				b.Text(k[1], render.Style{})
				continue
			}
			label := k[0]
			for line := range strings.SplitSeq(ansi.Wrap(k[1], b.Inner()-col, ""), "\n") {
				pad := strings.Repeat(" ", col-ansi.StringWidth(label))
				b.Spans(span(label+pad, key), span(line, render.Style{}))
				label = ""
			}
		}
	}
	if m.summary == nil {
		b.Blank()
		b.Text("Drafts are saved to "+m.cfg.ReviewPath+" when you save a comment.", render.Style{Fg: t.Dim})
	}
	// Keep the title and navigation hints visible while the body scrolls.
	body := b.Rows()[1:]
	height := min(m.helpHeight(), len(body))
	m.helpTop = max(0, min(m.helpTop, len(body)-height))
	hint := "esc close"
	if height < len(body) {
		hint = fmt.Sprintf("↑↓ scroll · space/b page · esc close · %d–%d/%d", m.helpTop+1, m.helpTop+height, len(body))
		if ansi.StringWidth(hint)+5 > b.Width() {
			hint = "↑↓ scroll · esc close"
		}
	}
	b.Bottom([]render.Span{span(hint, render.Style{Fg: t.Dim})})
	rows := b.Rows()
	visible := append([]string{rows[0]}, body[m.helpTop:m.helpTop+height]...)
	return append(visible, rows[len(rows)-1])
}

func (m *Model) stageView() []string {
	t, r := m.r.Theme, m.pendingStage
	b := m.r.NewPanel(max(12, min(m.width-4, 74)), t.Accent, t.Accent, true)
	b.Top([]render.Span{span(r.title, render.Style{Fg: t.Accent, Bold: true})}, nil)
	b.Text(r.subject, render.Style{Bold: true})
	b.Text(r.note, render.Style{Fg: t.Dim})
	b.Bottom([]render.Span{span("enter stage · esc cancel", render.Style{Fg: t.Accent})})
	return b.Rows()
}
