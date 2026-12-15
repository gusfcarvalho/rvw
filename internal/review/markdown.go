package review

import (
	"fmt"
	"strings"
)

// Markdown renders the review as a Markdown document, convenient to paste
// into a chat with an LLM or a pull request.
func Markdown(r *Review) string {
	var b strings.Builder
	status := string(r.Status)
	if r.Status == StatusSubmitted && r.Verdict != "" {
		status += ", " + r.Verdict.Label()
	}
	fmt.Fprintf(&b, "# Code review (%s)\n\n", strings.ReplaceAll(status, "_", " "))
	if r.Reviewer != "" {
		fmt.Fprintf(&b, "- Reviewer: %s\n", r.Reviewer)
	}
	if r.DiffCommand != "" {
		fmt.Fprintf(&b, "- Diff: `%s`\n", r.DiffCommand)
	}
	if r.HeadCommit != "" {
		fmt.Fprintf(&b, "- HEAD: `%s`\n", r.HeadCommit)
	}
	fmt.Fprintf(&b, "- Comments: %d\n", len(r.Comments))
	if r.Summary != "" {
		fmt.Fprintf(&b, "\n## Summary\n\n%s\n", r.Summary)
	}
	for _, c := range r.Comments {
		fmt.Fprintf(&b, "\n## %s · %s · `%s`", c.ID, c.Kind, c.Location())
		if c.Side == SideOld {
			b.WriteString(" (removed lines)")
		}
		var tags []string
		if c.Status != CommentSubmitted {
			tags = append(tags, string(c.Status))
		}
		if c.Outdated {
			tags = append(tags, "outdated")
		}
		if len(tags) > 0 {
			fmt.Fprintf(&b, " [%s]", strings.Join(tags, ", "))
		}
		b.WriteString("\n\n")
		if len(c.Code) > 0 {
			b.WriteString("```diff\n")
			if c.Hunk != "" {
				b.WriteString(c.Hunk + "\n")
			}
			for _, l := range c.Code {
				b.WriteString(l + "\n")
			}
			b.WriteString("```\n\n")
		}
		for _, m := range c.Thread {
			author := m.Author
			if author == "" {
				author = m.Role
			}
			fmt.Fprintf(&b, "> **%s**\n", author)
			for _, line := range strings.Split(strings.TrimSpace(m.Body), "\n") {
				fmt.Fprintf(&b, "> %s\n", line)
			}
			for _, block := range m.Diffs {
				b.WriteString(">\n> ```diff\n")
				for _, line := range strings.Split(strings.TrimSuffix(block, "\n"), "\n") {
					fmt.Fprintf(&b, "> %s\n", line)
				}
				b.WriteString("> ```\n")
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}
