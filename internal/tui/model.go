// Package tui is rvw's interactive diff viewer.
package tui

import (
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/pretty"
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
	// AllRemoved shows removed lines that have no counterpart in the new
	// text instead of folding them.
	AllRemoved bool
	// AllFiles shows every file in one scroll instead of one file at a time.
	AllFiles bool
	NoPretty bool
	// Blob supplies the preimage of a live Git hunk for document parsing.
	Blob func(string) []byte
	// Git is nil for saved reviews, stdin and non-working-tree diffs.
	Git Git
}

// Git is the repository of a live review of the working tree.
type Git interface {
	// StageFile runs git add on a whole file of the diff.
	StageFile(*diff.File) error
	// Apply applies a patch made from Diff to the index.
	Apply(patch string) error
	// Diff is the current diff of a file from the index to the working
	// tree, empty when it has nothing left to stage.
	Diff(path string) (string, error)
	// Read returns the current lines of a file, none when deleted.
	Read(path string) ([]string, error)
	// Snapshot records the working tree and the review in Git.
	Snapshot(review []byte, message string) (string, error)
}

// Result reports what happened during the session.
type Result struct {
	Saved     bool
	Submitted bool
	SaveErr   error
	Snapshots []string
	// Round is the round recorded on submit, if any.
	Round *review.Round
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
	// rkFold stands for a folded run of unrelated removed lines; its pos is
	// the run's first line.
	rkFold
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

func (r row) isTarget() bool {
	return r.kind == rkFileHeader || r.kind == rkLine || r.kind == rkFold
}

type overlay int

const (
	ovNone overlay = iota
	ovHelp
	ovFiles
	ovComments
	ovSubmit
	ovQuit
	ovDelete
	ovStage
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
	raw           bool
	formats       []pretty.File
	xoff          int

	collapsed []bool
	staged    []bool
	anchors   review.Anchors
	// stagedLines are lines staged with a range selection.
	stagedLines map[*diff.Line]bool
	// fresh caches the current diff and lines of files touched by
	// staging, states the state of reply changes; staging clears both.
	fresh  map[string]*freshFile
	states map[string]changeState
	// replies caches the parsed reply changes of every comment.
	replies map[*review.Comment][][]*change

	// comments are the threads shown: resolved ones only with
	// showResolved.
	comments     []*review.Comment
	showResolved bool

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

	summary       *summaryState
	editor        *editor
	overlay       overlay
	helpTop       int
	list          listState
	submit        *submitState
	pendingDelete *review.Comment
	pendingStage  *stageRequest

	status    string
	statusErr bool

	result Result
	done   bool

	// restore is a saved view applied once the terminal size is known.
	restore *review.ViewState
	profile string

	// showUnrelated disables folding of unrelated removed lines; expanded
	// holds the runs unfolded one by one (keyed by their first line).
	showUnrelated bool
	expanded      map[review.Position]bool

	// allFiles shows every file at once; otherwise only the cursor's file
	// (shown) is laid out. lastPos remembers the cursor in each file.
	allFiles bool
	shown    int
	lastPos  map[int]review.Position
}

// New builds the model.
func New(cfg Config) *Model {
	theme := render.DarkTheme()
	if cfg.Theme == "light" {
		theme = render.LightTheme()
	}
	m := &Model{
		cfg:           cfg,
		files:         cfg.Files,
		rev:           cfg.Review,
		r:             render.New(theme, cfg.TabWidth),
		themeAuto:     cfg.Theme == "" || cfg.Theme == "auto",
		now:           cfg.Now,
		save:          cfg.Save,
		wrap:          cfg.Wrap,
		raw:           cfg.NoPretty,
		formats:       make([]pretty.File, len(cfg.Files)),
		selStart:      -1,
		showUnrelated: cfg.AllRemoved,
		expanded:      map[review.Position]bool{},
		allFiles:      cfg.AllFiles,
		lastPos:       map[int]review.Position{},
		collapsed:     make([]bool, len(cfg.Files)),
		staged:        make([]bool, len(cfg.Files)),
		stagedLines:   map[*diff.Line]bool{},
		fresh:         map[string]*freshFile{},
		states:        map[string]changeState{},
		fileRows:      make([][]row, len(cfg.Files)),
		fileDirty:     make([]bool, len(cfg.Files)),
	}
	if m.now == nil {
		m.now = time.Now
	}
	if m.save == nil {
		m.save = review.Save
	}
	for i, f := range m.files {
		m.collapsed[i] = m.rev.IsViewed(f.Path()) || f.Added+f.Removed > largeDiff && pretty.Kind(f) != "Excalidraw" || generatedFiles[path.Base(f.Path())]
	}
	m.syncComments()
	m.anchors = review.Index(m.files, m.comments)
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
	if ids := m.autoResolve(); len(ids) > 0 {
		m.setStatus(resolvedStatus(ids), false)
	}
	if cfg.View == nil && len(m.comments) > 0 {
		if len(m.files) == 0 || m.rev.Summary != "" || hasAssistantReply(m.rev) {
			m.openSummary(nil)
		}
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
	return render.Options{Width: m.width, Wrap: m.wrap, XOffset: m.xoff, Raw: m.raw, Interactive: true}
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
		if pretty.Kind(f) != "" {
			m.format(fi)
		}
		for hi, h := range f.Hunks {
			for li := 0; li < len(h.Lines); li++ {
				p := review.Position{File: fi, Hunk: hi, Line: li}
				add(p)
				if b, anchored := m.preview(p); b != nil && !anchored {
					li = b.End - 1
				} else if end, folded := m.foldedRun(p); folded {
					li = end - 1
				}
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
	m.syncShown()
	m.rows = m.rows[:0]
	for fi := range m.files {
		if !m.allFiles && fi != m.shown {
			continue
		}
		if m.fileDirty[fi] || m.fileRows[fi] == nil {
			m.fileRows[fi] = m.layoutFile(fi)
			m.fileDirty[fi] = false
		}
		m.rows = append(m.rows, m.fileRows[fi]...)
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
		case rkFileHeader, rkLine, rkFold:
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
		File: f, Staged: m.staged[fi], StagedLines: m.stagedCount(fi), Collapsed: m.collapsed[fi], Viewed: m.rev.IsViewed(f.Path()), Threads: threads, Pending: pending,
	}, o)}}
	rows = m.appendThreads(rows, hpos, gw)
	if !m.collapsed[fi] {
		format := m.format(fi)
		for _, note := range render.FileNotes(f) {
			rows = append(rows, row{kind: rkNote, pos: review.Position{File: fi, Hunk: -2, Line: -1}, text: m.r.Note(note, numW, o)})
		}
		for hi, h := range f.Hunks {
			rows = append(rows, row{kind: rkHunk, pos: review.Position{File: fi, Hunk: hi, Line: -1}, text: m.r.HunkHeader(h, numW, o)})
			for li := 0; li < len(h.Lines); li++ {
				l := h.Lines[li]
				pos := review.Position{File: fi, Hunk: hi, Line: li}
				if end, folded := m.foldedRun(pos); folded {
					fv := render.FoldView{Lines: h.Lines[li:end], NumWidth: numW}
					rows = append(rows, row{kind: rkFold, pos: pos, text: m.r.Fold(fv, o)})
					li = end - 1
					continue
				}
				lv := render.LineView{Line: l, NumWidth: numW, Format: format[l], Staged: m.stagedLines[l]}
				lv.Block, lv.WithSource = m.preview(pos)
				if lv.Block != nil && !lv.WithSource {
					li = lv.Block.End - 1
				}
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
	m.syncShown()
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
	m.syncComments()
	m.replies = nil
	m.anchors = review.Index(m.files, m.comments)
	if fi >= 0 && pretty.Kind(m.files[fi]) != "" {
		m.buildTargets()
	}
	m.dirty(fi)
}

// syncComments lists the threads shown, hiding resolved ones unless asked.
// An open summary stays on its thread while it is shown.
func (m *Model) syncComments() {
	var cur *review.Comment
	if s := m.summary; s != nil && s.index < len(m.comments) {
		cur = m.comments[s.index]
	}
	m.comments = m.comments[:0]
	for _, c := range m.rev.Comments {
		if m.showResolved || c.Status != review.CommentResolved {
			m.comments = append(m.comments, c)
		}
	}
	s := m.summary
	switch i := slices.Index(m.comments, cur); {
	case s == nil:
	case len(m.comments) == 0:
		m.summary = nil
	case i >= 0:
		s.index = i
	default:
		s.index, s.detail = min(s.index, len(m.comments)-1), nil
	}
}

// hiddenResolved counts the resolved threads not shown.
func (m *Model) hiddenResolved() int {
	if m.showResolved {
		return 0
	}
	return len(m.rev.Comments) - len(m.comments)
}

func (m *Model) noComments() string {
	if n := m.hiddenResolved(); n > 0 {
		return "no open comments: " + plural(n, "resolved thread") + " hidden (H shows them)"
	}
	return "no comments yet"
}

// toggleShowResolved shows or hides resolved threads.
func (m *Model) toggleShowResolved() {
	m.showResolved = !m.showResolved
	m.reindex(-1)
	m.buildTargets()
	m.ensureVisible()
	if m.showResolved {
		m.setStatus("showing resolved threads (H hides them)", false)
	} else {
		m.setStatus("hiding resolved threads (H shows them)", false)
	}
}

// snapshotRound records the submitted round in Git and moves the resolved
// comments into it, so they stay in the history but leave the review. The
// review keeps them when the snapshot fails.
func (m *Model) snapshotRound() (*review.Round, error) {
	if m.cfg.Git == nil {
		return nil, nil
	}
	data, err := m.rev.Encode()
	if err != nil {
		return nil, err
	}
	commit, err := m.cfg.Git.Snapshot(data, fmt.Sprintf("rvw round %d: %s", len(m.rev.Rounds)+1, m.cfg.ReviewPath))
	if err != nil {
		return nil, err
	}
	round := m.rev.Archive(commit, m.now())
	m.reindex(-1)
	return &round, nil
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
	if start.IsHeader() || start.File != end.File {
		start = end
	}
	// A range can span a folded diagram or a run of removed lines.
	// Copy the original patch lines, including those without cursor targets.
	for hi := start.Hunk; hi <= end.Hunk; hi++ {
		lines := f.Hunks[hi].Lines
		lo, high := 0, len(lines)
		if hi == start.Hunk {
			lo = start.Line
		}
		if hi == end.Hunk {
			high = end.Line + 1
		}
		for _, l := range lines[lo:high] {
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

// foldedRun reports whether p starts a run of unrelated removed lines that
// is currently folded, and where the run ends. Runs holding a comment are
// never folded.
func (m *Model) foldedRun(p review.Position) (end int, folded bool) {
	if p.IsHeader() {
		return 0, false
	}
	h := m.files[p.File].Hunks[p.Hunk]
	end, ok := h.UnrelatedRun(p.Line)
	if !ok || m.showUnrelated || m.expanded[p] || m.anchors.AnyIn(p.File, p.Hunk, p.Line, end) || m.formats[p.File].HasPreview(h.Lines[p.Line:end]) {
		return end, false
	}
	return end, true
}

// runStart returns the first line of the unrelated run containing p.
func (m *Model) runStart(p review.Position) (review.Position, bool) {
	l := m.lineAt(p)
	if l == nil || !l.Unrelated || l.Kind != diff.Removed {
		return p, false
	}
	h := m.files[p.File].Hunks[p.Hunk]
	for p.Line > 0 && h.Lines[p.Line-1].Unrelated && h.Lines[p.Line-1].Kind == diff.Removed {
		p.Line--
	}
	_, ok := h.UnrelatedRun(p.Line)
	return p, ok
}

// toggleRun folds or unfolds the unrelated run under the cursor.
func (m *Model) toggleRun() {
	start, ok := m.runStart(m.curPos())
	if !ok {
		m.setStatus("not on removed lines without a counterpart (O toggles them all)", false)
		return
	}
	_, folded := m.foldedRun(start)
	switch {
	case folded:
		m.expanded[start] = true
	case m.showUnrelated:
		m.setStatus("all removed lines are shown: O folds them", false)
		return
	case !m.expanded[start]:
		m.setStatus("lines with comments stay visible", false)
		return
	default:
		delete(m.expanded, start)
	}
	m.buildTargets()
	if t, ok := m.tindex[start]; ok && !m.expanded[start] {
		m.cursor = t
	}
	m.dirty(start.File)
	m.ensureVisible()
}

// toggleAllRuns shows or folds every unrelated run.
func (m *Model) toggleAllRuns() {
	m.showUnrelated = !m.showUnrelated
	clear(m.expanded)
	m.buildTargets()
	m.dirtyAll()
	m.ensureVisible()
	if m.showUnrelated {
		m.setStatus("showing removed lines without a counterpart (O folds them)", false)
	} else {
		m.setStatus("folding removed lines without a counterpart (O shows them)", false)
	}
}

// syncShown follows the cursor to its file when one file is shown at a time,
// and remembers the cursor position in each file.
func (m *Model) syncShown() {
	if len(m.targets) == 0 {
		return
	}
	p := m.curPos()
	m.lastPos[p.File] = p
	if m.allFiles || p.File == m.shown {
		return
	}
	m.shown = p.File
	m.top = 0
	m.needLayout = true
}

// fileTargets returns the first and last target index of a file.
func (m *Model) fileTargets(fi int) (lo, hi int) {
	lo = m.tindex[review.Position{File: fi, Hunk: -1, Line: -1}]
	hi = len(m.targets) - 1
	if fi+1 < len(m.files) {
		hi = m.tindex[review.Position{File: fi + 1, Hunk: -1, Line: -1}] - 1
	}
	return lo, hi
}

// gotoFile switches to file fi, back where the cursor was in it (its header
// the first time).
func (m *Model) gotoFile(fi int) {
	switch {
	case fi < 0:
		m.setStatus("already at the first file", false)
		return
	case fi >= len(m.files):
		m.setStatus("already at the last file", false)
		return
	}
	t, _ := m.fileTargets(fi)
	if p, ok := m.lastPos[fi]; ok {
		if i, ok := m.tindex[p]; ok {
			t = i
		}
	}
	m.moveTo(t)
}

// toggleAllFiles switches between one file at a time and all files.
func (m *Model) toggleAllFiles() {
	m.allFiles = !m.allFiles
	m.needLayout = true
	m.ensureVisible()
	if m.allFiles {
		m.setStatus("showing all files (a: one file at a time)", false)
	} else {
		m.setStatus("one file at a time: ←/→ switch files (a: all files)", false)
	}
}

// extendSelection grows (or starts) a range selection by one line.
func (m *Model) extendSelection(dir int) {
	m.revealDiagram()
	cur := m.curPos()
	if cur.IsHeader() {
		m.setStatus("move to a diff line to start a selection", false)
		return
	}
	if m.selStart < 0 {
		m.selStart = m.cursor
	}
	next := m.cursor + dir
	if next < 0 || next >= len(m.targets) || m.targets[next].IsHeader() || m.targets[next].File != cur.File {
		return
	}
	m.cursor = next
	m.ensureVisible()
	m.setStatus("selecting: c (or 1-5) comments on the range, esc cancels", false)
}

func hasAssistantReply(r *review.Review) bool {
	for _, c := range r.Comments {
		for _, msg := range c.Thread {
			if msg.Role == review.RoleAssistant {
				return true
			}
		}
	}
	return false
}
