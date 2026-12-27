//go:build integration

package cli

import (
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"example.com/logo-generator/internal/testutil"
)

// TestIntegrationRealTools renders a site through the real resvg/cwebp/
// avifenc binaries — catches CLI-flag drift that stub tools can't.
// Run: make integration. INTEGRATION_REQUIRED=1 (set there and in CI) turns a
// missing tool into a failure, so the job cannot pass by skipping.
func TestIntegrationRealTools(t *testing.T) {
	for _, tool := range []string{"resvg", "cwebp", "avifenc"} {
		if _, err := exec.LookPath(tool); err != nil {
			if os.Getenv("INTEGRATION_REQUIRED") != "" {
				t.Fatalf("%s not in PATH", tool)
			}
			t.Skipf("%s not in PATH", tool)
		}
	}
	dir := t.TempDir()
	for _, d := range []string{"configs", "assets/templates", "img"} {
		testutil.MustMkdir(t, filepath.Join(dir, d))
	}
	t.Chdir(dir)
	testutil.WriteFile(t, "assets/templates/it.svg", `<svg xmlns="http://www.w3.org/2000/svg" width="120" height="60" viewBox="0 0 120 60">
  <rect width="120" height="60" fill="#ffffff"/>
  <text x="10" y="35" font-size="20">{{text1}}</text>
  <image href="{{image1}}" x="90" y="10" width="24" height="24"/>
</svg>`)
	testutil.WriteFile(t, "img/mark.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><circle cx="5" cy="5" r="5" fill="#e45842"/></svg>`)
	testutil.WriteFile(t, "configs/itest.json", `{
  "name": "itest",
  "template": "assets/templates/it.svg",
  "output": {"formats": ["svg", "png", "webp", "avif", "jpeg"]},
  "render": {"width": 240, "dpi": 96, "webpQuality": 80, "avifQuality": 70, "avifSpeed": 8},
  "text": {"text1": "IT"},
  "images": {"image1": "img/mark.svg"}
}`)
	// The remaining flags: height, fonts dir/family, system fonts, lossless.
	testutil.MustMkdir(t, "fonts")
	testutil.WriteFile(t, "configs/itest2.json", `{
  "name": "itest2",
  "template": "assets/templates/it.svg",
  "output": {"formats": ["png", "webp"]},
  "render": {"height": 30, "fontsDir": "fonts", "fontFamily": "Some Font", "skipSystemFonts": true, "webpLossless": true},
  "text": {"text1": "IT"},
  "images": {"image1": "img/mark.svg"}
}`)
	if err := runAll("configs", "output", ""); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{"svg", "png", "webp", "avif", "jpg"} {
		p := filepath.Join("output", "itest", "logo."+ext)
		if fi, err := os.Stat(p); err != nil || fi.Size() == 0 {
			t.Errorf("missing/empty output %s (err=%v)", p, err)
		}
	}
	if fi, err := os.Stat("output/itest2/logo.webp"); err != nil || fi.Size() == 0 {
		t.Errorf("missing/empty lossless webp (err=%v)", err)
	}
	// The template is 120x60; one side is set, the other follows.
	for site, want := range map[string][2]int{"itest": {240, 120}, "itest2": {60, 30}} {
		f, err := os.Open(filepath.Join("output", site, "logo.png"))
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := png.DecodeConfig(f)
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Width != want[0] || cfg.Height != want[1] {
			t.Errorf("%s: png %dx%d, want %dx%d", site, cfg.Width, cfg.Height, want[0], want[1])
		}
	}
}
