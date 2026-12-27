---
name: logo-release
description: Use when preparing a release or updating dependencies in this repo — bumping the version, editing CHANGELOG.md, fixing version-check drift, reviewing Dependabot PRs, updating Go, npm, GitHub Actions or container pins, or regenerating the README demo media.
---

# Releases, dependencies and demo media

## Release

1. Collect user-facing changes under `## [Unreleased]` in `CHANGELOG.md`.
2. Run `make ready` (needs network), then `make smoke`.
3. Run `make bump V=x.y.z`. It writes `VERSION`, `package.json`, the README
   badge and the dated changelog heading. Do not edit those by hand.
4. Review the diff. `make version-check` must pass.
5. Commit, tag `vx.y.z` and push **only when the owner asks**.

Releases are source-only for now; `README.todo.build.md` has the plan for
binaries.

## Dependency updates

| Update              | Also change                                                                        |
| ------------------- | ---------------------------------------------------------------------------------- |
| Go toolchain        | `go.mod`, the digest-pinned image in `ci.yml`, versions in `README.md`/`AGENTS.md` |
| `bulma`/`@alpinejs` | `npm ci && sh scripts/vendor-ui.sh`, commit `static/vendor/`, run `make smoke`     |
| `@biomejs/biome`    | `$schema` version in `biome.json`                                                  |
| `semgrep`           | The version in `ci.yml` and `AGENTS.md`                                            |

- Dependabot changes only the manifest and lockfile, so its pull requests miss
  the right-hand column.
- Dependabot does not see the Go and Node images, `golangci-lint`, `semgrep` and
  `resvg` (version and checksum) in `ci.yml`, or `govulncheck` in `ci.yml` and the `Makefile`. Compare those
  with their latest releases by hand before each release.
- `.npmrc` holds back packages younger than 7 days and disables install
  scripts. Wait for the age limit; do not override it.
- Pin actions to a commit SHA with a version comment, and images to a digest.
- Fix a govulncheck finding with an update, not by suppressing it.

## Demo media

`make demo-media` rebuilds `docs/assets/demo/`. It needs Chrome, `ffmpeg`,
`img2webp` and `webpinfo`, and renders every config in `configs/`, including
untracked private ones. Check the images for private content before committing.
Run it only when the UI or CLI output visibly changed.
