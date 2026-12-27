// Package svgtpl finds the replaceable elements of an SVG template and fills
// them with {{slot}} placeholders (the editor's "map template" flow).
package svgtpl

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"example.com/logo-generator/internal/config"
)

// Element is one SVG element that can act as a replacement region. Elements
// without an id get a synthetic "auto-<ord>" id — filled into the file by
// Fill so the result is stable afterwards. Fp fingerprints the element
// (tag + normalized open tag + text) so Fill can detect a template that
// changed since the map modal scanned it — ordinals are only valid for the
// file they were scanned from.
type Element struct {
	ID   string  `json:"id"`
	Tag  string  `json:"tag"`
	Slot string  `json:"slot,omitempty"`
	Ord  int     `json:"ord"`
	Fp   string  `json:"fp,omitempty"`
	Text string  `json:"text,omitempty"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`

	span     span
	tspans   []span // the tspans that hold no other tspan, in order
	attrs    map[string]string
	fontSize string
	anchor   string
	auto     bool // ID is synthetic
}

// Analysis is what Analyze found in a template.
type Analysis struct {
	Elements []Element
	ViewBox  []string // the four viewBox values, or empty
}

var (
	tplNumRe   = regexp.MustCompile(`-?\d+\.?\d*`)
	tplXYRe    = regexp.MustCompile(`matrix\(1 0 0 1 (-?\d+\.?\d*) (-?\d+\.?\d*)\)`)
	tplTransRe = regexp.MustCompile(
		`translate\(\s*(-?\d+\.?\d*)[\s,]+(-?\d+\.?\d*)`)
	// tplAttrRe matches one attribute of an open tag. It is exact only
	// because the tag has been parsed as XML before.
	tplAttrRe = regexp.MustCompile(`\s*([^\s=]+)\s*=\s*("[^"]*"|'[^']*')`)
)

// tplFingerprint hashes an element's identity — tag + whitespace-normalized
// open tag + text content — so Fill can tell "same element" from
// "template was edited since the map modal scanned it".
func tplFingerprint(tag, openTag, text string) string {
	norm := strings.Join(strings.Fields(openTag), " ")
	norm = strings.ReplaceAll(norm, "= ", "=")
	norm = strings.ReplaceAll(norm, " =", "=")
	sum := sha256.Sum256([]byte(tag + "|" + norm + "|" + text))
	return hex.EncodeToString(sum[:])[:12]
}

// Analyze finds mappable elements and their bounding boxes. Elements without
// an id are numbered auto-<ord> by document order. Input that is not
// well-formed XML is an error.
func Analyze(svg string) (Analysis, error) {
	s, err := scan(svg)
	if err != nil {
		return Analysis{}, err
	}
	for i := range s.els {
		e := &s.els[i]
		openTag := svg[e.span.start:e.span.openEnd]
		if e.ID == "" {
			e.auto = true
			e.ID = fmt.Sprintf("auto-%d", e.Ord)
			for n := 2; s.ids[e.ID]; n++ {
				e.ID = fmt.Sprintf("auto-%d-%d", e.Ord, n)
			}
		}
		e.Fp = tplFingerprint(e.Tag, strings.TrimSuffix(openTag, ">"), e.Text)
		content := openTag
		if e.Tag == "text" {
			content = svg[e.span.start:e.span.end]
		}
		if p := config.Placeholder.FindStringSubmatch(content); p != nil {
			e.Slot = p[1]
		}
		tplBBox(e)
	}
	return Analysis{Elements: s.els, ViewBox: s.viewBox}, nil
}

// tplBBox fills e's bounding box according to its tag kind.
func tplBBox(e *Element) {
	attrs := func(name string) float64 { return atof(e.attrs[name]) }
	switch e.Tag {
	case "path", "polygon", "polyline":
		coordPairBBox(e)
	case "text":
		textBBox(e)
	case "circle":
		e.X, e.Y = attrs("cx")-attrs("r"), attrs("cy")-attrs("r")
		e.W, e.H = 2*attrs("r"), 2*attrs("r")
	case "ellipse":
		e.X, e.Y = attrs("cx")-attrs("rx"), attrs("cy")-attrs("ry")
		e.W, e.H = 2*attrs("rx"), 2*attrs("ry")
	case "line":
		e.X, e.W = min(attrs("x1"), attrs("x2")), max(math.Abs(attrs("x2")-attrs("x1")), 1)
		e.Y, e.H = min(attrs("y1"), attrs("y2")), max(math.Abs(attrs("y2")-attrs("y1")), 1)
	default:
		e.X, e.Y, e.W, e.H = attrs("x"), attrs("y"), attrs("width"), attrs("height")
	}
}

// coordPairBBox boxes a path/polygon as min/max over coordinate pairs.
func coordPairBBox(e *Element) {
	data := e.attrs["points"]
	if e.Tag == "path" {
		data = e.attrs["d"]
	}
	nums := tplNumRe.FindAllString(data, -1)
	for i := 0; i+1 < len(nums); i += 2 {
		x, y := atof(nums[i]), atof(nums[i+1])
		if e.W == 0 && e.H == 0 && i == 0 {
			e.X, e.Y = x, y
		}
		e.X, e.Y = min(e.X, x), min(e.Y, y)
		e.W, e.H = max(e.W, x), max(e.H, y)
	}
	e.W, e.H = e.W-e.X, e.H-e.Y
}

// textBBox estimates a <text> box (no renderer exists): position from
// matrix()/translate()/x y attrs, size from font-size x text length. The
// y attr is the baseline, so the box extends above it.
func textBBox(e *Element) {
	if t := tplXYRe.FindStringSubmatch(e.attrs["transform"]); t != nil {
		e.X, e.Y = atof(t[1]), atof(t[2])
	} else if t := tplTransRe.FindStringSubmatch(e.attrs["transform"]); t != nil {
		e.X, e.Y = atof(t[1]), atof(t[2])
	} else {
		e.X, e.Y = atof(e.attrs["x"]), atof(e.attrs["y"])
	}
	size := 24.0
	if n := tplNumRe.FindString(e.fontSize); n != "" {
		size = atof(n)
	}
	e.W = float64(utf8.RuneCountInString(e.Text)) * size * 0.6
	e.W = max(e.W, size)
	e.H = size * 1.2
	switch e.anchor {
	case "middle":
		e.X -= e.W / 2
	case "end":
		e.X -= e.W
	}
	e.Y -= size * 0.9
}

func atof(s string) float64 {
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

// edit replaces svg[start:end] with text.
type edit struct {
	start, end int
	text       string
}

// Fill replaces mapped elements with {{slot}} placeholders: figures become
// <image> elements sized to the element's box (image keeps its aspect ratio
// via xMidYMid meet). For <text>, see fillText.
//
// Every element is verified against fps (fingerprints from the analyze pass
// that produced the mapping) — a template that changed since mapping fails
// loudly rather than writing the placeholder into the wrong element. Filled
// elements without an id get their synthetic one written into the file, so
// the output re-analyzes deterministically.
func Fill(svg string, mapping, fps map[string]string) (string, error) {
	doc, err := Analyze(svg)
	if err != nil {
		return "", err
	}
	byID := map[string][]string{}
	for slot, id := range mapping {
		byID[id] = append(byID[id], slot)
	}
	// Ids should be unique, but files with duplicates exist. The fingerprint
	// picks the scanned one; without it the first wins.
	targets := map[string]Element{}
	for _, e := range doc.Elements {
		prev, dup := targets[e.ID]
		if byID[e.ID] != nil && (!dup || (prev.Fp != fps[e.ID] && e.Fp == fps[e.ID])) {
			targets[e.ID] = e
		}
	}
	edits := []edit{}
	for id, slots := range byID {
		e, ok := targets[id]
		if !ok {
			return "", fmt.Errorf("element id %q not found in template", id)
		}
		if want := fps[id]; want != "" && want != e.Fp {
			return "", fmt.Errorf("element %s changed since mapping — reopen map template to remap", id)
		}
		sort.Strings(slots)
		if e.Tag == "text" {
			edits = append(edits, fillText(svg, e, slots)...)
		} else {
			edits = append(edits, edit{e.span.start, e.span.end, imageTag(e, slots[0])})
		}
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var out strings.Builder
	pos := 0
	for _, ed := range edits {
		out.WriteString(svg[pos:ed.start])
		out.WriteString(ed.text)
		pos = ed.end
	}
	out.WriteString(svg[pos:])
	return out.String(), nil
}

// imageTag is the <image> that takes the place of figure e.
func imageTag(e Element, slot string) string {
	return fmt.Sprintf(`<image id="%s" href="{{%s}}" x="%v" y="%v" width="%v" height="%v" preserveAspectRatio="xMidYMid meet"/>`,
		escape(e.ID), slot, e.X, e.Y, e.W, e.H)
}

// fillText distributes slots over the tspans of a <text> in slot order, so
// styled segments keep their classes. Only tspans that hold no other tspan
// count. Spare tspans are emptied; spare slots join the last tspan. Text
// outside those tspans is not part of any segment and stays as it is. A
// <text> without tspans gets the joined placeholders as its whole content.
func fillText(svg string, e Element, slots []string) []edit {
	id := ""
	if e.auto {
		id = e.ID
	}
	openTag := svg[e.span.start:e.span.openEnd]
	if len(e.tspans) == 0 {
		return []edit{{e.span.start, e.span.end, reopen(openTag, id) + placeholders(slots) + "</text>"}}
	}
	edits := []edit{}
	if e.auto {
		edits = append(edits, edit{e.span.start, e.span.openEnd, reopen(openTag, id)})
	}
	for i, t := range e.tspans {
		mine := slots[min(i, len(slots)):min(i+1, len(slots))]
		if i == len(e.tspans)-1 {
			mine = slots[min(i, len(slots)):]
		}
		switch {
		case !t.selfClosing():
			edits = append(edits, edit{t.openEnd, t.innerEnd, placeholders(mine)})
		case len(mine) > 0:
			edits = append(edits, edit{t.start, t.end, reopen(svg[t.start:t.end], "") + placeholders(mine) + "</tspan>"})
		}
	}
	return edits
}

func placeholders(slots []string) string {
	out := ""
	for _, s := range slots {
		out += "{{" + s + "}}"
	}
	return out
}

// reopen turns an open or self-closing tag into an open tag and, when id is
// not empty, adds it in place of an empty id attribute.
func reopen(tag, id string) string {
	if t, ok := strings.CutSuffix(tag, "/>"); ok {
		tag = strings.TrimRight(t, " \t\r\n") + ">"
	}
	if id == "" {
		return tag
	}
	tag = tplAttrRe.ReplaceAllStringFunc(tag, func(a string) string {
		if tplAttrRe.FindStringSubmatch(a)[1] == "id" {
			return ""
		}
		return a
	})
	return strings.TrimSuffix(tag, ">") + ` id="` + escape(id) + `">`
}

// escape makes s safe inside a double-quoted attribute.
func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s)) // strings.Builder never fails
	return b.String()
}

// ValidateMapping rejects mappings that name an unknown slot.
func ValidateMapping(mapping map[string]string) error {
	for slot := range mapping {
		if !config.ValidTextSlot(slot) && !config.ValidImageSlot(slot) {
			return fmt.Errorf("invalid slot %q", slot)
		}
	}
	return nil
}
