package tui

import (
	"fmt"
	"math"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/pretty"
	"github.com/gusfcarvalho/rvw/internal/review"
	"github.com/gusfcarvalho/rvw/internal/worddiff"
)

// The summary has its own selection and scroll state. Reviewing a reply
// must not move the cursor, open a fold or change files in the main diff.
type summaryState struct {
	index, offset int
	detail        *replyView
}

type replyView struct {
	inline, thread    bool
	messages          []int // thread indexes of replies with attachments
	reply, block, top int
	changes           []change
}

type change struct {
	path   string
	file   *diff.File
	hunk   *diff.Hunk
	format pretty.File
	raw    string
	// key identifies the change across visits, for its staged mark.
	key string
}

func (m *Model) openSummary(c *review.Comment) {
	if len(m.rev.Comments) == 0 {
		m.setStatus("no comments yet", false)
		return
	}
	m.summary = &summaryState{index: max(slices.Index(m.rev.Comments, c), 0)}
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
	d := &replyView{inline: inline}
	m.summary.detail = d
	for i, msg := range c.Thread {
		if _, blocks := msg.Content(); len(blocks) > 0 {
			d.messages = append(d.messages, i)
		}
	}
	d.selectReply(c, len(d.messages)-1)
}

func (d *replyView) selectReply(c *review.Comment, index int) {
	d.top, d.block = 0, 0
	d.changes = nil
	if len(d.messages) == 0 {
		d.thread = true
		return
	}
	d.reply = (index + len(d.messages)) % len(d.messages)
	d.thread = false
	msg := d.messages[d.reply]
	_, blocks := c.Thread[msg].Content()
	for _, block := range blocks {
		block = strings.ReplaceAll(block, "\r\n", "\n")
		files := diff.ParseBlock(block, c.File)
		if len(files) == 0 {
			d.changes = append(d.changes, change{raw: block})
			continue
		}
		for _, f := range files {
			for _, h := range f.Hunks {
				worddiff.AnnotateHunk(h)
				d.changes = append(d.changes, change{
					path: f.DisplayPath(), file: f, hunk: h,
					format: pretty.Format(&diff.File{NewPath: f.Path(), Hunks: []*diff.Hunk{h}}, nil),
					key:    fmt.Sprintf("%s/%d/%d", c.ID, msg, len(d.changes)),
				})
			}
		}
	}
}

func (m *Model) moveCard(delta int) {
	m.summary.index = max(0, min(len(m.rev.Comments)-1, m.summary.index+delta))
}

func (m *Model) updateSummary(key string) tea.Cmd {
	s := m.summary
	c := m.rev.Comments[s.index]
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
		case m.canStage(m.cfg.StagePatch != nil):
			m.stageChange(c, d)
		}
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
			m.inspect(m.rev.Comments[s.index], d.inline)
		}
	default:
		if d != nil {
			d.navigate(c, key, m.viewHeight())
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
			s.index = len(m.rev.Comments) - 1
		case "space", "pgdown", "ctrl+d":
			m.moveCard(m.visibleCards())
		case "b", "pgup", "ctrl+u":
			m.moveCard(-m.visibleCards())
		}
	}
	return nil
}

func (d *replyView) navigate(c *review.Comment, key string, height int) {
	switch key {
	case "tab":
		d.selectReply(c, d.reply+1)
	case "shift+tab":
		d.selectReply(c, d.reply-1)
	case "t", "enter", "D":
		if len(d.changes) > 0 {
			d.thread, d.top = !d.thread, 0
		}
	case "n", "right", "p", "left":
		if len(d.changes) > 0 {
			delta := 1
			if key == "p" || key == "left" {
				delta = -1
			}
			d.block = max(0, min(d.block+delta, len(d.changes)-1))
			d.thread, d.top = false, 0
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
	if index := s.offset + row/cardHeight; index < len(m.rev.Comments) {
		s.index = index
		m.inspect(m.rev.Comments[index], false)
	}
}
