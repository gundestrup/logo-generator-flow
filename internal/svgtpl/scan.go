package svgtpl

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

// mappableTags are the elements that can act as a replacement region.
var mappableTags = map[string]bool{
	"path": true, "rect": true, "image": true, "circle": true, "ellipse": true,
	"polygon": true, "polyline": true, "line": true, "text": true,
}

// hiddenTags hold content that is not drawn in place: definitions that are
// only referenced, foreign markup and descriptions.
var hiddenTags = map[string]bool{
	"defs": true, "clipPath": true, "mask": true, "symbol": true,
	"pattern": true, "marker": true, "metadata": true, "foreignObject": true,
	"style": true, "script": true, "title": true, "desc": true,
}

// entityRe matches the entity declarations of a DOCTYPE. Illustrator writes
// its namespace URLs that way, and encoding/xml does not read them itself.
var entityRe = regexp.MustCompile(`<!ENTITY\s+([^\s%]+)\s+(?:"([^"]*)"|'([^']*)')\s*>`)

// span holds the byte offsets of an element in the scanned document. For a
// self-closing element openEnd, innerEnd and end are equal.
type span struct {
	start    int // the "<" of the open tag
	openEnd  int // after the ">" of the open tag
	innerEnd int // the "<" of the close tag
	end      int // after the ">" of the close tag
}

func (s span) selfClosing() bool { return s.openEnd == s.end }

// frame is one open element during a scan.
type frame struct {
	name     xml.Name
	span     span
	ctm      matrix
	hidden   bool // descendants are not mappable and their text is not shown
	el       int  // index of the mappable element opened here, or -1
	tspan    bool
	hasTspan bool // a tspan that contains another tspan is not a leaf
}

// scanner walks the tokens of a template. RawToken checks the syntax of each
// token but not that tags nest, so the scanner does that itself.
type scanner struct {
	dec     *xml.Decoder
	stack   []frame
	text    int // index of the enclosing <text>, or -1
	label   strings.Builder
	rooted  bool
	ids     map[string]bool
	els     []Element
	viewBox []string
}

// scan parses svg and returns its mappable elements in document order,
// without boxes or fingerprints.
func scan(svg string) (*scanner, error) {
	s := &scanner{
		dec: xml.NewDecoder(strings.NewReader(svg)), text: -1,
		ids: map[string]bool{}, els: []Element{}, viewBox: []string{},
	}
	// Like resvg, read the bytes as UTF-8 whatever the declaration says. The
	// decoder still rejects bytes that are not valid UTF-8.
	s.dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	for {
		start := int(s.dec.InputOffset())
		tok, err := s.dec.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var syn *xml.SyntaxError
			if errors.As(err, &syn) {
				return nil, fmt.Errorf("template is not valid XML: line %d: %s", syn.Line, syn.Msg)
			}
			return nil, fmt.Errorf("template is not valid XML: %w", err)
		}
		if err := s.token(tok, start, int(s.dec.InputOffset())); err != nil {
			return nil, err
		}
	}
	if len(s.stack) > 0 {
		return nil, s.errorf("<%s> is not closed", tagName(s.stack[len(s.stack)-1].name))
	}
	if !s.rooted {
		return nil, s.errorf("no <svg> element")
	}
	return s, nil
}

func (s *scanner) errorf(format string, args ...any) error {
	line, _ := s.dec.InputPos()
	return fmt.Errorf("template is not valid XML: line %d: %s", line, fmt.Sprintf(format, args...))
}

func tagName(n xml.Name) string {
	if n.Space != "" {
		return n.Space + ":" + n.Local
	}
	return n.Local
}

func (s *scanner) token(tok xml.Token, start, end int) error {
	switch t := tok.(type) {
	case xml.Directive:
		for _, m := range entityRe.FindAllStringSubmatch(string(t), -1) {
			if s.dec.Entity == nil {
				s.dec.Entity = map[string]string{}
			}
			s.dec.Entity[m[1]] = m[2] + m[3]
		}
	case xml.CharData:
		if len(s.stack) == 0 {
			if strings.Trim(string(t), " \t\r\n\ufeff") != "" {
				return s.errorf("text outside the <svg> element")
			}
		} else if s.text >= 0 && !s.stack[len(s.stack)-1].hidden {
			s.label.Write(t)
		}
	case xml.StartElement:
		return s.open(t, start, end)
	case xml.EndElement:
		return s.close(t, start, end)
	}
	return nil
}

func (s *scanner) open(t xml.StartElement, start, end int) error {
	// Prefixed elements belong to another vocabulary (sodipodi:, inkscape:).
	tag := ""
	if t.Name.Space == "" {
		tag = t.Name.Local
	}
	attrs := map[string]string{}
	for _, a := range t.Attr {
		if a.Name.Space == "" {
			attrs[a.Name.Local] = a.Value
		}
	}
	f := frame{name: t.Name, span: span{start: start, openEnd: end}, ctm: parseTransform(attrs["transform"]), el: -1}
	if len(s.stack) == 0 {
		if s.rooted || t.Name.Local != "svg" {
			return s.errorf("<%s> where a single <svg> root element is expected", tagName(t.Name))
		}
		s.rooted = true
		if vb := splitNumbers(attrs["viewBox"]); len(vb) == 4 {
			s.viewBox = vb
		}
	} else {
		parent := s.stack[len(s.stack)-1]
		f.ctm = parent.ctm.mul(f.ctm)
		// Nothing below a mappable element is mappable: replacing both would
		// make the edits overlap.
		f.hidden = parent.hidden || (parent.el >= 0 && parent.el != s.text) || hiddenTags[tag]
	}
	if id := attrs["id"]; id != "" {
		s.ids[id] = true
	}
	switch {
	case f.hidden:
	case s.text >= 0:
		s.els[s.text].inheritFont(attrs)
		if tag == "tspan" {
			f.tspan = true
			for i := len(s.stack) - 1; s.stack[i].el < 0; i-- {
				if s.stack[i].tspan {
					s.stack[i].hasTspan = true
					break
				}
			}
		}
	case mappableTags[tag]:
		f.el = len(s.els)
		e := Element{ID: attrs["id"], Tag: tag, Ord: f.el, attrs: attrs, ctm: f.ctm}
		if tag == "text" {
			s.text = f.el
			s.label.Reset()
			e.inheritFont(attrs)
		}
		s.els = append(s.els, e)
	}
	s.stack = append(s.stack, f)
	return nil
}

func (s *scanner) close(t xml.EndElement, start, end int) error {
	if len(s.stack) == 0 {
		return s.errorf("</%s> without an open tag", tagName(t.Name))
	}
	f := s.stack[len(s.stack)-1]
	if f.name != t.Name {
		return s.errorf("<%s> is closed by </%s>", tagName(f.name), tagName(t.Name))
	}
	s.stack = s.stack[:len(s.stack)-1]
	f.span.innerEnd, f.span.end = start, end
	if f.tspan && !f.hasTspan {
		e := &s.els[s.text]
		e.tspans = append(e.tspans, f.span)
	}
	if f.el >= 0 {
		e := &s.els[f.el]
		e.span = f.span
		if f.el == s.text {
			e.Text = textLabel(s.label.String())
			s.text = -1
		}
	}
	return nil
}

// inheritFont records the first font-size and text-anchor found on a <text>
// element or its descendants; they size the estimated text box.
func (e *Element) inheritFont(attrs map[string]string) {
	if e.fontSize == "" {
		e.fontSize = property(attrs, "font-size")
	}
	if e.anchor == "" {
		e.anchor = property(attrs, "text-anchor")
	}
}

// property reads a presentation property; the style attribute wins over the
// attribute of the same name, as in CSS.
func property(attrs map[string]string, name string) string {
	for _, decl := range strings.Split(attrs["style"], ";") {
		if k, v, ok := strings.Cut(decl, ":"); ok && strings.TrimSpace(k) == name {
			return strings.TrimSpace(v)
		}
	}
	return strings.TrimSpace(attrs[name])
}

// textLabel shortens the text of a <text> element for the map-template list.
func textLabel(text string) string {
	s := strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(s) > 40 {
		s = string([]rune(s)[:40])
	}
	return s
}

// splitNumbers splits a comma- or space-separated list.
func splitNumbers(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\r' || r == '\n'
	})
}
