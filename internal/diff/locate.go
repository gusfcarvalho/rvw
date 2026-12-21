package diff

import (
	"maps"
	"strings"
)

// Region is a set of places in the current version of a file: the lines
// a change added, and the gaps where it removed lines (numbered by the line
// that follows the gap). Staging a region stages the lines of a fresh diff
// that fall in it, whatever version that diff started from.
type Region struct {
	Lines map[int]bool
	Gaps  map[int]bool
}

// Empty reports whether the region holds no place.
func (r Region) Empty() bool { return len(r.Lines) == 0 && len(r.Gaps) == 0 }

// Add merges o into r.
func (r *Region) Add(o Region) {
	if r.Lines == nil {
		r.Lines, r.Gaps = map[int]bool{}, map[int]bool{}
	}
	maps.Copy(r.Lines, o.Lines)
	maps.Copy(r.Gaps, o.Gaps)
}

// Overlaps reports whether r and o share a place.
func (r Region) Overlaps(o Region) bool {
	for n := range o.Lines {
		if r.Lines[n] {
			return true
		}
	}
	for n := range o.Gaps {
		if r.Gaps[n] {
			return true
		}
	}
	return false
}

// SelectRegion is the region of the picked lines of a diff whose new side is
// the current file. It reports false when a picked line no longer reads as
// the diff showed it, because the file changed since.
func SelectRegion(f *File, picked func(*Line) bool, current []string) (Region, bool) {
	r := Region{Lines: map[int]bool{}, Gaps: map[int]bool{}}
	for _, h := range f.Hunks {
		for i, l := range h.Lines {
			if !picked(l) {
				continue
			}
			switch l.Kind {
			case Added:
				if l.NewNo > len(current) || current[l.NewNo-1] != l.Content {
					return Region{}, false
				}
				r.Lines[l.NewNo] = true
			case Removed:
				r.Gaps[gapAfter(h, i)] = true
			}
		}
	}
	return r, true
}

// Locate finds where hunk h's result is in the current lines of a file,
// trusting its line numbers only to choose between equal matches. Like
// git apply, it lowers the context it requires when other edits changed
// the lines around: first one line on each side, then only the span of
// changes. It reports false when the file no longer has the lines the hunk
// produced, or the hunk has none to look for.
func Locate(h *Hunk, current []string) (Region, bool) {
	var want []string
	first, last := -1, -1 // the new-side span of the changes
	for _, l := range h.Lines {
		if l.Kind != Removed {
			want = append(want, l.Content)
		}
		if l.Kind != Context {
			if first < 0 {
				first = len(want)
				if l.Kind == Added {
					first--
				}
			}
			last = len(want)
		}
	}
	if first < 0 {
		return Region{}, false
	}
	// A deletion keeps one line on each side to find its gap.
	if first == last {
		first, last = max(first-1, 0), min(last+1, len(want))
	}
	for _, span := range [][2]int{{0, len(want)}, {max(first-1, 0), min(last+1, len(want))}, {first, last}} {
		lo, hi := span[0], span[1]
		if hi <= lo {
			continue
		}
		if start, ok := nearest(current, want[lo:hi], h.NewStart-1+lo); ok {
			return region(h, start-lo), true
		}
	}
	return Region{}, false
}

// nearest finds the occurrence of want in current that starts closest to
// line index at.
func nearest(current, want []string, at int) (int, bool) {
	start, best := -1, 0
	for s := 0; s+len(want) <= len(current); s++ {
		if !matchAt(current, s, want) {
			continue
		}
		if d := abs(s - at); start < 0 || d < best {
			start, best = s, d
		}
	}
	return start, start >= 0
}

// region numbers the changes of h as if its new side started at index
// start of the current lines.
func region(h *Hunk, start int) Region {
	r := Region{Lines: map[int]bool{}, Gaps: map[int]bool{}}
	no := start + 1
	for _, l := range h.Lines {
		switch l.Kind {
		case Removed:
			r.Gaps[no] = true
		case Added:
			r.Lines[no] = true
			no++
		default:
			no++
		}
	}
	return r
}

func matchAt(current []string, s int, want []string) bool {
	for i, w := range want {
		if current[s+i] != w {
			return false
		}
	}
	return true
}

// Pick lists the changed lines of f, a diff whose new side is the current
// file, that fall in the region: added lines on its lines, and removed lines
// in its gaps or right before its lines (where a rewritten line was).
func (r Region) Pick(f *File) map[*Line]bool {
	picked := map[*Line]bool{}
	for _, h := range f.Hunks {
		for i, l := range h.Lines {
			switch l.Kind {
			case Added:
				if r.Lines[l.NewNo] {
					picked[l] = true
				}
			case Removed:
				if gap := gapAfter(h, i); r.Lines[gap] || r.Gaps[gap] {
					picked[l] = true
				}
			}
		}
	}
	return picked
}

// gapAfter numbers the gap a removed line sits in by the new-side line that
// follows it.
func gapAfter(h *Hunk, i int) int {
	for _, l := range h.Lines[i+1:] {
		if l.Kind != Removed {
			return l.NewNo
		}
	}
	if h.NewCount == 0 {
		return h.NewStart + 1
	}
	return h.NewStart + h.NewCount
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// SplitLines splits file content into lines without their line endings.
func SplitLines(content []byte) []string {
	s := strings.TrimSuffix(string(content), "\n")
	if s == "" {
		return nil
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	return lines
}
