package pretty

import (
	"regexp"
	"strings"

	"github.com/gusfcarvalho/rvw/internal/diff"
)

var indexRE = regexp.MustCompile(`^index ([a-f0-9]{4,64})\.\.`)

// reconstruct supplies missing Markdown fences and diagram context from
// the exact preimage Git named. Reject mismatches (e.g. textconv output).
// Synthetic context is used only for parsing, never for display or anchors.
func reconstruct(f *diff.File, blob func(string) []byte) []*diff.Line {
	if f.Unmerged || f.Status == diff.StatusAdded || f.Binary || len(f.Hunks) == 0 {
		return nil
	}
	var data []byte
	for _, s := range f.Extended {
		if m := indexRE.FindStringSubmatch(s); m != nil {
			data = blob(m[1])
			break
		}
	}
	if len(data) == 0 || len(data) > 2<<20 {
		return nil
	}
	base := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	var out []*diff.Line
	at := 0
	for _, h := range f.Hunks {
		start := h.OldStart
		if h.OldCount > 0 {
			start--
		}
		if start < at || start > len(base) {
			return nil
		}
		for _, line := range base[at:start] {
			out = append(out, &diff.Line{Content: line})
		}
		at = start
		for _, l := range h.Lines {
			if l.Kind != diff.Added {
				if at >= len(base) || l.Content != base[at] {
					return nil
				}
				at++
			}
			out = append(out, l)
		}
		if at-start != h.OldCount {
			return nil
		}
	}
	for _, line := range base[at:] {
		out = append(out, &diff.Line{Content: line})
	}
	return out
}
