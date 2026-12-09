// Package tui is rvw's interactive diff viewer.
package tui

import (
	"path"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/render"
	"github.com/gusfcarvalho/rvw/internal/review"
)

// Config configures the viewer.
type Config struct {
	Files      []*diff.File
	Review     *review.Review
	ReviewPath string
	// Theme is "dark", "light" or "auto" (detect from the terminal).
	Theme    string
	Wrap     bool
	Mouse    bool
	TabWidth int
	Title    string
	// Now overrides the clock (tests).
	Now func() time.Time
	// Save overrides persistence (tests).
	Save func(path string, r *review.Review) error
	// Patch is the raw diff, stored in snapshots.
	Patch string
	// View restores a saved screen state (cursor, dialogs, editor, ...).
	View *review.ViewState
	// SnapshotDir is where snapshots are written (default: next to the
	// review file).
	SnapshotDir string
}

// Result reports what happened during the session.
type Result struct {
	Saved     bool
	Submitted bool
	SaveErr   error
	Snapshots []string
}

// Run starts the viewer and blocks until the user quits.
func Run(cfg Config) (Result, error) {
	m := New(cfg)
	if _, err := tea.NewProgram(m).Run(); err != nil {
		return m.result, err
	}
	return m.result, nil
}

type rowKind uint8

const (
	rkFileHeader rowKind = iota
	rkHunk
	rkLine
	rkThread
	rkEditor
	rkNote
	rkBlank
)

// row is one screen row of the laid out diff.
type row struct {
	kind rowKind
	// pos is the row's position, or the anchor of a thread/editor row.
	pos    review.Position
	part   int
	thread *review.Comment
	text   string
}

func (r row) isTarget() bool { return r.kind == rkFileHeader || r.kind == rkLine }

type overlay int

const (
	ovNone overlay = iota
	ovHelp
	ovFiles
	ovComments
	ovSubmit
	ovQuit
	ovDelete
)

// largeDiff is the number of changed lines above which files start folded.
const largeDiff = 1500

var generatedFiles = map[string]bool{
	"go.sum": true, "package-lock.json": true, "yarn.lock": true, "pnpm-lock.yaml": true,
	"Cargo.lock": true, "poetry.lock": true, "uv.lock": true, "Gemfile.lock": true,
	"composer.lock": true, "flake.lock": true, "bun.lockb": true,
}

// Model is the Bubble Tea model of the viewer.
type Model struct {
	cfg       Config
	files     []*diff.File
	rev       *review.Review
	r         *render.Renderer
	themeAuto bool
	now       func() time.Time
	save      func(string, *review.Review) error

	width, height int
	wrap          bool
	xoff          int

	collapsed []bool
	anchors   review.Anchors

	targets  []review.Position
	tindex   map[review.Position]int
	cursor   int
	selStart int

	fileRows  [][]row
	fileDirty []bool
	rows      []row
	// Per target: first and last row of the line itself, and last row of
	// the line plus its threads and editor.
	tFirst, tLast, tItemLast []int
	top                      int
	needLayout               bool

	editor        *editor
	overlay       overlay
	list          listState
	submit        *submitState
	pendingDelete *review.Comment

	status    string
	statusErr bool

	result Result
	done   bool

	// restore is a saved view applied once the terminal size is known.
	restore *review.ViewState
	profile string
}

// New builds the model.
func New(cfg Config) *Model {
	theme := render.DarkTheme()
	if cfg.Theme == "light" {
		theme = render.LightTheme()
	}
	m := &Model{
		cfg:       cfg,
		files:     cfg.Files,
		rev:       cfg.Review,
		r:         render.New(theme, cfg.TabWidth),
		themeAuto: cfg.Theme == "" || cfg.Theme == "auto",
		now:       cfg.Now,
		save:      cfg.Save,
		wrap:      cfg.Wrap,
		selStart:  -1,
		collapsed: make([]bool, len(cfg.Files)),
		fileRows:  make([][]row, len(cfg.Files)),
		fileDirty: make([]bool, len(cfg.Files)),
	}
	if m.now == nil {
		m.now = time.Now
	}
	if m.save == nil {
		m.save = review.Save
	}
	for i, f := range m.files {
		m.collapsed[i] = m.rev.IsViewed(f.Path()) || f.Added+f.Removed > largeDiff || generatedFiles[path.Base(f.Path())]
	}
	m.anchors = review.Index(m.files, m.rev.Comments)
	m.buildTargets()
	for i, p := range m.targets {
		if !p.IsHeader() {
			m.cursor = i
			break
		}
	}
	if cfg.View != nil {
		m.applyViewOptions(cfg.View)
		m.restore = cfg.View
	}
	if n := len(m.anchors.Detached); n > 0 {
		m.setStatus(plural(n, "comment")+" target files outside this diff (C lists them)", false)
	}
	m.dirtyAll()
	return m
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

func (m *Model) setStatus(s string, isErr bool) {
	m.status, m.statusErr = s, isErr
}

func (m *Model) dirtyAll() {
	for i := range m.fileDirty {
		m.fileDirty[i] = true
	}
	m.needLayout = true
}

func (m *Model) dirty(fi int) {
	if fi < 0 || fi >= len(m.fileDirty) {
		m.dirtyAll()
		return
	}
	m.fileDirty[fi] = true
	m.needLayout = true
}

func (m *Model) opts() render.Options {
	return render.Options{Width: m.width, Wrap: m.wrap, XOffset: m.xoff}
}

func (m *Model) viewHeight() int { return max(m.height-2, 1) }

func (m *Model) curPos() review.Position {
	if len(m.targets) == 0 {
		return review.Position{File: -1, Hunk: -1, Line: -1}
	}
	return m.targets[m.cursor]
}

func (m *Model) lineAt(p review.Position) *diff.Line {
	if p.File < 0 || p.IsHeader() {
		return nil
	}
	return m.files[p.File].Hunks[p.Hunk].Lines[p.Line]
}

// buildTargets lists the positions the cursor can visit, keeping the cursor
// on the same position (or its file header when folded away).
func (m *Model) buildTargets() {
	var cur review.Position
	hadCursor := len(m.targets) > 0
	if hadCursor {
		cur = m.curPos()
	}
	var selPos review.Position
	if m.selStart >= 0 {
		selPos = m.targets[m.selStart]
	}
	m.targets = m.targets[:0]
	m.tindex = make(map[review.Position]int, len(m.targets))
	add := func(p review.Position) {
		m.tindex[p] = len(m.targets)
		m.targets = append(m.targets, p)
	}
	for fi, f := range m.files {
		add(review.Position{File: fi, Hunk: -1, Line: -1})
		if m.collapsed[fi] {
			continue
		}
		for hi, h := range f.Hunks {
			for li := range h.Lines {
				add(review.Position{File: fi, Hunk: hi, Line: li})
			}
		}
	}
	if !hadCursor {
		return
	}
	if i, ok := m.tindex[cur]; ok {
		m.cursor = i
	} else {
		m.cursor = m.tindex[review.Position{File: cur.File, Hunk: -1, Line: -1}]
	}
	if m.selStart >= 0 {
		if i, ok := m.tindex[selPos]; ok {
			m.selStart = i
		} else {
			m.selStart = -1
		}
	}
	m.needLayout = true
}

// layout rebuilds dirty files' rows and the global row index.
func (m *Model) layout() {
	if m.width == 0 {
		return
	}
	for fi := range m.files {
		if m.fileDirty[fi] || m.fileRows[fi] == nil {
			m.fileRows[fi] = m.layoutFile(fi)
			m.fileDirty[fi] = false
		}
	}
	m.rows = m.rows[:0]
	for _, rs := range m.fileRows {
		m.rows = append(m.rows, rs...)
	}
	n := len(m.targets)
	m.tFirst, m.tLast, m.tItemLast = resize(m.tFirst, n), resize(m.tLast, n), resize(m.tItemLast, n)
	for i := range n {
		m.tFirst[i], m.tLast[i], m.tItemLast[i] = -1, -1, -1
	}
	for i, rw := range m.rows {
		t, ok := m.tindex[rw.pos]
		if !ok {
			continue
		}
		switch rw.kind {
		case rkFileHeader, rkLine:
			if m.tFirst[t] < 0 {
				m.tFirst[t] = i
			}
			m.tLast[t], m.tItemLast[t] = i, i
		case rkThread, rkEditor:
			m.tItemLast[t] = i
		}
	}
	m.needLayout = false
	m.clampTop()
}

func resize(s []int, n int) []int {
	if cap(s) >= n {
		return s[:n]
	}
	return make([]int, n)
}

func (m *Model) layoutFile(fi int) []row {
	f := m.files[fi]
	o := m.opts()
	numW := render.NumWidth(f)
	gw := render.GutterWidth(numW)
	hpos := review.Position{File: fi, Hunk: -1, Line: -1}
	threads, pending := m.anchors.FileThreads(fi)
	rows := []row{{kind: rkFileHeader, pos: hpos, text: m.r.FileHeader(render.FileHeaderView{
		File: f, Collapsed: m.collapsed[fi], Viewed: m.rev.IsViewed(f.Path()), Threads: threads, Pending: pending,
	}, o)}}
	rows = m.appendThreads(rows, hpos, gw)
	if !m.collapsed[fi] {
		for _, note := range render.FileNotes(f) {
			rows = append(rows, row{kind: rkNote, pos: review.Position{File: fi, Hunk: -2, Line: -1}, text: m.r.Note(note, numW, o)})
		}
		for hi, h := range f.Hunks {
			rows = append(rows, row{kind: rkHunk, pos: review.Position{File: fi, Hunk: hi, Line: -1}, text: m.r.HunkHeader(h, numW, o)})
			for li, l := range h.Lines {
				pos := review.Position{File: fi, Hunk: hi, Line: li}
				lv := render.LineView{Line: l, NumWidth: numW}
				if cs := m.anchors.At[pos]; len(cs) > 0 {
					lv.Thread = m.r.Theme.KindColor(cs[0].Kind)
				}
				for part, text := range m.r.Line(lv, o) {
					rows = append(rows, row{kind: rkLine, pos: pos, part: part, text: text})
				}
				rows = m.appendThreads(rows, pos, gw)
			}
		}
	}
	return append(rows, row{kind: rkBlank, pos: review.Position{File: fi, Hunk: -2, Line: -1}})
}

func (m *Model) appendThreads(rows []row, pos review.Position, indent int) []row {
	for _, c := range m.anchors.At[pos] {
		for part, text := range m.r.Thread(render.ThreadView{Comment: c, Now: m.now()}, indent, m.opts()) {
			rows = append(rows, row{kind: rkThread, pos: pos, part: part, thread: c, text: text})
		}
	}
	if m.editor != nil && m.editor.pos == pos {
		m.editor.indent = indent
		m.editor.rowCount = len(m.editorView())
		for part := range m.editor.rowCount {
			rows = append(rows, row{kind: rkEditor, pos: pos, part: part})
		}
	}
	return rows
}

func (m *Model) clampTop() {
	m.top = min(m.top, len(m.rows)-m.viewHeight())
	m.top = max(m.top, 0)
}

// ensureVisible scrolls so the cursor line (and, when it fits, its threads
// and editor) is on screen with a little context around it.
func (m *Model) ensureVisible() {
	if m.needLayout {
		m.layout()
	}
	if len(m.targets) == 0 || m.cursor >= len(m.tFirst) || m.tFirst[m.cursor] < 0 {
		return
	}
	vh := m.viewHeight()
	lo, hi := m.tFirst[m.cursor], m.tItemLast[m.cursor]
	if hi-lo+1 > vh {
		hi = max(m.tLast[m.cursor], lo+vh-1)
		hi = min(hi, lo+vh-1)
	}
	margin := min(3, vh/4)
	mlo, mhi := max(lo-margin, 0), min(hi+margin, len(m.rows)-1)
	if mhi-mlo+1 > vh {
		mlo, mhi = lo, hi
	}
	if mlo < m.top {
		m.top = mlo
	}
	if mhi >= m.top+vh {
		m.top = mhi - vh + 1
	}
	m.clampTop()
}

// targetAtRow returns the target a row belongs to, searching in direction
// dir (+1/-1) from non-target rows; -1 if none.
func (m *Model) targetAtRow(r, dir int) int {
	for r >= 0 && r < len(m.rows) {
		rw := m.rows[r]
		if rw.kind == rkThread || rw.kind == rkEditor || rw.isTarget() {
			if t, ok := m.tindex[rw.pos]; ok {
				return t
			}
		}
		r += dir
	}
	return -1
}

// moveTo puts the cursor on target t.
func (m *Model) moveTo(t int) {
	if len(m.targets) == 0 {
		return
	}
	t = max(0, min(t, len(m.targets)-1))
	if m.selStart >= 0 && (m.targets[t].File != m.targets[m.selStart].File || m.targets[t].IsHeader()) {
		m.selStart = -1
		m.setStatus("selection cleared (ranges stay within one file)", false)
	}
	m.cursor = t
	m.ensureVisible()
}

func (m *Model) highlight(t int) render.Highlight {
	if t == m.cursor {
		return render.HLCursor
	}
	if m.selStart >= 0 {
		lo, hi := min(m.selStart, m.cursor), max(m.selStart, m.cursor)
		if t >= lo && t <= hi {
			return render.HLSelected
		}
	}
	return render.HLNone
}

// reindex re-anchors comments after the review changed.
func (m *Model) reindex(fi int) {
	m.anchors = review.Index(m.files, m.rev.Comments)
	m.dirty(fi)
}

func (m *Model) persist() {
	m.rev.Touch(m.now())
	if err := m.save(m.cfg.ReviewPath, m.rev); err != nil {
		m.result.SaveErr = err
		m.setStatus("save failed: "+err.Error(), true)
		return
	}
	m.result.Saved, m.result.SaveErr = true, nil
}

func (m *Model) threadsAt(p review.Position) []*review.Comment { return m.anchors.At[p] }

// lastThreadAt is the thread actions (reply, edit, ...) apply to.
func (m *Model) lastThreadAt(p review.Position) *review.Comment {
	cs := m.anchors.At[p]
	if len(cs) == 0 {
		return nil
	}
	return cs[len(cs)-1]
}

func (m *Model) fileOf(c *review.Comment) int { return review.FindFile(m.files, c) }

// newComment builds a thread on the range start..end (equal for a single
// line; a header position for a file comment).
func (m *Model) newComment(start, end review.Position, kind review.Kind, body string) *review.Comment {
	now := m.now()
	f := m.files[end.File]
	c := &review.Comment{
		ID:        m.rev.NextID(),
		File:      f.Path(),
		Kind:      kind,
		Status:    review.CommentPending,
		CreatedAt: now,
		UpdatedAt: now,
		Thread: []review.Message{{
			Author: m.rev.Reviewer, Role: review.RoleReviewer, Body: body, CreatedAt: now,
		}},
	}
	if f.OldPath != "" && f.NewPath != "" && f.OldPath != f.NewPath {
		c.OldFile = f.OldPath
	}
	if end.IsHeader() {
		c.Side = review.SideFile
		return c
	}
	c.Hunk = f.Hunks[end.Hunk].Header
	c.Side, c.Line = review.LineSide(m.lineAt(end))
	for t := m.tindex[start]; t <= m.tindex[end]; t++ {
		p := m.targets[t]
		if l := m.lineAt(p); l != nil && p.File == end.File {
			c.Code = append(c.Code, l.Kind.Prefix()+l.Content)
		}
	}
	if start != end && !start.IsHeader() {
		c.StartSide, c.StartLine = review.LineSide(m.lineAt(start))
	}
	return c
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	l, _, _ := strings.Cut(s, "\n")
	return l
}
