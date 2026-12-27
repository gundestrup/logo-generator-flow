package svgtpl

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

type point struct{ x, y float64 }

// box is an axis-aligned bounding box. The zero value is empty.
type box struct {
	min, max point
	some     bool
}

func (b *box) add(ps ...point) {
	for _, p := range ps {
		if !b.some {
			b.min, b.max, b.some = p, p, true
			continue
		}
		b.min = point{min(b.min.x, p.x), min(b.min.y, p.y)}
		b.max = point{max(b.max.x, p.x), max(b.max.y, p.y)}
	}
}

func rect(x, y, w, h float64) box {
	return box{point{x, y}, point{x + w, y + h}, true}
}

// xywh returns position and size, free of float noise. A box that overflowed
// becomes zero: JSON cannot carry an infinity.
func (b box) xywh() (x, y, w, h float64) {
	v := [4]float64{b.min.x, b.min.y, b.max.x - b.min.x, b.max.y - b.min.y}
	for i := range v {
		if math.IsInf(v[i], 0) || math.IsNaN(v[i]) {
			return 0, 0, 0, 0
		}
		if r := math.Round(v[i]*1e6) / 1e6; !math.IsInf(r, 0) {
			v[i] = r + 0 // turns -0 into 0
		}
	}
	return v[0], v[1], v[2], v[3]
}

// matrix is an SVG transform [a b c d e f].
type matrix [6]float64

var identity = matrix{1, 0, 0, 1, 0, 0}

func (m matrix) mul(n matrix) matrix {
	return matrix{
		m[0]*n[0] + m[2]*n[1], m[1]*n[0] + m[3]*n[1],
		m[0]*n[2] + m[2]*n[3], m[1]*n[2] + m[3]*n[3],
		m[0]*n[4] + m[2]*n[5] + m[4], m[1]*n[4] + m[3]*n[5] + m[5],
	}
}

func (m matrix) apply(p point) point {
	return point{m[0]*p.x + m[2]*p.y + m[4], m[1]*p.x + m[3]*p.y + m[5]}
}

// outline boxes b after the transform. Under rotation or skew that is the box
// around the transformed corners.
func (m matrix) outline(b box) box {
	if !b.some {
		return b
	}
	var out box
	out.add(m.apply(b.min), m.apply(point{b.max.x, b.min.y}), m.apply(b.max), m.apply(point{b.min.x, b.max.y}))
	return out
}

var transformRe = regexp.MustCompile(`^[\s,]*([a-zA-Z]+)\s*\(([^()]*)\)`)

// parseTransform reads a transform attribute. An invalid one counts as no
// transform.
func parseTransform(s string) matrix {
	m := identity
	for strings.Trim(s, " \t\r\n,") != "" {
		f := transformRe.FindStringSubmatch(s)
		if f == nil {
			return identity
		}
		s = s[len(f[0]):]
		n, ok := transformFunc(f[1], numbers(f[2]))
		if !ok {
			return identity
		}
		m = m.mul(n)
	}
	return m
}

func transformFunc(name string, a []float64) (matrix, bool) {
	rad := func(deg float64) float64 { return deg * math.Pi / 180 }
	switch n := len(a); {
	case name == "matrix" && n == 6:
		return matrix(a), true
	case name == "translate" && n == 1:
		return matrix{1, 0, 0, 1, a[0], 0}, true
	case name == "translate" && n == 2:
		return matrix{1, 0, 0, 1, a[0], a[1]}, true
	case name == "scale" && n == 1:
		return matrix{a[0], 0, 0, a[0], 0, 0}, true
	case name == "scale" && n == 2:
		return matrix{a[0], 0, 0, a[1], 0, 0}, true
	case name == "rotate" && n == 1:
		sin, cos := math.Sincos(rad(a[0]))
		return matrix{cos, sin, -sin, cos, 0, 0}, true
	case name == "rotate" && n == 3:
		sin, cos := math.Sincos(rad(a[0]))
		return matrix{1, 0, 0, 1, a[1], a[2]}.mul(matrix{cos, sin, -sin, cos, 0, 0}).mul(matrix{1, 0, 0, 1, -a[1], -a[2]}), true
	case name == "skewX" && n == 1:
		return matrix{1, 0, math.Tan(rad(a[0])), 1, 0, 0}, true
	case name == "skewY" && n == 1:
		return matrix{1, math.Tan(rad(a[0])), 0, 1, 0, 0}, true
	}
	return identity, false
}

// numRe matches one number of the SVG grammar: "-1.5.5" is -1.5 and .5.
var numRe = regexp.MustCompile(`^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?`)

// lexer reads the compact number syntax of path data and point lists.
type lexer struct{ s string }

func (l *lexer) skip() { l.s = strings.TrimLeft(l.s, " \t\r\n\f,") }

func (l *lexer) number() (float64, bool) {
	l.skip()
	t := numRe.FindString(l.s)
	v, err := strconv.ParseFloat(t, 64)
	if err != nil {
		return 0, false
	}
	l.s = l.s[len(t):]
	return v, true
}

// flag reads an arc flag, which needs no separator after it: "a1 1 0 01.5.5".
func (l *lexer) flag() (float64, bool) {
	l.skip()
	if l.s == "" || (l.s[0] != '0' && l.s[0] != '1') {
		return 0, false
	}
	v := float64(l.s[0] - '0')
	l.s = l.s[1:]
	return v, true
}

// numbers reads numbers up to the first thing that is not one.
func numbers(s string) []float64 {
	l, out := lexer{s}, []float64{}
	for {
		v, ok := l.number()
		if !ok {
			return out
		}
		out = append(out, v)
	}
}

// unitPx is the size of the absolute CSS units in pixels. Relative units and
// percentages need context that is not tracked; they count as missing.
var unitPx = map[string]float64{
	"": 1, "px": 1, "pt": 96. / 72, "pc": 16, "mm": 96 / 25.4, "cm": 96 / 2.54, "in": 96,
}

var lengthRe = regexp.MustCompile(`^\s*([+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?)([a-zA-Z%]*)`)

// length reads a length, the first one if s is a list, or returns 0.
func length(s string) float64 {
	m := lengthRe.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	v, _ := strconv.ParseFloat(m[1], 64) // out of range gives an infinity; see xywh
	return v * unitPx[strings.ToLower(m[2])]
}

// localBox is the bounding box of e in its own coordinates, before any
// transform. Strokes are not included.
func (e *Element) localBox() box {
	at := func(name string) float64 { return length(e.attrs[name]) }
	switch e.Tag {
	case "path":
		return pathBox(e.attrs["d"])
	case "polygon", "polyline":
		var b box
		n := numbers(e.attrs["points"])
		for i := 0; i+1 < len(n); i += 2 {
			b.add(point{n[i], n[i+1]})
		}
		return b
	case "text":
		return e.textBox()
	case "circle":
		return rect(at("cx")-at("r"), at("cy")-at("r"), 2*at("r"), 2*at("r"))
	case "ellipse":
		return rect(at("cx")-at("rx"), at("cy")-at("ry"), 2*at("rx"), 2*at("ry"))
	case "line":
		// At least 1 wide and high, so an image can take its place.
		return rect(min(at("x1"), at("x2")), min(at("y1"), at("y2")),
			max(math.Abs(at("x2")-at("x1")), 1), max(math.Abs(at("y2")-at("y1")), 1))
	}
	return rect(at("x"), at("y"), at("width"), at("height"))
}

// textBox estimates a <text> box, because no renderer is available: the size
// comes from font-size and text length. y is the baseline, so the box extends
// above it.
func (e *Element) textBox() box {
	size := length(e.fontSize)
	if size <= 0 {
		size = 24
	}
	x, y := length(e.attrs["x"]), length(e.attrs["y"])
	w := max(float64(utf8.RuneCountInString(e.Text))*size*0.6, size)
	switch e.anchor {
	case "middle":
		x -= w / 2
	case "end":
		x -= w
	}
	return rect(x, y-size*0.9, w, size*1.2)
}

// pathArgs is the number of arguments per path command.
var pathArgs = map[byte]int{'M': 2, 'L': 2, 'H': 1, 'V': 1, 'C': 6, 'S': 4, 'Q': 4, 'T': 2, 'A': 7, 'Z': 0}

// pathBox is the exact bounding box of path data. Like a renderer, it uses
// everything up to the first error.
func pathBox(d string) box {
	var p pen
	l := lexer{d}
	for {
		l.skip()
		if l.s == "" {
			return p.box
		}
		letter := l.s[0]
		cmd := letter &^ 0x20
		if _, ok := pathArgs[cmd]; !ok || (p.prev == 0 && cmd != 'M') {
			return p.box
		}
		l.s = l.s[1:]
		a, ok := l.args(cmd)
		if !ok {
			return p.box
		}
		p.draw(cmd, letter != cmd, a)
		if cmd == 'M' {
			p.start = p.cur
			cmd = 'L' // further pairs are lines
		}
		// More argument sets repeat the command.
		for pathArgs[cmd] > 0 {
			if a, ok = l.args(cmd); !ok {
				break
			}
			p.draw(cmd, letter&0x20 != 0, a)
		}
	}
}

// args reads one set of arguments for cmd, or nothing if it is incomplete.
func (l *lexer) args(cmd byte) (a [7]float64, ok bool) {
	rest := l.s
	for i := range pathArgs[cmd] {
		if cmd == 'A' && (i == 3 || i == 4) {
			a[i], ok = l.flag()
		} else {
			a[i], ok = l.number()
		}
		if !ok {
			l.s = rest
			return a, false
		}
	}
	return a, true
}

// pen follows path commands and boxes what they draw.
type pen struct {
	box        box
	cur, start point
	ctrl       point // last control point, for S and T
	prev       byte  // previous command, upper case; 0 before the first
}

// draw runs one upper-case command with one set of arguments.
func (p *pen) draw(cmd byte, relative bool, a [7]float64) {
	var o point
	if relative {
		o = p.cur
	}
	at := func(i int) point { return point{o.x + a[i], o.y + a[i+1]} }
	from := p.cur
	switch cmd {
	case 'M':
		p.cur = at(0)
	case 'Z':
		p.lineTo(p.start)
	case 'L':
		p.lineTo(at(0))
	case 'H':
		p.lineTo(point{o.x + a[0], from.y})
	case 'V':
		p.lineTo(point{from.x, o.y + a[0]})
	case 'C':
		p.cubicTo(at(0), at(2), at(4))
	case 'S':
		p.cubicTo(p.mirror('C', 'S'), at(0), at(2))
	case 'Q':
		p.quadTo(at(0), at(2))
	case 'T':
		p.quadTo(p.mirror('Q', 'T'), at(0))
	case 'A':
		p.cur = at(5)
		p.box.addArc(from, a[0], a[1], a[2], a[3] == 1, a[4] == 1, p.cur)
	}
	p.prev = cmd
}

// mirror reflects the last control point if the previous command was one of
// the given kinds; otherwise the control point is the current point.
func (p *pen) mirror(kind, smooth byte) point {
	if p.prev != kind && p.prev != smooth {
		return p.cur
	}
	return point{2*p.cur.x - p.ctrl.x, 2*p.cur.y - p.ctrl.y}
}

func (p *pen) lineTo(to point) {
	p.box.add(p.cur, to)
	p.cur = to
}

func (p *pen) cubicTo(c1, c2, to point) {
	p.box.addCubic(p.cur, c1, c2, to)
	p.ctrl, p.cur = c2, to
}

// quadTo adds a quadratic curve as the same curve in cubic form.
func (p *pen) quadTo(c, to point) {
	p.box.addCubic(p.cur, lerp(p.cur, c, 2./3), lerp(to, c, 2./3), to)
	p.ctrl, p.cur = c, to
}

func lerp(p, q point, t float64) point {
	return point{p.x + (q.x-p.x)*t, p.y + (q.y-p.y)*t}
}

// addCubic adds a cubic curve: its ends and the points where it turns.
func (b *box) addCubic(p0, p1, p2, p3 point) {
	b.add(p0, p3)
	turn := func(a, c, d, e float64) {
		// Derivative / 3: qa t² + qb t + qc.
		qa, qb, qc := e-a+3*(c-d), 2*(a-2*c+d), c-a
		ts := []float64{-qc / qb}
		if math.Abs(qa) > 1e-12 {
			root := math.Sqrt(qb*qb - 4*qa*qc) // NaN when it never turns
			ts = []float64{(-qb + root) / (2 * qa), (-qb - root) / (2 * qa)}
		}
		for _, t := range ts {
			if t > 0 && t < 1 {
				b.add(lerp(lerp(lerp(p0, p1, t), lerp(p1, p2, t), t), lerp(lerp(p1, p2, t), lerp(p2, p3, t), t), t))
			}
		}
	}
	turn(p0.x, p1.x, p2.x, p3.x)
	turn(p0.y, p1.y, p2.y, p3.y)
}

// addArc adds an elliptical arc: its ends and the extremes of the ellipse
// that lie on it. The conversion to a center is SVG 1.1 appendix F.6.
func (b *box) addArc(p0 point, rx, ry, deg float64, large, sweep bool, p1 point) {
	b.add(p0, p1)
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 || p0 == p1 {
		return
	}
	sin, cos := math.Sincos(deg * math.Pi / 180)
	dx, dy := (p0.x-p1.x)/2, (p0.y-p1.y)/2
	x, y := cos*dx+sin*dy, cos*dy-sin*dx
	if l := x*x/(rx*rx) + y*y/(ry*ry); l > 1 {
		rx, ry = rx*math.Sqrt(l), ry*math.Sqrt(l)
	}
	d := x*x*ry*ry + y*y*rx*rx
	k := math.Sqrt(max(rx*rx*ry*ry-d, 0) / d)
	if large == sweep {
		k = -k
	}
	cx, cy := k*rx*y/ry, -k*ry*x/rx
	center := point{cos*cx - sin*cy + (p0.x+p1.x)/2, sin*cx + cos*cy + (p0.y+p1.y)/2}
	from := math.Atan2((y-cy)/ry, (x-cx)/rx)
	to := math.Atan2((-y-cy)/ry, (-x-cx)/rx)
	if !sweep {
		from, to = to, from
	}
	turn := func(a float64) float64 { return math.Mod(math.Mod(a, 2*math.Pi)+2*math.Pi, 2*math.Pi) }
	atX, atY := math.Atan2(-ry*sin, rx*cos), math.Atan2(ry*cos, rx*sin)
	for _, a := range []float64{atX, atX + math.Pi, atY, atY + math.Pi} {
		if turn(a-from) < turn(to-from) {
			s, c := math.Sincos(a)
			b.add(point{center.x + rx*cos*c - ry*sin*s, center.y + rx*sin*c + ry*cos*s})
		}
	}
}
