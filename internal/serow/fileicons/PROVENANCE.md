# File-type icon provenance

`catppuccin/mocha/` and `catppuccin/latte/` are curated subsets of the
Catppuccin Icons set, one directory per palette flavor, for common languages and
configs. They were copied from `~/workspace/kosca` `pkg/ui/icons/files` so the
two desktop clients share one file-icon table.

- Source: `@iconify-json/catppuccin` 1.2.17 (MIT), which packages the icons from
  `catppuccin/vscode-icons`. The package ships the **Macchiato** palette.
- Flavors: `mocha/` and `latte/` are generated from the Macchiato source by the
  official Catppuccin 1:1 palette substitution (16 role colors); no geometry is
  edited.
- Extraction: each icon's compact body is wrapped in an SVG with the icon's
  native viewBox (16×16 for this set).
- License: MIT, © Catppuccin — see `catppuccin/LICENSE` and the per-file header.
- Resolver: `internal/serow/fileicons` maps filename/extension → key and selects
  a flavor for `Asset`/`FS`; it is a polychrome set, separate from the mono
  hugeicons registry in `internal/serow/chrome/icons/`.
- Consumers: `chrome.FileIconEl` parses an asset once with `ui.ParseSVG` per
  (flavor, key) and paints it through `ui.Image`; a name outside the set keeps
  the mono registry slot.

Regeneration is a manual extraction from the Iconify JSON; keep the curated key
list in `files.go` and both flavor directories in sync (the test pins all
directions).
