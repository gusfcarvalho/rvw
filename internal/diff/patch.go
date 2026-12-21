package diff

import (
	"errors"
	"fmt"
	"strings"
)

// Patch renders the picked changes of f as a git patch, like git add -p
// does with a split hunk: added lines that are not picked are dropped and
// removed lines that are not picked stay, as context. Lines keep the hunk's
// order, so after realigning the staged text reads as the diff shows it.
// Hunks without picked changes are left out. It returns the patch and the
// number of changed lines it holds.
func Patch(f *File, picked func(*Line) bool) (string, int, error) {
	switch {
	case f.Binary:
		return "", 0, errors.New("binary files can only be staged whole")
	case f.Unmerged:
		return "", 0, errors.New("conflicted files can only be staged whole")
	case f.Status == StatusRenamed || f.Status == StatusCopied:
		return "", 0, errors.New("renamed files can only be staged whole")
	}
	created, deleted := f.Status == StatusAdded, f.Status == StatusDeleted
	var body strings.Builder
	total := 0
	// delta is how far the hunks written so far move the result.
	delta := 0
	for _, h := range f.Hunks {
		var lines []string
		oldN, newN, changed := 0, 0, 0
		emit := func(prefix string, l *Line) {
			lines = append(lines, prefix+l.Content)
			if l.NoNewline {
				lines = append(lines, `\ No newline at end of file`)
			}
			if prefix != "+" {
				oldN++
			}
			if prefix != "-" {
				newN++
			}
		}
		for _, l := range h.Lines {
			switch {
			case l.Kind == Context:
				emit(" ", l)
			case picked(l):
				emit(l.Kind.Prefix(), l)
				changed++
			case l.Kind == Removed:
				emit(" ", l)
				deleted = false
			}
		}
		before := h.OldStart - 1
		if h.OldCount == 0 {
			before = h.OldStart
		}
		if changed == 0 {
			continue
		}
		start := func(base, n int) int {
			if n == 0 {
				return base
			}
			return base + 1
		}
		fmt.Fprintf(&body, "@@ -%d,%d +%d,%d @@\n", start(before, oldN), oldN, start(before+delta, newN), newN)
		for _, l := range lines {
			body.WriteString(l)
			body.WriteByte('\n')
		}
		delta += newN - oldN
		total += changed
	}
	if total == 0 {
		return "", 0, nil
	}
	name := f.Path()
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git %s %s\n", quotePath("a/"+name), quotePath("b/"+name))
	from, to := headerPath("a/"+name), headerPath("b/"+name)
	switch {
	case created:
		fmt.Fprintf(&b, "new file mode %s\n", orDefault(f.NewMode, "100644"))
		from = "/dev/null"
	case deleted:
		fmt.Fprintf(&b, "deleted file mode %s\n", orDefault(f.OldMode, "100644"))
		to = "/dev/null"
	}
	fmt.Fprintf(&b, "--- %s\n+++ %s\n", from, to)
	b.WriteString(body.String())
	return b.String(), total, nil
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// headerPath ends names with spaces in a tab, as git does, so that patch
// tools find where they end.
func headerPath(name string) string {
	q := quotePath(name)
	if q == name && strings.Contains(name, " ") {
		return name + "\t"
	}
	return q
}

// quotePath quotes a name the way git does for paths holding special
// characters. Other bytes, UTF-8 included, are written as they are.
func quotePath(name string) string {
	if !strings.ContainsFunc(name, func(r rune) bool { return r < 0x20 || r == 0x7f || r == '"' || r == '\\' }) {
		return name
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := range len(name) {
		switch c := name[i]; c {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		default:
			if c < 0x20 || c == 0x7f {
				fmt.Fprintf(&b, `\%03o`, c)
			} else {
				b.WriteByte(c)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}
