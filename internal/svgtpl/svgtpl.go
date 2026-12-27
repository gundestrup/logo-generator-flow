// Package svgtpl finds the replaceable elements of an SVG template and fills
// them with {{slot}} placeholders (the editor's "map template" flow).
package svgtpl

import (
	"crypto/sha256"
	"encoding/hex"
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

	// Loc/Inner index into the scanned document — only used to splice
	// auto-* elements during Fill; never serialized.
	Loc   [2]int `json:"-"`
	Inner [2]int `json:"-"`
}

var (
	tplElemRe   = regexp.MustCompile(`(?s)<(path|rect|image|circle|ellipse|polygon|line)\b[^>]*>|<text\b[^>]*>(.*?)</text>`)
	tplIDRe     = regexp.MustCompile(`\sid="([^"]+)"`)
	tplPointsRe = regexp.MustCompile(`\spoints="([^"]*)"`)
	tplDRe      = regexp.MustCompile(`\bd="([^"]*)"`)
	tplNumRe    = regexp.MustCompile(`-?\d+\.?\d*`)
	// Attr names are preceded by whitespace so stroke-width= cannot alias
	// width= (a `-` is not a word boundary we want to match on).
	tplAttrRe  = regexp.MustCompile(`\s(x|y|cx|cy|r|rx|ry|x1|y1|x2|y2|width|height)="(-?\d+\.?\d*)"`)
	tplXYRe    = regexp.MustCompile(`matrix\(1 0 0 1 (-?\d+\.?\d*) (-?\d+\.?\d*)\)`)
	tplTransRe = regexp.MustCompile(
		`translate\(\s*(-?\d+\.?\d*)[\s,]+(-?\d+\.?\d*)`)
	tplFontSizeRe = regexp.MustCompile(`\bfont-size\s*[:=]\s*"?(-?\d+\.?\d*)`)
	tplAnchorRe   = regexp.MustCompile(`\btext-anchor="(middle|end)"`)
	// Comments, <style> and <defs> are blanked (length-preserving) before
	// scanning so markup inside them can't register as mappable elements —
	// offsets stay valid for splicing into the original document.
	tplSkipRe  = regexp.MustCompile(`(?s)<!--.*?-->|<style\b[^>]*>.*?</style>|<defs\b[^>]*>.*?</defs>`)
	tplInnerRe = regexp.MustCompile(`<[^>]*>`)
	tplEntRe   = regexp.MustCompile(`&[#a-zA-Z0-9]+;`)
	tplVBRe    = regexp.MustCompile(`viewBox="(-?[\d.]+)[ ,]+(-?[\d.]+)[ ,]+([\d.]+)[ ,]+([\d.]+)"`)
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

// Analyze finds mappable elements and their bounding boxes. Elements
// without an id are numbered auto-<ord> by document order. For <path> and
// <polygon> the box is min/max over coordinate pairs — exact for absolute
// outlines like the figure boxes, approximate otherwise.
func Analyze(svg string) []Element {
	svg = tplSkipRe.ReplaceAllStringFunc(svg, func(m string) string {
		return strings.Repeat(" ", len(m))
	})
	els := []Element{}
	for i, m := range tplElemRe.FindAllStringSubmatchIndex(svg, -1) {
		match := svg[m[0]:m[1]]
		e := Element{Ord: i, Loc: [2]int{m[0], m[1]}}
		if m[2] >= 0 {
			e.Tag = svg[m[2]:m[3]]
		} else {
			e.Tag = "text"
			e.Inner = [2]int{m[4], m[5]}
		}
		openTag := match
		if j := strings.IndexByte(openTag, '>'); j >= 0 {
			openTag = openTag[:j]
		}
		if idm := tplIDRe.FindStringSubmatch(openTag); idm != nil {
			e.ID = idm[1]
		} else {
			e.ID = fmt.Sprintf("auto-%d", e.Ord)
		}
		if e.Tag == "text" {
			e.Text = tplTextLabel(svg[e.Inner[0]:e.Inner[1]])
		}
		e.Fp = tplFingerprint(e.Tag, openTag, e.Text)
		if p := config.Placeholder.FindStringSubmatch(match); p != nil {
			e.Slot = p[1]
		}
		tplBBox(&e, match, openTag)
		els = append(els, e)
	}
	return els
}

// tplTextLabel extracts a short human-readable label from a <text>
// element's inner markup for the map-template list.
func tplTextLabel(inner string) string {
	inner = tplEntRe.ReplaceAllString(tplInnerRe.ReplaceAllString(inner, ""), "x")
	s := strings.Join(strings.Fields(inner), " ")
	if utf8.RuneCountInString(s) > 40 {
		s = string([]rune(s)[:40])
	}
	return s
}

// tplBBox fills e's bounding box according to its tag kind.
func tplBBox(e *Element, match, openTag string) {
	switch e.Tag {
	case "path", "polygon":
		coordPairBBox(e, match)
	case "text":
		textBBox(e, match, openTag)
	case "circle":
		attrs := tplAttrs(match)
		e.X, e.Y = attrs["cx"]-attrs["r"], attrs["cy"]-attrs["r"]
		e.W, e.H = 2*attrs["r"], 2*attrs["r"]
	case "ellipse":
		attrs := tplAttrs(match)
		e.X, e.Y = attrs["cx"]-attrs["rx"], attrs["cy"]-attrs["ry"]
		e.W, e.H = 2*attrs["rx"], 2*attrs["ry"]
	case "line":
		attrs := tplAttrs(match)
		e.X, e.W = min(attrs["x1"], attrs["x2"]), max(math.Abs(attrs["x2"]-attrs["x1"]), 1)
		e.Y, e.H = min(attrs["y1"], attrs["y2"]), max(math.Abs(attrs["y2"]-attrs["y1"]), 1)
	default:
		attrs := tplAttrs(match)
		e.X, e.Y, e.W, e.H = attrs["x"], attrs["y"], attrs["width"], attrs["height"]
	}
}

// coordPairBBox boxes a path/polygon as min/max over coordinate pairs.
func coordPairBBox(e *Element, match string) {
	var nums []string
	if e.Tag == "polygon" {
		if pm := tplPointsRe.FindStringSubmatch(match); pm != nil {
			nums = tplNumRe.FindAllString(pm[1], -1)
		}
	} else if dm := tplDRe.FindStringSubmatch(match); dm != nil {
		nums = tplNumRe.FindAllString(dm[1], -1)
	}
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
func textBBox(e *Element, match, openTag string) {
	if t := tplXYRe.FindStringSubmatch(match); t != nil {
		e.X, e.Y = atof(t[1]), atof(t[2])
	} else if t := tplTransRe.FindStringSubmatch(match); t != nil {
		e.X, e.Y = atof(t[1]), atof(t[2])
	} else {
		attrs := tplAttrs(openTag)
		e.X, e.Y = attrs["x"], attrs["y"]
	}
	size := 24.0
	if fs := tplFontSizeRe.FindStringSubmatch(match); fs != nil {
		size = atof(fs[1])
	}
	e.W = float64(utf8.RuneCountInString(e.Text)) * size * 0.6
	e.W = max(e.W, size)
	e.H = size * 1.2
	if a := tplAnchorRe.FindStringSubmatch(match); a != nil {
		if a[1] == "middle" {
			e.X -= e.W / 2
		} else {
			e.X -= e.W
		}
	}
	e.Y -= size * 0.9
}

func tplAttrs(tag string) map[string]float64 {
	attrs := map[string]float64{}
	for _, a := range tplAttrRe.FindAllStringSubmatch(tag, -1) {
		attrs[a[1]] = atof(a[2])
	}
	return attrs
}

func atof(s string) float64 {
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

// Fill replaces mapped elements with {{slot}} placeholders: figures
// become <image> elements sized to the element's box (image keeps its aspect
// ratio via xMidYMid meet). For <text>, multiple slots mapped to one id are
// distributed across its tspans in slot order (extra tspans are emptied) so
// styled segments keep their classes.
//
// Elements addressed by a synthetic auto-<ord> id are located by their
// document-order ordinal and verified against fps (fingerprint from the
// analyze pass that produced the mapping) — a template that changed since
// mapping fails loudly rather than writing the placeholder into the wrong
// element. Filled elements get a real id="auto-N" injected, so the output
// re-analyzes deterministically.
func Fill(svg string, mapping, fps map[string]string) (string, error) {
	byID := map[string][]string{}
	for slot, id := range mapping {
		byID[id] = append(byID[id], slot)
	}
	targets := []Element{}
	seen := map[string]bool{}
	for _, e := range Analyze(svg) {
		if _, ok := byID[e.ID]; !ok || seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		if want := fps[e.ID]; want != "" && want != e.Fp {
			return "", fmt.Errorf("element %s changed since mapping — reopen map template to remap", e.ID)
		}
		targets = append(targets, e)
	}
	for id := range byID {
		if !seen[id] {
			return "", fmt.Errorf("element id %q not found in template", id)
		}
	}
	// Splice right-to-left so earlier offsets stay valid.
	sort.Slice(targets, func(i, j int) bool { return targets[i].Loc[0] > targets[j].Loc[0] })
	for _, e := range targets {
		slots := byID[e.ID]
		sort.Strings(slots)
		if e.Tag == "text" {
			if strings.HasPrefix(e.ID, "auto-") {
				openTag := svg[e.Loc[0]:e.Loc[1]]
				openTag = openTag[:strings.IndexByte(openTag, '>')] + ` id="` + e.ID + `">`
				svg = svg[:e.Loc[0]] + openTag + fillTextInner(svg[e.Inner[0]:e.Inner[1]], slots) + "</text>" + svg[e.Loc[1]:]
			} else {
				svg = svg[:e.Inner[0]] + fillTextInner(svg[e.Inner[0]:e.Inner[1]], slots) + svg[e.Inner[1]:]
			}
			continue
		}
		img := fmt.Sprintf(`<image id="%s" href="{{%s}}" x="%v" y="%v" width="%v" height="%v" preserveAspectRatio="xMidYMid meet"/>`,
			e.ID, slots[0], e.X, e.Y, e.W, e.H)
		end := e.Loc[1]
		if !strings.HasSuffix(strings.TrimSpace(svg[e.Loc[0]:e.Loc[1]]), "/>") {
			if closeTag := "</" + e.Tag + ">"; strings.HasPrefix(svg[end:], closeTag) {
				end += len(closeTag)
			}
		}
		svg = svg[:e.Loc[0]] + img + svg[end:]
	}
	return svg, nil
}

// fillTextInner distributes slots across a <text> element's tspans (emptied
// when unmapped). A <text> without tspans gets the joined placeholders as
// plain content.
func fillTextInner(inner string, slots []string) string {
	tspans := regexp.MustCompile(`(?s)<tspan\b[^>]*>.*?</tspan>`).FindAllString(inner, -1)
	if len(tspans) == 0 {
		extra := ""
		for _, s := range slots {
			extra += "{{" + s + "}}"
		}
		return extra
	}
	filled := []string{}
	for i, t := range tspans {
		open := t[:strings.Index(t, ">")+1]
		if i < len(slots) {
			filled = append(filled, open+"{{"+slots[i]+"}}</tspan>")
		} else {
			filled = append(filled, open+"</tspan>")
		}
	}
	if len(slots) > len(tspans) {
		extra := ""
		for _, s := range slots[len(tspans):] {
			extra += "{{" + s + "}}"
		}
		filled[len(filled)-1] = strings.TrimSuffix(filled[len(filled)-1], "</tspan>") + extra + "</tspan>"
	}
	return strings.Join(filled, "")
}

// ViewBox returns the four viewBox values of the template, or an empty slice.
func ViewBox(svg string) []string {
	if m := tplVBRe.FindStringSubmatch(svg); m != nil {
		return m[1:]
	}
	return []string{}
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
