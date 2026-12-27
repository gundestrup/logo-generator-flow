package render

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"example.com/logo-generator/internal/config"
	"example.com/logo-generator/internal/testutil"
)

func validConfig() config.Config {
	c := config.Config{Name: "site", Template: "t.svg"}
	c.ApplyDefaults()
	return c
}

func writeTestPNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.Set(x, y, color.RGBA{0, 0, 255, 128})
		}
	}
	// #nosec G304 -- test fixture in a private t.TempDir().
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// fakeTool writes an executable script that copies fixture (or nothing) to its
// last argument — stand-in for resvg/cwebp/avifenc, which all take the output
// path last.
func fakeTool(t *testing.T, dir, name, fixture string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	var script string
	if fixture != "" {
		script = "#!/bin/sh\nfor last; do :; done\ncp \"" + fixture + "\" \"$last\"\n"
	} else {
		script = "#!/bin/sh\nfor last; do :; done\ntouch \"$last\"\n"
	}
	// #nosec G306 -- fake tool script must be executable.
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRenderTemplate(t *testing.T) {
	dir := t.TempDir()
	tpl := filepath.Join(dir, "t.svg")
	testutil.WriteFile(t, tpl, `<svg><text>{{text1}}</text><text>{{text2}}</text></svg>`)

	cfg := config.Config{
		Template: tpl,
		Text:     map[string]config.TextSlot{"text1": {Value: `A <B> & "C"`}, "text2": {Value: ""}},
	}
	got, err := Template(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	if !strings.Contains(s, `A &lt;B&gt; &amp; &#34;C&#34;`) {
		t.Fatalf("text not XML-escaped: %s", s)
	}
	if strings.Contains(s, "{{") {
		t.Fatalf("unresolved placeholder left: %s", s)
	}
}

func TestRenderTemplateUnresolved(t *testing.T) {
	dir := t.TempDir()
	tpl := filepath.Join(dir, "t.svg")
	testutil.WriteFile(t, tpl, `<svg>{{text1}} {{image3}}</svg>`)
	_, err := Template(config.Config{Template: tpl, Text: map[string]config.TextSlot{"text1": {Value: "x"}}})
	if err == nil || !strings.Contains(err.Error(), "unresolved placeholders: image3") {
		t.Fatalf("want unresolved error, got %v", err)
	}
}

func TestRenderTemplateEmptyImageSlot(t *testing.T) {
	dir := t.TempDir()
	tpl := filepath.Join(dir, "t.svg")
	testutil.WriteFile(t, tpl, `<svg><image href="{{image1}}"/></svg>`)
	got, err := Template(config.Config{Template: tpl, Images: map[string]config.ImageSlot{"image1": {Src: "  "}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `href="data:image/svg+xml;base64,`) {
		t.Fatalf("empty slot should render empty href: %s", got)
	}
}

func TestRenderTemplateImageDataURI(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "pic.png")
	writeTestPNG(t, imgPath)
	tpl := filepath.Join(dir, "t.svg")
	testutil.WriteFile(t, tpl, `<svg><image href="{{image1}}"/></svg>`)

	got, err := Template(config.Config{Template: tpl, Images: map[string]config.ImageSlot{"image1": {Src: imgPath}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `href="data:image/png;base64,`) {
		t.Fatalf("image not embedded as data URI: %s", got)
	}
}

func TestImageDataURI(t *testing.T) {
	if got, err := imageDataURI(config.ImageSlot{Src: "data:image/png;base64,AAAA"}); err != nil || got != "data:image/png;base64,AAAA" {
		t.Fatalf("data URI passthrough: %q %v", got, err)
	}
	for _, src := range []string{"https://x/p.png", "http://x/p.png"} {
		if _, err := imageDataURI(config.ImageSlot{Src: src}); err == nil {
			t.Fatalf("remote URL %q should be rejected", src)
		}
	}
	if _, err := imageDataURI(config.ImageSlot{Src: filepath.Join(t.TempDir(), "missing.png")}); err == nil {
		t.Fatal("missing file should error")
	}
	dir := t.TempDir()
	gif := filepath.Join(dir, "x.gif")
	testutil.WriteFile(t, gif, "GIF89a")
	if _, err := imageDataURI(config.ImageSlot{Src: gif}); err == nil || !strings.Contains(err.Error(), "unsupported image type") {
		t.Fatalf("want unsupported type error, got %v", err)
	}
}

func TestMimeFor(t *testing.T) {
	cases := map[string]string{
		"a.png": "image/png", "a.JPG": "image/jpeg", "a.jpeg": "image/jpeg",
		"a.svg": "image/svg+xml", "a.webp": "image/webp", "a.avif": "image/avif",
	}
	for path, want := range cases {
		got, err := mimeFor(path)
		if err != nil || got != want {
			t.Errorf("mimeFor(%q) = %q,%v want %q", path, got, err, want)
		}
	}
	if _, err := mimeFor("a.txt"); err == nil {
		t.Error("txt should be unsupported")
	}
}

func TestParseColor(t *testing.T) {
	c, err := config.ParseColor("#0369a1")
	if err != nil {
		t.Fatal(err)
	}
	if c.R != 0x03 || c.G != 0x69 || c.B != 0xa1 || c.A != 0xff {
		t.Fatalf("parseColor = %+v", c)
	}
	if _, err := config.ParseColor("#fff"); err == nil {
		t.Error("3-digit hex should be rejected")
	}
	if _, err := config.ParseColor("blue"); err == nil {
		t.Error("named color should be rejected")
	}
}

func TestToolPath(t *testing.T) {
	if p, err := toolPath("/bin/sh", "anything"); err != nil || p != "/bin/sh" {
		t.Fatalf("absolute configured path: %q %v", p, err)
	}
	if _, err := toolPath("/nonexistent/tool", "sh"); err == nil {
		t.Fatal("nonexistent absolute path should error")
	}
	if p, err := toolPath("sh", "definitely-not-sh"); err != nil || p == "" {
		t.Fatalf("configured bare name should resolve via PATH: %q %v", p, err)
	}
	if p, err := toolPath("", "sh"); err != nil || p == "" {
		t.Fatalf("PATH fallback: %q %v", p, err)
	}
	if _, err := toolPath("", "definitely-missing-tool-xyz"); err == nil {
		t.Fatal("missing tool should error")
	}
}

func TestResolveToolsMissing(t *testing.T) {
	cfg := config.Config{Tools: config.ToolConfig{
		Resvg: "/nonexistent/resvg", CWebP: "/nonexistent/cwebp", AvifEnc: "/nonexistent/avifenc",
	}}
	_, err := resolveTools(cfg, map[string]bool{"webp": true, "avif": true})
	if err == nil {
		t.Fatal("want missing tools error")
	}
	for _, name := range []string{"avifenc", "cwebp", "resvg"} {
		if !strings.Contains(err.Error(), name) {
			t.Fatalf("error should list %s: %v", name, err)
		}
	}
	// webp not requested → cwebp absence must not fail
	if _, err := resolveTools(cfg, map[string]bool{"png": true}); err == nil ||
		strings.Contains(err.Error(), "cwebp") {
		t.Fatalf("cwebp should not be required for png-only: %v", err)
	}
}

func TestPngToJPEG(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "in.png")
	dst := filepath.Join(dir, "out.jpg")
	writeTestPNG(t, src)
	if err := pngToJPEG(src, dst, 90, "#ffffff"); err != nil {
		t.Fatal(err)
	}
	// #nosec G304 -- reading our own rendered output in a test.
	b, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) < 2 || b[0] != 0xFF || b[1] != 0xD8 {
		t.Fatal("output is not a JPEG")
	}
}

func TestRenderSiteSVGOnly(t *testing.T) {
	dir := t.TempDir()
	tpl := filepath.Join(dir, "t.svg")
	testutil.WriteFile(t, tpl, `<svg><text>{{text1}}</text></svg>`)
	out := filepath.Join(dir, "out", "site")

	cfg := config.Config{Template: tpl, Text: map[string]config.TextSlot{"text1": {Value: "Hello"}}}
	cfg.Output.Formats = []string{"svg"}
	if err := Site(cfg, out); err != nil {
		t.Fatal(err)
	}
	// #nosec G304 -- reading our own rendered output in a test.
	b, err := os.ReadFile(filepath.Join(out, "logo.svg"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), ">Hello<") {
		t.Fatalf("placeholder not filled: %s", b)
	}
	if _, err := os.Stat(filepath.Join(out, "logo.png")); !os.IsNotExist(err) {
		t.Fatal("png should not exist for svg-only formats")
	}
}

func TestRenderSiteFakeTools(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	testutil.MustMkdir(t, bin)
	fixture := filepath.Join(dir, "fixture.png")
	writeTestPNG(t, fixture)

	tpl := filepath.Join(dir, "t.svg")
	testutil.WriteFile(t, tpl, `<svg><text>{{text1}}</text></svg>`)
	out := filepath.Join(dir, "out", "site")

	cfg := config.Config{
		Template: tpl,
		Text:     map[string]config.TextSlot{"text1": {Value: "x"}},
		Tools: config.ToolConfig{
			Resvg:   fakeTool(t, bin, "resvg", fixture),
			CWebP:   fakeTool(t, bin, "cwebp", ""),
			AvifEnc: fakeTool(t, bin, "avifenc", ""),
		},
	}
	cfg.ApplyDefaults()
	cfg.Output.Formats = []string{"svg", "png", "jpg", "webp", "avif"}
	if err := Site(cfg, out); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"logo.svg", "logo.png", "logo.jpg", "logo.webp", "logo.avif"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Errorf("missing output %s", f)
		}
	}
}

func TestRenderSiteRemovesIntermediatePNG(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	testutil.MustMkdir(t, bin)
	tpl := filepath.Join(dir, "t.svg")
	testutil.WriteFile(t, tpl, `<svg><text>{{text1}}</text></svg>`)
	out := filepath.Join(dir, "out", "site")

	cfg := config.Config{
		Template: tpl,
		Text:     map[string]config.TextSlot{"text1": {Value: "x"}},
		Tools: config.ToolConfig{
			Resvg: fakeTool(t, bin, "resvg", ""),
			CWebP: fakeTool(t, bin, "cwebp", ""),
		},
	}
	cfg.ApplyDefaults()
	cfg.Output.Formats = []string{"svg", "webp"}
	if err := Site(cfg, out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "logo.webp")); err != nil {
		t.Fatal("logo.webp missing")
	}
	if _, err := os.Stat(filepath.Join(out, "logo.png")); !os.IsNotExist(err) {
		t.Fatal("intermediate logo.png should be removed")
	}
}

func TestTextSlotColor(t *testing.T) {
	tpl := filepath.Join(t.TempDir(), "t.svg")
	// #nosec G306 -- test fixture in a private t.TempDir().
	if err := os.WriteFile(tpl, []byte(`<svg><text>{{text1}}</text></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Template: tpl, Text: map[string]config.TextSlot{
		"text1": {Value: `A & <B>`, Color: "#ff0000"},
	}}
	got, err := Template(cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := `<tspan fill="#ff0000">A &amp; &lt;B&gt;</tspan>`
	if !strings.Contains(string(got), want) {
		t.Fatalf("missing %q in %s", want, got)
	}
}

func TestRecolorSVG(t *testing.T) {
	in := `<svg><rect fill="#000000"/><path fill="none"/><circle stroke="#123456"/></svg>`
	out := string(recolorSVG([]byte(in), "#ff0000", "#00ff00"))
	if !strings.Contains(out, `fill="#ff0000"`) || !strings.Contains(out, `fill="none"`) ||
		!strings.Contains(out, `stroke="#00ff00"`) {
		t.Fatalf("recolorSVG = %s", out)
	}
	out = string(recolorSVG([]byte(`<svg><rect/></svg>`), "#112233", ""))
	if !strings.Contains(out, `<svg fill="#112233"`) {
		t.Fatalf("fill injection failed: %s", out)
	}
}

func TestImageRecolor(t *testing.T) {
	dir := t.TempDir()
	svg := filepath.Join(dir, "m.svg")
	// #nosec G306 -- test fixture in a private t.TempDir().
	if err := os.WriteFile(svg, []byte(`<svg><rect fill="#000"/></svg>`), 0o644); err != nil {
		t.Fatal(err)
	}
	uri, err := imageDataURI(config.ImageSlot{Src: svg, Fill: "#ff0000"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(uri, "data:image/svg+xml;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `fill="#ff0000"`) {
		t.Fatalf("data URI not recolored: %s", b)
	}
	png := filepath.Join(dir, "p.png")
	// #nosec G306 -- test fixture in a private t.TempDir().
	if err := os.WriteFile(png, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := imageDataURI(config.ImageSlot{Src: png, Fill: "#fff"}); err == nil {
		t.Fatal("expected recolor error for non-svg")
	}
}

func TestStyledText(t *testing.T) {
	cases := []struct{ in, want string }{
		{`plain`, `plain`},
		{`a <b>`, `a &lt;b&gt;`},
		{`hi **bold** end`, `hi <tspan font-weight="bold">bold</tspan> end`},
		{`*it*`, `<tspan font-style="italic">it</tspan>`},
		{`__u__`, `<tspan text-decoration="underline">u</tspan>`},
		{`[#f00]red[/]`, `<tspan fill="#f00">red</tspan>`},
		{`[color:#00ff00]g[/]`, `<tspan fill="#00ff00">g</tspan>`},
		{`[font:Menlo]m[/]`, `<tspan font-family="Menlo">m</tspan>`},
		{`[size:40px]big[/]`, `<tspan font-size="40px">big</tspan>`},
		{`**b *i***`, `<tspan font-weight="bold">b </tspan><tspan font-weight="bold" font-style="italic">i</tspan>`},
		{`\*lit\*`, `*lit*`},
		{`[font:<script>]x[/]`, `[font:&lt;script&gt;]x`},
	}
	for _, c := range cases {
		if got := styledText(c.in); got != c.want {
			t.Errorf("styledText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestRecolorDataURI(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg"><rect fill="#123456"/></svg>`
	uri := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(svg))
	out, err := recolorDataURI(uri, config.ImageSlot{Src: uri, Fill: "#ff0000"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(out, "data:image/svg+xml;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `fill="#ff0000"`) {
		t.Fatalf("recolor not applied: %s", b)
	}
	if _, err := recolorDataURI("data:image/png;base64,AAAA", config.ImageSlot{Fill: "#f00"}); err == nil {
		t.Fatal("non-svg data URI must be rejected")
	}
	if _, err := recolorDataURI("data:image/svg+xml;base64,!!!notb64", config.ImageSlot{Fill: "#f00"}); err == nil {
		t.Fatal("bad base64 must error")
	}
}

func TestFontFamilyOverride(t *testing.T) {
	dir := t.TempDir()
	tpl := filepath.Join(dir, "t.svg")
	testutil.WriteFile(t, tpl, `<svg xmlns="http://www.w3.org/2000/svg"><style>.a{font-family:&apos;Old Font&apos;,sans-serif}</style><text font-family="Old Font" x="0" y="10">{{text1}}</text><text font-family='Old Font' x="0" y="20">{{text2}}</text></svg>`)
	cfg := validConfig()
	cfg.Template = tpl
	cfg.Render.FontFamily = "New Font"
	cfg.Text = map[string]config.TextSlot{
		"text1": {Value: `plain [font:Keep]styled[/]`},
		"text2": {Value: `x`},
	}
	out, err := Template(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, `<text font-family="'New Font'"`) {
		t.Fatalf("template font not overridden: %s", s)
	}
	if !strings.Contains(s, `font-family="Keep"`) { // single ident stays unquoted
		t.Fatalf("styled [font:] run must keep its family: %s", s)
	}
	if strings.Contains(s, "Old Font") {
		t.Fatalf("single-quoted + CSS-decl families not overridden: %s", s)
	}
	if !strings.Contains(s, `font-family:'New Font'`) {
		t.Fatalf("style-block declaration not rewritten: %s", s)
	}
	// Unset → template untouched.
	cfg.Render.FontFamily = ""
	out, _ = Template(cfg)
	if !strings.Contains(string(out), `font-family="Old Font"`) {
		t.Fatal("template font changed without fontFamily")
	}
}

func TestParseColorRejects(t *testing.T) {
	for _, s := range []string{"", "#12", "#12345", "#1234567", "red", "#gggggg"} {
		if _, err := config.ParseColor(s); err == nil {
			t.Errorf("config.ParseColor(%q) should fail", s)
		}
	}
}

func TestToolPathConfiguredMissing(t *testing.T) {
	if _, err := toolPath(filepath.Join(t.TempDir(), "absent-resvg"), "resvg"); err == nil {
		t.Fatal("configured missing tool should error")
	}
	if _, err := toolPath("no-such-tool-xyzzy", "also-missing-xyzzy"); err == nil {
		t.Fatal("unresolvable tool should error")
	}
}

func TestRunToolFailure(t *testing.T) {
	fail := filepath.Join(t.TempDir(), "failtool")
	// #nosec G306 -- fake tool script must be executable.
	if err := os.WriteFile(fail, []byte("#!/bin/sh\necho oops >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := run(fail); err == nil || !strings.Contains(err.Error(), "oops") {
		t.Fatalf("run error = %v, want captured stderr", err)
	}
}

func TestRenderSiteToolFailure(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	testutil.MustMkdir(t, bin)
	fixture := filepath.Join(dir, "fixture.png")
	writeTestPNG(t, fixture)
	cwebpFail := filepath.Join(bin, "cwebp")
	// #nosec G306 -- fake tool script must be executable.
	if err := os.WriteFile(cwebpFail, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	tpl := filepath.Join(dir, "t.svg")
	testutil.WriteFile(t, tpl, `<svg><text>{{text1}}</text></svg>`)

	cfg := config.Config{
		Template: tpl,
		Text:     map[string]config.TextSlot{"text1": {Value: "x"}},
		Tools: config.ToolConfig{
			Resvg: fakeTool(t, bin, "resvg", fixture),
			CWebP: cwebpFail,
		},
	}
	cfg.ApplyDefaults()
	cfg.Output.Formats = []string{"svg", "webp"}
	if err := Site(cfg, filepath.Join(dir, "out")); err == nil {
		t.Fatal("failing cwebp should propagate an error")
	}
}

func TestUnusedSlots(t *testing.T) {
	tpl := []byte(`<svg><text>{{text1}}</text><image href="{{image1}}"/></svg>`)
	c := config.Config{
		Text: map[string]config.TextSlot{
			"text1": {Value: "used"},
			"text2": {Value: "dropped"},
			"text3": {Value: ""}, // empty — not a real drop
		},
		Images: map[string]config.ImageSlot{
			"image1": {Src: "a.png"},
			"image2": {Src: "b.png"},
		},
	}
	got := unusedSlots(c, tpl)
	want := []string{"image2", "text2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unusedSlots = %v, want %v", got, want)
	}
}

func TestEmbedUsedFonts(t *testing.T) {
	dir := t.TempDir()
	fdir := filepath.Join(dir, "fonts")
	testutil.MustMkdir(t, fdir)
	testutil.MakeFont(t, fdir, "used.ttf", "EmbedFam")
	testutil.MakeFont(t, fdir, "other.ttf", "UnusedFam")

	c := config.Config{Render: config.RenderConfig{FontsDir: fdir}}
	svg := []byte(`<svg xmlns="x"><text font-family="EmbedFam">hi</text></svg>`)
	out := string(embedUsedFonts(svg, c))
	if !strings.Contains(out, `@font-face{font-family:'EmbedFam';src:url(data:font/ttf;base64,`) {
		t.Fatalf("used font not embedded:\n%s", out[:300])
	}
	if strings.Contains(out, "UnusedFam") {
		t.Fatal("unreferenced font should not be embedded")
	}
	// no fonts dir → passthrough
	c2 := config.Config{}
	if got := embedUsedFonts(svg, c2); string(got) != string(svg) {
		t.Fatal("missing fonts dir should leave svg unchanged")
	}
	// self-closing svg → unchanged
	sc := []byte(`<svg xmlns="x" font-family="EmbedFam"/>`)
	if got := embedUsedFonts(sc, c); string(got) != string(sc) {
		t.Fatal("self-closing svg should be unchanged")
	}
}

// TestSiteEmbedsFonts covers both paths through Site: SVG-only output must
// carry its fonts too, and resvg must still see the SVG without the rules.
func TestSiteEmbedsFonts(t *testing.T) {
	dir := t.TempDir()
	fdir := filepath.Join(dir, "fonts")
	testutil.MustMkdir(t, fdir)
	testutil.MakeFont(t, fdir, "used.ttf", "EmbedFam")
	tpl := filepath.Join(dir, "t.svg")
	testutil.WriteFile(t, tpl, `<svg xmlns="x"><text font-family="EmbedFam">{{text1}}</text></svg>`)

	// Fails when any argument is a file that already has @font-face rules.
	resvg := filepath.Join(dir, "resvg")
	script := "#!/bin/sh\nfor last; do grep -qs -- '@font-face' \"$last\" && exit 1; done\ntouch \"$last\"\n"
	// #nosec G306 -- fake tool script must be executable.
	if err := os.WriteFile(resvg, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, formats := range [][]string{{"svg"}, {"svg", "png"}} {
		t.Run(strings.Join(formats, "+"), func(t *testing.T) {
			cfg := config.Config{
				Template: tpl,
				Text:     map[string]config.TextSlot{"text1": {Value: "x"}},
				Render:   config.RenderConfig{FontsDir: fdir},
				Tools:    config.ToolConfig{Resvg: resvg},
			}
			cfg.ApplyDefaults()
			cfg.Output.Formats = formats
			out := filepath.Join(t.TempDir(), "site")
			if err := Site(cfg, out); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(out, "logo.svg")) // #nosec G304 -- test output in a private t.TempDir()
			if err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(string(got), "@font-face{font-family:'EmbedFam'"); n != 1 {
				t.Fatalf("got %d @font-face rules, want 1", n)
			}
		})
	}
}

// argTool writes a stub converter that records its arguments, one per line,
// and copies fixture to its last argument.
func argTool(t *testing.T, dir, name, fixture string) (tool, log string) {
	t.Helper()
	tool, log = filepath.Join(dir, name), filepath.Join(dir, name+".args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"" + log + "\"\nfor last; do :; done\ncp \"" + fixture + "\" \"$last\"\n"
	// #nosec G306 -- fake tool script must be executable.
	if err := os.WriteFile(tool, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return tool, log
}

// TestToolArguments locks the exact command line of every converter: the
// other stubs accept anything, so a dropped or misspelled flag would pass.
func TestToolArguments(t *testing.T) {
	dir := t.TempDir()
	fixture := filepath.Join(dir, "fixture.png")
	writeTestPNG(t, fixture)
	tpl := filepath.Join(dir, "t.svg")
	testutil.WriteFile(t, tpl, `<svg><text>{{text1}}</text></svg>`)
	resvg, resvgLog := argTool(t, dir, "resvg", fixture)
	cwebp, cwebpLog := argTool(t, dir, "cwebp", fixture)
	avifenc, avifLog := argTool(t, dir, "avifenc", fixture)

	full := config.RenderConfig{
		Width: 640, Height: 480, DPI: 192.5,
		FontFamily: "Some Font", FontsDir: "fonts", FontFiles: []string{"a.ttf", "b.otf"},
		SkipSystemFonts: true,
		WebPQuality:     71, AVIFQuality: 62, AVIFSpeed: 3,
	}
	lossless := config.RenderConfig{WebPLossless: true}
	for _, tc := range []struct {
		name               string
		render             config.RenderConfig
		resvg, cwebp, avif []string // SVG, PNG, OUT stand for the site's paths
	}{
		{
			"every option", full,
			[]string{
				"--width", "640", "--height", "480", "--dpi", "192.5", "--font-family", "Some Font",
				"--use-fonts-dir", "fonts", "--use-font-file", "a.ttf", "--use-font-file", "b.otf",
				"--skip-system-fonts", "SVG", "PNG",
			},
			[]string{"-quiet", "-mt", "-q", "71", "-m", "6", "PNG", "-o", "OUT.webp"},
			[]string{"--qcolor", "62", "--qalpha", "100", "--speed", "3", "--yuv", "444", "PNG", "OUT.avif"},
		},
		{
			"defaults, lossless webp", lossless,
			[]string{"SVG", "PNG"},
			[]string{"-quiet", "-mt", "-lossless", "-z", "9", "-exact", "PNG", "-o", "OUT.webp"},
			[]string{"--qcolor", "80", "--qalpha", "100", "--speed", "6", "--yuv", "444", "PNG", "OUT.avif"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir()) // no assets/fonts to auto-detect
			cfg := config.Config{
				Template: tpl,
				Text:     map[string]config.TextSlot{"text1": {Value: "x"}},
				Render:   tc.render,
				Tools:    config.ToolConfig{Resvg: resvg, CWebP: cwebp, AvifEnc: avifenc},
			}
			cfg.ApplyDefaults()
			cfg.Output.Formats = []string{"svg", "png", "webp", "avif"}
			if err := Site(cfg, "site"); err != nil {
				t.Fatal(err)
			}
			stem := filepath.Join("site", "logo")
			paths := strings.NewReplacer("SVG", stem+".svg", "PNG", stem+".png", "OUT", stem)
			for _, c := range []struct {
				log  string
				want []string
			}{{resvgLog, tc.resvg}, {cwebpLog, tc.cwebp}, {avifLog, tc.avif}} {
				b, err := os.ReadFile(c.log)
				if err != nil {
					t.Fatal(err)
				}
				got := strings.TrimSuffix(string(b), "\n")
				if want := paths.Replace(strings.Join(c.want, "\n")); got != want {
					t.Errorf("%s:\n got %q\nwant %q", filepath.Base(c.log), got, want)
				}
			}
		})
	}
}

// TestPngToJPEGBackground checks that transparency is blended onto the
// configured background: the fixture is half-transparent blue.
func TestPngToJPEGBackground(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "in.png")
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for i := range 64 {
		img.Set(i%8, i/8, color.NRGBA{0, 0, 255, 128})
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, src, buf.String())

	for bg, want := range map[string][3]int{"#ffffff": {127, 127, 255}, "#ff0000": {127, 0, 128}} {
		dst := filepath.Join(dir, bg[1:]+".jpg")
		if err := pngToJPEG(src, dst, 100, bg); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(dst) // #nosec G304 -- test output in a private t.TempDir()
		if err != nil {
			t.Fatal(err)
		}
		out, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		r, g, bl, _ := out.At(4, 4).RGBA()
		for i, got := range []uint32{r >> 8, g >> 8, bl >> 8} {
			if d := int(got) - want[i]; d < -6 || d > 6 { // #nosec G115 -- 8-bit channel value
				t.Errorf("background %s: channel %d = %d, want about %d", bg, i, got, want[i])
			}
		}
	}
}

func TestPngToJPEGErrors(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "in.png")
	writeTestPNG(t, src)
	bad := filepath.Join(dir, "bad.png")
	testutil.WriteFile(t, bad, "not a png")
	for name, args := range map[string][3]string{
		"missing source":  {filepath.Join(dir, "none.png"), filepath.Join(dir, "o.jpg"), "#ffffff"},
		"not a PNG":       {bad, filepath.Join(dir, "o.jpg"), "#ffffff"},
		"bad color":       {src, filepath.Join(dir, "o.jpg"), "nope"},
		"unwritable path": {src, filepath.Join(dir, "none", "o.jpg"), "#ffffff"},
	} {
		if err := pngToJPEG(args[0], args[1], 90, args[2]); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// TestSiteWriteErrors covers Site's own file errors, including the final
// rewrite of logo.svg that embeds the fonts.
func TestSiteWriteErrors(t *testing.T) {
	dir := t.TempDir()
	tpl := filepath.Join(dir, "t.svg")
	testutil.WriteFile(t, tpl, `<svg/>`)
	cfg := config.Config{Template: tpl, Output: config.OutputConfig{Formats: []string{"svg"}}}

	blocked := filepath.Join(dir, "file")
	testutil.WriteFile(t, blocked, "x")
	if err := Site(cfg, filepath.Join(blocked, "out")); err == nil {
		t.Error("output dir below a file: expected an error")
	}

	svgIsDir := filepath.Join(dir, "a")
	testutil.MustMkdir(t, filepath.Join(svgIsDir, "logo.svg"))
	if err := Site(cfg, svgIsDir); err == nil || !strings.Contains(err.Error(), "write SVG") {
		t.Errorf("logo.svg is a directory: got %v, want a write SVG error", err)
	}

	// The progress callback runs between the two writes.
	out := filepath.Join(dir, "b")
	err := Site(cfg, out, func(path string) {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		testutil.MustMkdir(t, path)
	})
	if err == nil || !strings.Contains(err.Error(), "embed fonts") {
		t.Errorf("second write fails: got %v, want an embed fonts error", err)
	}
}
