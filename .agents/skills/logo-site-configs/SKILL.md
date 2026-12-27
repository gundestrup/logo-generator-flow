---
name: logo-site-configs
description: Use when adding or editing a site logo in this repo — writing configs/*.json, preparing an SVG template with {{text1-6}}/{{image1-6}} slots, choosing images or fonts, or diagnosing "unresolved placeholders", missing tools, wrong fonts or blank images in the output.
---

# Site configs and templates

The full schema and markup rules are in `README.md` ("Config format",
"Template", "Fonts"). `configs/acme.json` is a working example.

## Workflow

1. Copy `configs/acme.json` to `configs/<name>.json`; set a unique `name`.
   It becomes the output folder.
2. Point `template` at an SVG in `assets/templates/`. Every `{{slot}}` in the
   template needs a key in `text` or `images`; use `""` for one left empty.
3. Iterate with SVG only (`"formats": ["svg"]`), which needs no external tools.
4. Render just that site, from the repo root:

   ```bash
   make build
   ./logo-generator -sites <name>
   ```

5. Look at the output image. A zero exit code does not show a wrong font or a
   clipped text.

## What goes wrong

- **Paths resolve against the working directory**, not the config file. Run
  from the repo root.
- **`unresolved placeholders: …`**: the template has a slot the config lacks.
  The reverse (config slot not in the template) is only a printed note.
- **Only `text1`–`text6` and `image1`–`image6` exist.** Any other key is an
  error. Adding a slot means changing `internal/config`.
- **Remote image URLs are rejected.** Save the file in `assets/images/`.
- **`fill`/`stroke` recolouring works on `.svg` images only**, and only
  rewrites `fill="…"`/`stroke="…"` attributes. Colours set in CSS or `style=`
  stay as they are.
- **Wrong font**: `fontFamily` takes the family name, not the file name. For
  output that is the same on every machine, put the font in `assets/fonts/`
  and set `skipSystemFonts`.
- **`logo.svg` shows the wrong font in a browser**: only fonts found through
  `fontsDir`, `fontFiles` or `assets/fonts/` are embedded. System fonts are not.

## Before committing

`.gitignore` excludes fonts, `configs/borg*.json`, and every template and image
except the demo ones. Those are the owner's private assets: do not force-add
them, and do not make a tracked config or test depend on them.
