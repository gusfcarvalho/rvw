package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gusfcarvalho/rvw/internal/diagram"
	"github.com/gusfcarvalho/rvw/internal/diff"
)

func TestStageFoldedFile(t *testing.T) {
	h := newHarness(t)
	h.keys("A")
	if h.m.overlay != ovNone {
		t.Fatal("staging without a live repo")
	}
	var staged []*diff.File
	h.m.cfg.Stage = func(f *diff.File) error { staged = append(staged, f); return nil }
	h.keys("z", "A")
	if !strings.Contains(h.screen(), "Stage file?") || len(staged) != 0 {
		t.Fatal(h.screen())
	}
	h.keys("esc", "A", "enter")
	if len(staged) != 1 || staged[0] != h.m.files[0] || !h.m.collapsed[0] || !h.m.staged[0] || !h.m.curPos().IsHeader() {
		t.Fatal(h.screen())
	}
	h.m.cfg.Stage = func(*diff.File) error { return errors.New("index locked") }
	h.keys("right", "A", "y")
	if !h.m.statusErr || !strings.Contains(h.screen(), "index locked") || h.m.staged[1] {
		t.Fatal(h.screen())
	}
}

func TestDiagramSourceAndExport(t *testing.T) {
	h := newHarness(t)
	cfg := h.m.cfg
	cfg.SnapshotDir = filepath.Join(t.TempDir(), ".rvw")
	cfg.Files = diff.Parse("diff --git a/doc.md b/doc.md\n--- /dev/null\n+++ b/doc.md\n@@ -0,0 +1,6 @@\n+# Intro\n+```mermaid\n+flowchart LR\n+A[Client] --> B[Server]\n+```\n+end\n")
	h.m = New(cfg)
	h.send(tea.WindowSizeMsg{Width: 95, Height: 28})
	h.keys("j", "Y")
	if got := h.screen(); !strings.Contains(got, "Mermaid · after") || strings.Contains(got, "flowchart LR") || !strings.Contains(got, "Server") {
		t.Fatal(got)
	}
	files, err := filepath.Glob(filepath.Join(cfg.SnapshotDir, "*.excalidraw"))
	if err != nil || len(files) != 1 {
		t.Fatalf("export %v %v", files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil || diagram.Parse("Excalidraw", string(data)) == nil {
		t.Fatalf("invalid export %s %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(cfg.SnapshotDir, ".gitignore")); err != nil || string(data) != "*\n" {
		t.Fatalf("gitignore %q %v", data, err)
	}
	h.keys("enter", "j", "j")
	if !strings.Contains(h.screen(), "A[Client] --> B[Server]") || !h.m.captureView().NoPretty {
		t.Fatal(h.screen())
	}
	h.keys("P")
	if p := h.m.curPos(); p.Line != 1 || h.m.diagramAt(p) == nil {
		t.Fatalf("cursor %+v", p)
	}
	h.keys("P", "j", "j", "1")
	h.typeText("check this connection")
	h.keys("ctrl+s", "P")
	if got := h.m.rev.Comments[0]; got.Line != 4 || strings.Join(got.Code, "") != "+A[Client] --> B[Server]" {
		t.Fatalf("anchor %+v", got)
	}
	if got := h.screen(); !strings.Contains(got, "Mermaid · after") || !strings.Contains(got, "check this connection") {
		t.Fatal(got)
	}
}

func TestTallDiagramScroll(t *testing.T) {
	h := newHarness(t)
	cfg := h.m.cfg
	cfg.Files = diff.Parse("diff --git a/test.mmd b/test.mmd\n--- /dev/null\n+++ b/test.mmd\n@@ -0,0 +1,2 @@\n+graph TD\n+A --> B --> C --> D --> E\n")
	h.m = New(cfg)
	h.send(tea.WindowSizeMsg{Width: 80, Height: 10})
	top := h.m.top
	h.keys("j")
	if h.m.top <= top {
		t.Fatal("j did not scroll")
	}
	h.m.page(6)
	if h.m.top <= top+1 {
		t.Fatal("page snapped back to top")
	}
	h.m.page(-6)
	h.keys("k")
	if h.m.top != top {
		t.Fatalf("top %d want %d", h.m.top, top)
	}
}
