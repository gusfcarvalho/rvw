package tui

import (
	"maps"
	"slices"
	"strings"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/review"
)

// stageRequest is a staging action waiting for confirmation.
type stageRequest struct {
	title, subject, note string
	run                  func() (status string, err error)
}

func (m *Model) confirmStage(r *stageRequest) {
	m.pendingStage, m.overlay = r, ovStage
}

func (m *Model) canStage() bool {
	if m.cfg.Git == nil {
		m.setStatus("Staging is available only in a live working tree review", false)
		return false
	}
	return true
}

func (m *Model) stageFile() {
	fi := m.curPos().File
	f := m.files[fi]
	m.confirmStage(&stageRequest{
		title:   "Stage file?",
		subject: f.DisplayPath(),
		note:    "git add stages the entire current file, including edits made since opening this review.",
		run: func() (string, error) {
			defer m.refresh()
			if err := m.cfg.Git.StageFile(f); err != nil {
				return "", err
			}
			m.staged[fi] = true
			m.dirty(fi)
			m.refresh()
			status := "Staged " + f.DisplayPath()
			if ids := m.autoResolve(); len(ids) > 0 {
				status += " · " + resolvedStatus(ids)
			}
			return status, nil
		},
	})
}

// stageSelection stages the changed lines of the range selection as they
// are now in the working tree, leaving the rest of the file as it is in
// the index.
func (m *Model) stageSelection() {
	fi, picked := m.selectedLines()
	f := m.files[fi]
	if f.Status == diff.StatusRenamed || f.Status == diff.StatusCopied || f.Binary || f.Unmerged {
		m.setStatus("renamed, binary and conflicted files can only be staged whole (A without a selection)", false)
		return
	}
	path := f.Path()
	fresh := m.freshFile(path)
	if fresh.err != nil {
		m.setStatus(firstLine(fresh.err.Error()), true)
		return
	}
	region, ok := diff.SelectRegion(f, func(l *diff.Line) bool { return picked[l] }, fresh.lines)
	if !ok {
		m.setStatus(path+" changed since rvw opened: reopen rvw to stage part of it", false)
		return
	}
	m.stageRegions("Stage selected lines?", path, map[string]diff.Region{path: region}, nil, func() {
		for l := range picked {
			if l.Kind != diff.Context {
				m.stagedLines[l] = true
			}
		}
		m.selStart = -1
		m.dirty(fi)
	})
}

// stageReply stages the reply change on screen or, in the all changes
// view, every change of the comment's replies still in the working tree.
func (m *Model) stageReply(c *review.Comment, d *replyView) {
	if d.thread {
		m.setStatus("open a change to stage it (t shows the diff)", false)
		return
	}
	if d.all {
		regions := m.commentRegions(c, true)
		if len(regions) == 0 {
			m.setStatus(c.ID+" has nothing left to stage", false)
			return
		}
		m.stageRegions("Stage all changes of "+c.ID+"?", strings.Join(slices.Sorted(maps.Keys(regions)), ", "), regions, c, nil)
		return
	}
	ch := d.changes[d.block]
	s := m.state(ch)
	switch s.kind {
	case chUnreadable:
		m.setStatus("this diff block could not be read as a patch", false)
	case chStaged:
		m.setStatus("this change is already staged", false)
	case chSuperseded:
		m.setStatus("superseded by "+s.by+": a later change rewrote these lines (a shows all changes)", false)
	case chMissing:
		m.setStatus("the working tree does not have this change: the reply's diff may not match the files", false)
	case chPending:
		m.stageRegions("Stage this change?", ch.path+"  "+ch.hunk.Header, map[string]diff.Region{ch.file.Path(): s.region}, c, nil)
	}
}

// stageRegions stages the lines of each file's current diff that fall in
// its region, after confirmation.
func (m *Model) stageRegions(title, subject string, regions map[string]diff.Region, owner *review.Comment, done func()) {
	var patches []string
	total := 0
	for _, path := range slices.Sorted(maps.Keys(regions)) {
		fresh := m.freshFile(path)
		if fresh.err != nil {
			m.setStatus(firstLine(fresh.err.Error()), true)
			return
		}
		if fresh.diff == nil {
			continue
		}
		picked := regions[path].Pick(fresh.diff)
		patch, n, err := diff.Patch(fresh.diff, func(l *diff.Line) bool { return picked[l] })
		if err != nil {
			m.setStatus(err.Error(), false)
			return
		}
		if n > 0 {
			patches = append(patches, patch)
			total += n
		}
	}
	if total == 0 {
		m.setStatus("nothing left to stage there: it is already in the index", false)
		return
	}
	note := "git apply --cached stages " + plural(total, "changed line") + " as they are now in the working tree. The rest stays as it is in the index."
	if others := m.overlapping(regions, owner); len(others) > 0 {
		note += " These lines also hold changes of " + strings.Join(others, ", ") + "."
	}
	m.confirmStage(&stageRequest{
		title:   title,
		subject: subject,
		note:    note,
		run: func() (string, error) {
			// A failure after the first file still changed the index.
			defer m.refresh()
			for _, patch := range patches {
				if err := m.cfg.Git.Apply(patch); err != nil {
					return "", err
				}
			}
			if done != nil {
				done()
			}
			m.refresh()
			status := "Staged " + plural(total, "line")
			if ids := m.autoResolve(); len(ids) > 0 {
				status += " · " + resolvedStatus(ids)
			}
			return status, nil
		},
	})
}

// overlapping lists the other comments with unstaged changes in regions,
// or changes the owner's superseded.
func (m *Model) overlapping(regions map[string]diff.Region, owner *review.Comment) []string {
	var ids []string
	for _, c := range m.rev.Comments {
		if c == owner || c.Status == review.CommentResolved {
			continue
		}
		if owner != nil && m.supersededFor(c, owner.ID) {
			ids = append(ids, c.ID)
			continue
		}
		for path, r := range m.commentRegions(c, true) {
			if regions[path].Overlaps(r) {
				ids = append(ids, c.ID)
				break
			}
		}
	}
	return ids
}

// supersededFor reports whether a change of c was superseded by one of id.
func (m *Model) supersededFor(c *review.Comment, id string) bool {
	for _, msg := range m.replyChanges(c) {
		for _, ch := range msg {
			if s := m.state(ch); s.kind == chSuperseded && s.by == id {
				return true
			}
		}
	}
	return false
}

func (m *Model) stagedCount(fi int) int {
	if len(m.stagedLines) == 0 {
		return 0
	}
	n := 0
	for _, h := range m.files[fi].Hunks {
		for _, l := range h.Lines {
			if m.stagedLines[l] {
				n++
			}
		}
	}
	return n
}

// selectedLines lists the lines of the range selection, including those
// inside a folded run or diagram the range ends on.
func (m *Model) selectedLines() (int, map[*diff.Line]bool) {
	start, end := m.targets[min(m.selStart, m.cursor)], m.targets[max(m.selStart, m.cursor)]
	last := end.Line + 1
	if e, folded := m.foldedRun(end); folded {
		last = e
	} else if b, anchored := m.preview(end); b != nil && !anchored {
		last = b.End
	}
	picked := map[*diff.Line]bool{}
	for hi := start.Hunk; hi <= end.Hunk; hi++ {
		lines := m.files[end.File].Hunks[hi].Lines
		lo, high := 0, len(lines)
		if hi == start.Hunk {
			lo = start.Line
		}
		if hi == end.Hunk {
			high = last
		}
		for _, l := range lines[lo:high] {
			picked[l] = true
		}
	}
	return end.File, picked
}
