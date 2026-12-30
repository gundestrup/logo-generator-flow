---
name: logo-editor-ui
description: Use when changing the browser editor or its API — internal/server, static/index.html, static/app.js, Alpine CSP directives, Bulma styling, vendored assets, SSE render progress, or the map-template flow (internal/svgtpl) — and when make smoke or npm run check fails.
---

# Editor UI and server

`make edit` serves the editor on `127.0.0.1:8181`. Files in
`internal/server/static/` are embedded in the binary, so **rebuild and restart
to see a change**. Starting an editor, `make smoke` included, shuts down one
already running on that port, so ask before doing that while the owner may be editing.

## Frontend

- Alpine is the **CSP build**, with a restricted expression parser: no
  `x-html`, no object literals and no `||` in attributes. Put the logic in a
  method of `Alpine.data("editor", …)` in `app.js` and call that.
- Use `x-on:` and `x-bind:` as the existing markup does.
- Bulma and Alpine are vendored in `static/vendor/`; never load from a CDN. A
  version bump in `package.json` does **not** update them:

  ```bash
  npm ci && sh scripts/vendor-ui.sh
  ```

- `scripts/check-dom-refs.mjs` reads `.html` files only. It does not check
  selectors in `app.js`.

## Server

- Register routes in `Mux`, so tests exercise the real table.
- The server is loopback-only, which does not stop other websites. `guard`
  (applied in `Serve`) checks the Host and rejects cross-origin changes, so
  never serve `Mux` without it, and never change state on a `GET`.
- Programs to run come from the config file on disk (`savedTools`), never
  from a request.
- Keep the other guards: `configPath` for names,
  `anchoredPath` for file paths, `http.MaxBytesReader` on bodies.
- `POST /api/render` sends SSE frames only for `Accept: text/event-stream`.
  Keep the plain JSON response working too.
- Annotate a justified gosec or semgrep finding on its line, with the reason.

## Map-template flow

The code is in `internal/svgtpl`, not in the server, so that `internal/render`
can import it. `Analyze` lists the mappable elements; `Fill` replaces the
mapped ones.

- `scan.go` reads `xml.Decoder.RawToken` and records byte offsets, because
  fill splices into the original text and leaves the rest untouched.
  `RawToken` does not check that tags nest; the scanner does.
- A template that is not well-formed XML is an error. Do not add a fallback.
  Entities declared in the DOCTYPE (older Illustrator exports) and a declared
  encoding other than UTF-8 are accepted when the bytes are UTF-8, because
  `resvg` renders those files too.
- Fingerprints make fill fail when the template changed after the scan. Do not
  bypass them.
- Every element the analyzer reports must be fillable, and the result must
  parse again; `FuzzAnalyzeFill` checks this. Elements inside a mappable
  element are never listed, so edits cannot overlap.
- Slots go to the innermost tspans in order. Text outside them stays.
- `geom.go` computes two boxes. `X`/`Y`/`W`/`H` is the outline the editor
  draws, with all transforms applied. `local` is the box before them: the
  `<image>` stays in the same group and takes over the figure's `transform`.
  Never mix them up.
- Boxes must not need `resvg`; the editor works without it. Its `--query-all`
  gives global boxes, only for elements with an id: use it as a reference in
  tests, not in the code.

## Verify

```bash
go test -race ./internal/server ./internal/svgtpl
make frontend-check
make smoke
```

`make smoke` drives headless Chrome and fails on any console error. Set
`CHROME_BIN` if Chrome is not found. Go tests cannot see Alpine errors, so run
it for every change to `index.html` or `app.js`, and add a check for new
behaviour. It works on temporary copies of `configs/acme.json` and of the
templates it maps, so it may save and delete.
