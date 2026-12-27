---
name: logo-editor-ui
description: Use when changing the browser editor or its API — internal/server, static/index.html, static/app.js, Alpine CSP directives, Bulma styling, vendored assets, SSE render progress, or the map-template flow (analyzeTemplate/templateFill) — and when make smoke or npm run check fails.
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
- The server is loopback-only. Keep the guards: `configPath` for names,
  `anchoredPath` for file paths, `http.MaxBytesReader` on bodies.
- `POST /api/render` sends SSE frames only for `Accept: text/event-stream`.
  Keep the plain JSON response working too.
- Annotate a justified gosec or semgrep finding on its line, with the reason.

## Map-template flow

`analyzeTemplate` and `templateFill` parse SVG with regular expressions. Read
`README.todo.xmlparse.md` before touching them: it lists the known failures and
the planned replacement.

- Blanking of comments, `<style>` and `<defs>` keeps the length, because fill
  splices by byte offset into the original.
- Fingerprints make fill fail when the template changed after the scan. Do not
  bypass them.
- Every element the analyzer reports must be fillable; `FuzzAnalyzeFill`
  checks this.

## Verify

```bash
go test -race ./internal/server
make frontend-check
make smoke
```

`make smoke` drives headless Chrome and fails on any console error. Set
`CHROME_BIN` if Chrome is not found. Go tests cannot see Alpine errors, so run
it for every change to `index.html` or `app.js`, and add a check for new
behaviour. It works on a temporary copy of `configs/acme.json`, so it may save
and delete. It leaves out **map template → apply**, which writes to
`assets/templates/`.
