package worddiff

import (
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/gusfcarvalho/rvw/internal/diff"
)

// Line alignment.
//
// git (like any line diff) reports a rewritten passage as one block of
// removed lines followed by one block of added lines: when most lines were
// reworded, nothing is left in common to break the block up, and the old
// version of a sentence ends up dozens of lines away from its new version.
//
// Realign re-diffs each such block. It aligns removed lines with added lines
// by similarity (an order-preserving alignment that maximises the summed
// similarity), then lays the block out again so that:
//   - each line is followed directly by its rewritten version, with word
//     highlights;
//   - lines that are identical on both sides (blank lines, unchanged lines
//     git could not match) become context again;
//   - removed lines with no counterpart are flagged Unrelated, so viewers can
//     fold them away.
//
// The result is an equivalent diff: removed lines keep their order, added
// lines keep theirs.

const (
	// alignThreshold is the minimum similarity for two lines to be aligned.
	alignThreshold = 0.35
	// exactWeight rewards aligning identical lines, which become context.
	exactWeight = 1.5
	// trivialWeight is the reward for aligning identical lines without any
	// letter or digit (blank lines, "---"): just enough to break ties.
	trivialWeight = 0.02
	// maxRealignCells bounds the removed×added block size that is realigned.
	maxRealignCells = 4 << 20
	// stopFraction drops trigrams present in more than this fraction of a
	// block's lines (they carry no information and slow matching down).
	stopFraction = 4
	// smallBlock is the removed×added size up to which lines are compared
	// word by word instead of by trigrams.
	smallBlock = 64
)

// cand is a possible alignment of a removed line with added line j.
type cand struct {
	j int
	w float32
}

// lineFeatures describes a line for similarity matching.
type lineFeatures struct {
	trivial bool
	grams   []int32 // unique trigram ids
	weight  float32 // sum of the grams' idf weights
}

// Realign re-lays out a hunk; see the package notes.
//
// The lines git kept as context inside a hunk are not trusted blindly: in a
// rewritten document git happily anchors on a lone blank line or "---",
// which cuts the rewrite into blocks that pair the wrong passages (or none).
// Only runs of context holding at least two lines with text are kept as
// fixed points; between them, every old and new line (context included) is
// aligned again.
func Realign(h *diff.Hunk) {
	var out []*diff.Line
	lines := h.Lines
	start := 0
	for i := 0; i < len(lines); {
		if lines[i].Kind != diff.Context {
			i++
			continue
		}
		end := i
		text := 0
		for end < len(lines) && lines[end].Kind == diff.Context {
			if hasAlnum(lines[end].Content) {
				text++
			}
			end++
		}
		if text >= 2 {
			out = append(out, realignRegion(lines[start:i])...)
			out = append(out, lines[i:end]...)
			start = end
		}
		i = end
	}
	out = append(out, realignRegion(lines[start:])...)
	h.Lines = out
}

// realignRegion aligns the old lines (context and removed) of a stretch of a
// hunk with its new lines (context and added).
func realignRegion(lines []*diff.Line) []*diff.Line {
	var olds, news []*diff.Line
	removed, added := false, false
	for _, l := range lines {
		if l.Kind != diff.Added {
			olds = append(olds, l)
		}
		if l.Kind != diff.Removed {
			news = append(news, l)
		}
		removed = removed || l.Kind == diff.Removed
		added = added || l.Kind == diff.Added
	}
	if !removed || !added {
		return lines
	}
	if !lopsided(lines) || len(olds)*len(news) > maxRealignCells {
		return realignBlocks(lines)
	}

	out := make([]*diff.Line, 0, len(lines))
	asRemoved := func(l *diff.Line) *diff.Line {
		return &diff.Line{Kind: diff.Removed, Content: l.Content, OldNo: l.OldNo, NoNewline: l.NoNewline, Unrelated: true}
	}
	asAdded := func(l *diff.Line) *diff.Line {
		return &diff.Line{Kind: diff.Added, Content: l.Content, NewNo: l.NewNo, NoNewline: l.NoNewline}
	}
	i, j := 0, 0
	flush := func(toI, toJ int) {
		for ; i < toI; i++ {
			out = append(out, asRemoved(olds[i]))
		}
		for ; j < toJ; j++ {
			out = append(out, asAdded(news[j]))
		}
	}
	for _, p := range alignLines(olds, news) {
		flush(p[0], p[1])
		o, n := olds[i], news[j]
		if identical(o, n) {
			out = append(out, &diff.Line{Kind: diff.Context, Content: n.Content, OldNo: o.OldNo, NewNo: n.NewNo, NoNewline: n.NoNewline})
		} else {
			d, a := asRemoved(o), asAdded(n)
			d.Unrelated = false
			if len(d.Content)+len(a.Content) <= maxLineBytes {
				if r := Compare(d.Content, a.Content); r.Similarity >= segmentThreshold {
					d.Segments, a.Segments = r.Old, r.New
				}
			}
			out = append(out, d, a)
		}
		i++
		j++
	}
	flush(len(olds), len(news))
	return out
}

// lopsided reports whether git's split of a region looks wrong: several
// change blocks, at least one of which removes far more lines than it adds
// (or the reverse). That is the signature of a rewrite cut at stray anchors
// (old text in one block, its new version in another); when blocks are
// balanced, git's split is kept.
func lopsided(lines []*diff.Line) bool {
	blocks, skewed := 0, false
	for i := 0; i < len(lines); {
		if lines[i].Kind == diff.Context {
			i++
			continue
		}
		dels, adds := 0, 0
		for ; i < len(lines) && lines[i].Kind != diff.Context; i++ {
			if lines[i].Kind == diff.Removed {
				dels++
			} else {
				adds++
			}
		}
		blocks++
		if big := max(dels, adds); big >= 4 && 2*min(dels, adds) < big {
			skewed = true
		}
	}
	return blocks > 1 && skewed
}

// realignBlocks realigns each run of changed lines on its own, trusting all
// of git's context lines (used when a region is too large to align whole).
func realignBlocks(lines []*diff.Line) []*diff.Line {
	var out []*diff.Line
	for i := 0; i < len(lines); {
		if lines[i].Kind == diff.Context {
			out = append(out, lines[i])
			i++
			continue
		}
		var dels, adds []*diff.Line
		for ; i < len(lines) && lines[i].Kind != diff.Context; i++ {
			if lines[i].Kind == diff.Removed {
				dels = append(dels, lines[i])
			} else {
				adds = append(adds, lines[i])
			}
		}
		out = append(out, realignBlock(dels, adds)...)
	}
	return out
}

func realignBlock(dels, adds []*diff.Line) []*diff.Line {
	n, m := len(dels), len(adds)
	out := make([]*diff.Line, 0, n+m)
	if n == 0 || m == 0 {
		return append(append(out, dels...), adds...)
	}
	if n*m > maxRealignCells {
		pairBlock(dels, adds)
		return append(append(out, dels...), adds...)
	}

	pairs := alignLines(dels, adds)
	i, j := 0, 0
	flush := func(toI, toJ int) {
		for ; i < toI; i++ {
			dels[i].Unrelated = true
			out = append(out, dels[i])
		}
		out = append(out, adds[j:toJ]...)
		j = toJ
	}
	for _, p := range pairs {
		flush(p[0], p[1])
		d, a := dels[i], adds[j]
		if identical(d, a) {
			out = append(out, &diff.Line{Kind: diff.Context, Content: a.Content, OldNo: d.OldNo, NewNo: a.NewNo, NoNewline: a.NoNewline})
		} else {
			if len(d.Content)+len(a.Content) <= maxLineBytes {
				if r := Compare(d.Content, a.Content); r.Similarity >= segmentThreshold {
					d.Segments, a.Segments = r.Old, r.New
				}
			}
			out = append(out, d, a)
		}
		i++
		j++
	}
	flush(n, m)
	return out
}

// segmentThreshold is the minimum character similarity of an aligned pair
// for word highlights to be shown (below it the whole line changed).
const segmentThreshold = 0.3

func identical(d, a *diff.Line) bool {
	return d.Content == a.Content && d.NoNewline == a.NoNewline
}

// alignLines returns the aligned (removed, added) index pairs, in order.
func alignLines(dels, adds []*diff.Line) [][2]int {
	if len(dels)*len(adds) <= smallBlock {
		return bestAlignment(len(dels), len(adds), compareCands(dels, adds))
	}
	return bestAlignment(len(dels), len(adds), trigramCands(dels, adds))
}

// compareCands scores every pair with the word-level comparison: precise,
// but only affordable for small blocks.
func compareCands(dels, adds []*diff.Line) [][]cand {
	cands := make([][]cand, len(dels))
	for i, d := range dels {
		for j, a := range adds {
			switch {
			case identical(d, a) && !hasAlnum(d.Content):
				cands[i] = append(cands[i], cand{j, trivialWeight})
			case identical(d, a):
				cands[i] = append(cands[i], cand{j, exactWeight})
			case len(d.Content)+len(a.Content) <= maxLineBytes:
				if r := Compare(d.Content, a.Content); r.Similarity >= MinSimilarity {
					cands[i] = append(cands[i], cand{j, float32(r.Similarity)})
				}
			}
		}
	}
	return cands
}

// trigramCands scores pairs by the idf-weighted overlap of their character
// trigrams, found through an inverted index so that only lines sharing
// trigrams are compared.
func trigramCands(dels, adds []*diff.Line) [][]cand {
	n, m := len(dels), len(adds)
	feats, idf := features(dels, adds)
	cands := make([][]cand, n)

	// Index added lines by trigram and by content (for trivial lines).
	index := map[int32][]int{}
	trivialIdx := map[string][]int{}
	for j, a := range adds {
		f := feats[n+j]
		if f.trivial {
			trivialIdx[a.Content] = append(trivialIdx[a.Content], j)
			continue
		}
		for _, g := range f.grams {
			index[g] = append(index[g], j)
		}
	}
	acc := make([]float32, m)
	var touched []int
	for i, d := range dels {
		fi := feats[i]
		if fi.trivial {
			for _, j := range trivialIdx[d.Content] {
				if identical(d, adds[j]) {
					cands[i] = append(cands[i], cand{j, trivialWeight})
				}
			}
			continue
		}
		touched = touched[:0]
		for _, g := range fi.grams {
			w := idf[g]
			for _, j := range index[g] {
				if acc[j] == 0 {
					touched = append(touched, j)
				}
				acc[j] += w
			}
		}
		for _, j := range touched {
			fj := feats[n+j]
			sim := 2 * acc[j] / (fi.weight + fj.weight)
			acc[j] = 0
			switch {
			case identical(d, adds[j]):
				cands[i] = append(cands[i], cand{j, exactWeight})
			case sim >= alignThreshold:
				cands[i] = append(cands[i], cand{j, sim})
			}
		}
		slices.SortFunc(cands[i], func(a, b cand) int { return a.j - b.j })
	}
	return cands
}

// bestAlignment finds the order-preserving alignment with the largest total
// weight. cands[i] lists the allowed partners of removed line i, by
// increasing j.
func bestAlignment(n, m int, cands [][]cand) [][2]int {
	weight := func(i, j int) (float32, bool) {
		cs := cands[i]
		k, ok := slices.BinarySearchFunc(cs, j, func(c cand, j int) int { return c.j - j })
		if !ok {
			return 0, false
		}
		return cs[k].w, true
	}

	// score[i*(m+1)+j] is the best total weight aligning dels[i:] with adds[j:].
	w1 := m + 1
	score := make([]float32, (n+1)*w1)
	for i := n - 1; i >= 0; i-- {
		cs := cands[i]
		k := len(cs) - 1
		for j := m - 1; j >= 0; j-- {
			best := max(score[(i+1)*w1+j], score[i*w1+j+1])
			for k >= 0 && cs[k].j > j {
				k--
			}
			if k >= 0 && cs[k].j == j {
				best = max(best, score[(i+1)*w1+j+1]+cs[k].w)
			}
			score[i*w1+j] = best
		}
	}
	var pairs [][2]int
	for i, j := 0, 0; i < n && j < m; {
		if w, ok := weight(i, j); ok && score[i*w1+j] == score[(i+1)*w1+j+1]+w {
			pairs = append(pairs, [2]int{i, j})
			i++
			j++
		} else if score[(i+1)*w1+j] >= score[i*w1+j+1] {
			i++
		} else {
			j++
		}
	}
	return pairs
}

// features computes trigram features for dels followed by adds, and the
// idf weight of each trigram id (0 for trigrams too common to matter).
func features(dels, adds []*diff.Line) ([]lineFeatures, []float32) {
	all := make([]*diff.Line, 0, len(dels)+len(adds))
	all = append(append(all, dels...), adds...)
	ids := map[string]int32{}
	feats := make([]lineFeatures, len(all))
	var df []int32
	for k, l := range all {
		norm := normalizeLine(l.Content)
		if !hasAlnum(norm) {
			feats[k].trivial = true
			continue
		}
		seen := map[int32]bool{}
		r := []rune(norm)
		if len(r) < 3 {
			r = append(r, []rune("   ")[:3-len(r)]...)
		}
		for p := 0; p+3 <= len(r); p++ {
			g := string(r[p : p+3])
			id, ok := ids[g]
			if !ok {
				id = int32(len(ids))
				ids[g] = id
				df = append(df, 0)
			}
			if !seen[id] {
				seen[id] = true
				feats[k].grams = append(feats[k].grams, id)
				df[id]++
			}
		}
	}
	total := float64(len(all))
	stop := int32(max(50, len(all)/stopFraction))
	idf := make([]float32, len(df))
	for id, c := range df {
		if c > stop {
			continue // too common to tell lines apart
		}
		idf[id] = float32(math.Log(1 + total/float64(c)))
	}
	for k := range feats {
		grams := feats[k].grams[:0]
		for _, g := range feats[k].grams {
			if idf[g] > 0 {
				grams = append(grams, g)
				feats[k].weight += idf[g]
			}
		}
		feats[k].grams = grams
		if len(grams) == 0 && !feats[k].trivial {
			feats[k].trivial = true
		}
	}
	return feats, idf
}

// normalizeLine lowercases a line and collapses whitespace.
func normalizeLine(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func hasAlnum(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0
}
