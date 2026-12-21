package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/gusfcarvalho/rvw/internal/render"
	"github.com/gusfcarvalho/rvw/internal/review"
	"github.com/gusfcarvalho/rvw/internal/version"
)

// Screen renders a single frame of the viewer at the given size, restoring
// cfg.View when set. It shows non-interactively what a snapshot looked like.
func Screen(cfg Config, width, height int) string {
	m := New(cfg)
	m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return m.View().Content
}

var overlayNames = map[overlay]string{
	ovHelp: "help", ovFiles: "files", ovComments: "comments",
	ovSubmit: "submit", ovQuit: "quit", ovDelete: "delete",
}

var editorModes = map[editorMode]string{edNew: "new", edReply: "reply", edEdit: "edit"}

func (m *Model) anchorOf(p review.Position) *review.Anchor {
	if p.File < 0 {
		return nil
	}
	f := m.files[p.File]
	if p.IsHeader() {
		return &review.Anchor{File: f.Path(), Side: review.SideFile}
	}
	side, no := review.LineSide(m.lineAt(p))
	return &review.Anchor{File: f.Path(), Side: side, Line: no}
}

// posOf resolves an anchor in the current diff.
func (m *Model) posOf(a *review.Anchor) (review.Position, bool) {
	if a == nil {
		return review.Position{}, false
	}
	for fi, f := range m.files {
		if f.Path() != a.File {
			continue
		}
		if a.Side == review.SideFile {
			return review.Position{File: fi, Hunk: -1, Line: -1}, true
		}
		for hi, h := range f.Hunks {
			for li, l := range h.Lines {
				if side, no := review.LineSide(l); side == a.Side && no == a.Line {
					return review.Position{File: fi, Hunk: hi, Line: li}, true
				}
			}
		}
	}
	return review.Position{}, false
}

func (m *Model) targetOf(a *review.Anchor) (int, bool) {
	p, ok := m.posOf(a)
	if !ok {
		return 0, false
	}
	t, ok := m.tindex[p]
	return t, ok
}

// captureView records everything needed to redraw the current screen.
func (m *Model) captureView() *review.ViewState {
	v := &review.ViewState{
		Width:     m.width,
		Height:    m.height,
		Theme:     "dark",
		Wrap:      m.wrap,
		NoPretty:  m.raw,
		XOffset:   m.xoff,
		Top:       m.top,
		Cursor:    m.anchorOf(m.curPos()),
		Overlay:   overlayNames[m.overlay],
		Status:    m.status,
		Terminal:  m.terminalInfo(),
		Version:   version.String(),
		SavedAt:   m.now(),
		Collapsed: []string{},
	}
	if !m.r.Theme.Dark {
		v.Theme = "light"
	}
	if m.selStart >= 0 {
		v.Selection = m.anchorOf(m.targets[m.selStart])
	}
	v.AllRemoved = m.showUnrelated
	v.AllFiles = m.allFiles
	for p := range m.expanded {
		v.Expanded = append(v.Expanded, m.anchorOf(p))
	}
	for fi, c := range m.collapsed {
		if c {
			v.Collapsed = append(v.Collapsed, m.files[fi].Path())
		}
	}
	switch m.overlay {
	case ovHelp:
		v.HelpTop = m.helpTop
	case ovFiles, ovComments:
		v.Filter, v.ListIndex = m.list.filter, m.list.cursor
	case ovSubmit:
		v.Submit = &review.SubmitState{Verdict: review.Verdicts[m.submit.verdict], Text: m.submit.ta.Value()}
	case ovDelete:
		v.Target = m.pendingDelete.ID
	}
	if s := m.summary; s != nil {
		v.Summary = &review.SummaryState{Comment: m.comments[s.index].ID, Offset: s.offset}
		if d := s.detail; d != nil {
			v.Summary.Detail, v.Summary.Inline, v.Summary.Thread = true, d.inline, d.thread
			v.Summary.Block, v.Summary.Top = d.block, d.top
			if len(d.messages) > 0 {
				v.Summary.Message = d.messages[d.reply]
			}
		}
	}
	if ed := m.editor; ed != nil {
		es := &review.EditorState{
			Mode:   editorModes[ed.mode],
			Kind:   ed.kind,
			Anchor: m.anchorOf(ed.pos),
			Text:   ed.ta.Value(),
		}
		if ed.start != ed.pos {
			es.Start = m.anchorOf(ed.start)
		}
		if ed.comment != nil {
			es.Comment, es.Message = ed.comment.ID, ed.msg
		}
		v.Editor = es
	}
	return v
}

func (m *Model) terminalInfo() map[string]string {
	info := map[string]string{"os": runtime.GOOS + "/" + runtime.GOARCH}
	for _, k := range []string{"TERM", "COLORTERM", "TERM_PROGRAM", "TERM_PROGRAM_VERSION", "LANG", "LC_ALL"} {
		if v := os.Getenv(k); v != "" {
			info[k] = v
		}
	}
	if os.Getenv("TMUX") != "" {
		info["TMUX"] = "1"
	}
	if m.profile != "" {
		info["color_profile"] = m.profile
	}
	return info
}

// applyViewOptions applies the parts of a saved view that must be known
// before the first layout.
func (m *Model) applyViewOptions(v *review.ViewState) {
	if m.themeAuto && v.Theme != "" {
		m.themeAuto = false
		if v.Theme == "light" {
			m.r.Theme = render.LightTheme()
		}
	}
	m.wrap, m.xoff = v.Wrap, v.XOffset
	m.raw = m.cfg.NoPretty || v.NoPretty
	for fi, f := range m.files {
		m.collapsed[fi] = slices.Contains(v.Collapsed, f.Path())
	}
	m.showUnrelated = v.AllRemoved
	m.allFiles = v.AllFiles
	for _, a := range v.Expanded {
		if p, ok := m.posOf(a); ok {
			m.expanded[p] = true
		}
	}
	m.buildTargets()
	if t, ok := m.targetOf(v.Cursor); ok {
		m.cursor = t
	}
	if t, ok := m.targetOf(v.Selection); ok {
		m.selStart = t
	}
}

// restoreView reopens the editor and dialogs of a saved view and scrolls to
// where it was. It runs once the terminal size is known.
func (m *Model) restoreView(v *review.ViewState) {
	m.layout()
	if s := v.Summary; s != nil {
		if c := m.rev.Find(s.Comment); c != nil {
			if !slices.Contains(m.comments, c) {
				m.showResolved = true
				m.reindex(-1)
			}
			m.openSummary(c)
			m.summary.offset = s.Offset
			if s.Detail {
				m.inspect(c, s.Inline)
				d := m.summary.detail
				if i := slices.Index(d.messages, s.Message); i >= 0 {
					m.selectReply(d, c, i)
					d.block = max(0, min(s.Block, len(d.changes)-1))
					d.thread = s.Thread
				}
				d.top = s.Top
			}
		}
	}
	if e := v.Editor; e != nil {
		m.restoreEditor(e)
	}
	switch v.Overlay {
	case "help":
		m.overlay, m.helpTop = ovHelp, v.HelpTop
	case "quit":
		m.overlay = ovQuit
	case "files", "comments":
		kind := ovFiles
		if v.Overlay == "comments" {
			kind = ovComments
		}
		m.openList(kind)
		if m.overlay == kind {
			m.list.filter = v.Filter
			m.filterList()
			m.list.cursor = max(min(v.ListIndex, len(m.list.items)-1), 0)
		}
	case "submit":
		m.openSubmit()
		if s := v.Submit; s != nil {
			m.submit.verdict = max(slices.Index(review.Verdicts, s.Verdict), 0)
			m.submit.ta.SetValue(s.Text)
		}
	case "delete":
		if c := m.rev.Find(v.Target); c != nil {
			m.pendingDelete, m.overlay = c, ovDelete
		}
	}
	if m.needLayout {
		m.layout()
	}
	m.top = v.Top
	m.clampTop()
	m.status = v.Status
}

func (m *Model) restoreEditor(e *review.EditorState) {
	anchor, ok := m.targetOf(e.Anchor)
	if m.summary != nil {
		if e.Mode == "new" || m.comments[m.summary.index].ID != e.Comment {
			return
		}
	} else {
		if !ok {
			return
		}
		m.cursor = anchor
	}
	c := m.rev.Find(e.Comment)
	switch e.Mode {
	case "new":
		if start, ok := m.targetOf(e.Start); ok && start != anchor {
			m.selStart = start
		}
		m.openEditor(edNew, nil, 0)
	case "reply":
		if c != nil {
			m.openEditor(edReply, c, 0)
		}
	case "edit":
		if c != nil && e.Message >= 0 && e.Message < len(c.Thread) {
			m.openEditor(edEdit, c, e.Message)
		}
	}
	if m.editor == nil {
		return
	}
	if e.Kind != "" {
		m.editor.kind = e.Kind
	}
	m.editor.ta.SetValue(e.Text)
	m.dirty(m.editor.pos.File)
	m.layout()
}

// snapshot saves a self-contained review file: the diff, the comments and
// the current screen state.
func (m *Model) snapshot() {
	snap := *m.rev
	snap.Patch = m.cfg.Patch
	snap.View = m.captureView()
	dir := m.cfg.SnapshotDir
	if dir == "" {
		dir = filepath.Dir(m.cfg.ReviewPath)
	}
	base := "snapshot-" + m.now().Format("20060102-150405")
	p := filepath.Join(dir, base+".json")
	for i := 2; ; i++ {
		if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
			break
		}
		p = filepath.Join(dir, fmt.Sprintf("%s-%d.json", base, i))
	}
	if err := m.save(p, &snap); err != nil {
		m.setStatus("snapshot failed: "+err.Error(), true)
		return
	}
	m.result.Snapshots = append(m.result.Snapshots, p)
	m.setStatus("snapshot saved: "+p+" (reopen with rvw --open)", false)
}
