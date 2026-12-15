package pretty

import (
	"strings"
	"testing"

	"github.com/gusfcarvalho/rvw/internal/diff"
)

func TestFenceContext(t *testing.T) {
	f := diff.Parse("diff --git a/doc.md b/doc.md\nindex abcdef1..abcdef2 100644\n--- a/doc.md\n+++ b/doc.md\n@@ -3 +3 @@\n-return 1\n+return 2\n")[0]
	lines := f.Hunks[0].Lines
	format := Format(f, func(id string) []byte {
		if id != "abcdef1" {
			t.Fatal(id)
		}
		return []byte("intro\n```go\nreturn 1\n```\n")
	})
	for _, l := range lines {
		if p := format[l]; p == nil || p.Rail != "│ " || len(p.Runs) == 0 {
			t.Fatalf("missing Go fence annotations for %v", l)
		}
	}
	if len(format) != 2 {
		t.Fatal("the original document leaked into the diff")
	}
	mismatch := Format(f, func(string) []byte { return []byte("intro\n```go\nunrelated\n```\n") })
	if len(mismatch) != 0 {
		t.Fatal("used a mismatched base")
	}
}

func TestJSONAndContextScenes(t *testing.T) {
	src := `{"type":"excalidraw","elements":[{"type":"text","text":"hello"}]}`
	for _, path := range []string{"scene.json", "scene.excalidraw.json", "scene.excalidraw"} {
		f := diff.Parse("--- /dev/null\n+++ b/" + path + "\n@@ -0,0 +1 @@\n+" + src + "\n")[0]
		line := f.Hunks[0].Lines[0]
		p := Format(f, nil)[line]
		if p == nil || p.Block == nil || p.Block.After == nil || strings.TrimSpace(string(p.Block.After.Data)) != src {
			t.Fatalf("no native scene for %s", path)
		}
	}
	f := diff.Parse("--- a/doc.md\n+++ b/doc.md\n@@ -1,4 +1,4 @@\n-before\n+after\n ```json\n " + src + "\n ```\n")[0]
	lines := f.Hunks[0].Lines
	format := Format(f, nil)
	if b := format[lines[2]].Block; b == nil || !b.Context || b.End != len(lines) {
		t.Fatal("unchanged scene should use context colors")
	}
}
