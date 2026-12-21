package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/gusfcarvalho/rvw/internal/render"
	"github.com/gusfcarvalho/rvw/internal/review"
)

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd {
	if m.themeAuto {
		return tea.RequestBackgroundColor
	}
	return nil
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if m.editor != nil {
			m.editor.ta.SetWidth(m.editorWidth(m.editor.indent))
		}
		if m.submit != nil {
			m.submit.ta.SetWidth(m.submitWidth() - 4)
		}
		m.dirtyAll()
		m.ensureVisible()
		if v := m.restore; v != nil {
			m.restore = nil
			m.restoreView(v)
		}
	case tea.ColorProfileMsg:
		m.profile = msg.String()
	case tea.BackgroundColorMsg:
		if m.themeAuto && !msg.IsDark() {
			m.r.Theme = render.LightTheme()
			m.dirtyAll()
		}
	case tea.KeyPressMsg:
		cmd = m.handleKey(msg)
	case tea.PasteMsg:
		switch {
		case m.editor != nil && m.overlay == ovNone:
			cmd = m.updateEditor(msg)
		case m.overlay == ovSubmit:
			m.submit.ta, cmd = m.submit.ta.Update(msg)
		}
	case tea.MouseWheelMsg:
		if m.overlay == ovHelp {
			switch msg.Mouse().Button {
			case tea.MouseWheelUp:
				m.helpTop -= 3
			case tea.MouseWheelDown:
				m.helpTop += 3
			}
		} else if m.overlay == ovNone && m.summary != nil && m.editor == nil {
			switch msg.Mouse().Button {
			case tea.MouseWheelUp:
				m.summaryWheel(-1)
			case tea.MouseWheelDown:
				m.summaryWheel(1)
			}
		} else if m.overlay == ovNone && m.summary == nil {
			switch msg.Mouse().Button {
			case tea.MouseWheelUp:
				m.scroll(-3)
			case tea.MouseWheelDown:
				m.scroll(3)
			}
		}
	case tea.MouseClickMsg:
		if m.overlay == ovNone && m.editor == nil && msg.Mouse().Button == tea.MouseLeft {
			if y := msg.Mouse().Y; y >= 1 && y <= m.viewHeight() {
				if m.summary != nil {
					m.clickCard(y)
				} else if ri := m.top + y - 1; ri < len(m.rows) && m.rows[ri].kind == rkThread {
					m.inspect(m.rows[ri].thread, true)
				} else if t := m.targetAtRow(ri, -1); t >= 0 {
					m.moveTo(t)
				}
			}
		}
	default:
		switch {
		case m.editor != nil:
			cmd = m.updateEditor(msg)
		case m.overlay == ovSubmit:
			m.submit.ta, cmd = m.submit.ta.Update(msg)
		}
	}
	if m.needLayout && m.summary == nil {
		m.layout()
	}
	if m.quitting() {
		return m, tea.Quit
	}
	return m, cmd
}

func (m *Model) quitting() bool { return m.done }

func (m *Model) quit() { m.done = true }

// scroll moves the viewport, dragging the cursor along when it leaves it.
func (m *Model) scroll(delta int) {
	m.top += delta
	m.clampTop()
	vh := m.viewHeight()
	if m.cursor >= len(m.tFirst) || m.editor != nil {
		return
	}
	if m.tFirst[m.cursor] < m.top {
		if t := m.targetAtRow(m.top, 1); t >= 0 {
			m.cursor = t
		}
	} else if m.tFirst[m.cursor] >= m.top+vh {
		if t := m.targetAtRow(m.top+vh-1, -1); t >= 0 {
			m.cursor = t
		}
	}
	if m.selStart >= 0 && m.targets[m.cursor].File != m.targets[m.selStart].File {
		m.selStart = -1
	}
}

func (m *Model) handleKey(k tea.KeyPressMsg) tea.Cmd {
	key := k.String()
	if key == "ctrl+c" {
		m.quit()
		return nil
	}
	if key == "ctrl+x" || (key == "E" && m.editor == nil && m.overlay == ovNone) {
		m.snapshot()
		return nil
	}
	switch m.overlay {
	case ovHelp:
		m.updateHelp(key)
		return nil
	case ovFiles, ovComments:
		return m.updateList(k)
	case ovSubmit:
		return m.updateSubmit(k)
	case ovQuit:
		switch key {
		case "s", "S":
			m.overlay = ovNone
			return m.openSubmit()
		case "q", "y", "enter":
			m.quit()
		case "esc", "n":
			m.overlay = ovNone
		}
		return nil
	case ovStage:
		switch key {
		case "y", "enter":
			r := m.pendingStage
			m.overlay, m.pendingStage = ovNone, nil
			status, err := r.run()
			if err != nil {
				m.setStatus(firstLine(err.Error()), true)
				return nil
			}
			m.setStatus(status, false)
		case "n", "esc", "q":
			m.overlay, m.pendingStage = ovNone, nil
		}
		return nil
	case ovDelete:
		switch key {
		case "y", "enter":
			c := m.pendingDelete
			fi := m.fileOf(c)
			m.rev.Delete(c.ID)
			m.reindex(fi)
			if s := m.summary; s != nil {
				s.detail = nil
				if len(m.comments) == 0 {
					m.summary = nil
				} else {
					m.moveCard(0)
				}
			}
			m.setStatus("deleted "+c.ID, false)
			m.persist()
			fallthrough
		case "n", "esc":
			m.overlay, m.pendingDelete = ovNone, nil
		}
		return nil
	}
	if m.editor != nil {
		return m.updateEditor(k)
	}
	if m.width == 0 || m.summary == nil && len(m.tFirst) != len(m.targets) {
		return nil // not laid out yet
	}

	m.setStatus("", false)
	if key == "P" {
		m.togglePretty()
		return nil
	}
	if key != "q" && key != "?" && key != "S" {
		if m.summary != nil {
			return m.updateSummary(key)
		}
		if len(m.files) == 0 {
			return nil
		}
	}
	vh := m.viewHeight()
	switch key {
	case "q":
		if n := len(m.rev.Pending()); n > 0 {
			m.overlay = ovQuit
			return nil
		}
		m.quit()
	case "esc":
		if m.selStart >= 0 {
			m.selStart = -1
		}
	case "?":
		m.overlay, m.helpTop = ovHelp, 0
	case "j", "down":
		m.step(1)
	case "k", "up":
		m.step(-1)
	case "ctrl+d", "pgdown", "space", "ctrl+f":
		step := vh / 2
		if key != "ctrl+d" {
			step = vh - 2
		}
		m.page(step)
	case "ctrl+u", "pgup", "b", "ctrl+b":
		step := vh / 2
		if key != "ctrl+u" {
			step = vh - 2
		}
		m.page(-step)
	case "g", "home":
		if m.allFiles {
			m.moveTo(0)
		} else {
			lo, _ := m.fileTargets(m.curPos().File)
			m.moveTo(lo)
		}
	case "G", "end":
		if m.allFiles {
			m.moveTo(len(m.targets) - 1)
		} else {
			_, hi := m.fileTargets(m.curPos().File)
			m.moveTo(hi)
		}
	case "shift+down", "ctrl+down", "super+down", "alt+down", "J":
		m.extendSelection(+1)
	case "shift+up", "ctrl+up", "super+up", "alt+up", "K":
		m.extendSelection(-1)
	case "right", "tab":
		m.gotoFile(m.curPos().File + 1)
	case "left", "shift+tab":
		m.gotoFile(m.curPos().File - 1)
	case "a":
		m.toggleAllFiles()
	case "A":
		switch {
		case !m.canStage():
		case m.selStart >= 0:
			m.stageSelection()
		default:
			m.stageFile()
		}
	case "H":
		m.toggleShowResolved()
	case "Y":
		m.saveDiagram()
	case "1", "2", "3", "4", "5":
		m.revealDiagram()
		return m.commentWithKind(review.Kinds[key[0]-'1'])
	case "n":
		m.jump(+1, func(p review.Position) bool { return p.Line == 0 })
	case "p", "N":
		m.jumpHunkBack()
	case "]":
		m.jump(+1, review.Position.IsHeader)
	case "[":
		m.jump(-1, review.Position.IsHeader)
	case "}":
		m.jump(+1, func(p review.Position) bool { return len(m.threadsAt(p)) > 0 })
	case "{":
		m.jump(-1, func(p review.Position) bool { return len(m.threadsAt(p)) > 0 })
	case "h":
		if !m.wrap && m.xoff > 0 {
			m.xoff = max(m.xoff-8, 0)
			m.dirtyAll()
		}
	case "l":
		if !m.wrap {
			m.xoff += 8
			m.dirtyAll()
		}
	case "w":
		m.wrap = !m.wrap
		m.xoff = 0
		m.dirtyAll()
		m.ensureVisible()
		m.setStatus(map[bool]string{true: "wrapping long lines", false: "truncating long lines (h/l to scroll)"}[m.wrap], false)
	case "v", "V":
		m.revealDiagram()
		switch {
		case m.selStart >= 0:
			m.selStart = -1
		case m.curPos().IsHeader():
			m.setStatus("move to a diff line to start a selection", false)
		default:
			m.selStart = m.cursor
			m.setStatus("selecting: move to extend, c to comment on the range, esc to cancel", false)
		}
	case "o":
		m.toggleRun()
	case "O":
		m.toggleAllRuns()
	case "c", "enter":
		if b, anchored := m.preview(m.curPos()); b != nil && !anchored {
			m.revealDiagram()
			if key == "enter" {
				return nil
			}
		}
		if key == "enter" && m.curPos().IsHeader() && m.selStart < 0 {
			m.toggleFold(m.curPos().File)
			return nil
		}
		if _, folded := m.foldedRun(m.curPos()); folded {
			m.toggleRun()
			return nil
		}
		if m.selStart < 0 {
			if c := m.lastThreadAt(m.curPos()); c != nil {
				return m.openEditor(edReply, c, 0)
			}
		}
		return m.openEditor(edNew, nil, 0)
	case "C":
		m.openList(ovComments)
	case "R":
		m.openSummary(m.lastThreadAt(m.curPos()))
	case "D":
		m.inspect(m.lastThreadAt(m.curPos()), true)
	case "r":
		if c := m.lastThreadAt(m.curPos()); c != nil {
			return m.openEditor(edReply, c, 0)
		}
		m.setStatus("no thread on this line: c starts one", false)
	case "e":
		return m.editThread(m.lastThreadAt(m.curPos()))
	case "d":
		if c := m.lastThreadAt(m.curPos()); c != nil {
			m.pendingDelete, m.overlay = c, ovDelete
		} else {
			m.setStatus("no thread on this line", false)
		}
	case "x":
		c := m.lastThreadAt(m.curPos())
		if c == nil {
			m.setStatus("no thread on this line", false)
			return nil
		}
		m.toggleResolved(c)
	case "z":
		m.toggleFold(m.curPos().File)
	case "Z":
		m.toggleFoldAll()
	case "m":
		m.toggleViewed()
	case "f":
		m.openList(ovFiles)
	case "S":
		return m.openSubmit()
	}
	return nil
}

// Scroll through tall wrapped lines, table rows and diagrams before moving away.
func (m *Model) step(dir int) {
	first, last := m.tFirst[m.cursor], m.tLast[m.cursor]
	if last-first+1 > m.viewHeight() {
		if dir > 0 && last >= m.top+m.viewHeight() || dir < 0 && first < m.top {
			m.scroll(dir)
			return
		}
	}
	m.moveTo(m.cursor + dir)
}

func (m *Model) page(rows int) {
	if len(m.targets) == 0 {
		return
	}
	cur := max(m.top, m.tFirst[m.cursor])
	if m.tLast[m.cursor]-m.tFirst[m.cursor]+1 > m.viewHeight() {
		if rows > 0 && m.tLast[m.cursor] >= m.top+m.viewHeight() || rows < 0 && m.tFirst[m.cursor] < m.top {
			m.top = max(m.tFirst[m.cursor], min(m.top+rows, m.tLast[m.cursor]-m.viewHeight()+1))
			return
		}
		if rows > 0 {
			cur = m.tLast[m.cursor]
		}
	}
	m.top += rows
	m.clampTop()
	dir := 1
	if rows < 0 {
		dir = -1
	}
	t := m.targetAtRow(cur+rows, dir)
	switch {
	case t >= 0:
	case rows > 0:
		t = m.targetAtRow(len(m.rows)-1, -1)
	default:
		t = m.targetAtRow(0, 1)
	}
	if t >= 0 {
		m.cursor = t
	}
	if m.selStart >= 0 && m.targets[m.cursor].File != m.targets[m.selStart].File {
		m.selStart = -1
	}
	m.ensureVisible()
}

// jump moves to the next (dir=+1) or previous (dir=-1) target matching ok.
func (m *Model) jump(dir int, ok func(review.Position) bool) bool {
	for t := m.cursor + dir; t >= 0 && t < len(m.targets); t += dir {
		if ok(m.targets[t]) {
			m.moveTo(t)
			return true
		}
	}
	return false
}

func (m *Model) jumpHunkBack() {
	cur := m.curPos()
	for t := m.cursor - 1; t >= 0; t-- {
		p := m.targets[t]
		if p.Line == 0 && (p.File != cur.File || p.Hunk != cur.Hunk) {
			m.moveTo(t)
			return
		}
	}
}

func (m *Model) toggleFold(fi int) {
	if fi < 0 {
		return
	}
	m.collapsed[fi] = !m.collapsed[fi]
	m.buildTargets()
	m.dirty(fi)
	m.ensureVisible()
}

func (m *Model) toggleFoldAll() {
	fold := false
	for _, c := range m.collapsed {
		if !c {
			fold = true
			break
		}
	}
	for i := range m.collapsed {
		m.collapsed[i] = fold
	}
	m.buildTargets()
	m.dirtyAll()
	m.ensureVisible()
}

func (m *Model) toggleViewed() {
	fi := m.curPos().File
	if fi < 0 {
		return
	}
	f := m.files[fi]
	viewed := !m.rev.IsViewed(f.Path())
	m.rev.SetViewed(f.Path(), viewed)
	m.collapsed[fi] = viewed
	m.buildTargets()
	m.dirty(fi)
	m.persist()
	if viewed {
		m.setStatus(fmt.Sprintf("%s marked as viewed", f.Path()), false)
		if !m.jump(+1, review.Position.IsHeader) {
			m.ensureVisible()
		}
	} else {
		m.ensureVisible()
	}
}

// commentWithKind starts a new thread of the given kind on the line (or the
// selected range), even when the line already has one.
func (m *Model) commentWithKind(kind review.Kind) tea.Cmd {
	if _, folded := m.foldedRun(m.curPos()); folded {
		m.toggleRun()
		return nil
	}
	cmd := m.openEditor(edNew, nil, 0)
	if m.editor != nil {
		m.editor.kind = kind
	}
	return cmd
}

func (m *Model) editThread(c *review.Comment) tea.Cmd {
	if c == nil {
		m.setStatus("no thread on this line", false)
		return nil
	}
	for i := len(c.Thread) - 1; i >= 0; i-- {
		if c.Thread[i].Role != review.RoleAssistant {
			return m.openEditor(edEdit, c, i)
		}
	}
	m.setStatus("nothing of yours to edit in "+c.ID, false)
	return nil
}

func (m *Model) toggleResolved(c *review.Comment) {
	if c.Status == review.CommentResolved {
		c.Status = review.CommentPending
		m.setStatus(c.ID+" reopened", false)
	} else {
		c.Status = review.CommentResolved
		if m.showResolved {
			m.setStatus(c.ID+" resolved", false)
		} else {
			m.setStatus(c.ID+" resolved and hidden (H shows resolved threads)", false)
		}
	}
	c.UpdatedAt = m.now()
	m.reindex(m.fileOf(c))
	m.persist()
}
