package svgtpl

import (
	"slices"
	"strings"
	"testing"
)

// fill maps slots with the fingerprints of a fresh analysis and requires the
// result to parse.
func fill(t *testing.T, svg string, mapping map[string]string) string {
	t.Helper()
	fps := map[string]string{}
	for _, e := range elements(t, svg) {
		fps[e.ID] = e.Fp
	}
	out, err := Fill(svg, mapping, fps)
	if err != nil {
		t.Fatal(err)
	}
	elements(t, out)
	return out
}

func TestFill(t *testing.T) {
	const image = `<image id="a" href="{{image1}}" x="1" y="2" width="3" height="4" preserveAspectRatio="xMidYMid meet"/>`
	for _, tc := range []struct {
		name, in, want string
		mapping        map[string]string
	}{
		{
			"figure with a child",
			`<svg><rect id="a" x="1" y="2" width="3" height="4"><title>t</title></rect><g/></svg>`,
			`<svg>` + image + `<g/></svg>`,
			map[string]string{"image1": "a"},
		},
		{
			"close tag with whitespace",
			"<svg><rect id=\"a\" x=\"1\" y=\"2\" width=\"3\" height=\"4\">\n</rect ></svg>",
			`<svg>` + image + `</svg>`,
			map[string]string{"image1": "a"},
		},
		{
			"self-closing text leaves what follows",
			`<svg><text id="a"/><rect id="b"/><text id="c">x</text></svg>`,
			`<svg><text id="a">{{text1}}</text><rect id="b"/><text id="c">x</text></svg>`,
			map[string]string{"text1": "a"},
		},
		{
			"self-closing text without an id",
			`<svg><text x="1" /></svg>`,
			`<svg><text x="1" id="auto-0">{{text1}}</text></svg>`,
			map[string]string{"text1": "auto-0"},
		},
		{
			"text outside tspans stays",
			`<svg><text id="a">pre <tspan>x</tspan> mid <tspan>y</tspan> post</text></svg>`,
			`<svg><text id="a">pre <tspan>{{text1}}</tspan> mid <tspan></tspan> post</text></svg>`,
			map[string]string{"text1": "a"},
		},
		{
			"innermost tspans are the segments",
			`<svg><text id="a"><tspan x="0"><tspan class="b">x</tspan>-<tspan class="c">y</tspan></tspan></text></svg>`,
			`<svg><text id="a"><tspan x="0"><tspan class="b">{{text1}}</tspan>-<tspan class="c">{{text2}}</tspan></tspan></text></svg>`,
			map[string]string{"text1": "a", "text2": "a"},
		},
		{
			"self-closing tspans; spare slots join the last",
			`<svg><text id="a"><tspan class="b"/><tspan class="c" /></text></svg>`,
			`<svg><text id="a"><tspan class="b">{{text1}}</tspan><tspan class="c">{{text2}}{{text3}}</tspan></text></svg>`,
			map[string]string{"text1": "a", "text2": "a", "text3": "a"},
		},
		{
			"spare self-closing tspan",
			`<svg><text id="a"><tspan>x</tspan><tspan/></text></svg>`,
			`<svg><text id="a"><tspan>{{text1}}</tspan><tspan/></text></svg>`,
			map[string]string{"text1": "a"},
		},
		{
			"tspan in a comment is not a segment",
			`<svg><text id="a"><!-- <tspan>x</tspan> -->y</text></svg>`,
			`<svg><text id="a">{{text1}}</text></svg>`,
			map[string]string{"text1": "a"},
		},
		{
			"an id written by an earlier fill is not added twice",
			`<svg><text id="auto-0">x</text></svg>`,
			`<svg><text id="auto-0">{{text1}}</text></svg>`,
			map[string]string{"text1": "auto-0"},
		},
		{
			"an empty id is replaced",
			`<svg><text id="" aria-label=' id="" '>x</text></svg>`,
			`<svg><text id="auto-0" aria-label=' id="" '>{{text1}}</text></svg>`,
			map[string]string{"text1": "auto-0"},
		},
		{
			"a synthetic id avoids an existing one",
			`<svg><text>x</text><text id="auto-0">y</text></svg>`,
			`<svg><text id="auto-0-2">{{text1}}</text><text id="auto-0">y</text></svg>`,
			map[string]string{"text1": "auto-0-2"},
		},
		{
			"ids are escaped",
			`<svg><rect id='a"&amp;b' width="1" height="1"/></svg>`,
			`<svg><image id="a&#34;&amp;b" href="{{image1}}" x="0" y="0" width="1" height="1" preserveAspectRatio="xMidYMid meet"/></svg>`,
			map[string]string{"image1": `a"&b`},
		},
		{
			"the scanned one of two equal ids",
			`<svg><text id="a">x</text><text id="a">y</text></svg>`,
			`<svg><text id="a">x</text><text id="a">{{text1}}</text></svg>`,
			map[string]string{"text1": "a"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := fill(t, tc.in, tc.mapping); got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestAnalyzeAttributes(t *testing.T) {
	for name, svg := range map[string]string{
		"single quotes":        `<svg><rect id='box' x='1' y='2' width='3' height='4'/></svg>`,
		"> in an attribute":    `<svg><rect id="box" aria-label="x > y" x="1" y="2" width="3" height="4"/></svg>`,
		"spaces around equals": "<svg><rect\n id = \"box\" x= \"1\" y =\"2\" width=\"3\" height=\"4\"/></svg>",
		"look-alike names":     `<svg><rect data-id="no" foo:id="no" stroke-width="9" id="box" x="1" y="2" width="3" height="4"/></svg>`,
		"DOCTYPE entities":     `<!DOCTYPE svg [<!ENTITY i "box"> <!ENTITY w '3'>]><svg><rect id="&i;" x="1" y="2" width="&w;" height="4"/></svg>`,
		"declared encoding":    `<?xml version="1.0" encoding="ISO-8859-1"?><svg><rect id="box" x="1" y="2" width="3" height="4"/></svg>`,
		"byte order mark":      "\ufeff<svg><rect id=\"box\" x=\"1\" y=\"2\" width=\"3\" height=\"4\"/></svg>\n",
	} {
		els := elements(t, svg)
		if len(els) != 1 || els[0].ID != "box" || els[0].X != 1 || els[0].Y != 2 || els[0].W != 3 || els[0].H != 4 {
			t.Errorf("%s: %+v", name, els)
		}
	}
}

func TestAnalyzeSkipsHidden(t *testing.T) {
	const r = `<rect id="no"/>`
	svg := `<svg><defs>` + r + `</defs><clipPath>` + r + `</clipPath><symbol><g>` + r + `</g></symbol>` +
		`<mask>` + r + `</mask><pattern>` + r + `</pattern><marker>` + r + `</marker>` +
		`<style><![CDATA[ <rect id="no"/> ]]></style><!-- ` + r + ` --><g><![CDATA[<rect id="no"/>]]></g>` +
		`<x:rect id="no"/><circle id="yes">` + r + `</circle><polyline id="line" points="1,2 4,6"/></svg>`
	ids := []string{}
	for _, e := range elements(t, svg) {
		ids = append(ids, e.ID)
	}
	if !slices.Equal(ids, []string{"yes", "line"}) {
		t.Fatalf("ids = %v", ids)
	}
}

func TestAnalyzeText(t *testing.T) {
	els := elements(t, `<svg><text style="fill:red; font-size: 10px" font-size="99"><title>tip</title><![CDATA[a<b]]> <tspan>c</tspan></text>`+
		`<text x="100"><tspan font-size="10" text-anchor="end">12345</tspan></text></svg>`)
	if e := els[0]; e.Text != "a<b c" || e.H != 12 {
		t.Errorf("styled text = %+v", e)
	}
	if e := els[1]; e.X != 70 || e.W != 30 {
		t.Errorf("tspan font = %+v", e)
	}
}

func TestAnalyzeLongText(t *testing.T) {
	e := elements(t, `<svg><text>`+strings.Repeat("é", 41)+`</text></svg>`)[0]
	if e.Text != strings.Repeat("é", 40) {
		t.Fatalf("label = %q", e.Text)
	}
}

func TestAnalyzeViewBox(t *testing.T) {
	for in, want := range map[string][]string{
		`viewBox="0 0 10 20"`:       {"0", "0", "10", "20"},
		`viewBox=' -1,-2 , 10  20'`: {"-1", "-2", "10", "20"},
		`viewBox="0 0 10"`:          {},
		``:                          {},
	} {
		doc, err := Analyze(`<svg ` + in + `><svg viewBox="9 9 9 9"/></svg>`)
		if err != nil || !slices.Equal(doc.ViewBox, want) {
			t.Errorf("%s: %q, %v", in, doc.ViewBox, err)
		}
	}
}

func TestInvalidTemplate(t *testing.T) {
	for svg, want := range map[string]string{
		"<svg>\n<g><rect></g></svg>":    "line 2: <rect> is closed by </g>",
		"<svg><x:g></svg>":              "<x:g> is closed by </svg>",
		"<svg>\n<g>":                    "line 2: <g> is not closed",
		"<svg></svg></g>":               "line 1: </g> without an open tag",
		"<svg/><svg/>":                  "line 1: <svg> where a single <svg> root element is expected",
		"<html/>":                       "<html> where a single <svg>",
		"<svg/>x":                       "text outside the <svg> element",
		"garbage":                       "text outside the <svg> element",
		"":                              "no <svg> element",
		"<svg><rect x=1/></svg>":        "line 1: unquoted or missing attribute value",
		"<svg><text>&nbsp;</text>":      "invalid character entity &nbsp;",
		"<svg><text>a & b</text></svg>": "invalid character entity",
		"<svg><text>\xe9</text></svg>":  "invalid UTF-8",
		"<svg><rect ":                   "unexpected EOF",
		"<svg><!-- <rect/> </svg>":      "unexpected EOF",
		`<?xml version="1.1"?><svg/>`:   "unsupported version",
	} {
		_, err := Analyze(svg)
		if err == nil || !strings.HasPrefix(err.Error(), "template is not valid XML: ") || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %v, want %q", svg, err, want)
		}
	}
}
