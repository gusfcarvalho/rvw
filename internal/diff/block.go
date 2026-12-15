package diff

import "strings"

// ParseBlock parses a reply attachment. Unlike Parse, it must not silently
// discard lines from an incomplete or approximate patch. Return nil so the
// caller can show the original block verbatim when it can't be numbered.
func ParseBlock(block, defaultPath string) []*File {
	p := &parser{}
	for line := range strings.Lines(block) {
		line = strings.TrimSuffix(line, "\n")
		switch {
		case strings.HasPrefix(line, `\ `) && p.last != nil:
			p.last.NoNewline = true
		case p.inHunk():
			if !p.hunkLine(line) || p.oldLeft < 0 || p.newLeft < 0 {
				return nil
			}
		case strings.HasPrefix(line, "@@ "):
			if !hunkRe.MatchString(line) {
				return nil
			}
			if p.cur == nil {
				p.startFile(false)
				p.cur.OldPath, p.cur.NewPath = defaultPath, defaultPath
			}
			p.startHunk(line)
		case strings.HasPrefix(line, "diff --git "), strings.HasPrefix(line, "--- "):
			p.header(line)
		case strings.HasPrefix(line, "+++ ") && p.cur != nil && len(p.cur.Hunks) == 0:
			p.header(line)
		case line == "":
		case p.gitStyle && len(p.cur.Hunks) == 0 && !strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "-"):
			p.extendedHeader(line)
		default:
			return nil
		}
	}
	if p.inHunk() {
		return nil
	}
	p.finishFile()
	for _, f := range p.files {
		if len(f.Hunks) == 0 {
			return nil
		}
	}
	return p.files
}
