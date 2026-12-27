# Project skills

Skills that only make sense in this repository, one folder each:
`.agents/skills/<name>/SKILL.md`, following the
[Agent Skills specification](https://agentskills.io/specification).

This is the tool-neutral location. `.claude/skills` is a symlink to this folder
for Claude Code. An agent that loads neither path can read the files directly:
they are plain Markdown. Do not add copies under `.devin`, `.windsurf`,
`.cursor` or other tool folders.

| Skill                                                 | For                                                                  |
| ----------------------------------------------------- | -------------------------------------------------------------------- |
| [logo-site-configs](logo-site-configs/SKILL.md)       | Adding or editing a site: JSON config, template slots, images, fonts |
| [logo-render-pipeline](logo-render-pipeline/SKILL.md) | Go code in `internal/{cli,config,fonts,render}` and its tests        |
| [logo-editor-ui](logo-editor-ui/SKILL.md)             | The browser editor: `internal/server`, Alpine/Bulma, map-template    |
| [logo-release](logo-release/SKILL.md)                 | Version bumps, changelog, dependency updates, demo media             |

## Writing one

- Say what to do and what goes wrong. Link to `README.md` or `AGENTS.md` for
  the rest, so nothing is explained twice.
- The `description` decides when an agent opens the skill: name the tasks and
  words that should lead to it.
- Use only the standard frontmatter (`name`, `description`), and no
  tool-specific tool names or slash commands in the text.
- Change a skill together with the code it describes.

General skills (`go`, `bulma`, `alpine-js`, …) are shared between projects and
installed per user in `~/.agents/skills`, not copied here. [AGENTS.md](../../AGENTS.md)
takes precedence over any skill.
