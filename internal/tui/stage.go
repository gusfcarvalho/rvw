package tui

import (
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

func (m *Model) canStage(available bool) bool {
	if !available {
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
			if err := m.cfg.Stage(f); err != nil {
				return "", err
			}
			m.staged[fi] = true
			m.dirty(fi)
			return "Staged " + f.DisplayPath(), nil
		},
	})
}

// stageSelection stages the changed lines of the range selection exactly as
// shown, leaving the rest of the file as it is in the index.
func (m *Model) stageSelection() {
	fi, picked := m.selectedLines()
	f := m.files[fi]
	if m.staged[fi] {
		m.setStatus(f.DisplayPath()+" is already staged", false)
		return
	}
	patch, n, err := diff.Patch(f, func(l *diff.Line) diff.Pick {
		switch {
		case m.stagedLines[l]:
			return diff.Done
		case picked[l]:
			return diff.Take
		}
		return diff.Skip
	})
	switch {
	case err != nil:
		m.setStatus(err.Error()+" (A without a selection)", false)
		return
	case n == 0:
		m.setStatus("no unstaged changes in the selection", false)
		return
	}
	m.confirmStage(&stageRequest{
		title:   "Stage selected lines?",
		subject: f.DisplayPath(),
		note:    "git apply --cached stages " + plural(n, "changed line") + " exactly as shown. The rest of the file stays as it is in the index.",
		run: func() (string, error) {
			if err := m.cfg.StagePatch(patch, false); err != nil {
				return "", err
			}
			for l := range picked {
				if l.Kind != diff.Context {
					m.stagedLines[l] = true
				}
			}
			m.selStart = -1
			m.dirty(fi)
			return "Staged " + plural(n, "line") + " of " + f.DisplayPath(), nil
		},
	})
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

// stageChange stages the reply change on screen. The change must already
// be in the working tree, so staging it records what the reply did.
func (m *Model) stageChange(c *review.Comment, d *replyView) {
	if d.thread || len(d.changes) == 0 {
		m.setStatus("open a change to stage it (t shows the diff)", false)
		return
	}
	ch := d.changes[d.block]
	switch {
	case ch.hunk == nil:
		m.setStatus("this diff block could not be read as a patch", false)
		return
	case m.stagedChanges[ch.key]:
		m.setStatus("this change is already staged", false)
		return
	}
	f := *ch.file
	f.Hunks = []*diff.Hunk{ch.hunk}
	patch, n, err := diff.Patch(&f, func(*diff.Line) diff.Pick { return diff.Take })
	switch {
	case err != nil:
		m.setStatus(err.Error(), false)
		return
	case n == 0:
		m.setStatus("this change has no added or removed lines", false)
		return
	}
	m.confirmStage(&stageRequest{
		title:   "Stage this change?",
		subject: ch.path + "  " + ch.hunk.Header,
		note:    "git apply --cached stages " + plural(n, "changed line") + " from " + c.ID + "'s reply, if the working tree has them.",
		run: func() (string, error) {
			if err := m.cfg.StagePatch(patch, true); err != nil {
				return "", err
			}
			m.stagedChanges[ch.key] = true
			return "Staged the change to " + ch.path, nil
		},
	})
}
