package render

import (
	"io"
	"time"

	"github.com/gusfcarvalho/rvw/internal/diff"
	"github.com/gusfcarvalho/rvw/internal/pretty"
	"github.com/gusfcarvalho/rvw/internal/review"
)

// Print writes the whole diff, with review threads inline, to w. With
// fold, runs of removed lines that have no counterpart in the new text (and
// no comments) are shown as a single row.
func (r *Renderer) Print(w io.Writer, files []*diff.File, anchors review.Anchors, o Options, fold bool) error {
	now := time.Now()
	emit := func(rows ...string) error {
		for _, row := range rows {
			if _, err := io.WriteString(w, row+"\n"); err != nil {
				return err
			}
		}
		return nil
	}
	threads := func(pos review.Position, indent int) error {
		for _, c := range anchors.At[pos] {
			if err := emit(r.Thread(ThreadView{Comment: c, Now: now, Print: true}, indent, o)...); err != nil {
				return err
			}
		}
		return nil
	}
	for fi, f := range files {
		var format pretty.File
		if !o.Raw {
			format = pretty.Format(f, r.Blob)
		}
		numW := NumWidth(f)
		gw := GutterWidth(numW)
		th, pending := anchors.FileThreads(fi)
		if err := emit(r.FileHeader(FileHeaderView{File: f, Threads: th, Pending: pending}, o)); err != nil {
			return err
		}
		if err := threads(review.Position{File: fi, Hunk: -1, Line: -1}, gw); err != nil {
			return err
		}
		for _, note := range FileNotes(f) {
			if err := emit(r.Note(note, numW, o)); err != nil {
				return err
			}
		}
		for hi, h := range f.Hunks {
			if err := emit(r.HunkHeader(h, numW, o)); err != nil {
				return err
			}
			for li := 0; li < len(h.Lines); li++ {
				l := h.Lines[li]
				pos := review.Position{File: fi, Hunk: hi, Line: li}
				lv := LineView{Line: l, NumWidth: numW, Format: format[l]}
				if p := format[l]; p != nil && p.Block != nil {
					if b := p.Block; b.Start == li {
						lv.Block = b
						lv.WithSource = anchors.AnyIn(fi, hi, b.Start, b.End)
						if !lv.WithSource {
							li = b.End - 1
						}
					}
				} else if end, ok := h.UnrelatedRun(li); ok && fold && !anchors.AnyIn(fi, hi, li, end) && !format.HasPreview(h.Lines[li:end]) {
					if err := emit(r.Fold(FoldView{Lines: h.Lines[li:end], NumWidth: numW}, o)); err != nil {
						return err
					}
					li = end - 1
					continue
				}
				if cs := anchors.At[pos]; len(cs) > 0 {
					lv.Thread = r.Theme.KindColor(cs[0].Kind)
				}
				if err := emit(r.Line(lv, o)...); err != nil {
					return err
				}
				if err := threads(pos, gw); err != nil {
					return err
				}
			}
		}
		if err := emit(""); err != nil {
			return err
		}
	}
	return nil
}

// FileNotes describes changes that have no hunks to show.
func FileNotes(f *diff.File) []string {
	var notes []string
	switch {
	case f.Binary:
		notes = append(notes, "binary file changed")
	case len(f.Hunks) == 0 && f.Status == diff.StatusRenamed:
		notes = append(notes, "file renamed without changes")
	case len(f.Hunks) == 0 && f.Status == diff.StatusAdded:
		notes = append(notes, "empty file added")
	case len(f.Hunks) == 0 && f.Status == diff.StatusDeleted:
		notes = append(notes, "empty file deleted")
	case len(f.Hunks) == 0 && f.OldMode != f.NewMode:
		notes = append(notes, "file mode changed")
	}
	return notes
}
