// Package worddiff computes word-level differences between paired diff lines,
// so a renderer can point at exactly which words changed.
package worddiff

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gusfcarvalho/rvw/internal/diff"
)

const (
	// MinSimilarity is the minimum similarity for two lines to be treated as
	// an edit of one another. Below it, highlighting individual words is
	// noise: the whole line changed.
	MinSimilarity = 0.4
	// maxLineBytes skips word diffs of very long lines (minified files...).
	maxLineBytes = 8 << 10
	// maxCells bounds the LCS table size.
	maxCells = 1 << 20
	// maxAlignCells bounds the size of a removed×added block for which the
	// best line pairing is searched; larger blocks pair lines by position.
	maxAlignCells = 400
)

type opKind int

const (
	opEqual opKind = iota
	opDelete
	opInsert
)

type op struct {
	kind opKind
	text string
}

// Tokenize splits s into words (letters, digits, underscores), runs of
// whitespace, and single punctuation characters.
func Tokenize(s string) []string {
	var toks []string
	start := 0
	class := -1
	for i, r := range s {
		c := runeClass(r)
		if i > start && (c != class || c == classPunct) {
			toks = append(toks, s[start:i])
			start = i
		}
		class = c
	}
	if start < len(s) {
		toks = append(toks, s[start:])
	}
	return toks
}

const (
	classWord = iota
	classSpace
	classPunct
)

func runeClass(r rune) int {
	switch {
	case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
		return classWord
	case unicode.IsSpace(r):
		return classSpace
	default:
		return classPunct
	}
}

// Result is the word-level comparison of an old and a new line.
type Result struct {
	Old        []diff.Segment
	New        []diff.Segment
	Similarity float64
}

// Compare diffs two lines token by token.
func Compare(a, b string) Result {
	ops := diffTokens(Tokenize(a), Tokenize(b))
	ops = cleanupSemantic(ops)
	equal := 0
	var res Result
	for _, o := range ops {
		switch o.kind {
		case opEqual:
			equal += utf8.RuneCountInString(o.text)
			res.Old = appendSeg(res.Old, o.text, false)
			res.New = appendSeg(res.New, o.text, false)
		case opDelete:
			res.Old = appendSeg(res.Old, o.text, true)
		case opInsert:
			res.New = appendSeg(res.New, o.text, true)
		}
	}
	total := utf8.RuneCountInString(a) + utf8.RuneCountInString(b)
	if total == 0 {
		res.Similarity = 1
	} else {
		res.Similarity = 2 * float64(equal) / float64(total)
	}
	return res
}

func appendSeg(segs []diff.Segment, text string, changed bool) []diff.Segment {
	if text == "" {
		return segs
	}
	if n := len(segs); n > 0 && segs[n-1].Changed == changed {
		segs[n-1].Text += text
		return segs
	}
	return append(segs, diff.Segment{Text: text, Changed: changed})
}

// diffTokens returns the edit script turning a into b, as runs of equal,
// deleted and inserted text.
func diffTokens(a, b []string) []op {
	var ops []op
	add := func(k opKind, t string) {
		if t == "" {
			return
		}
		if n := len(ops); n > 0 && ops[n-1].kind == k {
			ops[n-1].text += t
			return
		}
		ops = append(ops, op{k, t})
	}

	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	add(opEqual, strings.Join(a[:pre], ""))
	ma, mb := a[pre:len(a)-suf], b[pre:len(b)-suf]

	n, m := len(ma), len(mb)
	switch {
	case n == 0 || m == 0 || n*m > maxCells:
		add(opDelete, strings.Join(ma, ""))
		add(opInsert, strings.Join(mb, ""))
	default:
		// lcs[i][j] is the LCS length of ma[i:] and mb[j:].
		lcs := make([][]int32, n+1)
		for i := range lcs {
			lcs[i] = make([]int32, m+1)
		}
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if ma[i] == mb[j] {
					lcs[i][j] = lcs[i+1][j+1] + 1
				} else {
					lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
				}
			}
		}
		i, j := 0, 0
		for i < n && j < m {
			switch {
			case ma[i] == mb[j]:
				add(opEqual, ma[i])
				i++
				j++
			case lcs[i+1][j] >= lcs[i][j+1]:
				add(opDelete, ma[i])
				i++
			default:
				add(opInsert, mb[j])
				j++
			}
		}
		add(opDelete, strings.Join(ma[i:], ""))
		add(opInsert, strings.Join(mb[j:], ""))
	}
	add(opEqual, strings.Join(a[len(a)-suf:], ""))
	return normalize(ops)
}

// normalize merges each run of consecutive changes into at most one delete
// followed by one insert, and merges adjacent equalities.
func normalize(ops []op) []op {
	var out []op
	var del, ins strings.Builder
	flush := func() {
		if del.Len() > 0 {
			out = append(out, op{opDelete, del.String()})
			del.Reset()
		}
		if ins.Len() > 0 {
			out = append(out, op{opInsert, ins.String()})
			ins.Reset()
		}
	}
	for _, o := range ops {
		switch o.kind {
		case opDelete:
			del.WriteString(o.text)
		case opInsert:
			ins.WriteString(o.text)
		default:
			if o.text == "" {
				continue
			}
			flush()
			if n := len(out); n > 0 && out[n-1].kind == opEqual {
				out[n-1].text += o.text
				continue
			}
			out = append(out, o)
		}
	}
	flush()
	return out
}

// cleanupSemantic folds small equalities that sit between two changes into
// the changes, so "a b c" → "x y z" highlights one run instead of three
// words separated by unchanged spaces. It follows diff-match-patch's
// semantic cleanup criterion: an equality is dropped when it is no longer
// than the changes on either side of it (strictly shorter, unless it is only
// whitespace).
func cleanupSemantic(ops []op) []op {
	for {
		changed := false
		for i, o := range ops {
			if o.kind != opEqual || i == 0 || i == len(ops)-1 {
				continue
			}
			bd, bi := changeLenAround(ops, i, -1)
			ad, ai := changeLenAround(ops, i, +1)
			if bd+bi == 0 || ad+ai == 0 {
				continue
			}
			l := utf8.RuneCountInString(o.text)
			if strings.TrimSpace(o.text) != "" {
				// Keep short unchanged punctuation between two one-character
				// edits visible: "f(a" → "g(b" should not underline "(".
				l++
			}
			if l <= max(bd, bi) && l <= max(ad, ai) {
				out := make([]op, 0, len(ops)+1)
				out = append(out, ops[:i]...)
				out = append(out, op{opDelete, o.text}, op{opInsert, o.text})
				out = append(out, ops[i+1:]...)
				ops = normalize(out)
				changed = true
				break
			}
		}
		if !changed {
			return ops
		}
	}
}

// changeLenAround sums the deleted and inserted rune counts in the change
// run adjacent to ops[i] in direction dir.
func changeLenAround(ops []op, i, dir int) (del, ins int) {
	for j := i + dir; j >= 0 && j < len(ops) && ops[j].kind != opEqual; j += dir {
		if ops[j].kind == opDelete {
			del += utf8.RuneCountInString(ops[j].text)
		} else {
			ins += utf8.RuneCountInString(ops[j].text)
		}
	}
	return del, ins
}

// AnnotateFiles realigns the changed blocks of every hunk (see Realign) and
// fills Line.Segments for lines paired with their rewritten version.
// Combined (merge conflict) diffs are only annotated in place.
func AnnotateFiles(files []*diff.File) {
	for _, f := range files {
		for _, h := range f.Hunks {
			if f.Unmerged {
				AnnotateHunk(h)
			} else {
				Realign(h)
			}
		}
	}
}

// AnnotateHunk pairs each block of removed lines with the block of added
// lines that follows it and computes word-level segments for each pair,
// without reordering lines.
func AnnotateHunk(h *diff.Hunk) {
	lines := h.Lines
	for i := 0; i < len(lines); {
		if lines[i].Kind != diff.Removed {
			i++
			continue
		}
		ds := i
		for i < len(lines) && lines[i].Kind == diff.Removed {
			i++
		}
		as := i
		for i < len(lines) && lines[i].Kind == diff.Added {
			i++
		}
		if as < i {
			pairBlock(lines[ds:as], lines[as:i])
		}
	}
}

func pairBlock(dels, adds []*diff.Line) {
	n, m := len(dels), len(adds)
	cache := map[[2]int]*Result{}
	compare := func(i, j int) *Result {
		k := [2]int{i, j}
		if r, ok := cache[k]; ok {
			return r
		}
		var r *Result
		a, b := dels[i].Content, adds[j].Content
		if len(a)+len(b) <= maxLineBytes {
			res := Compare(a, b)
			if res.Similarity >= MinSimilarity {
				r = &res
			}
		}
		cache[k] = r
		return r
	}
	apply := func(i, j int) {
		if r := compare(i, j); r != nil {
			dels[i].Segments = r.Old
			adds[j].Segments = r.New
		}
	}

	if n*m > maxAlignCells {
		for i := range min(n, m) {
			apply(i, i)
		}
		return
	}

	// Order-preserving alignment that maximises the summed similarity of
	// paired lines (a weighted LCS over lines).
	score := make([][]float64, n+1)
	for i := range score {
		score[i] = make([]float64, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			best := max(score[i+1][j], score[i][j+1])
			if r := compare(i, j); r != nil {
				best = max(best, score[i+1][j+1]+r.Similarity)
			}
			score[i][j] = best
		}
	}
	for i, j := 0, 0; i < n && j < m; {
		r := compare(i, j)
		switch {
		case r != nil && score[i][j] == score[i+1][j+1]+r.Similarity:
			apply(i, j)
			i++
			j++
		case score[i+1][j] >= score[i][j+1]:
			i++
		default:
			j++
		}
	}
}
