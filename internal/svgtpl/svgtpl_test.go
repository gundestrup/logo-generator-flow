package svgtpl

import (
	"strings"
	"testing"
)

func TestAnalyzeTemplate(t *testing.T) {
	svg := `<svg><g><path id="Box" d="M10 20 L60 20 C65 20 70 25 70 30 L70 80 L10 80 Z"/><text id="Lbl" transform="matrix(1 0 0 1 100 200)"><tspan>x</tspan></text><path d="M0 0"/></g></svg>`
	els := elements(t, svg)
	if len(els) != 3 {
		t.Fatalf("elements = %+v", els)
	}
	if els[0].ID != "Box" || els[0].X != 10 || els[0].Y != 20 || els[0].W != 60 || els[0].H != 60 {
		t.Fatalf("box = %+v", els[0])
	}
	if els[2].ID != "auto-2" || els[2].Ord != 2 || els[2].Fp == "" {
		t.Fatalf("auto element = %+v", els[2])
	}
	got := els[1]
	near := func(a, b float64) bool { d := a - b; return d > -0.01 && d < 0.01 }
	if got.ID != "Lbl" || got.Tag != "text" ||
		!near(got.X, 100) || !near(got.Y, 200-24*0.9) ||
		!near(got.W, 24) || !near(got.H, 28.8) {
		t.Fatalf("text = %+v", got)
	}
}

func TestTemplateFill(t *testing.T) {
	svg := `<svg><path id="Box" d="M10 20 L70 20 L70 80 L10 80 Z" class="c"/><text id="Lbl"><tspan class="a">one</tspan><tspan class="b">two</tspan><tspan class="c">three</tspan></text></svg>`
	out, err := Fill(svg, map[string]string{"image1": "Box", "text1": "Lbl", "text2": "Lbl"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := `<image id="Box" href="{{image1}}" x="10" y="20" width="60" height="60" preserveAspectRatio="xMidYMid meet"/>`
	if !strings.Contains(out, want) {
		t.Fatalf("missing image: %s", out)
	}
	if !strings.Contains(out, `<tspan class="a">{{text1}}</tspan>`) ||
		!strings.Contains(out, `<tspan class="b">{{text2}}</tspan>`) ||
		!strings.Contains(out, `<tspan class="c"></tspan>`) {
		t.Fatalf("tspans: %s", out)
	}
	if _, err := Fill(svg, map[string]string{"image1": "Nope"}, nil); err == nil {
		t.Fatal("expected missing-id error")
	}
}

func TestTemplateFillAuto(t *testing.T) {
	svg := `<svg><rect x="1" y="2" width="30" height="40" fill="#000"/><text x="10" y="50"><tspan class="a">one</tspan><tspan class="b">two</tspan></text><text x="10" y="90">plain</text></svg>`
	els := elements(t, svg)
	fps := map[string]string{}
	for _, e := range els {
		fps[e.ID] = e.Fp
	}
	if len(els) != 3 || els[0].ID != "auto-0" || els[1].ID != "auto-1" || els[2].ID != "auto-2" {
		t.Fatalf("elements = %+v", els)
	}
	if els[0].X != 1 || els[0].W != 30 || els[1].Tag != "text" || els[2].Text != "plain" {
		t.Fatalf("elements = %+v", els)
	}
	out, err := Fill(svg, map[string]string{
		"image1": "auto-0", "text1": "auto-1", "text2": "auto-1", "text3": "auto-2"}, fps)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<image id="auto-0" href="{{image1}}"`,
		`<text x="10" y="50" id="auto-1">`,
		`<tspan class="a">{{text1}}</tspan>`,
		`<tspan class="b">{{text2}}</tspan>`,
		` id="auto-2">{{text3}}</text>`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	// Re-analysis of the filled file sees real ids + slots — no autos left.
	els2 := elements(t, out)
	for _, e := range els2 {
		if strings.HasPrefix(e.ID, "auto-") && e.Fp != els[e.Ord].Fp && e.Slot == "" {
			t.Fatalf("unexpected auto remnant %+v", e)
		}
	}
	// Stale fingerprint → remap-needed error.
	bad := map[string]string{"auto-0": "deadbeef"}
	if _, err := Fill(svg, map[string]string{"image1": "auto-0"}, bad); err == nil ||
		!strings.Contains(err.Error(), "changed since mapping") {
		t.Fatalf("expected remap-needed error, got %v", err)
	}
}

func TestTemplateFillShapes(t *testing.T) {
	svg := `<svg><circle cx="760" cy="600" r="120" stroke="#fff" stroke-width="14"/><polygon points="0,0 10,0 10,20"/><line x1="1" y1="1" x2="50" y2="1"/></svg>`
	els := elements(t, svg)
	if len(els) != 3 {
		t.Fatalf("elements = %+v", els)
	}
	// circle bbox must come from cx/cy/r — not x/y/width (stroke-width must
	// not leak in as width).
	if els[0].X != 640 || els[0].Y != 480 || els[0].W != 240 || els[0].H != 240 {
		t.Fatalf("circle = %+v", els[0])
	}
	if els[1].X != 0 || els[1].Y != 0 || els[1].W != 10 || els[1].H != 20 {
		t.Fatalf("polygon = %+v", els[1])
	}
	if els[2].X != 1 || els[2].Y != 1 || els[2].W != 49 {
		t.Fatalf("line = %+v", els[2])
	}
}

// realWorldTemplate mimics what design tools actually emit: a <style> block,
// defs, comments, <g> nesting, multi-line open tags, paired (non-self-closing)
// elements, data-* attributes, entities — every historical analyzer bug at once.
const realWorldTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 800 700" width="800" height="700">
  <!-- comment with <text>fake</text> inside -->
  <style>.cls { fill: #fff; }</style>
  <defs><linearGradient id="grad"><stop offset="0"/></linearGradient></defs>
  <g id="layer1" data-name="Layer 1">
    <rect id="Frame" x="10" y="10" width="200" height="100" rx="4"/>
    <circle cx="300" cy="60" r="40" fill="#a00"/>
    <ellipse cx="450" cy="60" rx="50" ry="30"/>
    <polygon points="10,200 60,220 30,260"/>
    <line x1="500" y1="50" x2="600" y2="90"/>
    <path
      d="M100 300
         L200 300 L200 400 Z"/>
    <rect data-id="not-an-id" x="500" y="300" width="40" height="40"/>
    <rect id="Pair" x="600" y="300" width="30" height="30"></rect>
    <image id="Logo" x="10" y="500" width="60" height="60" href="data:image/png;base64,AA=="/>
    <text id="Title" x="100" y="450" font-size="24">Title</text>
    <text x="50" y="550"
          font-size="12">
      Multi
      <tspan class="cls">line</tspan>
    </text>
    <text x="50" y="580" class="cls">plain&amp;text</text>
  </g>
</svg>`

func TestAnalyzeRealWorld(t *testing.T) {
	els := elements(t, realWorldTemplate)
	byID := map[string]Element{}
	for _, e := range els {
		byID[e.ID] = e
	}
	// id'd elements keep their ids; defs/gradient/comment-innards are skipped.
	for _, id := range []string{"Frame", "Pair", "Logo", "Title"} {
		if _, ok := byID[id]; !ok {
			t.Fatalf("missing %s: %v", id, keys(byID))
		}
	}
	if _, ok := byID["grad"]; ok {
		t.Fatal("linearGradient inside <defs> must not be an element")
	}
	if _, ok := byID["layer1"]; ok {
		t.Fatal("<g> groups are not elements")
	}
	if _, ok := byID["not-an-id"]; ok {
		t.Fatal("data-id= must not be treated as an element id")
	}
	// ellipse bbox comes from cx/cy/rx/ry.
	if e := byID["auto-2"]; e.Tag != "ellipse" || e.X != 400 || e.Y != 30 || e.W != 100 || e.H != 60 {
		t.Fatalf("ellipse = %+v", e)
	}
	// multi-line <text> is found, whitespace normalized, font-size read.
	multi, ok := byID["auto-10"]
	if !ok || multi.Tag != "text" || multi.Text != "Multi line" {
		t.Fatalf("multi-line text = %+v", multi)
	}
	// entity text: &amp; decodes to one character.
	if e := byID["auto-11"]; e.Tag != "text" || e.Text != "plain&text" {
		t.Fatalf("entity text = %+v", e)
	}
}

// elements analyzes a template that must parse.
func elements(t *testing.T, svg string) []Element {
	t.Helper()
	doc, err := Analyze(svg)
	if err != nil {
		t.Fatal(err)
	}
	return doc.Elements
}

func keys(m map[string]Element) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestAnalyzeCRLF(t *testing.T) {
	crlf := strings.ReplaceAll(realWorldTemplate, "\n", "\r\n")
	els := elements(t, crlf)
	if len(els) != len(elements(t, realWorldTemplate)) {
		t.Fatalf("CRLF file: %d elements vs LF", len(els))
	}
}

func TestFpStableAcrossReformat(t *testing.T) {
	// Whitespace-only edits must not invalidate a mapping fingerprint.
	reformatted := strings.ReplaceAll(realWorldTemplate, `x="10" y="10"`, "x=\n        \"10\"\n        y=\"10\"")
	reformatted = strings.ReplaceAll(reformatted, "Multi", "Multi")
	a, b := elements(t, realWorldTemplate), elements(t, reformatted)
	if len(a) != len(b) || a[0].Fp != b[0].Fp {
		t.Fatalf("fp drifted on reformat: %q vs %q", a[0].Fp, b[0].Fp)
	}
}

func TestFillRealWorldPairedTag(t *testing.T) {
	els := elements(t, realWorldTemplate)
	fps := map[string]string{}
	for _, e := range els {
		fps[e.ID] = e.Fp
	}
	out, err := Fill(realWorldTemplate, map[string]string{
		"image1": "Pair",    // paired <rect></rect> — must swallow the close tag
		"text1":  "auto-10", // multi-line text, auto id
	}, fps)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `<image id="Pair" href="{{image1}}"`) {
		t.Fatalf("paired tag fill:\n%s", out)
	}
	if strings.Contains(out, `</rect>`) {
		t.Fatalf("close tag survived:\n%s", out)
	}
	if !strings.Contains(out, `id="auto-10"`) || !strings.Contains(out, `{{text1}}`) {
		t.Fatalf("auto text fill:\n%s", out)
	}
}

func TestTemplateFillValidate(t *testing.T) {
	if err := ValidateMapping(map[string]string{"image1": "a", "text6": "b"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"image7", "text0", "foo", "Image1"} {
		if ValidateMapping(map[string]string{bad: "x"}) == nil {
			t.Fatalf("slot %q should be rejected", bad)
		}
	}
}
