package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gusfcarvalho/rvw/internal/render"
	"github.com/gusfcarvalho/rvw/internal/review"
)

type editorMode int

const (
	edNew editorMode = iota
	edReply
	edEdit
)

// editor is the inline comment editor shown below its anchor line.
type editor struct {
	mode editorMode
	// pos is where the editor (and the new thread) is anchored; start is the
	// first line of a range comment.
	pos, start review.Position
	comment    *review.Comment
	msg        int
	kind       review.Kind
	ta         textarea.Model
	indent     int
	// rowCount is the number of rows reserved for the box by the layout.
	rowCount int
	armed    bool
}

func newTextarea(t render.Theme, width int, placeholder string) textarea.Model {
	ta := textarea.New()
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	ta.CharLimit = 0
	ta.MaxWidth = 0
	ta.DynamicHeight = true
	ta.MinHeight = 3
	ta.MaxHeight = 12
	ta.MaxContentHeight = 100000
	ta.Placeholder = placeholder
	base := lipgloss.NewStyle().Foreground(t.Fg).Background(t.PanelBg)
	s := textarea.DefaultStyles(t.Dark)
	for _, st := range []*textarea.StyleState{&s.Focused, &s.Blurred} {
		st.Base = lipgloss.NewStyle()
		st.Text = base
		st.CursorLine = base
		st.EndOfBuffer = base
		st.Prompt = base
		st.Placeholder = base.Foreground(t.Dim)
	}
	s.Cursor.Blink = false
	s.Cursor.Color = t.Accent
	ta.SetStyles(s)
	ta.SetWidth(width)
	return ta
}

// editorWidth is the text width inside the editor box.
func (m *Model) editorWidth(indent int) int {
	return render.BoxWidth(indent, m.opts()) - 4
}

// openEditor starts editing at the cursor.
func (m *Model) openEditor(mode editorMode, c *review.Comment, msg int) tea.Cmd {
	pos := m.curPos()
	ed := &editor{mode: mode, pos: pos, start: pos, comment: c, msg: msg, kind: review.KindComment}
	placeholder := "Leave a comment… (tab: kind, ctrl+s: save, esc: cancel)"
	switch mode {
	case edNew:
		if m.selStart >= 0 {
			lo, hi := min(m.selStart, m.cursor), max(m.selStart, m.cursor)
			ed.start, ed.pos = m.targets[lo], m.targets[hi]
		}
	case edReply:
		ed.pos, _ = review.Locate(m.files, c)
		ed.kind = c.Kind
		placeholder = "Reply… (ctrl+s: save, esc: cancel)"
	case edEdit:
		ed.pos, _ = review.Locate(m.files, c)
		ed.kind = c.Kind
	}
	if ed.pos.File < 0 {
		ed.pos = pos
	}
	indent := 1
	if m.summary == nil {
		indent = render.GutterWidth(render.NumWidth(m.files[ed.pos.File]))
	} else {
		// The summary editor floats above the selected card, including
		// when there is no matching file in the current diff.
		ed.pos, ed.start = review.Position{File: -1}, review.Position{File: -1}
	}
	ed.indent = indent
	ed.ta = newTextarea(m.r.Theme, m.editorWidth(indent), placeholder)
	if mode == edEdit {
		ed.ta.SetValue(c.Thread[msg].Body)
	}
	m.editor = ed
	m.setStatus("", false)
	if m.summary != nil {
		return ed.ta.Focus()
	}
	m.selStart = -1
	if t, ok := m.tindex[ed.pos]; ok {
		m.cursor = t
	}
	m.dirty(ed.pos.File)
	m.ensureVisible()
	m.scrollToEditor()
	return ed.ta.Focus()
}

// scrollToEditor makes sure the whole editor box is visible.
func (m *Model) scrollToEditor() {
	if m.editor == nil {
		return
	}
	if m.needLayout {
		m.layout()
	}
	first, last := -1, -1
	for i, rw := range m.rows {
		if rw.kind == rkEditor {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return
	}
	vh := m.viewHeight()
	if last >= m.top+vh {
		m.top = last - vh + 1
	}
	if first < m.top {
		m.top = first
	}
	m.clampTop()
}

func (m *Model) closeEditor() {
	if m.editor == nil {
		return
	}
	fi := m.editor.pos.File
	m.editor = nil
	if m.summary != nil {
		return
	}
	m.dirty(fi)
	m.ensureVisible()
}

func (m *Model) updateEditor(msg tea.Msg) tea.Cmd {
	ed := m.editor
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "ctrl+s", "ctrl+enter", "alt+enter":
			m.saveEditor()
			return nil
		case "esc":
			if strings.TrimSpace(ed.ta.Value()) != "" && !ed.armed && ed.mode != edEdit {
				ed.armed = true
				m.setStatus("press esc again to discard this comment", false)
				return nil
			}
			m.closeEditor()
			m.setStatus("comment discarded", false)
			return nil
		case "tab":
			if ed.mode == edNew || (ed.mode == edEdit && ed.msg == 0) {
				ed.kind = ed.kind.Next()
			}
			return nil
		}
		ed.armed = false
	}
	var cmd tea.Cmd
	ed.ta, cmd = ed.ta.Update(msg)
	if m.summary == nil && len(m.editorView()) != ed.rowCount {
		// The box grew or shrank: re-layout so rows below it move.
		m.dirty(ed.pos.File)
		m.layout()
		m.scrollToEditor()
	}
	return cmd
}

func (m *Model) saveEditor() {
	ed := m.editor
	body := strings.TrimSpace(ed.ta.Value())
	if body == "" {
		m.setStatus("comment is empty: type something or press esc to cancel", true)
		return
	}
	now := m.now()
	var fi int
	switch ed.mode {
	case edNew:
		c := m.newComment(ed.start, ed.pos, ed.kind, body)
		m.rev.Comments = append(m.rev.Comments, c)
		fi = ed.pos.File
		m.setStatus(fmt.Sprintf("%s added as pending: S submits the review", c.ID), false)
	case edReply:
		c := ed.comment
		c.Thread = append(c.Thread, review.Message{
			Author: m.rev.Reviewer, Role: review.RoleReviewer, Body: body, CreatedAt: now,
		})
		c.Status, c.UpdatedAt = review.CommentPending, now
		fi = m.fileOf(c)
		m.setStatus("reply added to "+c.ID, false)
	case edEdit:
		c := ed.comment
		c.Thread[ed.msg].Body = body
		c.Thread[ed.msg].UpdatedAt = now
		if ed.msg == 0 {
			c.Kind = ed.kind
		}
		c.Status, c.UpdatedAt = review.CommentPending, now
		fi = m.fileOf(c)
		m.setStatus(c.ID+" updated", false)
	}
	m.editor = nil
	m.reindex(fi)
	m.persist()
	if m.summary == nil {
		m.ensureVisible()
	}
}

// editorView renders the editor box rows.
func (m *Model) editorView() []string {
	ed := m.editor
	t := m.r.Theme
	b := m.r.NewBox(ed.indent, m.opts(), t.Accent, t.Accent, true)
	var title []render.Span
	switch ed.mode {
	case edNew:
		title = append(title, render.Span{Text: "✎ new comment", Style: render.Style{Fg: t.Accent, Bold: true}})
		if ed.start != ed.pos {
			preview := review.Comment{}
			preview.StartSide, preview.StartLine = review.LineSide(m.lineAt(ed.start))
			preview.Side, preview.Line = review.LineSide(m.lineAt(ed.pos))
			title = append(title, render.Span{Text: " · lines " + preview.LineRange(), Style: render.Style{Fg: t.Dim}})
		} else if ed.pos.IsHeader() {
			title = append(title, render.Span{Text: " · whole file", Style: render.Style{Fg: t.Dim}})
		}
	case edReply:
		title = append(title, render.Span{Text: "↳ reply to " + ed.comment.ID, Style: render.Style{Fg: t.Accent, Bold: true}})
	case edEdit:
		title = append(title, render.Span{Text: "✎ edit " + ed.comment.ID, Style: render.Style{Fg: t.Accent, Bold: true}})
	}
	var kinds []render.Span
	if ed.mode != edReply && (ed.mode == edNew || ed.msg == 0) {
		for i, k := range review.Kinds {
			if i > 0 {
				kinds = append(kinds, render.Span{Text: " ", Style: render.Style{}})
			}
			if k == ed.kind {
				kinds = append(kinds, render.Span{Text: "[" + string(k) + "]", Style: render.Style{Fg: t.KindColor(k), Bold: true}})
			} else {
				kinds = append(kinds, render.Span{Text: string(k), Style: render.Style{Fg: t.Dim}})
			}
		}
	}
	b.Top(title, kinds)
	for _, l := range strings.Split(ed.ta.View(), "\n") {
		l = ansi.Truncate(l, b.Inner(), "")
		b.Raw(l, ansi.StringWidth(l))
	}
	hint := "ctrl+s save · esc cancel"
	if len(kinds) > 0 {
		hint = "tab kind · " + hint
	}
	b.Bottom([]render.Span{{Text: hint, Style: render.Style{Fg: t.Dim}}})
	return b.Rows()
}
