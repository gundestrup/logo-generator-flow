---
name: logo-render-pipeline
description: Use when changing or testing the Go code that loads configs and renders logos — internal/cli, internal/config, internal/fonts, internal/render — including new config fields, output formats, slots, text markup, recolouring, external tools (resvg, cwebp, avifenc), golden files, fuzz tests or coverage failures.
---

# Render pipeline

`config.Load` → `render.Template` (font override, slot substitution) →
`logo.svg` → `resvg` → master PNG → JPEG/WebP/AVIF → `@font-face` embedding.

## Rules that are easy to break

- **Every raster derives from the one master PNG.** Never render a format
  straight from the SVG.
- **`logo.svg` is written before tools are resolved**, so SVG-only sites work
  with nothing installed. Keep tool lookups in `resolveTools`, which reports
  all missing tools at once.
- **Fonts are embedded last**, because resvg warns on `@font-face` rules.
- **Config text is untrusted.** It goes through `styledText`/`xmlSafe`. New
  markup needs a restricted character set in `styleTok`, so that it cannot
  inject attributes.
- **Fail loudly.** An unknown key, format or slot is an error, not a fallback.
- `go.mod` has no dependencies. Prefer the standard library.

## Adding a config field

1. Struct field in `internal/config/config.go`, default in `ApplyDefaults`,
   check in `validateConfig` or one of its helpers.
2. Use it in `internal/render`.
3. Tests for the default, a valid value and a rejected value.
4. `README.md` schema block and rules, plus `CHANGELOG.md`, in the same commit.

An external tool also needs a `ToolConfig` field, a `resolveTools` entry, and
`toolPath` + `run` to call it.

## Tests

- Use `t.TempDir()`, `t.Chdir` and the helpers in `internal/testutil`. No real
  tools and no network.
- `fakeTool` in `render_test.go` stubs a converter. It assumes the output path
  is the **last** argument.
- `internal/render/testdata/template.golden` is byte-exact. Regenerate it only
  for an intended change, then read the diff:

  ```bash
  go test ./internal/render -run Golden -update
  ```

- Parsers of outside input (markup, colours, slots, SVG) have fuzz targets in
  `fuzz_test.go`. Extend them with the parser:

  ```bash
  go test ./internal/render -run '^$' -fuzz '^FuzzName$' -fuzztime 30s
  ```

- `TestToolArguments` locks every converter's command line. After changing one,
  update it and run the real binaries too, since stubs accept anything:

  ```bash
  make integration
  ```

Finish with `make check`. It includes the race tests and an 80 % coverage floor
for each package.
