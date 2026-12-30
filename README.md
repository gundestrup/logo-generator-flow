<!-- markdownlint-disable MD013 MD033 -->

# logo-generator <a href="https://gundestrup.github.io/flow/"><img align="right" src="https://gundestrup.github.io/flow/assets/badges/part-of-flow.svg?v=2" alt="Part of Flow software" height="40"></a>

<!-- markdownlint-enable MD013 MD033 -->

[![CI][ci-badge]][ci-workflow]
[![CodeFactor](https://www.codefactor.io/repository/github/gundestrup/logo-generator-flow/badge)](https://www.codefactor.io/repository/github/gundestrup/logo-generator-flow)
[![codecov](https://codecov.io/gh/gundestrup/logo-generator-flow/branch/main/graph/badge.svg)](https://app.codecov.io/gh/gundestrup/logo-generator-flow)
[![Semgrep](https://img.shields.io/badge/SAST-Semgrep-4A90E2)](https://semgrep.dev/)
[![Go 1.27+](https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Version][version-badge]][changelog]
[![License: AGPL-3.0-or-later](https://img.shields.io/badge/license-AGPL--3.0--or--later-blue.svg)](LICENSE)
<!-- markdownlint-disable MD033 -->

[<img src="https://devin.ai/assets/askdeepwiki.png" alt="Ask DeepWiki" height="20"/>](https://deepwiki.com/gundestrup/logo-generator-flow)
<!-- markdownlint-enable MD033 -->

[![Render: resvg](https://img.shields.io/badge/render-resvg-orange)](https://github.com/linebender/resvg)
[![Encode: libwebp](https://img.shields.io/badge/encode-libwebp-green)](https://developers.google.com/speed/webp)
[![Encode: libavif](https://img.shields.io/badge/encode-libavif-blueviolet)](https://github.com/AOMediaCodec/libavif)

[ci-badge]: https://github.com/gundestrup/logo-generator-flow/actions/workflows/ci.yml/badge.svg
[ci-workflow]: https://github.com/gundestrup/logo-generator-flow/actions/workflows/ci.yml
[version-badge]: https://img.shields.io/badge/version-0.6.1-blue.svg
[changelog]: CHANGELOG.md

CLI that renders per-site SVG logos from a shared `{{placeholder}}` template and
JSON configs, then exports raster formats with the resvg / libwebp / libavif
tools.

- `resvg` renders the filled SVG to PNG (the master raster)
- `cwebp` (libwebp) converts PNG → WebP
- `avifenc` (libavif) converts PNG → AVIF
- Go `image/jpeg` converts PNG → JPEG (optional), flattened on a background color

All raster formats derive from the same PNG, so they are pixel-identical.

<!-- markdownlint-disable MD033 -->
<picture>
  <source srcset="docs/assets/demo/logo-generator-flow.avif" type="image/avif" />
  <img
    src="docs/assets/demo/logo-generator-flow.webp"
    alt="logo-generator demo: CLI run, config → template → output pipeline, and the live editor UI" />
</picture>
<picture>
  <source srcset="docs/assets/demo/logo-generator-cli.avif" type="image/avif" />
  <img
    src="docs/assets/demo/logo-generator-cli.webp"
    alt="logo-generator CLI: renders every configs/*.json to output/<name>/logo.* then -ui opens the editor" />
</picture>
<!-- markdownlint-enable MD033 -->

## Install

### Download a binary

Releases after v0.5.2 have archives for macOS (`darwin`), Linux and Windows,
each for `amd64` and `arm64`, on the
[releases page](https://github.com/gundestrup/logo-generator-flow/releases).
Macs with Apple Silicon use `darwin_arm64`. Example for version `x.y.z`:

```bash
tar -xzf logo-generator_x.y.z_darwin_arm64.tar.gz
cd logo-generator_x.y.z_darwin_arm64
./logo-generator -version
./logo-generator -h               # list all flags
./logo-generator                  # renders configs/acme.json
```

The archive also holds a starter set: one config, its template and the demo
images. Run the program from the unpacked folder, because it looks for
`configs/` and `assets/` where you start it. The example config also asks for
PNG, WebP and AVIF, so it needs the [tools below](#requirements); set
`"formats": ["svg"]` to render without them.

To check a download, put `checksums.txt` from the same release next to it:

```bash
shasum -a 256 --check --ignore-missing checksums.txt
```

**macOS:** the binaries are not notarized by Apple, so macOS blocks them after
a browser download. If you trust the download, remove the quarantine mark, or
build from source instead:

```bash
xattr -d com.apple.quarantine logo-generator
```

### Build from source

Needs Go 1.27.5:

```bash
go build -o logo-generator ./cmd/logo-generator
```

## Requirements

- `resvg`, `cwebp`, `avifenc` on PATH (or set paths per config under `tools`)

```bash
brew install resvg webp libavif   # macOS
```

Tools are only required for the formats a site requests: `resvg` for any
raster output, `cwebp` for WebP, `avifenc` for AVIF. Before rendering, each
site preflights the tools it needs; missing ones are reported together, e.g.
`missing tool(s): avifenc, resvg — install with brew install resvg webp libavif`.
The `logo.svg` is always written first, so SVG-only output works with no tools
installed.

## Usage

```bash
./logo-generator                        # renders every configs/*.json
./logo-generator -configs configs       # same
./logo-generator -configs site.json     # single config file
./logo-generator -sites acme            # only matching site names
./logo-generator -out output            # output root (default: output)
./logo-generator -ui                    # browser editor → http://127.0.0.1:8181/
./logo-generator -h                     # list all flags
```

Each site writes to `output/<name>/logo.<ext>`:

```text
output/acme/logo.svg
output/acme/logo.png
output/acme/logo.webp
output/acme/logo.avif
```

One failing site does not stop the others; the run exits non-zero with a
summary of failures.

## Config format

One JSON file per site in `configs/`. Relative paths (template, images,
fontFiles) resolve against the working directory.

```json
{
  "name": "acme",
  "template": "assets/templates/logo.svg",
  "output": { "formats": ["svg", "png", "webp", "avif", "jpg"] },
  "render": {
    "width": 1600,
    "height": 0,
    "dpi": 0,
    "jpegBackground": "#ffffff",
    "jpegQuality": 92,
    "webpQuality": 90,
    "webpLossless": false,
    "avifQuality": 80,
    "avifSpeed": 6,
    "fontFamily": "",
    "fontsDir": "",
    "fontFiles": [],
    "skipSystemFonts": false
  },
  "tools": { "resvg": "", "cwebp": "", "avifenc": "" },
  "text": { "text1": "Acme Corporation", "text2": "..." },
  "images": {
    "image1": "assets/images/mark.svg",
    "image2": "assets/images/photo.png"
  }
}
```

Rules:

- `text.<textN>` may also be `{"text": "...", "color": "#rrggbb"}` —
  rendered wrapped in `<tspan fill>` so it overrides the template fill
- inline markup inside text values produces styled `<tspan>` runs:
  `**bold**`, `*italic*`, `__underline__`, `[#ff0000]…[/]` or
  `[color:#hex]…[/]`, `[font:Family]…[/]`, `[size:NN]…[/]`; escape
  literals with `\*` `\_` `\[`; every run is XML-escaped
- `images.<imageN>` may also be `{"src": "...", "fill": "#hex",
"stroke": "#hex"}` — recolors `.svg` sources (fill/stroke attrs are
  rewritten, `fill="none"` preserved, fill injected when absent);
  non-SVG sources reject fill/stroke
- `name` is required and becomes the output subdirectory
  (`[A-Za-z0-9][A-Za-z0-9_-]{0,63}`); names must be unique across configs.
- `template` is required and points at the original (unfilled) SVG template —
  per site, so different sites may use different templates.
- Text fields are fixed slots `text1`–`text6`; image fields `image1`–`image6`.
  Unused slots are simply omitted, and empty values (`"text3": ""`,
  `"image2": ""`) are accepted and render nothing. Any other key is a config
  error.
- Images are conventionally kept in `assets/images/`.
- `formats`: subset of `svg`, `png`, `webp`, `avif`, `jpg` (default: svg, png,
  webp, avif). JPEG has no alpha; transparency is flattened on
  `jpegBackground`.
- Images may be local PNG/JPEG/SVG/WebP/AVIF files or ready-made `data:` URIs.
  Remote URLs are not fetched.
- Everything under `render` and `tools` is optional; shown values are the
  defaults (empty = omit / PATH lookup).

## Template

Placeholders are `{{slot}}` in the SVG:

```svg
<image href="{{image1}}" x="70" y="55" width="105" height="105"/>
<text x="70" y="250">{{text1}}</text>
```

Text values are XML-escaped automatically; image values become base64 data
URIs. A placeholder left over after substitution fails the site with a clear
error instead of producing partial output.

## Fonts

resvg uses the system fonts by default. For reproducible output across
machines, drop font files in `assets/fonts/` — it is picked up automatically
(`--use-fonts-dir`) when no explicit `fontsDir` is set. Setting `fontFamily`
overrides the template's font declarations — `font-family` attributes and
CSS `font-family:` rules inside `<style>` blocks — (explicit `[font:…]`
markup in text slots still wins) and sets resvg's default font — use the
font's real family name, not the file name. To ignore system fonts
entirely and use only the bundled ones:

```json
"render": { "fontFamily": "Inter", "skipSystemFonts": true }
```

Alternatively, convert text to paths in the design tool before exporting the
template.

The exported `logo.svg` also embeds `@font-face` rules — base64 data URIs —
for every font family it references (from `fontsDir`/`fontFiles`), so the
file renders correctly in browsers without the fonts installed. Raster
outputs are unaffected; the rules are injected after resvg runs.

## Demo

```bash
make demo   # renders all sites, then serves the repo on :8080
```

Open <http://localhost:8080/demo/> — a three-pane view per site: the JSON
config, the raw template (placeholders visible), and the generated output
with all produced raster formats.

### Interactive editor

```bash
make edit   # ./logo-generator -ui (or -edit) → http://127.0.0.1:8181/
```

The editor is a loopback-only UI in three columns — **global settings /
config** · **template** (+ region outlines, map template…, and the
contextual **edit** card pinned below it) · **generated** — where
you can edit a site's JSON, watch the SVG re-render live, run
**render all formats** to write `output/<name>/logo.*`, and **save** the
config back to `configs/<name>.json`. No rasters are produced while
editing — preview is SVG-only, so it works even without resvg/cwebp/
avifenc installed.

The editor only answers requests made to `127.0.0.1:8181` or
`localhost:8181`, and refuses changes sent by other websites. **Render all
formats** runs the `tools` of the saved config file, so save after changing
them.

The **site** dropdown lists each config's own `name` field (with the ⧉
button to duplicate the current config to a new file) and accepts
`?site=<name>` deep links. **Global settings** holds the font dropdown
(`assets/fonts/`, real family names, each previewed in its own glyphs, or the `Aa…` picker
modal listing every family rendered in its own font — sets
`render.fontFiles` + `render.fontFamily`).
**Generated** holds a backdrop selector (checker/white/black/dark/
custom) that only changes the CSS behind the preview, never the output.

Clicking a region in the template pane opens the contextual **edit**
card below it: text slots get a markup toolbar (B/I/U, inline color,
per-run font, and size), a content field, and a slot color; image slots get **pick…**
(thumbnail popup of `assets/images/`) and an optional svg **recolor**
(fill + stroke; leave it off to keep the image's original colors).
Edits flow into a draft and re-render the generated preview immediately;
**apply** (visible only when something changed) merges the draft into
the JSON, and **save** writes it to disk.

**map template…** (template headline, with the `outlines` toggle)
analyzes the configured template's `id`'d elements and lists each
region with its bounding box in a card below the template; assigning an
element per slot and clicking **apply** writes
`assets/templates/<name>-filled.svg` — figure outlines become `<image>`
elements at their box geometry (aspect preserved via `xMidYMid meet`) and
keep the figure's own `transform`;
text elements distribute assigned slots across their innermost tspans.
Text outside those tspans stays in the file as fixed text, so delete it
from the template if the slot should replace it. The template must be
well-formed XML; anything else is reported with its line number. Outlines
follow group transforms and are exact for shapes and paths, without the
stroke. Text boxes are estimates from font size and text length.

## Development

```bash
make check        # version drift, gofmt, vet, lint, race tests, build
make ready        # check + frontend + deps/semgrep/vuln scans (needs network)
make frontend-check # biome lint + prettier check (npm run check)
make integration  # render through the real resvg/cwebp/avifenc
make smoke        # headless-Chrome test of the editor
make dist         # release archives for all platforms in dist/
make cover        # tests + HTML coverage report
make vuln-check   # govulncheck reachable-advisory scan
make deps-check   # list modules with updates available
make demo         # render sites + serve GUI demo on :8080
make edit         # browser editor — live config editing on :8181
                  # (restarting -ui stops a previous instance on the same port)
make demo-media   # scripts/docs-demo.sh → docs/assets/demo/{logo-generator-flow,logo-generator-cli}.*
                  # (pipeline mock embeds a real -ui screenshot; CLI anim types a full render)
make install-hooks # point core.hooksPath at hooks/ — run once per clone
```

Git hooks live in `hooks/` (`pre-commit`: staged gofmt/vet/prettier/semgrep;
`pre-push`: the full gate). `SKIP_HOOKS=1` / `SEMGREP_SKIP=1` are the escape
hatches.

CI (`.github/workflows/ci.yml`) runs the same gates with every action pinned
to a commit SHA: `make check` + svg-only smoke
test, coverage (Codecov + optional SonarCloud via `SONAR_TOKEN` — Dependabot
PRs need a Dependabot-scope secret), golangci-lint + govulncheck, semgrep,
the real-tool integration test, the editor smoke test, and the frontend job
(`npm ci --ignore-scripts`, biome/prettier, npm audit).

Pushing a `vX.Y.Z` tag runs `.github/workflows/release.yml`: it checks the tag
against `VERSION`, runs the tests, builds the archives with `make dist` and
creates the GitHub Release with that version's changelog section as notes.
