// Package diff models a unified (git) diff and parses `git diff` output.
package diff

// LineKind is the role a line plays inside a hunk.
type LineKind int

const (
	// Context is an unchanged line present on both sides.
	Context LineKind = iota
	// Added is a line only present on the new side.
	Added
	// Removed is a line only present on the old side.
	Removed
)

// Prefix returns the unified-diff prefix character for the kind.
func (k LineKind) Prefix() string {
	switch k {
	case Added:
		return "+"
	case Removed:
		return "-"
	default:
		return " "
	}
}

// Segment is a run of text within a line. Changed marks text that differs
// from the paired line on the other side of the diff.
type Segment struct {
	Text    string
	Changed bool
}

// Line is a single line of a hunk.
type Line struct {
	Kind    LineKind
	Content string
	// OldNo and NewNo are 1-based line numbers; 0 when the line does not
	// exist on that side.
	OldNo int
	NewNo int
	// NoNewline is set when git reported "\ No newline at end of file" for
	// this line.
	NoNewline bool
	// Segments holds the word-level breakdown of the line when it was paired
	// with a similar line on the other side. Nil means no word-level
	// highlighting applies.
	Segments []Segment
	// Unrelated marks a removed line with no counterpart among the lines
	// added in its place: text that was dropped rather than rewritten.
	Unrelated bool
}

// Hunk is a contiguous block of changes introduced by an @@ header.
type Hunk struct {
	Header   string
	OldStart int
	OldCount int
	NewStart int
	NewCount int
	Section  string
	Lines    []*Line
}

// Status is the kind of change applied to a file.
type Status string

// File statuses, matching git's single-letter codes.
const (
	StatusModified Status = "M"
	StatusAdded    Status = "A"
	StatusDeleted  Status = "D"
	StatusRenamed  Status = "R"
	StatusCopied   Status = "C"
)

// File is the diff of a single file.
type File struct {
	OldPath    string
	NewPath    string
	Status     Status
	OldMode    string
	NewMode    string
	Similarity int
	Binary     bool
	// Unmerged is set for combined (merge conflict) diffs.
	Unmerged bool
	// Extended holds git's extended header lines (mode changes, index, ...).
	Extended []string
	Hunks    []*Hunk
	Added    int
	Removed  int
}

// Path is the path that best identifies the file: the new path unless the
// file was deleted.
func (f *File) Path() string {
	if f.NewPath != "" {
		return f.NewPath
	}
	return f.OldPath
}

// DisplayPath renders renames as "old → new".
func (f *File) DisplayPath() string {
	if (f.Status == StatusRenamed || f.Status == StatusCopied) && f.OldPath != "" && f.OldPath != f.NewPath {
		return f.OldPath + " → " + f.NewPath
	}
	return f.Path()
}

// MaxLineNo returns the largest line number appearing in the file's hunks.
func (f *File) MaxLineNo() int {
	m := 0
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			m = max(m, l.OldNo, l.NewNo)
		}
	}
	return m
}

// MinFoldRun is the smallest run of unrelated removed lines worth folding.
const MinFoldRun = 3

// UnrelatedRun reports whether line li of the hunk starts a foldable run of
// unrelated removed lines, and where the run ends (exclusive).
func (h *Hunk) UnrelatedRun(li int) (end int, ok bool) {
	isUnrelated := func(i int) bool {
		l := h.Lines[i]
		return l.Kind == Removed && l.Unrelated
	}
	if !isUnrelated(li) || (li > 0 && isUnrelated(li-1)) {
		return 0, false
	}
	end = li
	for end < len(h.Lines) && isUnrelated(end) {
		end++
	}
	return end, end-li >= MinFoldRun
}
