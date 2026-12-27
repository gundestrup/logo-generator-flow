package svgtpl

import (
	"fmt"
	"strings"
	"testing"
)

// FuzzAnalyzeFill asserts that the analyzer never panics, that every element
// it reports can be filled, also all at once, and that the result is still a
// well-formed template with the same elements.
func FuzzAnalyzeFill(f *testing.F) {
	for _, s := range []string{
		realWorldTemplate,
		`<svg><text id="t"><tspan>a</tspan><tspan>b</tspan></text><path id="p" d="M0 0"/></svg>`,
		`<svg><!-- <rect id="inComment"/> --><rect x="1" y="1" width="2" height="2"/></svg>`,
		`<svg><text x="1" y="2">multi
line</text></svg>`,
		`<svg><rect x="1" y="2" width="3" height="4"></rect></svg>`,
		`<svg><circle cx="5" cy="5" r="3"/><polygon points="0,0 9,9"/><line x1="0" y1="0" x2="9" y2="9"/></svg>`,
		`<svg><text id="a">{{text1}}</text><image id="i" href="{{image1}}"/></svg>`,
		`<svg><rect id="r"><title>t</title></rect><text id=""/><text>a<tspan>b<tspan/></tspan>c</text></svg>`,
		`<svg><g transform="rotate(30) scale(-1 .5)"><path transform="skewX(9)" d="m.5.5h9v-9a3 2 10 013 3c1 1 2 2 3 3sq1-1 2 0t4 4z"/></g></svg>`,
		`<svg><rect id="a"/><circle id="a"/><rect id="auto-3"/><rect/></svg>`,
		`<!DOCTYPE svg [<!ENTITY n "x">]><svg id='&n;'><polyline id='&lt;"' points="-1-2 3 4"/></svg>`,
		`<svg><text id=""A=""/></svg>`,
		`garbage`, `<`, `<svg>`, `{{`, `<text>`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, svg string) {
		doc, err := Analyze(svg)
		if err != nil {
			if _, err := Fill(svg, nil, nil); err == nil {
				t.Fatal("fill accepted a template the analyzer rejected")
			}
			return
		}
		mapping, fps, byID := map[string]string{}, map[string]string{}, map[string]string{}
		for i, e := range doc.Elements {
			if e.ID == "" || e.Ord != i {
				t.Fatalf("element %d: %+v", i, e)
			}
			fps[e.ID] = e.Fp
			byID[e.ID] = fmt.Sprintf("slot%d", i) // the last of a duplicated id
		}
		for id, slot := range byID {
			mapping[slot] = id
		}
		out, err := Fill(svg, mapping, fps)
		if err != nil {
			t.Fatalf("fill failed on its own analysis: %v\nsvg: %.200s", err, svg)
		}
		for slot := range mapping {
			if !strings.Contains(out, "{{"+slot+"}}") {
				t.Fatalf("%s is missing\nsvg: %.200s\nout: %.200s", slot, svg, out)
			}
		}
		again, err := Analyze(out)
		if err != nil {
			t.Fatalf("fill broke the template: %v\nsvg: %.200s\nout: %.200s", err, svg, out)
		}
		if len(again.Elements) != len(doc.Elements) {
			t.Fatalf("%d elements became %d\nsvg: %.200s\nout: %.200s", len(doc.Elements), len(again.Elements), svg, out)
		}
		for i, e := range again.Elements {
			if e.ID != doc.Elements[i].ID {
				t.Fatalf("id %q became %q\nsvg: %.200s\nout: %.200s", doc.Elements[i].ID, e.ID, svg, out)
			}
		}
	})
}
