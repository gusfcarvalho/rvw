package diagram

import (
	"math"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// outline returns canvas coordinates, including Excalidraw's local points
// and rotation about the bounding box centre.
func (e element) outline() []point {
	w, h := e.Width, e.Height
	x, y := w/2, h/2
	var ps []point
	switch e.Type {
	case "ellipse":
		for i := 0; i <= 64; i++ {
			a := float64(i) * math.Pi / 32
			ps = append(ps, point{x + x*math.Cos(a), y + y*math.Sin(a)})
		}
	case "diamond":
		ps = []point{{x, 0}, {w, y}, {x, h}, {0, y}, {x, 0}}
	case "line", "arrow", "freedraw":
		ps = append(ps, e.Points...)
	default:
		ps = []point{{0, 0}, {w, 0}, {w, h}, {0, h}, {0, 0}}
	}
	sin, cos := math.Sincos(e.Angle)
	for i, p := range ps {
		u, v := p[0]-x, p[1]-y
		ps[i] = point{e.X + x + u*cos - v*sin, e.Y + y + u*sin + v*cos}
	}
	return ps
}

// Draw scales a scene into terminal cells. Straight boxes use box drawing
// characters, curves and freehand strokes use a 2×4 dot grid per cell.
func (s *Scene) Draw(width int) []string {
	width = max(8, min(width, 180))
	left, top, right, bottom := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	paths := make([][]point, len(s.elements))
	for i, e := range s.elements {
		paths[i] = e.outline()
		for _, p := range paths[i] {
			left, top = min(left, p[0]), min(top, p[1])
			right, bottom = max(right, p[0]), max(bottom, p[1])
		}
	}
	if math.IsInf(left, 1) {
		return nil
	}
	w, h := max(right-left, 1), max(bottom-top, 1)
	scale := min(float64(width-3)/w, 76/h, 1.0/9)
	cols, rows := min(width, max(8, int(math.Round(w*scale))+3)), int(math.Round(h*scale/2))+3
	c := canvas{width: cols, height: rows, grid: make([]rune, cols*rows)}
	for i := range c.grid {
		c.grid[i] = ' '
	}
	for _, path := range paths {
		for j, p := range path {
			path[j] = point{1 + (p[0]-left)*scale, 1 + (p[1]-top)*scale/2}
		}
	}
	for i, e := range s.elements {
		ps := paths[i]
		if e.Type == "text" || len(ps) < 2 {
			continue
		}
		if (e.Type == "rectangle" || e.Type == "frame") && e.Angle == 0 {
			c.box(ps[0], ps[2])
		} else {
			for j := 1; j < len(ps); j++ {
				c.stroke(ps[j-1], ps[j])
			}
		}
	}
	for i, e := range s.elements {
		ps := paths[i]
		if len(ps) < 2 {
			continue
		}
		if e.StartArrowhead != "" {
			c.arrow(ps[0], ps[1:])
		}
		if e.EndArrowhead != "" || e.Type == "arrow" && e.StartArrowhead == "" {
			for j := len(ps) - 2; j >= 0; j-- {
				if c.arrow(ps[len(ps)-1], ps[j:j+1]) {
					break
				}
			}
		}
	}
	for _, e := range s.elements {
		if e.Text == "" {
			continue
		}
		lines := strings.Split(e.Text, "\n")
		cx := 1 + int(math.Round((e.X+e.Width/2-left)*scale))
		cy := 1 + int(math.Round((e.Y+e.Height/2-top)*scale/2))
		for j, line := range lines {
			line = strings.Map(func(r rune) rune {
				if unicode.IsControl(r) {
					return ' '
				}
				return r
			}, line)
			line = ansi.Truncate(line, cols, "…")
			x := max(0, min(cols-ansi.StringWidth(line), cx-ansi.StringWidth(line)/2))
			y := cy + j - len(lines)/2
			for _, ch := range line {
				n := ansi.StringWidth(string(ch))
				if n == 0 {
					continue
				}
				c.put(x, y, ch)
				for k := 1; k < n; k++ {
					c.put(x+k, y, 0)
				}
				x += n
			}
		}
	}
	var lines []string
	for y := range rows {
		line := string(c.grid[y*cols : (y+1)*cols])
		lines = append(lines, strings.TrimRight(strings.ReplaceAll(line, "\x00", ""), " "))
	}
	return lines[1 : len(lines)-1]
}

type canvas struct {
	width, height int
	grid          []rune
}

func (c canvas) put(x, y int, ch rune) {
	if x >= 0 && x < c.width && y >= 0 && y < c.height {
		c.grid[y*c.width+x] = ch
	}
}

func cell(p point) (int, int) { return int(math.Round(p[0])), int(math.Round(p[1])) }

func (c canvas) box(a, b point) {
	x, y := cell(a)
	u, v := cell(b)
	for i := x + 1; i < u; i++ {
		c.put(i, y, '─')
		c.put(i, v, '─')
	}
	for j := y + 1; j < v; j++ {
		c.put(x, j, '│')
		c.put(u, j, '│')
	}
	c.put(x, y, '╭')
	c.put(u, y, '╮')
	c.put(x, v, '╰')
	c.put(u, v, '╯')
}

func (c canvas) arrow(end point, path []point) bool {
	x, y := cell(end)
	for _, p := range path {
		dx, dy := end[0]-p[0], (end[1]-p[1])*2
		if math.Hypot(dx, dy) < 0.1 {
			continue
		}
		dir := int(math.Round(math.Atan2(dy, dx)*4/math.Pi)+8) % 8
		c.put(x, y, []rune("▶↘▼↙◀↖▲↗")[dir])
		return true
	}
	return false
}

func (c canvas) stroke(a, b point) {
	x, y := cell(a)
	u, v := cell(b)
	if math.Abs(a[0]-b[0]) < 1e-6 && y != v {
		for j := min(y, v) + 1; j < max(y, v); j++ {
			c.put(x, j, '│')
		}
		return
	}
	if math.Abs(a[1]-b[1]) < 1e-6 && x != u {
		for i := min(x, u) + 1; i < max(x, u); i++ {
			c.put(i, y, '─')
		}
		return
	}
	dx, dy := b[0]-a[0], b[1]-a[1]
	n := max(1, int(math.Ceil(math.Hypot(dx*2, dy*4))))
	for i := 0; i <= n; i++ {
		t := float64(i) / float64(n)
		px, py := int((a[0]+dx*t+0.5)*2), int((a[1]+dy*t+0.5)*4)
		pos := (py/4)*c.width + px/2
		if pos < 0 || pos >= len(c.grid) {
			continue
		}
		ch := c.grid[pos]
		if ch == ' ' {
			ch = 0x2800
		}
		if ch >= 0x2800 && ch <= 0x28ff {
			c.grid[pos] = ch | (1 << [4][2]uint{{0, 3}, {1, 4}, {2, 5}, {6, 7}}[py%4][px%2])
		}
	}
}
