// Package server hosts the loopback browser editor (-ui): config CRUD,
// live SVG preview, template mapping, and on-demand raster renders.
package server

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"example.com/logo-generator/internal/config"
	"example.com/logo-generator/internal/fonts"
	"example.com/logo-generator/internal/render"
	"example.com/logo-generator/internal/svgtpl"
)

//go:embed static
var staticFS embed.FS

// Mux builds the editor's route table; kept separate from Serve so
// tests exercise the real registered routes instead of re-dispatching.
// Mux builds the editor's route table; kept separate from Serve so
// tests exercise the real registered routes instead of re-dispatching.
func Mux(h *handler, onShutdown func()) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", h.index)
	mux.HandleFunc("GET /favicon.ico", h.favicon)
	sub, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/",
		cacheStatic(http.FileServerFS(sub))))
	mux.HandleFunc("GET /api/sites", h.sites)
	mux.HandleFunc("GET /api/site", h.site)
	mux.HandleFunc("GET /api/images", h.assetList("assets/images", "images"))
	mux.HandleFunc("GET /api/fonts", h.assetList("assets/fonts", "fonts"))
	mux.HandleFunc("GET /api/templates", h.assetList("assets/templates", "templates"))
	mux.HandleFunc("GET /fonts.css", h.fontsCSS)
	mux.HandleFunc("GET /asset/", h.assetFile)
	mux.HandleFunc("GET /out/", h.outputFile)
	mux.HandleFunc("POST /api/template-analyze", h.tplAnalyze)
	mux.HandleFunc("POST /api/template-fill", h.tplFill)
	mux.HandleFunc("POST /api/preview", h.preview)
	mux.HandleFunc("POST /api/render", h.renderAll)
	mux.HandleFunc("POST /api/save", h.save)
	mux.HandleFunc("POST /api/duplicate", h.duplicate)
	mux.HandleFunc("POST /api/rename", h.rename)
	mux.HandleFunc("POST /api/delete", h.deleteConfig)
	mux.HandleFunc("GET /api/ping", h.ping)
	mux.HandleFunc("POST /api/shutdown", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		go onShutdown()
	})
	return mux
}

// guard rejects requests another website could make through the user's
// browser. A loopback listener alone does not stop those: a page can post to
// 127.0.0.1, or point its own host name there (DNS rebinding) and read the
// replies. So the Host must be the editor's own, and a cross-origin request
// that changes anything is refused. Requests without browser headers (the
// stale-instance shutdown, curl) pass.
func guard(next http.Handler, addr string) http.Handler {
	hosts := map[string]bool{addr: true}
	if _, port, err := net.SplitHostPort(addr); err == nil {
		hosts[net.JoinHostPort("localhost", port)] = true
	}
	protected := http.NewCrossOriginProtection().Handler(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hosts[r.Host] {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		protected.ServeHTTP(w, r)
	})
}

// Serve starts the loopback-only browser editor: pick a site, edit its
// JSON config, see the rendered SVG update live, and run the full raster
// pipeline into output/<name>/ on demand.
func Serve(configsPath, outDir, addr, version string) error {
	h := &handler{configsPath: configsPath, outDir: outDir, version: version}
	srv := &http.Server{} // #nosec G112 -- loopback dev tool
	srv.Handler = guard(Mux(h, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}), addr)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		if !stopStaleEditor(addr) {
			return fmt.Errorf("editor: %w (port held by a different process?)", err)
		}
		if ln, err = listenWhenFree(addr, 3*time.Second); err != nil {
			return err
		}
	}
	fmt.Println("editor: http://" + addr + "/  (Ctrl+C to stop)")
	// nosemgrep: go.lang.security.audit.net.use-tls.use-tls
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) { // #nosec G114 -- loopback dev tool
		return err
	}
	return nil
}

// ping identifies this editor so a newly started instance can recognise (and
// stop) a stale process still holding the port.
func (h *handler) ping(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"app":     "logo-generator",
		"version": h.version,
		"pid":     os.Getpid(),
	})
}

// stopStaleEditor asks a previous logo-generator editor on addr to shut down.
// Returns false if whatever holds the port isn't this program.
func stopStaleEditor(addr string) bool {
	cli := &http.Client{Timeout: 500 * time.Millisecond}
	res, err := cli.Get("http://" + addr + "/api/ping") // NOSONAR -- loopback-only dev tool, addr is always 127.0.0.1
	if err != nil {
		return false
	}
	defer func() { _ = res.Body.Close() }()
	var p struct {
		App     string `json:"app"`
		Version string `json:"version"`
		PID     int    `json:"pid"`
	}
	if json.NewDecoder(res.Body).Decode(&p) != nil || p.App != "logo-generator" {
		return false
	}
	resp, err := cli.Post("http://"+addr+"/api/shutdown", "", nil) // NOSONAR -- loopback-only dev tool, addr is always 127.0.0.1
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	fmt.Printf("editor: stopped previous instance (pid %d, v%s)\n", p.PID, p.Version)
	return true
}

func listenWhenFree(addr string, timeout time.Duration) (net.Listener, error) {
	deadline := time.Now().Add(timeout)
	for {
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			return ln, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("editor: port still busy after stopping previous instance: %w", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

type handler struct {
	version     string
	configsPath string
	outDir      string
	fontsDir    string // assets/fonts unless overridden (tests)
	fontMu      sync.Mutex
	fontIdx     map[string]string
	fontIdxAt   time.Time
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func jsonErr(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
}

func (h *handler) configPath(name string) (string, error) {
	if !config.ValidSiteName(name) {
		return "", fmt.Errorf("invalid site name %q", name)
	}
	return filepath.Join(h.configsPath, name+".json"), nil
}

func (h *handler) index(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	b, _ := staticFS.ReadFile("static/index.html")
	// nosemgrep: go.lang.security.audit.xss.no-direct-write-to-responsewriter.no-direct-write-to-responsewriter -- serving fixed embedded bytes, not user input
	_, _ = w.Write(b)
}

// cacheStatic makes embedded UI assets revalidate every load — the same
// URL serves different bytes after a rebuild, and a long max-age once
// stranded a stale app.js in the browser for an hour.
func cacheStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
	})
}

func (h *handler) favicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	http.ServeFileFS(w, r, staticFS, "static/favicon.svg")
}

// siteEntry is one configs/*.json file: file is the API key (basename
// without .json), name is the config's own "name" field shown in the UI.
type siteEntry struct {
	Name string `json:"name"`
	File string `json:"file"`
}

func (h *handler) sites(w http.ResponseWriter, _ *http.Request) {
	files, err := config.Files(h.configsPath)
	if err != nil {
		jsonErr(w, err)
		return
	}
	sites := make([]siteEntry, 0, len(files))
	for _, f := range files {
		e := siteEntry{File: strings.TrimSuffix(filepath.Base(f), ".json")}
		if b, rerr := os.ReadFile(f); rerr == nil { // #nosec G304 -- f comes from config.Files under configsPath
			var probe struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(b, &probe) == nil {
				e.Name = probe.Name
			}
		}
		if e.Name == "" {
			e.Name = e.File
		}
		sites = append(sites, e)
	}
	writeJSON(w, http.StatusOK, map[string]any{"sites": sites})
}

func (h *handler) site(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	path, err := h.configPath(name)
	if err != nil {
		jsonErr(w, err)
		return
	}
	raw, err := os.ReadFile(path) // #nosec G304 -- name is regex-validated, path joins configsPath
	if err != nil {
		jsonErr(w, err)
		return
	}
	var tpl string
	var cfg config.Config
	if json.Unmarshal(raw, &cfg) == nil && cfg.Template != "" {
		if b, rerr := os.ReadFile(cfg.Template); rerr == nil { // #nosec G304 -- template path comes from the site config
			tpl = string(b)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":     name,
		"config":   string(raw),
		"template": tpl,
	})
}

func (h *handler) preview(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		jsonErr(w, err)
		return
	}
	cfg, err := config.Parse(body)
	if err != nil {
		jsonErr(w, err)
		return
	}
	svg, err := render.Template(cfg)
	if err != nil {
		jsonErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"svg": h.injectFontFaces(string(svg), cfg)})
}

var fontFamilyVal = regexp.MustCompile(
	`font-family="([^"]*)"|font-family='([^']*)'|font-family\s*:\s*((?:&[#a-zA-Z0-9]+;|[^;}])*)`)

// fontsCSS serves @font-face rules for every font under the fonts dir so
// the editor chrome (pickers, previews) can render each family.
func (h *handler) fontsCSS(w http.ResponseWriter, _ *http.Request) {
	dir := h.fontsDir
	if dir == "" {
		dir = "assets/fonts"
	}
	var rules strings.Builder
	names := make([]string, 0, 8)
	for fam := range h.fontIndex(dir) {
		names = append(names, fam)
	}
	sort.Strings(names)
	for _, fam := range names {
		fmt.Fprintf(&rules, `@font-face{font-family:'%s';font-display:swap;src:url('/asset/fonts/%s')}`,
			cssSafe(fam), url.PathEscape(filepath.Base(h.fontIndex(dir)[fam])))
	}
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	// nosemgrep: go.lang.security.audit.xss.no-io-writestring-to-responsewriter.no-io-writestring-to-responsewriter -- generated fonts.css served as text/css from local font metadata
	_, _ = io.WriteString(w, rules.String())
}

// injectFontFaces adds <style>@font-face</style> rules covering every
// font-family the SVG references — configured files plus anything matching
// an assets/fonts file — so the browser preview renders custom fonts.
// Rasters don't need it: resvg loads the same files via --use-font-file.
func (h *handler) injectFontFaces(svg string, cfg config.Config) string {
	dir := h.fontsDir
	if dir == "" {
		dir = "assets/fonts"
	}
	fams := h.svgFontFaces(svg, cfg, dir)
	if len(fams) == 0 {
		return svg
	}
	names := make([]string, 0, len(fams))
	for fam := range fams {
		names = append(names, fam)
	}
	sort.Strings(names)
	var rules strings.Builder
	for _, fam := range names {
		fmt.Fprintf(&rules, `@font-face{font-family:'%s';font-display:swap;src:url('/asset/fonts/%s')}`,
			fam, url.PathEscape(filepath.Base(fams[fam])))
	}
	return spliceStyleTag(svg, rules.String())
}

// svgFontFaces collects family → font file for every family the SVG
// references: configured fontFiles first, then assets/fonts matches.
func (h *handler) svgFontFaces(svg string, cfg config.Config, dir string) map[string]string {
	fams := map[string]string{}
	for _, f := range cfg.Render.FontFiles {
		if filepath.ToSlash(filepath.Dir(f)) != filepath.ToSlash(dir) {
			continue
		}
		fam := fonts.FamilyName(f)
		if fam == "" {
			fam = cfg.Render.FontFamily
		}
		if fam = cssSafe(fam); fam != "" {
			fams[fam] = f
		}
	}
	for _, m := range fontFamilyVal.FindAllStringSubmatch(svg, -1) {
		v := m[1]
		if v == "" {
			v = m[2]
		}
		if v == "" {
			v = m[3]
		}
		for _, fam := range strings.Split(html.UnescapeString(v), ",") {
			fam = cssSafe(strings.TrimSpace(fam))
			if fam == "" || fams[fam] != "" {
				continue
			}
			if p := h.fontIndex(dir)[fam]; p != "" {
				fams[fam] = p
			}
		}
	}
	return fams
}

// spliceStyleTag injects <style>…</style> just inside the root <svg> tag.
func spliceStyleTag(svg, rules string) string {
	i := strings.Index(svg, "<svg")
	if i < 0 {
		return svg
	}
	j := strings.Index(svg[i:], ">")
	if j < 0 {
		return svg
	}
	j += i
	if svg[j-1] == '/' { // self-closing <svg/> — nothing to style
		return svg
	}
	return svg[:j+1] + "<style>" + rules + "</style>" + svg[j+1:]
}

// cssSafe strips characters that could break out of a single-quoted CSS
// declaration — family names and URLs come from font files on disk.
func cssSafe(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`';{}\\`, r) {
			return -1
		}
		return r
	}, s)
}

// fontIndex maps font family → file for everything parseable under dir,
// rebuilt when the directory's mtime changes (fonts are dropped in ad hoc).
func (h *handler) fontIndex(dir string) map[string]string {
	st, err := os.Stat(dir)
	h.fontMu.Lock()
	defer h.fontMu.Unlock()
	if err == nil && h.fontIdx != nil && st.ModTime().Equal(h.fontIdxAt) {
		return h.fontIdx
	}
	idx := fonts.Index(dir)
	h.fontIdx, h.fontIdxAt = idx, time.Time{}
	if err == nil {
		h.fontIdxAt = st.ModTime()
	}
	return idx
}

// savedTools returns the tools block of the config file on disk. The render
// endpoint runs these programs, so their paths never come from the request.
// site only selects among the files that exist; no path is built from it.
func (h *handler) savedTools(site string) config.ToolConfig {
	files, err := config.Files(h.configsPath)
	if err != nil {
		return config.ToolConfig{}
	}
	for _, f := range files {
		if strings.TrimSuffix(filepath.Base(f), ".json") != site {
			continue
		}
		if cfg, err := config.Load(f); err == nil {
			return cfg.Tools
		}
	}
	return config.ToolConfig{}
}

func (h *handler) renderAll(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		jsonErr(w, err)
		return
	}
	cfg, err := config.Parse(body)
	if err != nil {
		jsonErr(w, err)
		return
	}
	saved := h.savedTools(r.URL.Query().Get("name"))
	if cfg.Tools != saved {
		fmt.Println("editor: using the tools from the saved config; save it to change them")
	}
	cfg.Tools = saved
	files := make([]string, 0, len(cfg.Output.Formats))
	for _, f := range cfg.Output.Formats {
		if norm := config.NormalizeFormat(f); norm != "" {
			files = append(files, cfg.Name+"/logo."+norm)
		}
	}
	if !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		if err := render.Site(cfg, filepath.Join(h.outDir, cfg.Name)); err != nil {
			jsonErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"files": files})
		return
	}
	// SSE progress: one data: {"file":…} frame per written file, then a
	// final {"done":true,"files":[…]} (or {"error":…}) frame.
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusServiceUnavailable)
		return
	}
	send := func(v any) {
		b, _ := json.Marshal(v)
		// nosemgrep: go.lang.security.audit.xss.no-fprintf-to-responsewriter.no-fprintf-to-responsewriter -- SSE frame; b is json.Marshal'd, content is text/event-stream
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		fl.Flush()
	}
	if err := render.Site(cfg, filepath.Join(h.outDir, cfg.Name), func(path string) {
		send(map[string]string{"file": filepath.Base(path)})
	}); err != nil {
		send(map[string]string{"error": err.Error()})
		return
	}
	send(map[string]any{"done": true, "files": files})
}

func (h *handler) save(w http.ResponseWriter, r *http.Request) {
	path, err := h.configPath(r.URL.Query().Get("name"))
	if err != nil {
		jsonErr(w, err)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		jsonErr(w, err)
		return
	}
	if _, err := config.Parse(body); err != nil {
		jsonErr(w, err)
		return
	}
	if err := os.WriteFile(path, body, 0o644); err != nil { // #nosec G306 -- site configs are committed files, not secrets
		jsonErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"saved": path})
}

// duplicate copies configs/<name>.json to configs/<to>.json, rewriting the
// "name" field so the copy is a valid standalone site. `to` must not exist
// yet — duplicates never clobber an existing config.
func (h *handler) duplicate(w http.ResponseWriter, r *http.Request) {
	if err := h.copyConfig(r.URL.Query().Get("name"), r.URL.Query().Get("to")); err != nil {
		jsonErr(w, err)
		return
	}
	dst, _ := h.configPath(r.URL.Query().Get("to"))
	writeJSON(w, http.StatusOK, map[string]string{"saved": dst})
}

// copyConfig writes configs/<to>.json as a copy of configs/<name>.json with
// its "name" field rewritten to <to>. Both names are validated through
// configPath — copies never clobber an existing config.
func (h *handler) copyConfig(name, to string) error {
	src, err := h.configPath(name)
	if err != nil {
		return err
	}
	dst, err := h.configPath(to)
	if err != nil {
		return err
	}
	body, err := os.ReadFile(src) // #nosec G304 -- name is regex-validated, path joins configsPath
	if err != nil {
		return err
	}
	if _, statErr := os.Stat(dst); statErr == nil {
		return fmt.Errorf("%s already exists", filepath.Base(dst))
	}
	enc, _ := json.Marshal(to) // always ValidSiteName here — safe chars
	if nameRe.Match(body) {
		body = nameRe.ReplaceAll(body, []byte(`"name": `+string(enc)))
	} else {
		body = append([]byte(`{"name": `+string(enc)+`,`), body[1:]...)
	}
	if _, err := config.Parse(body); err != nil {
		return fmt.Errorf("copied config would be invalid: %w", err)
	}
	if err := os.WriteFile(dst, body, 0o644); err != nil { // #nosec G306 G703 -- `to` is regex-validated via configPath and dst joins configsPath; site configs are committed files, not secrets
		return err
	}
	return nil
}

// rename moves configs/<name>.json to configs/<to>.json — a copy followed
// by removal of the source.
func (h *handler) rename(w http.ResponseWriter, r *http.Request) {
	name, to := r.URL.Query().Get("name"), r.URL.Query().Get("to")
	if name == to {
		jsonErr(w, fmt.Errorf("nothing to rename: %s", name))
		return
	}
	src, err := h.configPath(name)
	if err != nil {
		jsonErr(w, err)
		return
	}
	if err := h.copyConfig(name, to); err != nil {
		jsonErr(w, err)
		return
	}
	// #nosec G703 -- src is regex-validated via configPath and joins configsPath.
	if err := os.Remove(src); err != nil {
		jsonErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"saved": r.URL.Query().Get("to")})
}

// deleteConfig removes configs/<name>.json. The last remaining config is
// refused — the editor needs at least one site.
func (h *handler) deleteConfig(w http.ResponseWriter, r *http.Request) {
	p, err := h.configPath(r.URL.Query().Get("name"))
	if err != nil {
		jsonErr(w, err)
		return
	}
	if entries, derr := filepath.Glob(filepath.Join(h.configsPath, "*.json")); derr == nil && len(entries) <= 1 {
		jsonErr(w, fmt.Errorf("refusing to delete the last config"))
		return
	}
	// #nosec G703 -- p is regex-validated via configPath and joins configsPath.
	if err := os.Remove(p); err != nil {
		jsonErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": filepath.Base(p)})
}

// nameRe targets the top-level "name" field for duplicate's rewrite.
var nameRe = regexp.MustCompile(`"name"\s*:\s*"([^"\\]|\\.)*"`)

// assetList serves the contents of an assets subdirectory as
// {key: [{name, path, svg}]}; a missing dir yields an empty list.
func (h *handler) assetList(dir, key string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		items := []map[string]any{}
		if entries, err := os.ReadDir(dir); err == nil {
			for _, e := range entries {
				if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				it := map[string]any{
					"name": e.Name(),
					"path": filepath.ToSlash(filepath.Join(dir, e.Name())),
					"svg":  strings.HasSuffix(strings.ToLower(e.Name()), ".svg"),
				}
				if fam := fonts.FamilyName(filepath.Join(dir, e.Name())); fam != "" {
					it["family"] = fam
				}
				items = append(items, it)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{key: items})
	}
}

// anchoredPath cleans a request path so ".." can never escape the serve
// root: anchoring at "/" makes traversal collapse to the root, then the
// leading slash is trimmed for a safe filepath.Join.
func anchoredPath(p string) string {
	return filepath.FromSlash(strings.TrimPrefix(
		filepath.Clean("/"+strings.Trim(filepath.FromSlash(p), "/")), "/"))
}

// assetFile serves files under assets/images or assets/fonts for previews.
func (h *handler) assetFile(w http.ResponseWriter, r *http.Request) {
	rel := anchoredPath(strings.TrimPrefix(r.URL.Path, "/asset/"))
	sub := strings.SplitN(rel, "/", 2)
	if len(sub) != 2 || (sub[0] != "images" && sub[0] != "fonts") {
		jsonErr(w, fmt.Errorf("invalid asset path"))
		return
	}
	// Content assets (fonts/images) change rarely — an hour of caching
	// skips revalidation of multi-hundred-KB files while bounding staleness.
	w.Header().Set("Cache-Control", "max-age=3600")
	http.ServeFile(w, r, filepath.Join("assets", rel)) // #nosec G703 -- path is root-anchored Clean + restricted to images|fonts
}

func (h *handler) outputFile(w http.ResponseWriter, r *http.Request) {
	rel := anchoredPath(strings.TrimPrefix(r.URL.Path, "/out/"))
	http.ServeFile(w, r, filepath.Join(h.outDir, rel)) // #nosec G703 -- path is root-anchored Clean, cannot escape outDir
}

// ---- template analysis & placeholder fill (editor "map template" flow) ----

func (h *handler) tplAnalyze(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		jsonErr(w, err)
		return
	}
	var cfg config.Config
	if json.Unmarshal(body, &cfg) != nil || cfg.Template == "" {
		jsonErr(w, fmt.Errorf("config needs a template path"))
		return
	}
	b, err := os.ReadFile(cfg.Template) // #nosec G304 -- template path comes from the posted config
	if err != nil {
		jsonErr(w, err)
		return
	}
	doc, err := svgtpl.Analyze(string(b))
	if err != nil {
		jsonErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"elements": doc.Elements,
		"viewBox":  doc.ViewBox,
		"svg":      string(b),
	})
}

type tplFillReq struct {
	Config  json.RawMessage   `json:"config"`
	Mapping map[string]string `json:"mapping"`
	// FPs carries element fingerprints from the template-analyze pass that
	// produced the mapping — guards auto-* ordinals against template drift.
	FPs map[string]string `json:"fps,omitempty"`
	Out string            `json:"out"`
}

func (h *handler) tplFill(w http.ResponseWriter, r *http.Request) {
	var req tplFillReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		jsonErr(w, fmt.Errorf("invalid JSON: %w", err))
		return
	}
	cfg, err := config.Parse(req.Config)
	if err != nil {
		jsonErr(w, err)
		return
	}
	b, err := os.ReadFile(cfg.Template) // #nosec G304 -- template path comes from the posted config
	if err != nil {
		jsonErr(w, err)
		return
	}
	if err := svgtpl.ValidateMapping(req.Mapping); err != nil {
		jsonErr(w, err)
		return
	}
	filled, err := svgtpl.Fill(string(b), req.Mapping, req.FPs)
	if err != nil {
		jsonErr(w, err)
		return
	}
	dst := strings.TrimSuffix(strings.TrimSuffix(cfg.Template, filepath.Ext(cfg.Template)), "-filled") + "-filled.svg"
	if req.Out != "" {
		if !strings.HasPrefix(req.Out, "assets/templates/") || strings.Contains(req.Out, "..") || !strings.HasSuffix(req.Out, ".svg") {
			jsonErr(w, fmt.Errorf("out must stay under assets/templates/ and end in .svg"))
			return
		}
		dst = req.Out
	}
	// #nosec G306 G703 -- dst is constrained to assets/templates/*.svg or derived from the config template path.
	if err := os.WriteFile(dst, []byte(filled), 0o644); err != nil {
		jsonErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"template": dst})
}
