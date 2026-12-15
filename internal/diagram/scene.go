// Package diagram converts Mermaid flowcharts and Excalidraw JSON into
// editable scenes and terminal previews. It never evaluates diagram code.
package diagram

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/luo-studio/go-mermaid/displaylist"
	"github.com/luo-studio/go-mermaid/flowchart"
	"github.com/luo-studio/go-mermaid/layoutopts"
)

// Scene keeps native JSON intact, including bindings, styles and attachments
// that a text terminal cannot display.
type Scene struct {
	Kind     string
	Data     []byte
	elements []element
}

type point [2]float64

type element struct {
	ID              string  `json:"id"`
	Type            string  `json:"type"`
	X               float64 `json:"x"`
	Y               float64 `json:"y"`
	Width           float64 `json:"width"`
	Height          float64 `json:"height"`
	Angle           float64 `json:"angle"`
	Text            string  `json:"text,omitempty"`
	Points          []point `json:"points,omitempty"`
	StartArrowhead  string  `json:"startArrowhead,omitempty"`
	EndArrowhead    string  `json:"endArrowhead,omitempty"`
	IsDeleted       bool    `json:"isDeleted,omitempty"`
	StrokeColor     string  `json:"strokeColor,omitempty"`
	BackgroundColor string  `json:"backgroundColor,omitempty"`
	StrokeStyle     string  `json:"strokeStyle,omitempty"`
	FillStyle       string  `json:"fillStyle,omitempty"`
	FontSize        float64 `json:"fontSize,omitempty"`
	FontFamily      int     `json:"fontFamily,omitempty"`
	TextAlign       string  `json:"textAlign,omitempty"`
	LineHeight      float64 `json:"lineHeight,omitempty"`
	Opacity         float64 `json:"opacity,omitempty"`
	StrokeWidth     float64 `json:"strokeWidth,omitempty"`
	Seed            int64   `json:"seed,omitempty"`
	Version         int64   `json:"version,omitempty"`
	VersionNonce    int64   `json:"versionNonce,omitempty"`
	OriginalText    string  `json:"originalText,omitempty"`
}

// Parse returns nil for incomplete diagrams. The caller keeps the source
// visible in that case. Bound work before passing untrusted text to layout.
func Parse(kind, source string) (scene *Scene) {
	defer func() {
		if recover() != nil {
			scene = nil
		}
	}()
	s := &Scene{Kind: kind}
	switch kind {
	case "Excalidraw":
		if len(source) > 8<<20 {
			return nil
		}
		var doc struct {
			Type     string
			Elements []element
		}
		if json.Unmarshal([]byte(source), &doc) != nil || (doc.Type != "" && doc.Type != "excalidraw") || len(doc.Elements) > 5000 {
			return nil
		}
		s.Data = []byte(source)
		for _, e := range doc.Elements {
			if e.IsDeleted {
				continue
			}
			switch e.Type {
			case "rectangle", "diamond", "ellipse", "text", "line", "arrow", "freedraw", "frame":
			default:
				// Do not hide unsupported content behind a partial drawing.
				return nil
			}
			if math.Abs(e.X)+math.Abs(e.Y)+math.Abs(e.Height)+math.Abs(e.Width) > 1e9 || len(e.Points) > 20000 {
				return nil
			}
			for _, p := range e.Points {
				if math.Abs(p[0])+math.Abs(p[1]) > 1e9 {
					return nil
				}
			}
			if e.Type == "text" {
				if e.Width == 0 {
					e.Width = 10 * float64(ansi.StringWidth(e.Text))
				}
				if e.Height == 0 {
					e.Height = 20 * float64(strings.Count(e.Text, "\n")+1)
				}
			}
			if (e.Type == "arrow" || e.Type == "line" || e.Type == "freedraw") && len(e.Points) < 2 {
				return nil
			}
			s.elements = append(s.elements, e)
		}
	case "Mermaid":
		if len(source) > 32768 || strings.Count(source, "\n") > 512 {
			return nil
		}
		g, err := flowchart.Parse(expandChains(source))
		if err != nil || len(g.Nodes) == 0 || len(g.Nodes) > 100 || len(g.Edges) > 180 {
			return nil
		}
		s.fromFlowchart(g)
		if len(s.elements) == 0 {
			return nil
		}
		s.Data, err = json.MarshalIndent(map[string]any{
			"type": "excalidraw", "version": 2, "source": "https://excalidraw.com",
			"elements": s.elements, "appState": map[string]any{"viewBackgroundColor": "#ffffff"}, "files": map[string]any{},
		}, "", "  ")
		if err != nil {
			return nil
		}
	default:
		return nil
	}
	if len(s.elements) == 0 {
		return nil
	}
	return s
}

// The flowchart parser handles one edge per statement. Split chains before
// parsing, retaining the intermediate node and each edge's own label.
var edgeRE = regexp.MustCompile(`<?(?:-->|==>|-\.->|---)(?:\s*\|[^|]*\|)?`)

func expandChains(src string) string {
	var out strings.Builder
	for _, line := range strings.Split(src, "\n") {
		line, _, _ = strings.Cut(line, "%%")
		for stmt := range strings.SplitSeq(line, ";") {
			ops := edgeRE.FindAllStringIndex(stmt, -1)
			if len(ops) == 0 {
				out.WriteString(stmt + "\n")
				continue
			}
			left := parallelNodes(stmt[:ops[0][0]])
			for i, op := range ops {
				end := len(stmt)
				if i+1 < len(ops) {
					end = ops[i+1][0]
				}
				right := parallelNodes(stmt[op[1]:end])
				for _, src := range left {
					for _, dst := range right {
						if out.Len() > 128<<10 {
							return ""
						}
						out.WriteString(src + stmt[op[0]:op[1]] + dst + "\n")
					}
				}
				left = right
			}
		}
	}
	return out.String()
}

// A & B --> C fans in from two nodes. Ampersands in labels remain text.
func parallelNodes(s string) []string {
	var nodes []string
	depth, start := 0, 0
	for i, ch := range s {
		switch ch {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case '&':
			if depth == 0 {
				nodes = append(nodes, s[start:i])
				start = i + 1
			}
		}
	}
	return append(nodes, s[start:])
}

type measurer struct{}

func (measurer) Measure(text string, _ displaylist.Role) (float64, float64) {
	return float64(max(3, ansi.StringWidth(text))) * 2.5, 5
}

func (s *Scene) fromFlowchart(g *flowchart.Diagram) {
	const scale = 4
	dl := flowchart.Layout(g, layoutopts.Options{Measurer: measurer{}, LayerSpacing: 24, NodeSpacing: 12})
	add := func(e element) {
		e.ID = fmt.Sprintf("rvw-%d", len(s.elements)+1)
		e.StrokeColor = "#1e3a5f"
		e.Opacity, e.StrokeWidth, e.Version = 100, 2, 1
		e.Seed, e.VersionNonce = int64(len(s.elements)+1), int64(len(s.elements)+1)
		if e.StrokeStyle == "" {
			e.StrokeStyle = "solid"
		}
		if e.BackgroundColor == "" {
			e.BackgroundColor = "transparent"
		}
		if e.Type == "text" {
			e.StrokeColor = "#182637"
			e.OriginalText = e.Text
		}
		s.elements = append(s.elements, e)
	}
	label := func(x, y float64, lines []string) {
		var width float64
		for _, line := range lines {
			width = max(width, float64(ansi.StringWidth(line))*10)
		}
		height := float64(len(lines)) * 20
		add(element{Type: "text", X: x - width/2, Y: y - height/2, Width: width, Height: height, Text: strings.Join(lines, "\n"), FontFamily: 3, FontSize: 16, LineHeight: 1.25, TextAlign: "center"})
	}
	for _, item := range dl.Items {
		switch it := item.(type) {
		case displaylist.Cluster:
			b := it.BBox
			add(element{Type: "rectangle", X: b.X * scale, Y: b.Y * scale, Width: b.W * scale, Height: b.H * scale, StrokeStyle: "dashed"})
			label((b.X+b.W/2)*scale, b.Y*scale+12, []string{it.Title})
		case displaylist.Shape:
			b := it.BBox
			e := element{Type: "rectangle", X: b.X * scale, Y: b.Y * scale, Width: b.W * scale, Height: b.H * scale, BackgroundColor: "#dbeafe", FillStyle: "solid"}
			switch it.Kind {
			case displaylist.ShapeKindDiamond:
				e.Type, e.BackgroundColor = "diamond", "#ffecb3"
			case displaylist.ShapeKindEllipse, displaylist.ShapeKindCircle, displaylist.ShapeKindDoubleCircle:
				e.Type, e.BackgroundColor = "ellipse", "#ccfbef"
			}
			add(e)
		case displaylist.Text:
			label(it.Pos.X*scale, it.Pos.Y*scale, it.Lines)
		case displaylist.Edge:
			if len(it.Points) < 2 {
				continue
			}
			e := element{Type: "line", X: it.Points[0].X * scale, Y: it.Points[0].Y * scale}
			if it.ArrowEnd != "" {
				e.Type, e.EndArrowhead = "arrow", "arrow"
			}
			if it.ArrowStart != "" {
				e.Type, e.StartArrowhead = "arrow", "arrow"
			}
			if it.LineStyle == displaylist.LineStyleDotted {
				e.StrokeStyle = "dotted"
			}
			for _, p := range it.Points {
				dx, dy := p.X*scale-e.X, p.Y*scale-e.Y
				if n := len(e.Points); n > 0 && e.Points[n-1] == (point{dx, dy}) {
					continue
				}
				e.Points = append(e.Points, point{dx, dy})
				e.Width, e.Height = max(e.Width, math.Abs(dx)), max(e.Height, math.Abs(dy))
			}
			if len(e.Points) > 1 {
				add(e)
			}
		}
	}
}
