package svgtpl

import (
	"encoding/json"
	"math"
	"testing"
)

func checkBox(t *testing.T, name string, e Element, want [4]float64) {
	t.Helper()
	for i, got := range [4]float64{e.X, e.Y, e.W, e.H} {
		if math.Abs(got-want[i]) > 1e-5 {
			t.Errorf("%s: box = %v %v %v %v, want %v", name, e.X, e.Y, e.W, e.H, want)
			return
		}
	}
}

func TestPathBox(t *testing.T) {
	for d, want := range map[string][4]float64{
		"M10 20 L60 20 L60 80 Z":      {10, 20, 50, 60},
		"M-10-20L-60-20-60-80z":       {-60, -80, 50, 60},
		"M.5.5L1.5.5 1.5 2.5":         {.5, .5, 1, 2},
		"M1e1,2E1 L+3e+1,4e1":         {10, 20, 20, 20},
		"m10 20 h50 v60 h-50 z":       {10, 20, 50, 60},
		"M10 20 H60 V80 H10 Z":        {10, 20, 50, 60},
		"M5 5 H1 9 V2 8":              {1, 2, 8, 6},
		"m10 20 50 0 0 60":            {10, 20, 50, 60},
		"M10 10 h5 z l-5 -5":          {5, 5, 10, 5},
		"M10 10 h5 v5 z m20 20 h1 v1": {10, 10, 21, 21},
		"M99 99 M10 10 L20 20":        {10, 10, 10, 10},
		// Curves: the box follows the curve, not its control points.
		"M0 0 C0 40 100 40 100 0":         {0, 0, 100, 30},
		"m10 10 c0 40 100 40 100 0":       {10, 10, 100, 30},
		"M0 0 C0 0 0 30 50 30 S100 0 0 0": {0, 0, 82.842712, 30},
		"M0 0 Q50 40 100 0":               {0, 0, 100, 20},
		"M0 0 Q50 40 100 0 T200 0":        {0, -20, 200, 40},
		"M0 0 q50 40 100 0 t100 0":        {0, -20, 200, 40},
		"M0 0 T50 50":                     {0, 0, 50, 50},
		"M0 0 S50 50 50 50":               {0, 0, 50, 50},
		// Arcs.
		"M0 10 A10 10 0 0 1 20 10": {0, 0, 20, 10},
		"M0 10 A10 10 0 0 0 20 10": {0, 10, 20, 10},
		"M0 10 a10 10 0 0120 0":    {0, 0, 20, 10},
		"M10 0 A10 10 0 1 1 0 10":  {0, 0, 20, 20},
		"M0 0 A1 1 0 0 1 20 0":     {0, -10, 20, 10},
		"M0 0 A0 5 0 0 1 20 3":     {0, 0, 20, 3},
		"M0 0 A5 5 0 0 1 0 0":      {0, 0, 0, 0},
		// A full tilted ellipse, its radii scaled up to reach: half axes √50 and √12.5.
		"M-5 -5 a2 1 45 1 0 10 10 a2 1 45 1 0-10-10z": {-5.590170, -5.590170, 11.180340, 11.180340},
		// Invalid data: everything up to the error counts.
		"M0 0 L10 10 L20 x": {0, 0, 10, 10},
		"M0 0 L10 10 # 99":  {0, 0, 10, 10},
		"M0 0 A9 9 0 2 0 1": {},
		"L10 10":            {},
		"M5 5":              {},
		"":                  {},
	} {
		checkBox(t, d, elements(t, `<svg><path d="`+d+`"/></svg>`)[0], want)
	}
}

func TestShapeBox(t *testing.T) {
	for shape, want := range map[string][4]float64{
		`<polyline points="-1-2-3-4"/>`:                                       {-3, -4, 2, 2},
		`<polygon points=".5.5 1.5,2.5 9"/>`:                                  {.5, .5, 1, 2},
		`<line x1="9" y1="5" x2="1" y2="5"/>`:                                 {1, 5, 8, 1},
		`<rect x="1px" y=".5" width="72pt" height="1in"/>`:                    {1, .5, 96, 96},
		`<rect x="1" width="50%" height="2em"/>`:                              {1, 0, 0, 0},
		`<rect x="1e999" width="5" height="5"/>`:                              {},
		`<rect x="-0" width="0.1" height="5"/>`:                               {0, 0, .1, 5},
		`<text x="10 20" y="30" font-size="10pt">abcde</text>`:                {10, 18, 40, 16},
		`<text x="50" y="9" font-size="10" text-anchor="middle">abcde</text>`: {35, 0, 30, 12},
		`<text x="9" y="9" font-size="2em" text-anchor="start"/>`:             {9, 9 - 21.6, 24, 28.8},
	} {
		checkBox(t, shape, elements(t, `<svg>`+shape+`</svg>`)[0], want)
	}
}

func TestOutlineTransforms(t *testing.T) {
	const r = `<rect x="10" y="20" width="30" height="40"/>`
	for name, tc := range map[string]struct {
		svg  string
		want [4]float64
	}{
		"group":      {`<g transform="translate(100,50)">` + r + `</g>`, [4]float64{110, 70, 30, 40}},
		"one offset": {`<g transform="translate(100)">` + r + `</g>`, [4]float64{110, 20, 30, 40}},
		"nested":     {`<g transform="translate(100 50)"><a><g transform="scale(2)">` + r + `</g></a></g>`, [4]float64{120, 90, 60, 80}},
		"list":       {`<g transform="translate(100 50), scale(2 1)">` + r + `</g>`, [4]float64{120, 70, 60, 40}},
		"mirror":     {`<g transform="scale(-1 1)">` + r + `</g>`, [4]float64{-40, 20, 30, 40}},
		"rotate":     {`<g transform="rotate(90)">` + r + `</g>`, [4]float64{-60, 10, 40, 30}},
		"rotate at":  {`<g transform="rotate(180 25 40)">` + r + `</g>`, [4]float64{10, 20, 30, 40}},
		"skewX":      {`<g transform="skewX(45)">` + r + `</g>`, [4]float64{30, 20, 70, 40}},
		"skewY":      {`<g transform="skewY(45)">` + r + `</g>`, [4]float64{10, 30, 30, 70}},
		"matrix":     {`<g transform="matrix(2 0 0 3 4 5)">` + r + `</g>`, [4]float64{24, 65, 60, 120}},
		"own":        {`<rect transform="translate(1 2)" width="3" height="4"/>`, [4]float64{1, 2, 3, 4}},
		"closed":     {`<g transform="scale(9)"/>` + r, [4]float64{10, 20, 30, 40}},
		"invalid":    {`<g transform="translate(1 2) spin(3)">` + r + `</g>`, [4]float64{10, 20, 30, 40}},
		"no parens":  {`<g transform="none">` + r + `</g>`, [4]float64{10, 20, 30, 40}},
		"empty path": {`<g transform="translate(5 5)"><path/></g>`, [4]float64{}},
		"text":       {`<g transform="scale(2)"><text transform="translate(5 9)" x="1" font-size="10">a</text></g>`, [4]float64{12, 0, 20, 24}},
	} {
		checkBox(t, name, elements(t, `<svg>`+tc.svg+`</svg>`)[0], tc.want)
	}
}

// The image stays in the group of the figure it replaces: it must get the box
// from before the transforms and the figure's own transform.
func TestFillKeepsTransforms(t *testing.T) {
	got := fill(t, `<svg><g transform="translate(100 50)"><path id="a" transform='rotate(45) scale(2)' d="M-1-2h3v4z"/></g></svg>`,
		map[string]string{"image1": "a"})
	want := `<svg><g transform="translate(100 50)"><image id="a" href="{{image1}}" x="-1" y="-2" width="3" height="4" transform="rotate(45) scale(2)" preserveAspectRatio="xMidYMid meet"/></g></svg>`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	before := elements(t, `<svg><g transform="scale(3)"><rect id="a" transform="rotate(30)" width="5" height="7"/></g></svg>`)[0]
	after := elements(t, fill(t, `<svg><g transform="scale(3)"><rect id="a" transform="rotate(30)" width="5" height="7"/></g></svg>`, map[string]string{"image1": "a"}))[0]
	checkBox(t, "outline after fill", after, [4]float64{before.X, before.Y, before.W, before.H})
}

// An infinity cannot be encoded as JSON and would break the whole response.
func TestBoxIsAlwaysFinite(t *testing.T) {
	doc, err := Analyze(`<svg><g transform="scale(1e200) scale(1e200)"><rect width="1e300" height="1"/><path d="M0 0 C1e308 -1e308 -1e308 1e308 1 1 A1e200 1e200 0 0 1 9 9"/></g></svg>`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := json.Marshal(doc.Elements); err != nil {
		t.Fatal(err)
	}
}
