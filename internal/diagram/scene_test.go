package diagram

import (
	"strings"
	"testing"
)

func TestFlowchart(t *testing.T) {
	for _, src := range []string{"flowchart LR\nA[Client] --> B[Server] --> C[Store]", "flowchart TD\nA[Client] --> B{Ready?}\nB -->|Yes| C[Server]\nB -->|No| D[Wait]"} {
		scene := Parse("Mermaid", src)
		if scene == nil {
			t.Fatal(src)
		}
		view := strings.Join(scene.Draw(80), "\n")
		t.Log("\n" + view)
		if !strings.Contains(view, "Client") || !strings.Contains(view, "Server") {
			t.Fatal(view)
		}
	}
}

func TestNativeScene(t *testing.T) {
	const src = `{"type":"excalidraw","elements":[{"type":"rectangle","width":180,"height":80},{"type":"text","x":50,"y":30,"text":"Service","fontSize":16.5},{"type":"image","isDeleted":true}],"appState":{"custom":"preserved"}}`
	scene := Parse("Excalidraw", src)
	if scene == nil || string(scene.Data) != src {
		t.Fatal("native JSON was lost")
	}
	if got := strings.Join(scene.Draw(50), "\n"); !strings.Contains(got, "Service") || !strings.Contains(got, "╭") {
		t.Fatal(got)
	}
	for _, bad := range []string{`{"elements":[]}`, `{"elements":[{"type":"image"}]}`, `{"type":"other","elements":[{"type":"rectangle"}]}`, `{"elements":[{"type":"line"}]}`, `{`} {
		if Parse("Excalidraw", bad) != nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if Parse("Mermaid", "sequenceDiagram\nA->>B: hello") != nil {
		t.Fatal("unsupported diagram should keep source")
	}
}

func TestFanOut(t *testing.T) {
	s := Parse("Mermaid", "graph TD; A[Build & test] --> B[Client] & C[Server] --> D[Ship]")
	if s == nil {
		t.Fatal("missing diagram")
	}
	arrows := 0
	for _, e := range s.elements {
		if e.Type == "arrow" {
			arrows++
		}
	}
	if arrows != 4 || !strings.Contains(string(s.Data), "Server") {
		t.Fatalf("wrong graph: %s", s.Data)
	}
}
