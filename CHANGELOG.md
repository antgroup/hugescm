# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- **serow**: The terminal form (`serow --terminal`) gains floating panes: a pane-head button or `Cmd+Ctrl+Enter` lifts the focused pane into a centered card above the tiled layout (which reflows around it); the card drags by its head, resizes from its edges and corners, splits, searches and closes panes inside itself, maximizes to the content area (or double-clicks the head) and restores, docks its whole group back in the original split direction and ratio, and stays with its tab when switching sessions; pane-head verbs reveal on the focused or hovered pane, latch on an accent disc with a gray hover disc, and their tooltips carry the current chord. Docked split panes also zoom to fill the tiled area from their header maximize verb or `Cmd/Ctrl+Shift+Enter` (splitting a zoomed pane leaves the zoom), and a floating card minimizes to its header bar with the new minimize verb; a maximized card keeps only its restore, minimize, find and close verbs. Floating cards now glide between states on a short frame-clock transition (raising from the pane's seat, docking back to it, maximizing, minimizing and restoring), and their stored position and size clamp back into the window on resize, shrinking below the 360×220 floor when the window itself is smaller. Each floated pane now gets its own independent card (staggered and stacked by focus order, at least one docked pane stays), and minimizing or docking acts on one card without disturbing the others. Float-card find bars and dead-shell exit/restart states stay inside their card, and a float-focused keyboard no longer hijacks the tiled lone pane's panel head or its search bar; single-pane tabs keep the float verb hidden. The `--terminal` form can now remember its sessions across launches through `[terminal] remember_sessions` (or the Startup pane's Remember terminal sessions switch): tabs, split layouts, the active tab and each pane's display replay persist to `terminal-session.json` beside `session.json`, floating cards restore as docked splits, and the workbench session file stays untouched. Floating panes also work in the workbench's bottom terminal panel: cards overlay the workbench window, hide with a closed or folded panel, park and restore per repository across repo switches, and merge into the saved repository terminal tree
- **serow**: The status card's sync menu adds Fetch, Pull and Push with a cancelable busy face; Pull follows the repository's policy (git's `pull.rebase`/`pull.ff`, zeta's native merge), asks before stashing a dirty set, and stops on conflicts with the markers left in the worktree. A conflict then opens the merge editor: the sidebar banner carries the unresolved count and Review / Continue / Abort, the editor shows the incoming and current sides over the editable result with per-side washes and a conflict chip per hunk, the toolbar accepts current / incoming / both for the focused conflict and Complete merge saves and stages the file, non-text conflicts fall back to whole-file sides, and commit or bulk staging is refused until nothing is unresolved. The branch picker now lists remote branches and tags: a remote row checks out a tracking branch, branch rows rename or delete, and tags are created at HEAD or deleted behind a confirm
- **serow**: Desktop client updates — `serow --editor` with no file opens an untitled buffer that asks for a path on save, the editor form's title band carries the workbench's file chips (label-measured widths, new-file button) and a markdown file toggles its rendered preview from the tab's menu or `Cmd/Ctrl+Shift+V`, the diagnostics-only window starts its read-only sweep itself instead of standing on the loading placeholder, and window close no longer waits on a language server whose child holds the pipe. The Chinese catalog fills its remaining gaps ("Shell", untitled buffers, empty/error notes, the stash drop button and the terminal link menu), and the repository-less simple editor streams its save baseline and bounds the conflict read instead of loading the whole file
- **blame**: New `zeta blame [<revision>] <path>` command rendering git-blame style output — colored commit hash, dimmed date and line number on color terminals and through `--color always`; new exported `Repository.BlameFile` API resolves and blames a file at any revision. Two attribution bugs surfaced on first use were fixed: the internal walk abandoned the remainder of a hunk after the first deletion (mislabeled `continue out`), and it desynchronized line counters because only hunk context lines were visited — lines after the first change of a file were misattributed to the newest commit. A full-file diff context and a plain `continue` restore correct attribution; empty-file blame confirmed safe
- **diff/show**: Add `-U<n>` / `--unified=<n>` to control the number of context lines, threaded through the whole pipeline (`--no-index`, worktree, index, commit-to-commit, merge-base, show). `-U0` suppresses all context like git; negative values keep the default of 3
- **global**: Add `--color=<always|never|auto>` tri-state flag on all commands; the explicit flag overrides `FORCE_COLOR` / `NO_COLOR` environment variables; `--color always` keeps ANSI colors through pipes without spawning a pager, `--color never` disables colors everywhere
- **diff**: Hunk headers now carry the enclosing section context (git's default funcname heuristic): `diferenco`'s `ToPatch` scans upward from the hunk start over its line index registry and anchors on the nearest column-zero identifier line (`hunkSection`, bounded window; indented, blank and non-identifier lines never anchor — a go.mod change is labeled `require (`, not the entry above it) — a field that previously only the diff-parsing paths ever filled. The section flows to the unified encoder output, `--json` and the `--nav` patchview hunk headers; regression-tested in `TestUnifiedHunkSection` and performance-gated by `BenchmarkUnifiedToPatch` (zero added allocations; typical case within noise; engineered worst case +4%)

### Changed

- **serow**: File rows in the Files tree, Command Center, workspace search and file history now show colored file-type glyphs (Catppuccin Icons: Mocha on dark themes, Latte on light); types outside the curated set keep the mono hugeicons fallback
- **serow**: Workbench terminals are scoped to the repository — switching repositories parks the running shells and starts new ones in the new repository's root; switching back restores the previous shells and their split layout, and each repository's layout and scrollback persist in the session so a restart restores them when that repository opens

### Fixed

- **serow**: A `Ctrl/Cmd`-click on the Files tree now opens or re-activates the file's tab (VS Code's modified click) instead of only adding the row to the multi-row choice, so switching files with the modifier no longer leaves the previous tab in front
- **serow**: A plain click on the Files tree keeps its pointer focus flavor across page rebuilds, so the row no longer turns into a keyboard focus ring; the ring stays reserved for arrow/Tab navigation
- **patchview**: `Render()` locates the viewport hunk via binary search over the precomputed hunk offsets instead of scanning every line from the patch top — deep-scroll frame cost on a 1.8M-line patch drops from ~2.4ms to ~0.53ms, independent of scroll position and patch size. New render benchmarks (`BenchmarkRenderViewport`, `BenchmarkRenderScrollStep`) lock this in as a regression gate
- **pager**: `NewPrinter` spawns a pager only when stdout is a real terminal (the pager decision was keyed on the color level); `--nav` mode is likewise gated on a real terminal so `--color always` piped can no longer launch a full-screen TUI into the pipe
- **cat-file**: Inline image protocol rendering (kitty/iTerm2) is additionally gated on a real terminal so `--color=always` cannot flush binary image escapes into non-terminal streams
- **add**: Absolute pathspecs pointing inside the repository are honored as-is (matching `git add`) instead of being joined onto the process cwd — previously they failed with "is outside repository" and, when the cwd already sat at the worktree root, silently matched nothing; the same resolution now backs `add --chmod` and `rename` path validation. Regression-tested in `TestAddAbsolutePathspec`

## [0.30.0] - 2026-07-30

### Fixed

- **keyring**: Avoid D-Bus process leak on Linux when `secret-service` storage is enabled — `NewSecretService` now uses `SessionBusPrivateNoAutoStartup` instead of the shared `SessionBus`, preventing auto-launch of `dbus-daemon` / `gnome-keyring-daemon` on headless systems (root cause of orphaned process accumulation and PID exhaustion under concurrent tasks); add `defer svc.Close()` to all three Secret Service code paths (`getFromSecretService`, `storeToSecretService`, `eraseFromSecretService`) to properly close the private D-Bus connection; add 30 s timeout to `handlePrompt` to prevent indefinite blocking when no GUI is available
- **git**: Fix `ParseVersionOutput` failing on Apple Git output format (`git version 2.50.1 (Apple Git-155)`) — use `strings.Cut` instead of `strings.SplitN` to correctly parse version strings with trailing parenthesized suffixes
- **merge**: Fix `nameConflicts` returning duplicate entries when multiple paths share the same prefix — add `break` after first match to avoid redundant conflict pairs
- **hot**: `command_graft` and `command_smart` now propagate `ctx` through `newMatcher` into `multiSelect`, replacing `form.Run()` with `form.RunWithContext(ctx)` so cancellation works during interactive file selection
- **sshserver**: Use `errors.AsType[*zeta.ErrStatusCode]` in `TagPush` error handling for correct typed error unwrapping
- **zeta-release**: Suppress unused error from `pr.Close()` in `uploadOne` error path

### Changed

- **ls-tree**: Add `--sort`/`-S` flag (e.g. `--sort=size`) to sort entries by file size, and `--summarize`/`-s` flag to display total size summary only
- **imgview**: Rework Kitty graphics protocol rendering — non-PNG image formats (JPEG, GIF, BMP, TIFF, WebP) are now transcoded to PNG before transmission instead of being rejected; both iTerm2 and Kitty protocols support all formats in `renderableMIMETypes`
- **merge**: Rename `TextGetter` → `TextResolver` in `MergeOptions` and `mergeOptions` for clarity; remove unused `MERGE_VARIANT_NORMAL` / `MERGE_VARIANT_OURS` / `MERGE_VARIANT_THEIRS` constants; `RefUpdater.closeWithError` now wraps close error with `%w` verb for proper error chaining
- **mime**: Update vendored mimetype to upstream `2995287b`; add CDF (OLE2) file parser (`modules/mime/internal/cdf`) for improved MS Office (`.doc`, `.ppt`, `.xls`) detection via CLSID-based classification; improve MP3 frame detection with linear frame search and `.mo3`/`.swa` disqualification; add MP3 frame extractor (`modules/mime/internal/mp3`)
- **zeta-release**: Use explicit subcommand names (`login`, `logout`, `release`) instead of relying on field-name inference
- **zh-CN**: Remove legacy `zh-CN.tomlp1` translation file (469 lines); unified translation is in `zh-CN.toml`

### Documentation

- **merge**: Add comprehensive merge documentation — `docs/merge.md` (497 lines, Chinese) and `docs/merge-en.md` (504 lines, English) covering merge strategies, conflict resolution, and driver configuration
- **merge-review-test**: Add `pkg/zeta/odb/merge_review_test.go` (191 lines) for merge review verification

## [0.29.0] - 2026-06-10

### Fixed

- **ignore**: Fix `readIgnoreFile` regression (introduced in `70fc094d` "ansi: code tidy") that silently discarded all parsed patterns from `.zetaignore` and `.gitignore` — the `} else if` → `} if` refactor caused `return nil, nil` when the file was successfully opened (`!os.IsNotExist(nil)` is true), making all ignore rules ineffective

### Changed

- **ignore**: Exclude `.git` directory by default in filesystem traversal (`merkletrie/filesystem`) and `ReadPatterns` recursion, consistent with `.zeta` directory handling

## [0.28.0] - 2026-06-09

### Fixed

- **term**: Fix OSC 11 background color query leaking `11;rgb:ffff/ffff/ffff` on terminals that do not support the protocol (e.g., web-based IDEs, basic xterm). Replace `lipgloss/v2/compat` package-level eager query with a lazy `sync.Once` detection that only fires when `detectColorLevel() >= Level16M` or `VTE_VERSION` is set
- **patchview**: Inline `hasDarkBackground()` wrapper into `DefaultStyle()`

### Changed

- **term**: Add `HasDarkBackground()` (lazy, safe) and `AdaptiveColor` type to `modules/term`, removing all imports of `charm.land/lipgloss/v2/compat`
- **term**: Export `MakeRaw` / `Restore` wrappers so callers no longer need a direct `golang.org/x/term` dependency

## [0.27.0] - 2026-06-08

### Fixed

- **config**: Fix `StringArray` TOML decoding failure when value is a single string (e.g., `extraHeader = "X-Custom: value"`) — replace dead `UnmarshalTOML(any)` (BurntSushi/toml interface) with `UnmarshalText` for `pelletier/go-toml/v2` compatibility
- **deflect**: Exclude tmp pack files from `Auditor.Size()` calculation; surface garbage stats in `hot stat/az`

## [0.26.0] - 2026-06-05

### Changed

- **patchview**: Flatten `DiffViewStyle` + `PatchViewStyle` into a single `Style` struct; add `Symbol` field to `LineStyle` for independent `+`/`-` symbol styling
- **patchview**: Separate symbol rendering from code content so symbols stay visible during horizontal scroll; remove diff percentage indicator
- **patchview**: Fix syntax highlight background color lost for zero-value tokens

### Fixed

- **hot replay**: Add case-insensitive ref conflict detection for Windows/macOS — `detectCaseConflicts()` checks for refs that differ only in case and reports them before `update-ref` fails
- **hot replay**: Improve `RefUpdater.closeWithError` to preserve both stderr and close error context instead of discarding one
- **hot replay**: Remove `pack.packSizeLimit=16g` from `git gc` invocation
- **setup**: Include `hot.exe` in Windows installer (`zeta.iss`)

### Documentation

- **CDC**: Major revision (v2.0 → v3.0) — fix mask strategy naming, update default parameters, add tail-merge and call-chain sections, correct config file paths
- **config**: Fix Size format description (unified 1024-based units), correct system config path
- **hot**: Document `hot diff` and `hot show` commands
- **README**: Add `status-perf-large-file.md` link; fix fragment config example

## [0.25.0] - 2026-06-03

### Added

- **Image Rendering**: `zeta cat` can now render images inline on capable terminals (`--image` flag)
- **`hot stat` Dashboard**: Redesign `hot stat` as a lipgloss card-style dashboard
- **Hexview**: Use rounded corners for border styling

### Changed

- **diferenco**: Refactor text/merge API and fix charset parsing; remove experimental parallel merge code (~2100 lines removed)
- **patchview**: Replace deprecated `charmtone.Charcoal` with `Char`
- **Translations**: Add zh-CN translation for `cat --image` flag

### Fixed

- **push**: Fix critical regression where all push operations fail with "read object length error: EOF" — caused by `unconvert tidy` (`4d8f045b`) incorrectly reusing the `size` variable for both wire-length header and payload verification
- **push**: Propagate write errors via `pipeWriter.CloseWithError` instead of silently closing the pipe
- **ssh**: Fix host alias lookup, swallowed IO error, and known_hosts test

## [0.24.0] - 2026-05-29

### Added

- **Configuration System Rewrite**: New TOML-based configuration system in `modules/zeta/config`
  - Introduce `Value`, `Document` abstractions with strong typing and validation
  - Add `codec_toml.go` for round-trip TOML encoding/decoding
  - Add comprehensive compatibility tests against legacy behavior
  - Replace `github.com/BurntSushi/toml` with `github.com/pelletier/go-toml/v2`
- **`pathmatch` Module**: New Git-compatible path matching module (`modules/pathmatch`)
  - Idiomatic Go port of Git's `wildmatch.c` (v2.54.0) with full bracket / POSIX class support
  - Case-fold and no-case-fold build variants
  - 1128 lines of test cases and 232 lines of fix-regression tests
  - Replaces and removes the legacy `modules/wildmatch` module
- **`--json` Output Flag**: Add structured JSON output across commands
  - `zeta tag`, `zeta branch`, `zeta config`, `zeta diff`, `zeta stash`, `zeta status`, `zeta log`, `zeta remote`, `zeta version`
- **Hot Subcommand JSON / Raw / Dry-run**:
  - `hot show`: support tree/blob objects with structured JSON output
  - `hot scan-refs` / `hot expire-refs`: add `--json`, `--raw` and `--dry-run`
- **PatchView Enhancements**:
  - Support `Enter` / `Space` / `PgUp` / `PgDown` for diff scrolling
  - Borderless key:value top header with full hash and colorized files
  - Status bar rounded border with optional top header card
  - Add layout contract tests and `sanitizeLine` for safer rendering
- **Worktree Status Cache**: New cache for `worktree_status` to speed up `status` on repos with large files
  - Add `modules/merkletrie/filesystem/cache.go` and supporting tests
  - Add `docs/status-perf-large-file.md`

### Changed

- **Go Version**: Bump to Go 1.26.3
- **Signal Handling**: Migrate `zeta` and `hot` commands to `signal.NotifyContext` for cleaner cancellation
- **CDC Refactor**: Inline chunk strategy into `writeFixedFragments` / `writeCDCFragments`; split out `cdc_gear.go`; add `cdc_test.go`
- **Safetensors**: Restructure parsing / writing paths alongside the CDC refactor
- **Ignore Engine**: Rewrite `modules/plumbing/format/ignore/pattern.go` to use the new `pathmatch`-style segment matcher, removing the `path/filepath` dependency
- **PatchView Cache**: Switch syntax highlight cache from custom LRU to `hashicorp/golang-lru/v2`
- **Diff Parser**: Remove deprecated `Patch.Binary` field and harden the parser (`cmd/hot/pkg/diff`)
- **Progress Bar**: Rewrite/clean up `modules/progressbar` (~570 lines of churn); fix progress bar / cancellation behavior
- **Lint / Code Quality**:
  - `error.As` cleanup across the codebase
  - `staticcheck QF1008` fixes
  - `unconvert`, `golangci-lint`, `go fix` cleanups; add `.golangci.yml`
  - `bufio.NewScanner` warning cleanup
- **Translations**: Add zh-CN strings for new flags / messages; drop legacy `zh-CN.tomlp1`

### Fixed

- Fix `hot diff` command
- Fix `hot` git version detection
- Fix `show` to render merge-commit metadata without entering the pager TUI
- Fix `branch` / `log`: restore pager in `ListBranch` and remove default JSON limit in `log`
- Fix `findAllBackends` bug
- Fix patchview regression after `zeta show --nav` revert
- `keyring`: fix file storage lock ordering and stale-lock detection
- `systemproxy`: harden `scutil` parsing on macOS; fix Windows SOCKS URL and `CONNECT 407` error reporting
- Bypass an out-of-bounds access bug in `go fix`

### Dependencies

- **Updated**:
  - `github.com/alecthomas/chroma/v2` v2.23.1 → v2.26.1
  - `github.com/charmbracelet/x/exp/charmtone` → 2026-05-27 snapshot
  - `github.com/charmbracelet/ultraviolet` → 2026-05-25 snapshot
  - `github.com/charmbracelet/x/exp/slice` → 2026-05-27 snapshot
  - `github.com/ebitengine/purego` v0.10.0 → v0.10.1
  - `github.com/go-sql-driver/mysql` v1.9.3 → v1.10.0
  - `github.com/klauspost/compress` v1.18.5 → v1.18.6
  - `github.com/dlclark/regexp2` v1.12.0 → `regexp2/v2` v2.1.1
  - `golang.org/x/crypto` v0.50.0 → v0.52.0
  - `golang.org/x/net` v0.53.0 → v0.55.0
  - `golang.org/x/sys` v0.43.0 → v0.45.0
  - `golang.org/x/term` v0.42.0 → v0.43.0
  - `golang.org/x/text` v0.36.0 → v0.37.0
- **Added**:
  - `github.com/hashicorp/golang-lru/v2` v2.0.7
  - `github.com/pelletier/go-toml/v2` v2.3.1
- **Removed**:
  - `github.com/BurntSushi/toml`
  - `modules/wildmatch` (replaced by `modules/pathmatch`)

## [0.23.0] - 2026-04-22

### Added

- **Hot Diff/Show Commands**: Add `hot diff` and `hot show` commands for viewing differences in git repositories
- **Interactive Diff Navigation**: Add `--nav` flag to `zeta diff` and `zeta show` commands for built-in interactive diff viewer with syntax highlighting
- **Advanced Viewport Module**: Import feature-rich viewport component with text wrapping, selection, and filtering capabilities
- **MultiBar Progress**: Rewrite progress bar component using `bubbles/progress` with concurrent multi-bar rendering and EWMA speed tracking
- **LOONG64 Support**: Enable builds for LoongArch64 architecture

### Changed

- **Patch View Improvements**:
  - Refactor patchview module with improved navigation mode
  - Add LRU cache for syntax highlighting (up to 1000 entries)
  - Remove standalone word-diff in favor of integrated nav mode
  - Enhance diff theme and rendering
- **TUI Enhancements**:
  - Switch to custom viewport implementation for better control
  - Optimize pager rendering performance
  - Improve word diff performance
- **Code Cleanup**:
  - Remove legacy `diffformat.go` module (287 lines removed)
  - Code tidy and refactoring across multiple modules

### Fixed

- Fix double close issue in `writeCredentials` for keyring file storage
- Harden keyring file storage with atomic writes and lock handling
- Fix `truncatePath` in hot commands
- Fix pager status bar space display
- Fix multi `-m` flag handling in commit command
- Fix small bug in diferenco module

### Dependencies

- **Updated**:
  - `charm.land/bubbletea/v2` from v2.0.2 to v2.0.6
  - `charm.land/lipgloss/v2` from v2.0.2 to v2.0.3
  - `golang.org/x/crypto` from v0.49.0 to v0.50.0
  - `golang.org/x/net` from v0.52.0 to v0.53.0
  - `golang.org/x/sys` from v0.42.0 to v0.43.0
  - `golang.org/x/term` from v0.41.0 to v0.42.0
  - `golang.org/x/text` from v0.35.0 to v0.36.0
- **Added**: `github.com/zeebo/xxh3` v1.1.0 for fast hashing
- **Removed**: `github.com/vbauerster/mpb/v8` (replaced by custom MultiBar implementation)

## [0.22.0] - 2026-03-27

### Added

#### FastCDC Chunking for AI Model Storage
- Implement FastCDC content-defined chunking algorithm for AI model storage optimization
- Add Safetensors format support with tensor metadata parsing
- Add CDC configuration options in `zeta.toml`
- Add comprehensive documentation (`docs/cdc.md`)

#### Word Diff Support
- Add simple word-level diff functionality for better change visualization
- Implement `diffformat.go` module with 287 lines of new code
- Enhance `diff` and `show` commands with word diff output

#### TUI Components
- Add **Pager** component with space key support for page navigation (248 lines)
- Add **Input** component for user text input with styling (153 lines)
- Add **Confirm** component for yes/no confirmation dialogs (45 lines)
- Improve TUI rendering by replacing `go-pretty` with `bubbletea` table

#### Filesystem Warning
- Add warning when repository is on network filesystem (NFS, Ceph, SMB)
- Highlight filesystem name in warning message

### Changed

#### Keyring Module - Major Rewrite
- **BREAKING**: Complete rewrite of keyring module (+2,797 lines)
- Add support for file-based storage backend
- Add macOS Security framework integration (`keyring_darwin_security.go`, 346 lines)
- Improve Windows credential management
- Add Linux file store support
- Add comprehensive test coverage (+240 lines of tests)
- Support multiple storage backends: file, security storage, system keyring

#### Diferenco Diff Engine
- Improve Myers diff algorithm performance
- Optimize `MergeParallel` implementation
- Add Unicode text processing module (402 lines)
- Add `SplitWords` improvement for better word segmentation
- Add `name` field to `FileStat`
- Add `Format()` method to `Patch`
- Total changes: +6,835 lines

#### System Proxy Detection
- Improve accuracy and completeness of system proxy detection
- Enhance Windows proxy detection with better registry handling
- Add URL parsing and validation tests
- Total changes: +873 lines

#### Hot Module
- Replace `go-pretty` with `bubbletea` table for better TUI rendering
- Improve `hot cat` command display and performance

#### Internationalization (i18n)
- Improve Chinese (zh-CN) translations
- Add error message translations

#### Dependencies Upgrade
- **Go**: 1.25 → 1.26
- **Charm.land v2 ecosystem** (breaking changes):
  - `charm.land/bubbles/v2` v2.0.0
  - `charm.land/bubbletea/v2` v2.0.2
  - `charm.land/glamour/v2` v2.0.0
  - `charm.land/huh/v2` v2.0.3
  - `charm.land/lipgloss/v2` v2.0.2
- `github.com/ProtonMail/go-crypto` 1.3.0 → 1.4.1
- `golang.org/x/crypto` 0.46.0 → 0.49.0
- `golang.org/x/net` 0.48.0 → 0.52.0
- `golang.org/x/sys` 0.39.0 → 0.42.0
- `golang.org/x/text` 0.32.0 → 0.35.0
- `github.com/klauspost/compress` 1.18.2 → 1.18.5

#### Dependencies Removed
- `github.com/jedib0t/go-pretty/v6` (replaced by bubbletea)
- `github.com/Netflix/go-expect`
- `github.com/hinshun/vt10x`
- `github.com/mgutz/ansi`

### Fixed

- Fix `AskPassword` and `AskInput` TUI components
- Fix pager display with empty content
- Fix keyring issues on Windows platform
- Fix keyring target name handling
- Fix `SplitWords` word segmentation logic
- Fix `wildmatch` panic on edge cases
- Fix tree cache issues
- Fix zlib handling
- Fix `max/min` function edge cases
- Fix trace color display

### Documentation

- Add `docs/design.md` - Design documentation (+306 lines)
- Add `docs/hot.md` - Hot feature documentation (+309 lines)
- Improve `docs/pull-strategy.md` - Pull strategy guide
- Improve `docs/sparse-checkout.md` - Sparse checkout documentation
- Improve `docs/stash.md` - Stash feature guide (+429 lines)
- Improve `docs/switch.md` - Switch command documentation (+318 lines)
- Improve `docs/version-negotiation.md` - Version negotiation (+439 lines)
- Add `docs/cdc.md` - CDC chunking documentation (+246 lines)
- Update `docs/zeta.toml.example` with new configuration options

### CI/CD

- Improve Docker image build process
- Switch to distroless base image for smaller image size
- Use `bali` for building RPM packages
- Update CI workflows

### Code Quality

- Remove `testify` dependency, use standard library testing
- Run `go fix ./...` for automatic code modernization
- Code cleanup and refactoring across multiple modules
- Update copyright year to 2026

### Statistics

- **Commits**: 90
- **Files changed**: 359
- **Lines added**: 23,477
- **Lines deleted**: 13,468

---

## [0.21.0] - 2025-03-09

### Added
- Initial release with core Git functionality
- Basic TUI support
- Keyring integration for credential storage
- Diff engine with multiple algorithms

[Unreleased]: https://github.com/antgroup/hugescm/compare/v0.26.0...HEAD
[0.26.0]: https://github.com/antgroup/hugescm/compare/v0.25.0...v0.26.0
[0.25.0]: https://github.com/antgroup/hugescm/compare/v0.24.0...v0.25.0
[0.24.0]: https://github.com/antgroup/hugescm/compare/v0.23.0...v0.24.0
[0.23.0]: https://github.com/antgroup/hugescm/compare/v0.22.0...v0.23.0
[0.22.0]: https://github.com/antgroup/hugescm/compare/v0.21.0...v0.22.0
[0.21.0]: https://github.com/antgroup/hugescm/releases/tag/v0.21.0