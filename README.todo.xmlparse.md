# README.todo — XML parsing for template analysis

## Background

Template analysis + fill (`internal/server/server.go`: `analyzeTemplate`,
`templateFill`, `fillTextInner`, `recolorSVG` in render) parse SVG with
regular expressions over the raw bytes. SVG is XML — regexes assume
formatting and keep leaking formatting-variance bugs:

- `(?s)` needed for multi-line `<text>` (missed all multi-line elements)
- `cx/cy/r` vs `x/y/w/h` per-shape attribute vocabulary
- `stroke-width=` aliasing `width=`; `data-id=` aliasing `id=`
- markup inside `<!-- -->`, `<style>`, `<defs>` scanned as real elements
- self-closing `<rect/>` vs paired `<rect></rect>` splice handling

Current mitigation (committed): `tplSkipRe` blanks comments/style/defs,
whitespace-prefixed attr names, `(?s)` matchers, corpus test
`realWorldTemplate` + `FuzzAnalyzeFill` covering the analyze→fill
round-trip.

## Known failures

Reproduced 2026-12-27 against `analyzeTemplate`/`templateFill`. Each one is a
test case for the port.

**Fill writes a broken or wrong file, without an error:**

| Input                                           | Result                                                     |
| ----------------------------------------------- | ---------------------------------------------------------- |
| `<rect …><title>t</title></rect>` as image slot | `</rect>` is left behind — the output is not valid XML     |
| `<text id="a"/>` followed by other elements     | Matches up to the next `</text>`; fill deletes all between |
| `<text>pre <tspan>x</tspan> post</text>`        | The text outside the tspan is dropped                      |

**Wrong or missing regions:**

| Input                                          | Result                                 |
| ---------------------------------------------- | -------------------------------------- |
| `id='box' x='1'` (single quotes)               | Id and box are lost (`auto-0`, 0×0)    |
| `aria-label="x > y"` before the geometry       | The tag ends at that `>`; box is 0×0   |
| Shapes in `<clipPath>`/`<symbol>` or CDATA     | Listed as mappable elements            |
| `<polyline>`                                   | Not listed                             |
| Shape inside `<g transform="…">`               | Box ignores the group transform        |
| Path with only negative coordinates            | Box stretches to 0                     |
| Path numbers such as `.5`; relative or `H`/`V` | Misread; `H`/`V` is right only by luck |

The last three are geometry, not parsing. `encoding/xml` alone does not fix
them.

## Proposal

Port `analyzeTemplate`/`templateFill` to `encoding/xml` token stream
(`xml.Decoder` with `.RawToken` to keep positions), recording element
byte ranges for splicing. `encoding/xml` lacks position info — options:

- `RawToken` + manual offset tracking via `Decoder.InputOffset()`
- a byte-scan pass that maps token order to offsets

Benefits: attribute parsing is exact (no aliasing), comments/CDATA/
processing instructions are structurally invisible, entities decode for
free, and `<g>` groups could become mappable containers for free.

Caution: resvg tolerance — the editor also _renders_ these templates, so
well-formedness is already a soft requirement, but malformed templates
that regex "handled" would now fail — needs a graceful fallback or a
clear error message.

## Design decisions (tested 2026-12-27)

- **Use `Decoder.RawToken` with `InputOffset`.** Read before each token, the
  offset points at the `<` of every element. Checked on all templates here and
  on a VectorCraft export (up to 87 elements each); no dependency needed.
- **Check tag nesting ourselves.** `RawToken` accepts `<svg><g></svg>`.
- **Reject what does not parse, with a clear message; no regex fallback.**
  Go refuses unquoted attributes, entities such as `&nbsp;`, entities declared
  in a DOCTYPE (older Illustrator exports) and non-UTF-8 encodings. Re-saving
  the file as plain SVG solves all four.
- **Keep two boxes per element.** Fill splices the `<image>` into the same
  parent group, so it needs the box in _local_ coordinates, as today. Only the
  editor's region outline needs the group transforms applied. Mixing them up
  would move images in templates that work now.
- **Carry over the element's own `transform`** to the `<image>`. Fill drops it
  today, so a rotated or moved figure ends up in the wrong place.
- **Do not take boxes from `resvg --query-all`.** Its boxes are correct, but
  global, only for elements with an id, and the editor must work without
  resvg. It is a good reference in the integration test.

Order: (1) move the code to its own package unchanged, (2) swap the scanner and
add the failure table as tests, (3) path commands and transforms.

## Scope estimate

`analyzeTemplate`, `templateFill`, `fillTextInner` + tests — medium.
Move them to their own package (e.g. `internal/svgtpl`) in the same change:
`README.todo.vectorcraft` needs them from `internal/render`, which cannot
import `internal/server`. Do this task before that one.

`recolorSVG` (render path) is a separate, lower-risk candidate since it
rewrites attribute _values_ not structure.
