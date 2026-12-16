// Package pretty derives display-only annotations. Source text, word diffs,
// line numbers and review anchors remain owned by the original patch.
package pretty

import (
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"

	"github.com/gusfcarvalho/rvw/internal/diagram"
	"github.com/gusfcarvalho/rvw/internal/diff"
)

type File map[*diff.Line]*Line

type Line struct {
	Runs          []Run
	Rail          string
	Fence         string // display text replacing a fence delimiter
	Block         *Block
	Table         *TableRow
	before, after *diagram.Scene
}

// Run ends at a byte offset in the original line.
type Run struct {
	End   int
	Token chroma.TokenType
}

// Block is a contiguous group of original hunk lines [Start, End).
type Block struct {
	Start, End    int
	Before, After *diagram.Scene
	OldNo, NewNo  int
	Context       bool
}

var sceneType = regexp.MustCompile(`"type"\s*:\s*"excalidraw"`)

// Kind identifies documents whose previews may change the number of
// cursor targets. Ordinary source files can be highlighted lazily.
func Kind(f *diff.File) string {
	filename := f.Path()
	switch strings.ToLower(path.Ext(filename)) {
	case ".md", ".markdown", ".mdx", ".mdown", ".mkd":
		return "Markdown"
	case ".mermaid", ".mmd":
		return "Mermaid"
	case ".json":
		if strings.HasSuffix(strings.ToLower(filename), ".excalidraw.json") {
			return "Excalidraw"
		}
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				if sceneType.MatchString(l.Content) {
					return "Excalidraw"
				}
			}
		}
	case ".excalidraw":
		return "Excalidraw"
	}
	return ""
}

// Format lexes the two sides independently. A removed fence or multiline
// comment must never affect the lexer state of the added lines.
func Format(f *diff.File, blob func(string) []byte) File {
	out := File{}
	kind := Kind(f)
	var lexer chroma.Lexer
	if kind == "" {
		lexer = lexers.Match(path.Base(f.Path()))
		if lexer == nil {
			return out
		}
	}
	groups := f.Hunks
	if kind != "" && blob != nil {
		if all := reconstruct(f, blob); all != nil {
			groups = []*diff.Hunk{{Lines: all}}
		}
	}
	for _, h := range groups {
		for _, old := range []bool{true, false} {
			var lines []*diff.Line
			for _, l := range h.Lines {
				if old && l.Kind == diff.Added || !old && l.Kind == diff.Removed {
					continue
				}
				lines = append(lines, l)
			}
			if len(lines) == 0 {
				continue
			}
			switch kind {
			case "Markdown":
				out.markdown(lines, old)
			case "Excalidraw", "Mermaid":
				if !out.scene(lines, lines, kind, old) && kind == "Excalidraw" {
					out.lex(lines, lexers.Get("json"), old)
				}
			default:
				out.lex(lines, lexer, old)
			}
		}
	}
	if kind != "" {
		for _, h := range f.Hunks {
			out.group(h.Lines)
			if kind == "Markdown" {
				out.groupTables(h.Lines)
			}
		}
	}
	return out
}

// HasPreview prevents a fold of unrelated deletions from swallowing
// the opening lines of a preview.
func (f File) HasPreview(lines []*diff.Line) bool {
	for _, l := range lines {
		if p := f[l]; p != nil && (p.Block != nil || p.Table != nil) {
			return true
		}
	}
	return false
}

func (f File) line(l *diff.Line) *Line {
	if f[l] == nil {
		f[l] = &Line{}
	}
	return f[l]
}

func (f File) scene(all, body []*diff.Line, kind string, old bool) bool {
	var b strings.Builder
	visible := false
	for _, l := range all {
		if l.OldNo != 0 || l.NewNo != 0 {
			visible = true
			break
		}
	}
	if !visible {
		return false
	}
	for _, l := range body {
		b.WriteString(l.Content)
		b.WriteByte('\n')
	}
	s := diagram.Parse(kind, b.String())
	if s == nil {
		return false
	}
	for _, l := range all {
		if l.OldNo == 0 && l.NewNo == 0 {
			continue
		}
		if old {
			f.line(l).before = s
		} else {
			f.line(l).after = s
		}
	}
	return true
}

// Pair contiguous old/new scenes even when the patch has no shared
// context. A context line must belong to a valid diagram on both sides.
func (f File) group(lines []*diff.Line) {
	for i := 0; i < len(lines); {
		if p := f[lines[i]]; p == nil || p.before == nil && p.after == nil {
			i++
			continue
		}
		b := &Block{Start: i, Context: true}
		for i < len(lines) {
			l, p := lines[i], f[lines[i]]
			if p == nil || l.Kind != diff.Added && p.before == nil || l.Kind != diff.Removed && p.after == nil {
				break
			}
			if p.before != nil && b.Before != nil && b.Before != p.before {
				break
			}
			if p.after != nil && b.After != nil && b.After != p.after {
				break
			}
			if p.before != nil && b.Before == nil {
				b.Before, b.OldNo = p.before, l.OldNo
			}
			if p.after != nil && b.After == nil {
				b.After, b.NewNo = p.after, l.NewNo
			}
			b.Context = b.Context && l.Kind == diff.Context
			p.Block = b
			i++
		}
		b.End = i
		if i == b.Start {
			i++
		}
	}
}

func (f File) lex(lines []*diff.Line, lexer chroma.Lexer, old bool) {
	if lexer == nil || len(lines) == 0 {
		return
	}
	var src strings.Builder
	for _, l := range lines {
		if len(l.Content) > 64<<10 || src.Len() > 1<<20 || !utf8.ValidString(l.Content) {
			return
		}
		src.WriteString(l.Content)
		src.WriteByte('\n')
	}
	iter, err := lexer.Tokenise(&chroma.TokeniseOptions{State: "root"}, src.String())
	if err != nil {
		return
	}
	for i, tokens := range chroma.SplitTokensIntoLines(iter.Tokens()) {
		if i >= len(lines) {
			break
		}
		l := lines[i]
		if old && l.Kind == diff.Context || l.OldNo == 0 && l.NewNo == 0 {
			continue
		}
		var runs []Run
		end := 0
		for _, t := range tokens {
			text := strings.TrimSuffix(t.Value, "\n")
			if !strings.HasPrefix(l.Content[end:], text) {
				runs = nil
				break
			}
			end += len(text)
			if text != "" {
				runs = append(runs, Run{end, t.Type})
			}
		}
		if len(runs) > 0 && end == len(l.Content) {
			f.line(l).Runs = runs
		}
	}
}

var fenceRE = regexp.MustCompile("^[ \\t]*(```+|~~~+)(.*)$")

func (f File) markdown(lines []*diff.Line, old bool) {
	for i := 0; i < len(lines); {
		m := fenceRE.FindStringSubmatch(lines[i].Content)
		if m == nil {
			if n := f.table(lines[i:], old); n > 0 {
				i += n
				continue
			}
			if (!old || lines[i].Kind == diff.Removed) && (lines[i].OldNo != 0 || lines[i].NewNo != 0) {
				f.prose(lines[i])
			}
			i++
			continue
		}
		end := i + 1
		for ; end < len(lines); end++ {
			s := strings.TrimSpace(lines[end].Content)
			if len(s) >= len(m[1]) && strings.Trim(s, m[1][:1]) == "" {
				break
			}
		}
		info := strings.Fields(strings.TrimSpace(m[2]))
		lang := ""
		if len(info) > 0 {
			lang = strings.ToLower(strings.Trim(info[0], "{}. "))
		}
		body := lines[i+1 : end]
		if end < len(lines) && (lang == "mermaid" || lang == "excalidraw" || lang == "json") {
			kind := "Excalidraw"
			if lang == "mermaid" {
				kind = "Mermaid"
			}
			f.scene(lines[i:end+1], body, kind, old)
		}
		if lang == "excalidraw" {
			lang = "json"
		}
		if lang != "" {
			f.lex(body, lexers.Get(lang), old)
		}
		for j := i; j <= end && j < len(lines); j++ {
			l := lines[j]
			if old && l.Kind == diff.Context || l.OldNo == 0 && l.NewNo == 0 {
				continue
			}
			p := f.line(l)
			switch j {
			case i:
				p.Rail = "╭─ "
				p.Fence = strings.TrimSpace(m[2])
				if p.Fence == "" {
					p.Fence = "code"
				}
			case end:
				p.Rail, p.Fence = "╰─", "────"
			default:
				p.Rail = "│ "
			}
			if j == i || j == end {
				p.Runs = []Run{{len(l.Content), chroma.GenericHeading}}
			}
		}
		i = end + 1
	}
}

var inlineRE = regexp.MustCompile("\x60+[^\x60]+\x60+" + `|\*\*[^*]+\*\*|__[^_]+__|\*[^*]+\*|!?\[[^\]]+\]\([^)]+\)|^\s*(?:[-*+] |[0-9]+\. |>[ ]?)`)

func (f File) prose(l *diff.Line) {
	s := strings.TrimSpace(l.Content)
	if strings.HasPrefix(s, "#") && strings.HasPrefix(strings.TrimLeft(s, "#"), " ") {
		f.line(l).Runs = []Run{{len(l.Content), chroma.GenericHeading}}
		return
	}
	end := 0
	for _, loc := range inlineRE.FindAllStringIndex(l.Content, -1) {
		p := f.line(l)
		if loc[0] > end {
			p.Runs = append(p.Runs, Run{loc[0], chroma.Text})
		}
		t := chroma.NameTag
		switch word := l.Content[loc[0]:loc[1]]; {
		case strings.HasPrefix(word, "`"):
			t = chroma.StringBacktick
		case strings.HasPrefix(word, "**"), strings.HasPrefix(word, "__"):
			t = chroma.GenericStrong
		case strings.HasPrefix(word, "*") && strings.HasSuffix(word, "*"):
			t = chroma.GenericEmph
		}
		end = loc[1]
		p.Runs = append(p.Runs, Run{end, t})
	}
}
