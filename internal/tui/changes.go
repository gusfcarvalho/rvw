package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/pretty"
	"github.com/gusfcarvalho/rvw/internal/review"
	"github.com/gusfcarvalho/rvw/internal/worddiff"
)

// change is one hunk of a reply's diffs, or a block that is not a patch.
type change struct {
	comment *review.Comment
	path    string // the file's path, DisplayPath for renames
	file    *diff.File
	hunk    *diff.Hunk
	format  pretty.File
	raw     string
	// key identifies the change across visits.
	key string
}

// changeKind is how a reply change relates to the current files.
type changeKind uint8

const (
	// chOffline: no live repository to check the change against.
	chOffline changeKind = iota
	// chUnreadable: the block is not a patch.
	chUnreadable
	// chPending: the working tree has the change and some of it is
	// not staged.
	chPending
	// chStaged: the working tree has the change and so does the index.
	chStaged
	// chSuperseded: another change replaced the lines it wrote.
	chSuperseded
	// chMissing: the working tree does not have the change.
	chMissing
)

type changeState struct {
	kind   changeKind
	region diff.Region
	// by is the comment whose change superseded this one, byStaged set
	// when that change is staged (and so this one with it).
	by       string
	byStaged bool
}

// done reports whether the change is in the index, itself or through the
// change that superseded it.
func (s changeState) done() bool { return s.kind == chStaged || s.kind == chSuperseded && s.byStaged }

// freshFile is a file as it is now: its lines, and its diff from the index
// to the working tree (nil when there is nothing to stage).
type freshFile struct {
	diff  *diff.File
	lines []string
	err   error
}

// parseChanges lists the changes attached to message msg of c.
func parseChanges(c *review.Comment, msg int) []*change {
	var changes []*change
	_, blocks := c.Thread[msg].Content()
	for _, block := range blocks {
		block = strings.ReplaceAll(block, "\r\n", "\n")
		key := fmt.Sprintf("%s/%d/%d", c.ID, msg, len(changes))
		files := diff.ParseBlock(block, c.File)
		if len(files) == 0 {
			changes = append(changes, &change{comment: c, raw: block, key: key})
			continue
		}
		for _, f := range files {
			for _, h := range f.Hunks {
				worddiff.AnnotateHunk(h)
				changes = append(changes, &change{
					comment: c, path: f.DisplayPath(), file: f, hunk: h,
					format: pretty.Format(&diff.File{NewPath: f.Path(), Hunks: []*diff.Hunk{h}}, nil),
					key:    fmt.Sprintf("%s/%d/%d", c.ID, msg, len(changes)),
				})
			}
		}
	}
	return changes
}

// replyChanges returns the changes of every message of c (nil for messages
// without diffs).
func (m *Model) replyChanges(c *review.Comment) [][]*change {
	if m.replies == nil {
		m.replies = map[*review.Comment][][]*change{}
	}
	if r, ok := m.replies[c]; ok {
		return r
	}
	r := make([][]*change, len(c.Thread))
	for i := range c.Thread {
		r[i] = parseChanges(c, i)
	}
	m.replies[c] = r
	return r
}

// refresh forgets what staging may have changed.
func (m *Model) refresh() {
	clear(m.fresh)
	clear(m.states)
}

func (m *Model) freshFile(path string) *freshFile {
	if f, ok := m.fresh[path]; ok {
		return f
	}
	f := &freshFile{}
	m.fresh[path] = f
	if f.lines, f.err = m.cfg.Git.Read(path); f.err != nil {
		return f
	}
	patch, err := m.cfg.Git.Diff(path)
	if err != nil {
		f.err = err
		return f
	}
	files := diff.Parse(patch)
	worddiff.AnnotateFiles(files)
	for _, file := range files {
		if file.Path() == path {
			f.diff = file
		}
	}
	return f
}

// state checks a reply change against the current working tree and index.
func (m *Model) state(ch *change) changeState {
	switch {
	case ch.hunk == nil:
		return changeState{kind: chUnreadable}
	case m.cfg.Git == nil:
		return changeState{kind: chOffline}
	}
	if s, ok := m.states[ch.key]; ok {
		return s
	}
	s := m.locate(ch)
	if s.kind == chMissing {
		if by, later := m.supersededBy(ch); by != "" {
			s.kind, s.by, s.byStaged = chSuperseded, by, later.kind == chStaged
		}
	}
	m.states[ch.key] = s
	return s
}

func (m *Model) locate(ch *change) changeState {
	f := m.freshFile(ch.file.Path())
	if f.err != nil {
		return changeState{kind: chMissing}
	}
	region, ok := diff.Locate(ch.hunk, f.lines)
	if !ok {
		return changeState{kind: chMissing}
	}
	if f.diff != nil && len(region.Pick(f.diff)) > 0 {
		return changeState{kind: chPending, region: region}
	}
	return changeState{kind: chStaged, region: region}
}

// supersededBy finds a change, still in the working tree, that removed a
// line ch wrote: the same lines edited again, for this comment or another.
func (m *Model) supersededBy(ch *change) (string, changeState) {
	wrote := map[string]bool{}
	for _, l := range ch.hunk.Lines {
		if l.Kind == diff.Added && strings.TrimSpace(l.Content) != "" {
			wrote[l.Content] = true
		}
	}
	by, byState := "", changeState{kind: chMissing}
	for _, c := range m.rev.Comments {
		for _, msg := range m.replyChanges(c) {
			for _, other := range msg {
				if other == ch || other.hunk == nil || other.file.Path() != ch.file.Path() ||
					!slices.ContainsFunc(other.hunk.Lines, func(l *diff.Line) bool { return l.Kind == diff.Removed && wrote[l.Content] }) {
					continue
				}
				if s := m.locate(other); s.kind == chPending || s.kind == chStaged {
					return c.ID, s
				}
				by = c.ID
			}
		}
	}
	return by, byState
}

// supersedersOf lists the comments whose changes superseded c's.
func (m *Model) supersedersOf(c *review.Comment) []string {
	var ids []string
	for _, msg := range m.replyChanges(c) {
		for _, ch := range msg {
			if s := m.state(ch); s.kind == chSuperseded && !slices.Contains(ids, s.by) {
				ids = append(ids, s.by)
			}
		}
	}
	return ids
}

// commentRegions is where the changes of c's replies still are, by file.
func (m *Model) commentRegions(c *review.Comment, pendingOnly bool) map[string]diff.Region {
	regions := map[string]diff.Region{}
	for _, msg := range m.replyChanges(c) {
		for _, ch := range msg {
			s := m.state(ch)
			if s.kind != chPending && (pendingOnly || s.kind != chStaged) {
				continue
			}
			r := regions[ch.file.Path()]
			r.Add(s.region)
			regions[ch.file.Path()] = r
		}
	}
	return regions
}

// autoResolve resolves the threads whose latest reply has changes that are
// all staged, and returns their ids.
func (m *Model) autoResolve() []string {
	if m.cfg.Git == nil {
		return nil
	}
	var ids []string
	for _, c := range m.rev.Comments {
		last := len(c.Thread) - 1
		if c.Status == review.CommentResolved || last < 0 || c.Thread[last].Role != review.RoleAssistant {
			continue
		}
		changes := m.replyChanges(c)[last]
		if len(changes) == 0 || slices.ContainsFunc(changes, func(ch *change) bool { return !m.state(ch).done() }) {
			continue
		}
		c.Status, c.UpdatedAt = review.CommentResolved, m.now()
		ids = append(ids, c.ID)
	}
	if len(ids) > 0 {
		m.reindex(-1)
		m.persist()
	}
	return ids
}

func resolvedStatus(ids []string) string {
	return "resolved " + strings.Join(ids, ", ") + ": their changes are staged (H shows resolved threads)"
}

// changeCounts summarises the states of the changes of c's replies.
func (m *Model) changeCounts(c *review.Comment) map[changeKind]int {
	counts := map[changeKind]int{}
	for _, msg := range m.replyChanges(c) {
		for _, ch := range msg {
			counts[m.state(ch).kind]++
		}
	}
	return counts
}
