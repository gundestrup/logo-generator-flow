package server

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"example.com/logo-generator/internal/config"
	"example.com/logo-generator/internal/svgtpl"
	"example.com/logo-generator/internal/testutil"
)

const editTestTemplate = `<svg xmlns="http://www.w3.org/2000/svg"><text>{{text1}}</text></svg>`

const editTestConfig = `{
  "name": "acme",
  "template": "assets/templates/logo.svg",
  "output": {"formats": ["svg"]},
  "text": {"text1": "Acme Co", "text2": "", "text3": "", "text4": ""}
}`

func newEditTestHandler(t *testing.T) *handler {
	t.Helper()
	root := t.TempDir()
	configs := filepath.Join(root, "configs")
	testutil.MustMkdir(t, filepath.Join(root, "assets/templates"))
	testutil.MustMkdir(t, configs)
	// #nosec G306 -- test fixture file
	if err := os.WriteFile(filepath.Join(configs, "acme.json"), []byte(editTestConfig), 0o644); err != nil {
		t.Fatal(err)
	}
	// #nosec G306 -- test fixture file
	if err := os.WriteFile(filepath.Join(root, "assets/templates", "logo.svg"), []byte(editTestTemplate), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	return &handler{configsPath: configs, outDir: filepath.Join(root, "output")}
}

// doEdit drives requests through the real registered mux so route drift
// between production and tests can't go unnoticed.
func doEdit(h *handler, method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	w := httptest.NewRecorder()
	Mux(h, func() {}).ServeHTTP(w, req)
	return w
}

func TestEditSites(t *testing.T) {
	h := newEditTestHandler(t)
	w := doEdit(h, "GET", "/api/sites", "")
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	var res struct {
		Sites []siteEntry `json:"sites"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Sites) != 1 || res.Sites[0] != (siteEntry{Name: "acme", File: "acme"}) {
		t.Fatalf("sites = %+v", res.Sites)
	}
}

func TestEditSitesNameField(t *testing.T) {
	h := newEditTestHandler(t)
	// file name and config name may differ — the dropdown shows "name".
	other := strings.ReplaceAll(editTestConfig, `"name": "acme"`, `"name": "Display Name"`)
	// #nosec G306 -- test fixture file
	if err := os.WriteFile(filepath.Join(h.configsPath, "odd-file.json"), []byte(other), 0o644); err != nil {
		t.Fatal(err)
	}
	w := doEdit(h, "GET", "/api/sites", "")
	var res struct {
		Sites []siteEntry `json:"sites"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Sites) != 2 || res.Sites[1] != (siteEntry{Name: "Display Name", File: "odd-file"}) {
		t.Fatalf("sites = %+v", res.Sites)
	}
}

func TestDuplicate(t *testing.T) {
	h := newEditTestHandler(t)
	w := doEdit(h, "POST", "/api/duplicate?name=acme&to=acme-two", "")
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	b, err := os.ReadFile(filepath.Join(h.configsPath, "acme-two.json"))
	if err != nil {
		t.Fatal(err)
	}
	var probe struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(b, &probe); err != nil || probe.Name != "acme-two" {
		t.Fatalf("name = %q err=%v", probe.Name, err)
	}
	// refuses to clobber an existing file, and validates the new name.
	if w := doEdit(h, "POST", "/api/duplicate?name=acme&to=acme-two", ""); w.Code != 400 {
		t.Fatalf("clobber status %d", w.Code)
	}
	if w := doEdit(h, "POST", "/api/duplicate?name=acme&to=bad%2Fname", ""); w.Code != 400 {
		t.Fatalf("invalid name status %d", w.Code)
	}
}

func TestRename(t *testing.T) {
	h := newEditTestHandler(t)
	w := doEdit(h, "POST", "/api/rename?name=acme&to=acme-renamed", "")
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(h.configsPath, "acme.json")); !os.IsNotExist(err) {
		t.Fatal("source should be removed after rename")
	}
	b, err := os.ReadFile(filepath.Join(h.configsPath, "acme-renamed.json"))
	if err != nil {
		t.Fatal(err)
	}
	var probe struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(b, &probe); err != nil || probe.Name != "acme-renamed" {
		t.Fatalf("name = %q err=%v", probe.Name, err)
	}
	if w := doEdit(h, "POST", "/api/rename?name=acme-renamed&to=acme-renamed", ""); w.Code != 400 {
		t.Fatalf("same-name rename status %d", w.Code)
	}
	if w := doEdit(h, "POST", "/api/rename?name=acme-renamed&to=bad%2Fname", ""); w.Code != 400 {
		t.Fatalf("invalid name status %d", w.Code)
	}
}

func TestDelete(t *testing.T) {
	h := newEditTestHandler(t)
	if w := doEdit(h, "POST", "/api/delete?name=nope", ""); w.Code != 400 {
		t.Fatalf("missing file status %d", w.Code)
	}
	// refuse deleting the last remaining config
	entries, err := filepath.Glob(filepath.Join(h.configsPath, "*.json"))
	if err != nil || len(entries) == 0 {
		t.Fatal("test handler should have configs")
	}
	for _, e := range entries[:len(entries)-1] {
		if err := os.Remove(e); err != nil {
			t.Fatal(err)
		}
	}
	w := doEdit(h, "POST", "/api/delete?name="+filepath.Base(entries[len(entries)-1])[:len(filepath.Base(entries[len(entries)-1]))-5], "")
	if w.Code != 400 || !strings.Contains(w.Body.String(), "last config") {
		t.Fatalf("last-config delete: %d %s", w.Code, w.Body)
	}
	// with two configs again, delete works
	testutil.WriteFile(t, filepath.Join(h.configsPath, "extra.json"), `{"name":"extra"}`)
	if w := doEdit(h, "POST", "/api/delete?name=extra", ""); w.Code != 200 {
		t.Fatalf("delete status %d: %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(h.configsPath, "extra.json")); !os.IsNotExist(err) {
		t.Fatal("config should be removed")
	}
}

func TestEditSite(t *testing.T) {
	h := newEditTestHandler(t)
	w := doEdit(h, "GET", "/api/site?name=acme", "")
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	var res struct {
		Config   string `json:"config"`
		Template string `json:"template"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Config, `"name": "acme"`) || !strings.Contains(res.Template, "{{text1}}") {
		t.Fatal("site response missing config or template")
	}
}

func TestEditSiteBadName(t *testing.T) {
	h := newEditTestHandler(t)
	if w := doEdit(h, "GET", "/api/site?name=../x", ""); w.Code != 400 {
		t.Fatalf("status %d", w.Code)
	}
}

func TestEditPreview(t *testing.T) {
	h := newEditTestHandler(t)
	w := doEdit(h, "POST", "/api/preview", strings.ReplaceAll(editTestConfig, "Acme Co", "New Name"))
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var res struct {
		SVG string `json:"svg"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.SVG, "New Name") {
		t.Fatalf("preview missing edited text: %s", res.SVG)
	}
}

func TestEditPreviewErrors(t *testing.T) {
	h := newEditTestHandler(t)
	for _, body := range []string{`{`, `{"name":"BAD!"}`, `{"name":"acme","unknown":1}`} {
		if w := doEdit(h, "POST", "/api/preview", body); w.Code != 400 {
			t.Fatalf("body %q: status %d", body, w.Code)
		}
	}
}

func TestEditSave(t *testing.T) {
	h := newEditTestHandler(t)
	w := doEdit(h, "POST", "/api/save?name=acme", editTestConfig)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	b, err := os.ReadFile(filepath.Join(h.configsPath, "acme.json"))
	if err != nil || !strings.Contains(string(b), "Acme Co") {
		t.Fatalf("saved file: %v %q", err, b)
	}
}

func TestEditSaveRejectsInvalid(t *testing.T) {
	h := newEditTestHandler(t)
	if w := doEdit(h, "POST", "/api/save?name=bad%2Fname", editTestConfig); w.Code != 400 {
		t.Fatalf("bad name: status %d", w.Code)
	}
	if w := doEdit(h, "POST", "/api/save?name=acme", `{`); w.Code != 400 {
		t.Fatalf("bad json: status %d", w.Code)
	}
}

func TestEditRenderAll(t *testing.T) {
	h := newEditTestHandler(t)
	w := doEdit(h, "POST", "/api/render", editTestConfig)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	out := filepath.Join(h.outDir, "acme", "logo.svg")
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("expected %s", out)
	}
}

func TestEditRenderAllSSE(t *testing.T) {
	h := newEditTestHandler(t)
	req := httptest.NewRequest("POST", "/api/render", strings.NewReader(editTestConfig))
	req.Header.Set("Accept", "text/event-stream")
	w := httptest.NewRecorder()
	Mux(h, func() {}).ServeHTTP(w, req)
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("content-type %q, want event-stream", ct)
	}
	body := w.Body.String()
	if !strings.Contains(body, `data: {"file":"logo.svg"}`) {
		t.Fatalf("missing progress frame: %q", body)
	}
	if !strings.Contains(body, `data: {"done":true,"files":["acme/logo.svg"]}`) {
		t.Fatalf("missing done frame: %q", body)
	}
}

func TestOutputFile(t *testing.T) {
	h := newEditTestHandler(t)
	// #nosec G301 -- test fixture in a private t.TempDir().
	testutil.MustMkdir(t, filepath.Join(h.outDir, "acme"))
	// #nosec G306 -- test fixture in a private t.TempDir().
	if err := os.WriteFile(filepath.Join(h.outDir, "acme", "logo.svg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w := doEdit(h, "GET", "/out/acme/logo.svg", ""); w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	if w := doEdit(h, "GET", "/out/../configs/acme.json", ""); w.Code == 200 {
		t.Fatal("traversal was served")
	}
}

func TestEditAssets(t *testing.T) {
	h := newEditTestHandler(t)
	// #nosec G301 -- test fixture dir
	testutil.MustMkdir(t, "assets/images")
	// #nosec G306 -- test fixture file
	if err := os.WriteFile("assets/images/badge.svg", []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := doEdit(h, "GET", "/api/images", "")
	var res struct {
		Images []struct {
			Name string `json:"name"`
			Path string `json:"path"`
			SVG  bool   `json:"svg"`
		} `json:"images"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Images) != 1 || res.Images[0].Name != "badge.svg" || !res.Images[0].SVG {
		t.Fatalf("images = %+v", res.Images)
	}
	// fonts dir missing → empty list, not an error
	w = doEdit(h, "GET", "/api/fonts", "")
	if w.Code != 200 {
		t.Fatalf("fonts status %d", w.Code)
	}
	// asset file serves + rejects non-asset paths
	if w := doEdit(h, "GET", "/asset/images/badge.svg", ""); w.Code != 200 {
		t.Fatalf("asset status %d", w.Code)
	}
	if w := doEdit(h, "GET", "/asset/../configs/acme.json", ""); w.Code == 200 {
		t.Fatal("asset traversal was served")
	}
}

func TestEditPreviewObjectSlots(t *testing.T) {
	h := newEditTestHandler(t)
	cfg := `{"name":"acme","template":"assets/templates/logo.svg","output":{"formats":["svg"]},
		"text":{"text1":{"text":"Styled","color":"#ff0000"},"text2":"","text3":"","text4":""}}`
	w := doEdit(h, "POST", "/api/preview", cfg)
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var res struct {
		SVG string `json:"svg"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.SVG, `<tspan fill="#ff0000">Styled</tspan>`) {
		t.Fatalf("missing tspan: %s", res.SVG)
	}
}

func TestEditPing(t *testing.T) {
	h := &handler{configsPath: t.TempDir(), outDir: t.TempDir()}
	w := doEdit(h, "GET", "/api/ping", "")
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	var p struct {
		App string `json:"app"`
		PID int    `json:"pid"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p.App != "logo-generator" || p.PID <= 0 {
		t.Fatalf("unexpected ping: %+v", p)
	}
}

func TestStopStaleEditor(t *testing.T) {
	var gotShutdown bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ping":
			writeJSON(w, 200, map[string]any{"app": "logo-generator", "pid": 123})
		case "/api/shutdown":
			gotShutdown = true
			writeJSON(w, 200, map[string]bool{"ok": true})
		}
	}))
	defer srv.Close()
	if !stopStaleEditor(strings.TrimPrefix(srv.URL, "http://")) {
		t.Fatal("expected stale editor to be stopped")
	}
	if !gotShutdown {
		t.Fatal("shutdown endpoint was never called")
	}
}

func TestStopStaleEditorForeign(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]string{"app": "other"})
	}))
	defer srv.Close()
	if stopStaleEditor(strings.TrimPrefix(srv.URL, "http://")) {
		t.Fatal("foreign process must not be stopped")
	}
	// Nothing listening at all.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	if stopStaleEditor(addr) {
		t.Fatal("dead port must not report success")
	}
}

func TestEditIndex(t *testing.T) {
	h := &handler{configsPath: t.TempDir(), outDir: t.TempDir()}
	w := doEdit(h, "GET", "/", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "<html") {
		t.Fatalf("index status %d", w.Code)
	}
}

func TestTplAnalyze(t *testing.T) {
	dir := t.TempDir()
	tpl := filepath.Join(dir, "t.svg")
	svg := `<svg viewBox="0 0 10 20"><rect id="Box" x="1" y="2" width="3" height="4"/><text id="T">{{text1}}</text></svg>`
	if err := os.WriteFile(tpl, []byte(svg), 0o600); err != nil {
		t.Fatal(err)
	}
	h := &handler{configsPath: dir, outDir: dir}
	body, _ := json.Marshal(map[string]string{"template": tpl})
	w := doEdit(h, "POST", "/api/template-analyze", string(body))
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	var res struct {
		Elements []svgtpl.Element `json:"elements"`
		ViewBox  []string         `json:"viewBox"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Elements) != 2 || res.Elements[0].ID != "Box" {
		t.Fatalf("unexpected elements: %+v", res.Elements)
	}
	if len(res.ViewBox) != 4 || res.ViewBox[3] != "20" {
		t.Fatalf("viewBox %+v", res.ViewBox)
	}
	// Missing template path → 400.
	w = doEdit(h, "POST", "/api/template-analyze", `{"template":""}`)
	if w.Code != 400 {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestTplInvalidXML(t *testing.T) {
	dir := t.TempDir()
	tpl := filepath.Join(dir, "t.svg")
	if err := os.WriteFile(tpl, []byte(`<svg><rect id="Box"></svg>`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := &handler{configsPath: dir, outDir: dir}
	cfg := `{"name":"s","template":"` + tpl + `","output":{"formats":["svg"]}}`
	for target, body := range map[string]string{
		"/api/template-analyze": cfg,
		"/api/template-fill":    `{"config":` + cfg + `,"mapping":{"image1":"Box"}}`,
	} {
		w := doEdit(h, "POST", target, body)
		if w.Code != 400 || !strings.Contains(w.Body.String(), "template is not valid XML: line 1") {
			t.Errorf("%s: %d %s", target, w.Code, w.Body)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "t-filled.svg")); err == nil {
		t.Error("a rejected template must not be written")
	}
}

func TestTplFill(t *testing.T) {
	dir := t.TempDir()
	tpl := filepath.Join(dir, "t.svg")
	svg := `<svg><rect id="Box" x="0" y="0" width="10" height="10"/></svg>`
	if err := os.WriteFile(tpl, []byte(svg), 0o600); err != nil {
		t.Fatal(err)
	}
	h := &handler{configsPath: dir, outDir: dir}
	cfg := `{"name":"s","template":"` + tpl + `","output":{"formats":["svg"]}}`
	body, _ := json.Marshal(tplFillReq{
		Config:  json.RawMessage(cfg),
		Mapping: map[string]string{"image1": "Box"},
	})
	w := doEdit(h, "POST", "/api/template-fill", string(body))
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	filled, err := os.ReadFile(filepath.Join(dir, "t-filled.svg")) // #nosec G304 -- fixed name inside t.TempDir
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(filled), `{{image1}}`) {
		t.Fatalf("filled template missing slot: %s", filled)
	}
	// Invalid slot name → 400.
	body, _ = json.Marshal(tplFillReq{Config: json.RawMessage(cfg), Mapping: map[string]string{"image9": "Box"}})
	if w = doEdit(h, "POST", "/api/template-fill", string(body)); w.Code != 400 {
		t.Fatalf("invalid slot: expected 400, got %d", w.Code)
	}
	// Out path escaping assets/templates/ → 400.
	body, _ = json.Marshal(tplFillReq{Config: json.RawMessage(cfg), Mapping: map[string]string{"image1": "Box"}, Out: "../x.svg"})
	if w = doEdit(h, "POST", "/api/template-fill", string(body)); w.Code != 400 {
		t.Fatalf("bad out: expected 400, got %d", w.Code)
	}
}

func TestListenWhenFree(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	got, err := listenWhenFree(addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_ = got.Close()
	// Held port → times out.
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	if _, err := listenWhenFree(held.Addr().String(), 200*time.Millisecond); err == nil {
		t.Fatal("expected timeout error for held port")
	}
}

func TestPreviewFontFaces(t *testing.T) {
	h := &handler{configsPath: t.TempDir(), outDir: t.TempDir()}
	svg := `<svg xmlns="http://www.w3.org/2000/svg"><text>hi</text></svg>`
	cfg := config.Config{}
	cfg.Render.FontFamily = "Fam"
	cfg.Render.FontFiles = []string{"assets/fonts/x.ttf"}
	out := h.injectFontFaces(svg, cfg)
	if !strings.Contains(out, `<style>@font-face`) || !strings.Contains(out, `/asset/fonts/x.ttf`) {
		t.Fatalf("missing @font-face: %s", out)
	}
	if !strings.Contains(out, `font-family:'Fam'`) {
		t.Fatalf("missing family: %s", out)
	}
	// Fonts outside assets/fonts are not servable → skipped.
	cfg.Render.FontFiles = []string{"/elsewhere/x.ttf"}
	if out := h.injectFontFaces(svg, cfg); strings.Contains(out, "@font-face") {
		t.Fatalf("outside font should be skipped: %s", out)
	}
	// Self-closing <svg/> must not be modified.
	if out := h.injectFontFaces(`<svg xmlns="http://www.w3.org/2000/svg"/>`, cfg); strings.Contains(out, "<style>") {
		t.Fatalf("self-closing svg modified: %s", out)
	}
}

func TestFontIndexAndMarkupFaces(t *testing.T) {
	dir := t.TempDir()
	testutil.MakeFont(t, dir, "mark.ttf", "MarkFam")
	h := &handler{configsPath: t.TempDir(), outDir: t.TempDir(), fontsDir: dir}
	idx := h.fontIndex(dir)
	if idx["MarkFam"] == "" {
		t.Fatalf("fontIndex missing MarkFam: %v", idx)
	}
	// A font-family used by the SVG (e.g. a [font:] run or template text)
	// resolves through the index into an @font-face rule.
	svg := `<svg xmlns="http://www.w3.org/2000/svg"><tspan font-family="MarkFam">x</tspan></svg>`
	out := h.injectFontFaces(svg, config.Config{})
	if !strings.Contains(out, `font-family:'MarkFam'`) || !strings.Contains(out, `/asset/fonts/mark.ttf`) {
		t.Fatalf("index font not injected: %s", out)
	}
	// Comma fallback lists try each candidate.
	svg = `<svg xmlns="http://www.w3.org/2000/svg"><tspan font-family="Nope, MarkFam, sans">x</tspan></svg>`
	if out := h.injectFontFaces(svg, config.Config{}); !strings.Contains(out, `'MarkFam'`) {
		t.Fatalf("fallback family not resolved: %s", out)
	}
}

func TestServeEditEndToEnd(t *testing.T) {
	root := t.TempDir()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- Serve(root, root, addr, "test") }()

	// Poll ping until the server is up.
	var ping []byte
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get("http://" + addr + "/api/ping") // #nosec G107 -- loopback test
		if err == nil {
			ping, _ = io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(string(ping), `"app":"logo-generator"`) {
		t.Fatalf("server never came up; ping = %s", ping)
	}
	resp, err := http.Post("http://"+addr+"/api/shutdown", "", nil) // #nosec G107 -- loopback test
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serveEdit: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown did not return")
	}
}

func TestEditShutdownEndpoint(t *testing.T) {
	called := make(chan struct{}, 1)
	h := newEditTestHandler(t)
	mux := Mux(h, func() { called <- struct{}{} })
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/shutdown", nil))
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	select {
	case <-called:
	case <-time.After(time.Second):
		t.Fatal("shutdown callback not invoked")
	}
}

func TestEditMethodNotAllowed(t *testing.T) {
	h := newEditTestHandler(t)
	if w := doEdit(h, "POST", "/api/sites", "{}"); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status %d", w.Code)
	}
}

func TestEditSitesMissingDir(t *testing.T) {
	h := &handler{configsPath: filepath.Join(t.TempDir(), "missing")}
	if w := doEdit(h, "GET", "/api/sites", ""); w.Code == 200 {
		t.Fatal("missing configs dir should fail")
	}
}

func TestEditSiteErrors(t *testing.T) {
	h := newEditTestHandler(t)
	for _, target := range []string{"/api/site", "/api/site?name=../x", "/api/site?name=ghost"} {
		if w := doEdit(h, "GET", target, ""); w.Code == 200 {
			t.Fatalf("%s: expected error status", target)
		}
	}
}

func TestEditBadBodies(t *testing.T) {
	h := newEditTestHandler(t)
	for _, target := range []string{"/api/preview", "/api/render", "/api/template-analyze", "/api/template-fill"} {
		if w := doEdit(h, "POST", target, "{oops"); w.Code == 200 {
			t.Fatalf("%s: bad JSON should fail", target)
		}
	}
}

func TestEditSaveErrors(t *testing.T) {
	h := newEditTestHandler(t)
	if w := doEdit(h, "POST", "/api/save", "{}"); w.Code == 200 {
		t.Fatal("missing name should fail")
	}
	if w := doEdit(h, "POST", "/api/save?name=acme", "{oops"); w.Code == 200 {
		t.Fatal("bad JSON should fail")
	}
}

func TestEditRenderAllMissingTools(t *testing.T) {
	h := newEditTestHandler(t)
	t.Setenv("PATH", t.TempDir()) // no resvg/cwebp/avifenc on PATH
	cfg := `{"name":"acme","template":"assets/templates/logo.svg","output":{"formats":["svg","png"]}}`
	if w := doEdit(h, "POST", "/api/render", cfg); w.Code == 200 {
		t.Fatal("missing tools should fail at preflight")
	}
}

func TestAssetFileGuardsAndCache(t *testing.T) {
	h := newEditTestHandler(t)
	testutil.MustMkdir(t, filepath.Join("assets", "images"))
	testutil.WriteFile(t, filepath.Join("assets", "images", "mark.png"), "x")
	w := doEdit(h, "GET", "/asset/images/mark.png", "")
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	if got := w.Header().Get("Cache-Control"); !strings.Contains(got, "max-age=3600") {
		t.Fatalf("Cache-Control = %q", got)
	}
	for _, target := range []string{"/asset/nope/x.png", "/asset/images/../../etc/passwd"} {
		if w := doEdit(h, "GET", target, ""); w.Code == 200 {
			t.Fatalf("%s should not be served", target)
		}
	}
}

func TestCSSSafe(t *testing.T) {
	if got := cssSafe(`a'b;c{d}\e`); got != "abcde" {
		t.Fatalf("cssSafe = %q", got)
	}
}

// TestAnchoredPath tests the guard itself: over HTTP, ServeMux and
// http.ServeFile also reject "..", which would hide a broken guard.
func TestAnchoredPath(t *testing.T) {
	for in, want := range map[string]string{
		"images/a.svg":            "images/a.svg",
		"/images/a.svg/":          "images/a.svg",
		"../secret":               "secret",
		"images/../../../etc/pwd": "etc/pwd",
		"..":                      "",
	} {
		if got := filepath.ToSlash(anchoredPath(in)); got != want {
			t.Errorf("anchoredPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTplFillOutPath(t *testing.T) {
	h := newEditTestHandler(t)
	testutil.WriteFile(t, "assets/templates/box.svg", `<svg><rect id="Box" width="10" height="10"/></svg>`)
	fill := func(out string) int {
		body, err := json.Marshal(tplFillReq{
			Config:  json.RawMessage(`{"name":"s","template":"assets/templates/box.svg"}`),
			Mapping: map[string]string{"image1": "Box"},
			Out:     out,
		})
		if err != nil {
			t.Fatal(err)
		}
		return doEdit(h, "POST", "/api/template-fill", string(body)).Code
	}
	// Each path breaks exactly one of the three rules.
	for _, out := range []string{"configs/x.svg", "assets/templates/../x.svg", "assets/templates/x.json"} {
		if code := fill(out); code != http.StatusBadRequest {
			t.Errorf("out %q: status %d, want 400", out, code)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("out %q was written", out)
		}
	}
	if code := fill("assets/templates/ok.svg"); code != http.StatusOK {
		t.Fatalf("valid out: status %d", code)
	}
	if _, err := os.Stat("assets/templates/ok.svg"); err != nil {
		t.Error(err)
	}
	if code := fill("assets/templates/none/x.svg"); code != http.StatusBadRequest {
		t.Errorf("missing folder: status %d, want 400", code)
	}
}

func TestFontsCSS(t *testing.T) {
	h := newEditTestHandler(t)
	if w := doEdit(h, "GET", "/fonts.css", ""); w.Code != http.StatusOK || w.Body.Len() != 0 {
		t.Fatalf("no fonts: status %d, body %q", w.Code, w.Body)
	}
	testutil.MustMkdir(t, "assets/fonts")
	testutil.MakeFont(t, "assets/fonts", "b file.ttf", "Beta")
	testutil.MakeFont(t, "assets/fonts", "a.ttf", "Al'pha")
	w := doEdit(h, "GET", "/fonts.css", "")
	want := `@font-face{font-family:'Alpha';font-display:swap;src:url('/asset/fonts/a.ttf')}` +
		`@font-face{font-family:'Beta';font-display:swap;src:url('/asset/fonts/b%20file.ttf')}`
	if got := w.Body.String(); got != want {
		t.Errorf("css:\n got %s\nwant %s", got, want)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
		t.Errorf("Content-Type = %q", ct)
	}
	if w := doEdit(h, "GET", "/asset/fonts/b%20file.ttf", ""); w.Code != http.StatusOK {
		t.Errorf("font URL from the CSS: status %d", w.Code)
	}
}

func TestStaticAssets(t *testing.T) {
	h := newEditTestHandler(t)
	for _, p := range []string{"/favicon.ico", "/static/app.js", "/static/vendor/bulma.min.css", "/static/vendor/alpine-csp.min.js"} {
		if w := doEdit(h, "GET", p, ""); w.Code != http.StatusOK || w.Body.Len() == 0 {
			t.Errorf("%s: status %d, %d bytes", p, w.Code, w.Body.Len())
		}
	}
}

func TestGuard(t *testing.T) {
	h := newEditTestHandler(t)
	const addr = "127.0.0.1:8181"
	g := guard(Mux(h, func() {}), addr)
	for _, c := range []struct {
		name, method, host, origin, site string
		want                             int
	}{
		{"editor page", "POST", addr, "http://" + addr, "same-origin", 200},
		{"localhost", "POST", "localhost:8181", "http://localhost:8181", "same-origin", 200},
		{"no browser headers", "POST", addr, "", "", 200},
		{"other website", "POST", addr, "https://evil.example", "cross-site", 403},
		{"other website, old browser", "POST", addr, "https://evil.example", "", 403},
		{"other local port", "POST", addr, "http://127.0.0.1:3000", "same-site", 403},
		{"rebound host name", "POST", "evil.example:8181", "http://evil.example:8181", "same-origin", 403},
		{"rebound read", "GET", "evil.example:8181", "", "", 403},
	} {
		target := "/api/preview"
		if c.method == "GET" {
			target = "/api/sites"
		}
		req := httptest.NewRequest(c.method, target, strings.NewReader(editTestConfig))
		req.Host = c.host
		if c.origin != "" {
			req.Header.Set("Origin", c.origin)
		}
		if c.site != "" {
			req.Header.Set("Sec-Fetch-Site", c.site)
		}
		w := httptest.NewRecorder()
		g.ServeHTTP(w, req)
		if w.Code != c.want {
			t.Errorf("%s: status %d, want %d", c.name, w.Code, c.want)
		}
	}
}

func TestEditRenderUsesSavedTools(t *testing.T) {
	h := newEditTestHandler(t)
	posted := strings.Replace(editTestConfig, `"output"`, `"tools": {"resvg": "./posted-tool"}, "output"`, 1)
	saved := strings.Replace(editTestConfig, `"output"`, `"tools": {"resvg": "./saved-tool"}, "output"`, 1)
	// #nosec G306 -- test fixture file
	if err := os.WriteFile(filepath.Join(h.configsPath, "acme.json"), []byte(saved), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := h.savedTools("acme").Resvg; got != "./saved-tool" {
		t.Fatalf("saved tools = %q", got)
	}
	for _, name := range []string{"", "missing", "../acme"} {
		if got := h.savedTools(name); got != (config.ToolConfig{}) {
			t.Fatalf("savedTools(%q) = %+v", name, got)
		}
	}
	// The posted tool must not run, with or without a saved config to use.
	marker := filepath.Join(t.TempDir(), "ran")
	// #nosec G306 -- executable test stub
	if err := os.WriteFile("posted-tool", []byte("#!/bin/sh\n: > '"+marker+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	posted = strings.Replace(posted, `["svg"]`, `["png"]`, 1)
	t.Setenv("PATH", t.TempDir())
	for _, target := range []string{"/api/render", "/api/render?name=acme"} {
		doEdit(h, "POST", target, posted)
		if _, err := os.Stat(marker); err == nil {
			t.Fatalf("%s ran the posted tool", target)
		}
	}
}
