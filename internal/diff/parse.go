package diff

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	hunkRe         = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@ ?(.*)$`)
	combinedHunkRe = regexp.MustCompile(`^(@@@+) ((?:-\d+(?:,\d+)? )+)\+(\d+)(?:,(\d+))? @@@+ ?(.*)$`)
	similarityRe   = regexp.MustCompile(`^(?:dis)?similarity index (\d+)%$`)
	binaryRe       = regexp.MustCompile(`^Binary files (.+) and (.+) differ$`)
)

type parser struct {
	files []*File
	cur   *File
	hunk  *Hunk
	// remaining old/new lines expected in the current (non-combined) hunk.
	oldLeft, newLeft int
	oldNo, newNo     int
	// parents is the number of parents of a combined diff hunk (0 otherwise).
	parents  int
	gitStyle bool
	last     *Line
}

// Parse parses the output of `git diff` (or any unified diff) into files.
// Lines that are not part of a recognised diff structure are ignored.
func Parse(input string) []*File {
	p := &parser{}
	lines := strings.Split(input, "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	for _, l := range lines {
		p.line(l)
	}
	p.finishFile()
	return p.files
}

func (p *parser) inHunk() bool {
	if p.hunk == nil {
		return false
	}
	if p.parents > 0 {
		return true
	}
	return p.oldLeft > 0 || p.newLeft > 0
}

func (p *parser) line(l string) {
	if strings.HasPrefix(l, `\ `) && p.last != nil {
		p.last.NoNewline = true
		return
	}
	if p.inHunk() && p.hunkLine(l) {
		return
	}
	p.header(l)
}

// hunkLine consumes a content line; it reports false when the line is not
// hunk content (which ends the hunk).
func (p *parser) hunkLine(l string) bool {
	if p.parents > 0 {
		return p.combinedLine(l)
	}
	var kind LineKind
	switch {
	case l == "":
		// Some tools strip the trailing space of empty context lines.
		kind = Context
	case l[0] == ' ':
		kind = Context
	case l[0] == '-':
		kind = Removed
	case l[0] == '+':
		kind = Added
	default:
		p.hunk = nil
		return false
	}
	content := ""
	if l != "" {
		content = l[1:]
	}
	ln := &Line{Kind: kind, Content: content}
	switch kind {
	case Context:
		ln.OldNo, ln.NewNo = p.oldNo, p.newNo
		p.oldNo++
		p.newNo++
		p.oldLeft--
		p.newLeft--
	case Removed:
		ln.OldNo = p.oldNo
		p.oldNo++
		p.oldLeft--
		p.cur.Removed++
	case Added:
		ln.NewNo = p.newNo
		p.newNo++
		p.newLeft--
		p.cur.Added++
	}
	p.hunk.Lines = append(p.hunk.Lines, ln)
	p.last = ln
	return true
}

func (p *parser) combinedLine(l string) bool {
	if len(l) < p.parents {
		p.hunk = nil
		return false
	}
	prefix := l[:p.parents]
	if strings.Trim(prefix, " +-") != "" {
		p.hunk = nil
		return false
	}
	removed := strings.Contains(prefix, "-")
	inFirstParent := prefix[0] == '-' || (!removed && prefix[0] == ' ')
	ln := &Line{Content: l[p.parents:]}
	switch {
	case removed:
		ln.Kind = Removed
		p.cur.Removed++
	case strings.Contains(prefix, "+"):
		ln.Kind = Added
		p.cur.Added++
	default:
		ln.Kind = Context
	}
	if inFirstParent {
		ln.OldNo = p.oldNo
		p.oldNo++
	}
	if !removed {
		ln.NewNo = p.newNo
		p.newNo++
	}
	p.hunk.Lines = append(p.hunk.Lines, ln)
	p.last = ln
	return true
}

func (p *parser) header(l string) {
	p.last = nil
	switch {
	case strings.HasPrefix(l, "diff --git "):
		p.startFile(true)
		p.cur.OldPath, p.cur.NewPath = splitGitPaths(strings.TrimPrefix(l, "diff --git "))
	case strings.HasPrefix(l, "diff --cc "), strings.HasPrefix(l, "diff --combined "):
		p.startFile(true)
		_, path, _ := strings.Cut(strings.TrimPrefix(l, "diff --"), " ")
		path = unquote(path)
		p.cur.OldPath, p.cur.NewPath = path, path
		p.cur.Unmerged = true
	case strings.HasPrefix(l, "--- "):
		if p.cur == nil || len(p.cur.Hunks) > 0 || !p.gitStyle {
			p.startFile(false)
		}
		path := parsePath(strings.TrimPrefix(l, "--- "), "a/")
		if path == "" {
			p.cur.Status = StatusAdded
		} else {
			p.cur.OldPath = path
		}
		if p.cur.Status == StatusAdded {
			p.cur.OldPath = ""
		}
	case strings.HasPrefix(l, "+++ ") && p.cur != nil && len(p.cur.Hunks) == 0:
		path := parsePath(strings.TrimPrefix(l, "+++ "), "b/")
		if path == "" {
			p.cur.Status = StatusDeleted
			p.cur.NewPath = ""
		} else {
			p.cur.NewPath = path
		}
	case strings.HasPrefix(l, "@@@") && p.cur != nil:
		p.startCombinedHunk(l)
	case strings.HasPrefix(l, "@@ ") && p.cur != nil:
		p.startHunk(l)
	case p.cur != nil && len(p.cur.Hunks) == 0:
		p.extendedHeader(l)
	}
}

func (p *parser) extendedHeader(l string) {
	f := p.cur
	switch {
	case strings.HasPrefix(l, "new file mode "):
		f.Status = StatusAdded
		f.NewMode = strings.TrimPrefix(l, "new file mode ")
		f.OldPath = ""
	case strings.HasPrefix(l, "deleted file mode "):
		f.Status = StatusDeleted
		f.OldMode = strings.TrimPrefix(l, "deleted file mode ")
		f.NewPath = ""
	case strings.HasPrefix(l, "old mode "):
		f.OldMode = strings.TrimPrefix(l, "old mode ")
	case strings.HasPrefix(l, "new mode "):
		f.NewMode = strings.TrimPrefix(l, "new mode ")
	case strings.HasPrefix(l, "rename from "):
		f.Status = StatusRenamed
		f.OldPath = unquote(strings.TrimPrefix(l, "rename from "))
	case strings.HasPrefix(l, "rename to "):
		f.Status = StatusRenamed
		f.NewPath = unquote(strings.TrimPrefix(l, "rename to "))
	case strings.HasPrefix(l, "copy from "):
		f.Status = StatusCopied
		f.OldPath = unquote(strings.TrimPrefix(l, "copy from "))
	case strings.HasPrefix(l, "copy to "):
		f.Status = StatusCopied
		f.NewPath = unquote(strings.TrimPrefix(l, "copy to "))
	case strings.HasPrefix(l, "GIT binary patch"):
		f.Binary = true
	default:
		if m := similarityRe.FindStringSubmatch(l); m != nil {
			f.Similarity, _ = strconv.Atoi(m[1])
		} else if m := binaryRe.FindStringSubmatch(l); m != nil {
			f.Binary = true
			if f.OldPath == "" && f.NewPath == "" {
				f.OldPath = parsePath(m[1], "a/")
				f.NewPath = parsePath(m[2], "b/")
			}
			if parsePath(m[1], "a/") == "" {
				f.Status = StatusAdded
				f.OldPath = ""
			}
			if parsePath(m[2], "b/") == "" {
				f.Status = StatusDeleted
				f.NewPath = ""
			}
		}
	}
	f.Extended = append(f.Extended, l)
}

func (p *parser) startFile(gitStyle bool) {
	p.finishFile()
	p.cur = &File{}
	p.gitStyle = gitStyle
}

func (p *parser) finishFile() {
	p.hunk = nil
	p.parents = 0
	f := p.cur
	if f == nil {
		return
	}
	if f.Status == "" {
		f.Status = StatusModified
	}
	if f.Status == StatusModified && f.OldPath != "" && f.NewPath != "" && f.OldPath != f.NewPath {
		f.Status = StatusRenamed
	}
	if f.Path() != "" || len(f.Hunks) > 0 {
		p.files = append(p.files, f)
	}
	p.cur = nil
}

func (p *parser) startHunk(l string) {
	m := hunkRe.FindStringSubmatch(l)
	if m == nil {
		return
	}
	h := &Hunk{
		Header:   l,
		OldStart: atoi(m[1]),
		OldCount: countOrOne(m[2]),
		NewStart: atoi(m[3]),
		NewCount: countOrOne(m[4]),
		Section:  m[5],
	}
	p.cur.Hunks = append(p.cur.Hunks, h)
	p.hunk = h
	p.parents = 0
	p.oldLeft, p.newLeft = h.OldCount, h.NewCount
	p.oldNo, p.newNo = h.OldStart, h.NewStart
}

func (p *parser) startCombinedHunk(l string) {
	m := combinedHunkRe.FindStringSubmatch(l)
	if m == nil {
		return
	}
	parents := len(m[1]) - 1
	olds := strings.Fields(m[2])
	h := &Hunk{
		Header:   l,
		NewStart: atoi(m[3]),
		NewCount: countOrOne(m[4]),
		Section:  m[5],
	}
	if len(olds) > 0 {
		start, count, _ := strings.Cut(strings.TrimPrefix(olds[0], "-"), ",")
		h.OldStart = atoi(start)
		h.OldCount = countOrOne(count)
	}
	p.cur.Unmerged = true
	p.cur.Hunks = append(p.cur.Hunks, h)
	p.hunk = h
	p.parents = parents
	p.oldNo, p.newNo = h.OldStart, h.NewStart
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func countOrOne(s string) int {
	if s == "" {
		return 1
	}
	return atoi(s)
}

// parsePath extracts a path from a ---/+++ header value, stripping the
// optional timestamp and the given prefix. It returns "" for /dev/null.
func parsePath(s, prefix string) string {
	if strings.HasPrefix(s, `"`) {
		s = unquote(s)
	} else if i := strings.IndexByte(s, '\t'); i >= 0 {
		s = s[:i]
	}
	if s == "/dev/null" {
		return ""
	}
	return strings.TrimPrefix(s, prefix)
}

// splitGitPaths splits the "a/<old> b/<new>" part of a `diff --git` line.
func splitGitPaths(s string) (string, string) {
	if strings.HasPrefix(s, `"`) {
		a, rest := readQuoted(s)
		rest = strings.TrimPrefix(rest, " ")
		b := rest
		if strings.HasPrefix(rest, `"`) {
			b, _ = readQuoted(rest)
		}
		return strings.TrimPrefix(a, "a/"), strings.TrimPrefix(b, "b/")
	}
	if strings.HasSuffix(s, `"`) {
		if i := strings.Index(s, ` "`); i >= 0 {
			b, _ := readQuoted(s[i+1:])
			return strings.TrimPrefix(s[:i], "a/"), strings.TrimPrefix(b, "b/")
		}
	}
	// Unrenamed files have identical halves: "a/<p> b/<p>".
	if n := len(s); n >= 5 && (n-5)%2 == 0 {
		half := (n - 5) / 2
		a := s[2 : 2+half]
		if s[2+half:5+half] == " b/" && s[5+half:] == a {
			return a, a
		}
	}
	if i := strings.LastIndex(s, " b/"); i >= 0 {
		return strings.TrimPrefix(s[:i], "a/"), s[i+3:]
	}
	return s, s
}

// readQuoted reads a C-style quoted string at the start of s and returns the
// unquoted value and the remainder.
func readQuoted(s string) (string, string) {
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"':
			return unquote(s[:i+1]), s[i+1:]
		}
	}
	return s, ""
}

// unquote decodes git's C-style quoted paths; unquoted input is returned as is.
func unquote(s string) string {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s
	}
	if u, err := strconv.Unquote(s); err == nil {
		return u
	}
	return s[1 : len(s)-1]
}
