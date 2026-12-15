package tui

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/gusfcarvalho/rvw/internal/pretty"
	"github.com/gusfcarvalho/rvw/internal/review"
)

func (m *Model) format(fi int) pretty.File {
	if m.raw {
		return nil
	}
	if m.formats[fi] == nil {
		m.formats[fi] = pretty.Format(m.files[fi], m.cfg.Blob)
	}
	return m.formats[fi]
}

func (m *Model) diagramAt(p review.Position) *pretty.Block {
	if m.raw || p.File < 0 || p.IsHeader() {
		return nil
	}
	l := m.formats[p.File][m.lineAt(p)]
	if l == nil || l.Block == nil {
		return nil
	}
	return l.Block
}

// Keep the original lines and their threads below a preview when any
// line in the block has comments.
func (m *Model) preview(p review.Position) (*pretty.Block, bool) {
	b := m.diagramAt(p)
	if b == nil || b.Start != p.Line {
		return nil, false
	}
	return b, m.anchors.AnyIn(p.File, p.Hunk, b.Start, b.End)
}

func (m *Model) togglePretty() {
	cur := m.curPos()
	m.raw = !m.raw
	m.buildTargets()
	if _, ok := m.tindex[cur]; !ok && m.diagramAt(cur) != nil {
		b := m.diagramAt(cur)
		cur.Line = b.Start
		m.cursor = m.tindex[cur]
	}
	m.dirtyAll()
	m.ensureVisible()
	if m.summary != nil && m.summary.detail != nil {
		m.summary.detail.top = 0
	}
	if m.raw {
		m.setStatus("Original source · P prettify", false)
	} else {
		m.setStatus("Pretty view · P original source", false)
	}
}

// A preview spans several lines. Expose those source lines before starting
// a range or a comment so every anchor and selection remains literal.
func (m *Model) revealDiagram() {
	if b, anchored := m.preview(m.curPos()); b != nil && !anchored {
		m.togglePretty()
	}
}

func (m *Model) saveDiagram() {
	b := m.diagramAt(m.curPos())
	if b == nil {
		m.setStatus("Move to a diagram preview to save it", false)
		return
	}
	scene := b.After
	if scene == nil {
		scene = b.Before
	}
	dir := m.cfg.SnapshotDir
	if dir == "" {
		dir = filepath.Dir(m.cfg.ReviewPath)
	}
	if err := review.EnsureDir(dir); err != nil {
		m.setStatus(err.Error(), true)
		return
	}
	f, err := os.CreateTemp(dir, "diagram-*.excalidraw")
	if err != nil {
		m.setStatus(err.Error(), true)
		return
	}
	_, err = f.Write(scene.Data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		m.setStatus(fmt.Sprintf("save diagram: %v", err), true)
		return
	}
	m.setStatus("Saved "+f.Name(), false)
}
