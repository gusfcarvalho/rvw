package review

import (
	"slices"
	"strings"
)

// Content separates an assistant's explanation from its reviewable blocks.
// Also accept fenced diffs in the body without rewriting the stored message.
// Unclosed fences and examples inside other code fences stay in the text.
func (m Message) Content() (string, []string) {
	if m.Role != RoleAssistant || !strings.Contains(m.Body, "```") {
		return m.Body, m.Diffs
	}
	lines := strings.Split(m.Body, "\n")
	blocks := slices.Clip(m.Diffs)
	start := 0
	var text []string
	for i := 0; i < len(lines); i++ {
		open := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(open, "```") {
			continue
		}
		fence := open[:len(open)-len(strings.TrimLeft(open, "`"))]
		lang := strings.TrimSpace(open[len(fence):])
		end := i + 1
		for end < len(lines) && strings.TrimSpace(lines[end]) != fence {
			end++
		}
		if end == len(lines) {
			break
		}
		if strings.EqualFold(lang, "diff") || strings.EqualFold(lang, "patch") {
			block := strings.Join(lines[i+1:end], "\n")
			if strings.TrimSpace(block) != "" {
				text = append(text, lines[start:i]...)
				blocks = append(blocks, block)
				start = end + 1
			}
		}
		i = end
	}
	if start == 0 {
		return m.Body, blocks
	}
	return strings.TrimSpace(strings.Join(append(text, lines[start:]...), "\n")), blocks
}
