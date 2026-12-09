package review

import (
	"github.com/gusfcarvalho/rvw/internal/diff"
)

// Position locates a diff line: Hunk and Line are -1 for the file header.
type Position struct {
	File, Hunk, Line int
}

// IsHeader reports whether the position is a file header.
func (p Position) IsHeader() bool { return p.Hunk < 0 }

// FindFile returns the index of the file a comment belongs to, or -1.
func FindFile(files []*diff.File, c *Comment) int {
	for i, f := range files {
		if f.Path() == c.File {
			return i
		}
	}
	for i, f := range files {
		if (c.OldFile != "" && f.OldPath == c.OldFile) || f.OldPath == c.File {
			return i
		}
	}
	return -1
}

// LineSide returns the side and line number a comment on l refers to.
// Removed lines live on the old side; everything else on the new side.
func LineSide(l *diff.Line) (Side, int) {
	if l.Kind == diff.Removed {
		return SideOld, l.OldNo
	}
	return SideNew, l.NewNo
}

// LineNo returns the line number of l on the given side, or 0 when the line
// does not exist there. Context lines exist on both sides, so a comment made
// on a removed line still finds it when a later diff shows it as unchanged.
func LineNo(l *diff.Line, side Side) int {
	switch {
	case side == SideOld && l.Kind != diff.Added:
		return l.OldNo
	case side == SideNew && l.Kind != diff.Removed:
		return l.NewNo
	}
	return 0
}

// Locate finds where a comment is anchored in the current diff. When the
// commented line moved (other edits shifted it), the comment's line numbers
// are updated in place. ok is false when the code is no longer in the diff.
func Locate(files []*diff.File, c *Comment) (pos Position, ok bool) {
	fi := FindFile(files, c)
	if fi < 0 {
		return Position{File: -1, Hunk: -1, Line: -1}, false
	}
	header := Position{File: fi, Hunk: -1, Line: -1}
	if c.Side == SideFile {
		return header, true
	}
	text, hasText := c.AnchorText()
	f := files[fi]

	best, bestDist := Position{}, -1
	for hi, h := range f.Hunks {
		for li, l := range h.Lines {
			no := LineNo(l, c.Side)
			if no == 0 {
				continue
			}
			if no == c.Line && (!hasText || l.Content == text) {
				return Position{fi, hi, li}, true
			}
			if hasText && l.Content == text {
				d := abs(no - c.Line)
				if bestDist < 0 || d < bestDist {
					best, bestDist = Position{fi, hi, li}, d
				}
			}
		}
	}
	if bestDist < 0 {
		return header, false
	}
	no := LineNo(files[fi].Hunks[best.Hunk].Lines[best.Line], c.Side)
	if c.StartLine != 0 && c.StartSide == c.Side {
		c.StartLine += no - c.Line
	}
	c.Line = no
	return best, true
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// Anchors maps diff positions to the comment threads attached to them.
type Anchors struct {
	At map[Position][]*Comment
	// Detached comments target files that are not part of the diff.
	Detached []*Comment
}

// Index locates every comment in the diff, flagging comments whose code is
// gone as outdated (they are attached to their file header instead).
func Index(files []*diff.File, comments []*Comment) Anchors {
	a := Anchors{At: map[Position][]*Comment{}}
	for _, c := range comments {
		pos, ok := Locate(files, c)
		c.Outdated = !ok
		if pos.File < 0 {
			a.Detached = append(a.Detached, c)
			continue
		}
		a.At[pos] = append(a.At[pos], c)
	}
	return a
}

// FileThreads counts the threads and pending threads anchored in a file.
func (a Anchors) FileThreads(file int) (threads, pending int) {
	for pos, cs := range a.At {
		if pos.File != file {
			continue
		}
		for _, c := range cs {
			threads++
			if c.Status == CommentPending {
				pending++
			}
		}
	}
	return threads, pending
}

// AnyIn reports whether a thread is anchored on lines [from, to) of a hunk.
func (a Anchors) AnyIn(file, hunk, from, to int) bool {
	for li := from; li < to; li++ {
		if len(a.At[Position{File: file, Hunk: hunk, Line: li}]) > 0 {
			return true
		}
	}
	return false
}
