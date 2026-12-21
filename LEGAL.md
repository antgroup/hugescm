Legal Disclaimer

Within this source code, the comments in Chinese shall be the original, governing version. Any comment in other languages are for reference only. In the event of any conflict between the Chinese language version comments and other language version comments, the Chinese language version shall prevail.

法律免责声明

关于代码注释部分，中文注释为官方版本，其它语言注释仅做参考。中文注释可能与其它语言注释存在不一致，当中文注释与其它语言注释存在不一致时，请以中文注释为准。

## Third-Party Notices

### FluentUI System Icons

The web UI embeds the FluentUI System Icons Regular webfont
(`pkg/serve/httpserver/web/static/fonts/FluentSystemIcons-Regular.woff2`).

- License: MIT
- Copyright (c) Microsoft Corporation
- Source: https://github.com/microsoft/fluentui-system-icons

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.

中文说明：Web 界面内嵌了 FluentUI System Icons Regular 图标字体，其采用 MIT 许可协议，版权归 Microsoft Corporation 所有，来源见上方链接。

## Bundled Source Trees and Assets

Original HugeSCM code is licensed under Apache-2.0 (see `LICENSE`). The
following bundled trees and assets keep their upstream licenses. The MIT text
reproduced under FluentUI above applies to every entry marked MIT.

### rio / rio-vt / rio-graphics

- Files: `modules/vt/`, `modules/graphics/`
- License: MIT
- Copyright (c) 2022-present Raphael Amorim
- Source: https://github.com/raphamorim/rio
- Local license and provenance: `modules/vt/LICENSE`, `modules/vt/PROVENANCE.md`,
  `modules/graphics/LICENSE`, `modules/graphics/PROVENANCE.md`
- Note: `modules/vt` is a pure-Go port carried through basco, the author's own
  MIT-licensed terminal project; comments are porting notes. The ports under
  `modules/vt` and `modules/graphics` share the copyright holder with basco and
  are redistributed here under the same MIT license, so they need no separate
  authorization.

### ghostty

- Referenced by: `modules/vt` behavior and test oracles
- License: MIT
- Copyright (c) 2024 Mitchell Hashimoto and Ghostty contributors
- Source: https://github.com/ghostty-org/ghostty
- Note: cited as a behavioral reference; the shipped code is the Go port.

### Microsoft Terminal / OpenConsole

- Referenced by: `modules/conosta` and `modules/vt/console` (console-API
  dispatch and Win32 console semantics; `dep/Console/conmsgl1-3.h` is the
  ABI source)
- License: MIT
- Copyright (c) Microsoft Corporation. All rights reserved.
- Source: https://github.com/microsoft/terminal
- Note: cited as the ABI and behavioral reference; the shipped code is the
  Go port, with the upstream source files named in comments.

### corehost

- Referenced by: `modules/conosta` (console-host semantics and console-API
  handler coverage)
- License: MIT
- Copyright (c) 2025-2026 YexuanXiao
- Source: https://github.com/YexuanXiao/corehost
- Note: cited as the behavioral reference; the shipped code is the Go port,
  with the upstream source files named in comments.

### clipperhouse/uax29

- Files: `modules/graphemes/`
- License: MIT
- Copyright (c) 2020 Matt Sherman
- Source: https://github.com/clipperhouse/uax29
- Local license: `modules/graphemes/LICENSE`

### clipperhouse/displaywidth

- Files: `modules/displaywidth/`
- License: MIT
- Copyright (c) 2025 Matt Sherman
- Source: https://github.com/clipperhouse/displaywidth
- Local license: `modules/displaywidth/LICENSE`

### Hugeicons

- Files: `internal/serow/chrome/icons/*.svg`, `packaging/serow.svg`,
  and the Hugeicons entries under `internal/serow/chrome/persona/*.svg`
- License: MIT
- Copyright (c) 2025 Hugeicons
- Source: https://github.com/hugeicons/hugeicons
- Local license: `internal/serow/chrome/icons/LICENSE.md` and
  `internal/serow/chrome/persona/LICENSE-hugeicons.md`

### Simple Icons brand marks

- Files: `internal/serow/chrome/persona/*.svg` (brand glyphs such as the
  Claude, Codex, Gemini and Copilot marks)
- License: CC0 1.0 for the glyph artwork
- Source: https://simpleicons.org
- Local license: `internal/serow/chrome/persona/LICENSE-simpleicons.md`
- Trademarks: the marks are the property of their respective owners and
  are shipped only to identify the program running in a terminal pane;
  they do not imply affiliation or endorsement. `PROVENANCE.md` in that
  directory records the asset lineage.

### Terminal themes

- Files: `internal/palette/themes/*.toml`
- Licenses: MIT for the Catppuccin, Dracula, Gruvbox, Nord, Atom One,
  Solarized and Tokyo Night palettes; Apache-2.0 for the HugeSCM palettes.
- Per-file sources: `internal/palette/themes/NOTICE.md`

### containerd-derived helpers

- Files: `modules/strengthen/path_unix.go`,
  `modules/strengthen/path_windows.go`,
  `modules/strengthen/formatsize.go`
- License: Apache-2.0
- Copyright The containerd Authors
- Source: https://github.com/containerd/containerd
- Local notice: each file's header reproduces the copyright and license.

`modules/strengthen/rid.go` credits `https://github.com/zincium/zinc`;
its upstream license should be confirmed before the community sync (see
`modules/strengthen/PROVENANCE.md`).

### Other bundled modules

Each tree under `modules/` that carries a `LICENSE` file keeps that license;
the file governs that subtree. Dependency licenses for code fetched through
`go.mod` are those of the respective modules.

## Contributor Licensing

HugeSCM uses the **Developer Certificate of Origin 1.1 (DCO)**, not a CLA.
Contributors certify the DCO by signing off every commit:

```sh
git commit -s -m "your message"
```

The sign-off line (`Signed-off-by: Name <email>`) is required for a pull
request to be merged. The DCO text is available at
https://developercertificate.org/.