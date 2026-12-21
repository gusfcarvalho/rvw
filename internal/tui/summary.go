package tui

import (
	"math"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/gusfcarvalho/rvw/internal/review"
)

// The summary has its own selection and scroll state. Reviewing a reply
// must not move the cursor, open a fold or change files in the main diff.
type summaryState struct {
	index, offset int
	detail        *replyView
}

type replyView struct {
	// all shows every change of the comment as staging sees it, instead
	// of one reply's diff.
	inline, thread, all bool
	messages            []int // thread indexes of replies with attachments
	reply, block, top   int
	changes             []*change
}

func (m *Model) openSummary(c *review.Comment) {
	if len(m.comments) == 0 {
		m.setStatus(m.noComments(), false)
		return
	}
	m.summary = &summaryState{index: max(slices.Index(m.comments, c), 0)}
	m.setStatus("", false)
}

func (m *Model) inspect(c *review.Comment, inline bool) {
	if c == nil {
		m.setStatus("no thread on this line", false)
		return
	}
	if m.summary == nil {
		m.openSummary(c)
	}
	// Check the replies against the files as they are now.
	m.refresh()
	d := &replyView{inline: inline}
	m.summary.detail = d
	for i, changes := range m.replyChanges(c) {
		if len(changes) > 0 {
			d.messages = append(d.messages, i)
		}
	}
	m.selectReply(d, c, len(d.messages)-1)
}

func (m *Model) selectReply(d *replyView, c *review.Comment, index int) {
	d.top, d.block = 0, 0
	d.changes = nil
	if len(d.messages) == 0 {
		d.thread = true
		return
	}
	d.reply = (index + len(d.messages)) % len(d.messages)
	d.thread = false
	d.changes = m.replyChanges(c)[d.messages[d.reply]]
}

func (m *Model) moveCard(delta int) {
	m.summary.index = max(0, min(len(m.comments)-1, m.summary.index+delta))
}

func (m *Model) updateSummary(key string) tea.Cmd {
	s := m.summary
	c := m.comments[s.index]
	d := s.detail
	switch key {
	case "esc", "R":
		if d != nil && !d.inline && key == "esc" {
			s.detail = nil
		} else if len(m.files) > 0 {
			m.summary = nil
		} else {
			s.detail = nil
		}
	case "x":
		m.toggleResolved(c)
	case "A":
		switch {
		case d == nil:
			m.setStatus("open a reply's changes to stage one (enter)", false)
		case m.canStage():
			m.stageReply(c, d)
		}
	case "H":
		m.toggleShowResolved()
	case "r":
		return m.openEditor(edReply, c, 0)
	case "e":
		return m.editThread(c)
	case "d":
		m.pendingDelete, m.overlay = c, ovDelete
	case "f":
		if m.fileOf(c) < 0 {
			m.setStatus(c.File+" is outside this diff", false)
			return nil
		}
		m.summary = nil
		m.jumpToComment(c)
	case "}", "{":
		if key == "}" {
			m.moveCard(1)
		} else {
			m.moveCard(-1)
		}
		if d != nil {
			m.inspect(m.comments[s.index], d.inline)
		}
	default:
		if d != nil {
			m.navigateReply(c, d, key)
			return nil
		}
		switch key {
		case "enter", "D", "right":
			m.inspect(c, false)
		case "j", "down", "tab":
			m.moveCard(1)
		case "k", "up", "shift+tab":
			m.moveCard(-1)
		case "g", "home":
			s.index = 0
		case "G", "end":
			s.index = len(m.comments) - 1
		case "space", "pgdown", "ctrl+d":
			m.moveCard(m.visibleCards())
		case "b", "pgup", "ctrl+u":
			m.moveCard(-m.visibleCards())
		}
	}
	return nil
}

func (m *Model) navigateReply(c *review.Comment, d *replyView, key string) {
	height := m.viewHeight()
	switch key {
	case "tab":
		m.selectReply(d, c, d.reply+1)
		d.all = false
	case "shift+tab":
		m.selectReply(d, c, d.reply-1)
		d.all = false
	case "t", "enter", "D":
		if len(d.changes) > 0 {
			d.thread, d.top = !d.thread, 0
		}
	case "a":
		if len(d.changes) > 0 {
			d.all, d.thread, d.top = !d.all, false, 0
		}
	case "n", "right", "p", "left":
		if len(d.changes) > 0 {
			delta := 1
			if key == "p" || key == "left" {
				delta = -1
			}
			d.block = max(0, min(d.block+delta, len(d.changes)-1))
			d.thread, d.all, d.top = false, false, 0
		}
	case "j", "down":
		d.top++
	case "k", "up":
		d.top--
	case "space", "pgdown", "ctrl+d":
		d.top += max(1, height-2)
	case "b", "pgup", "ctrl+u":
		d.top -= max(1, height-2)
	case "g", "home":
		d.top = 0
	case "G", "end":
		d.top = math.MaxInt
	}
}

func (m *Model) summaryWheel(dir int) {
	if d := m.summary.detail; d != nil {
		d.top += dir * 3
	} else {
		m.moveCard(dir)
	}
}

func (m *Model) clickCard(y int) {
	s := m.summary
	row := y - 1 - m.summaryIntro()
	if s.detail != nil || row < 0 || row >= m.visibleCards()*cardHeight {
		return
	}
	if index := s.offset + row/cardHeight; index < len(m.comments) {
		s.index = index
		m.inspect(m.comments[index], false)
	}
}
