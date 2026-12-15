package review

import (
	"slices"
	"strings"
	"testing"
)

func TestReplyContent(t *testing.T) {
	m := Message{Role: RoleAssistant, Body: "Start\n```diff\n-old\n+new\n```\nEnd\n```patch\n+another\n```", Diffs: []string{"+attached"}}
	body, blocks := m.Content()
	if body != "Start\nEnd" || !slices.Equal(blocks, []string{"+attached", "-old\n+new", "+another"}) {
		t.Fatalf("content: %q %q", body, blocks)
	}
	md := Markdown(&Review{Comments: []*Comment{{Thread: []Message{m}}}})
	if !strings.Contains(md, "> ```diff\n> +attached\n> ```") || strings.Count(md, "+new") != 1 {
		t.Fatalf("markdown: %s", md)
	}
	for _, msg := range []Message{
		{Role: RoleReviewer, Body: m.Body},
		{Role: RoleAssistant, Body: "```diff\n+unclosed"},
		{Role: RoleAssistant, Body: "````md\n```diff\n+example\n```\n````"},
	} {
		if body, blocks := msg.Content(); body != msg.Body || len(blocks) != 0 {
			t.Errorf("expected plain body: %q %q", body, blocks)
		}
	}
}
