# modules/vt — pure-Go VT terminal core

A dependency-light, pure-Go terminal core: a Williams state-machine parser, a full
terminal model (grid / modes / charsets / selection / scrollback), the kitty graphics
protocol, and an embedder-facing pull-model API. Zero external module dependencies —
everything below the `modules/vt` tree is stdlib-only.

## Layout

| Package | Role |
|---|---|
| `modules/vt` (root) | Embedder API: `Engine` → `Surface` → `RenderState` pull model, sealed `Action` event sum-type, host→PTY key encoder, UTF-8 validation |
| `modules/vt/parser` | Paul Williams' ANSI parser state machine (16 states × 256 entries) with batched bulk-run fast paths; stdlib-only |
| `modules/vt/crosswords` | The terminal model: grid + cursor + SGR, ANSI/DEC modes, scroll region, tab stops, charsets, selection, OSC (0/4/7/8/10-19/52/104/110-119/133/5522/7501/7577), kitty graphics (transmit/placement/animation/chunked/file/shm), sixel, iTerm2 1337, DECRQSS/XTGETTCAP replies, glyph protocol (session glossary over APC `25a1`; borrowed from rio's specs/glyph-protocol.md v1.12, behavior pinned to ghostty's implementation) |
| `modules/vt/grid` | Shared screen storage: row/ring storage, packed 8-byte cells, styles/extras, column-reflow resize |
| `modules/vt/console` | Console semantics over `grid`: legacy 16-color `Attr` ↔ style projection (Win32 ingress, phase 2) |
| `modules/vt/console/vtparse` | Console ingress VT event parser (ECMA-48 subset; separate from the terminal parser) |

## Pull model

The host never gets called mid-render. It pulls a `RenderState` snapshot (per-row dirty
flags; the host resets them after drawing) and renders it however it likes. Terminal
events (title, bell, clipboard, color queries, …) arrive as synchronous sealed-`Action`
callbacks on `SurfaceDelegate` — there is no channel and no queue: a host that blocks
inside a callback stalls the parser and the pty feeder, so callbacks must only schedule.
All `Surface` access is one mutex; delegate callbacks fire on
the `Inject`/`Advance` path **under that lock**, so a host must never call back into
the `Surface` from a callback (even a read-only method self-deadlocks the non-reentrant
mutex).

## Copying this module out

The complete, self-contained set is **four packages** (all stdlib-only):

```
modules/vt/                (this tree, incl. parser + crosswords)
modules/graphics/          image decode for kitty/sixel/iTerm2 payloads
modules/displaywidth/      east-asian width + grapheme width table (internal/ codegen excluded — carries golang.org/x/text)
modules/graphemes/         UAX #29 grapheme cluster segmentation
```

plus one companion the suite itself needs: `docs/perf/serow-cluster-smoke.txt`
(pinned by `modules/vt/crosswords/smoke_corpus_test.go`). The relative layout
(`modules/` + `docs/`) must be preserved verbatim; a bare `go.mod` with no
`require` lines is enough for every import to resolve.

In this repository `modules/graphics` and `modules/displaywidth` are also used by
the desktop renderer and the CLI, so they cannot move under `modules/vt` — a
standalone copy takes all four together. Everything under `modules/vt` imports
nothing outside this set (pinned per package by `deps_pin_test.go` over the
non-test closure).

## API map

The `Example` functions in `example_test.go` are the external-consumer entry (create →
inject → snapshot; key encode) and compile in the copied-out module.

- `crosswords.New(rows, cols, scrollback, cursorShape)` and
  `Crosswords.SetSize(rows, cols)` are **rows-first**. The engine-level `SurfaceDesc`
  and `Surface.Resize` are cols-first; the swap lives in `surface.go`. Don't write it
  backwards.
- `Engine`/`Surface`/`RenderState`/`SurfaceDelegate` (root): creation, feeding VT bytes
  (`Inject`), key encoding (`Encode`), snapshot pulls (`RenderState.Update`, per-row
  dirty reset), and event fan-out.
- `parser.Parser.Advance(perform, bytes)`: drive any `parser.Perform` implementor; the
  `crosswords` terminal model is one consumer.
- Host→child bytes handed to `SurfaceDelegate.Output` are **transient** (key/mouse
  encoders return caller-frame scratch; a host must copy before retaining them).

## Tests

- `go test ./modules/vt/...` — the full suite (unit + corpus + metamorphic + stress; stress
  tiers skip under `-short`).
- Corpus fingerprint ledger: `testdata/corpus/` + `fingerprints.txt` — any behavior
  change shows up as a fingerprint drift in `corpus_e2e_test.go`. Refresh with
  `SEROW_CORPUS_WRITE_GOLDEN=1 go test ./modules/vt/ -run TestCorpusE2E` **only** after an
  intentionally reviewed semantics change.
- Metamorphic layer: `verify_metamorphic_test.go` drives the full ≤2-byte stream space
  plus chunked-invariance properties.
- Parser exhaustiveness: `parser/fsm_matrix_test.go` machine-checks the FSM table
  (4096 nodes, injective transitions).
- Stress: `stress_bytes_test.go` (random/mutated stream long-run), 
  `stress_concurrent_test.go` (interleaved feed/read/resize under `-race`),
  `stress_scenarios_test.go` (resize/scroll/alt-screen storms, big paste, graphics
  churn), `crosswords/graphics_ledger_stress_test.go` (graphics byte-pool cap).
- Fuzz: `FuzzInjectSurface` / `FuzzRenderStateIncremental` (+ crosswords package fuzz
  targets); committed seeds under `testdata/fuzz/`.

## Claim ↔ pin ledger (2026-11-19)

Every capability claim this README / the layout table makes above, mapped to its actual
verification gate. Strength: **strong** = exhaustive or machine-checked matrix; **medium**
= dedicated unit/seam tests (parse→model→Surface, no rendered pixels); **weak** =
scattered / indirect / incidental coverage only.

| Claim (as stated above) | Gate | Strength | Gap |
|---|---|---|---|
| Williams FSM 16 states × 256 entries | `parser/fsm_matrix_test.go` (`TestFSMMatrixWhole/PerByte/RandomSplit:170-179`, exhaustive + probe soundness `:196`) + parser corpus | strong | — |
| Batched bulk-run fast paths | `parser/fsm_matrix_test.go` arms sliced per cut (`:170-179` semantics identical vs. whole advance) | strong | — |
| Metamorphic ≤2-byte space + chunk invariance | `modules/vt/verify_metamorphic_test.go:317` | strong | — |
| Corpus fingerprint ledger | `modules/vt/corpus_e2e_test.go` + `testdata/corpus/` (96 fingerprints) | strong | graphics family reduced to `08-apc` (one 1×1 empty `_G` frame) + two no-ink 1337 fixtures (`14-osc1337-file-inline`, `15-osc1337-invalid`); zero real image/sixel payload locked |
| grid + cursor + SGR core | ghostty parity suite (`crosswords/ghostty_sgr_parity_test.go:12` + 6 more parity files) + corpus ledger | strong | — |
| ANSI/DEC modes | `crosswords/dispatch_matrix_test.go:95-206` (CSI/ESC/DCS/OSC dispatch matrices) + `crosswords/esctest_semantics_test.go` | strong | per-mode subfamilies uneven (see 2031/2048 rows) |
| Scroll region | `crosswords/ghostty_scroll_region_parity_test.go:12-65` + corpus `15-scroll-region` | strong | — |
| Tab stops | `crosswords/tabstops_test.go` (dedicated unit) | medium | no corpus/oracle entry lights tabs directly; exposure only via incidental contents |
| Charsets (G0/G1/single shift) | `crosswords/charset_single_shift_test.go:11-111` (SS2/SS3 cluster path dedicated) | medium | corpus has no charset entry; locking-shift glyph mapping not snapshot-oracle-locked |
| Selection | `crosswords/selection_test.go` + `selection_hooks_test.go` | medium | model selection only; the render-side highlight chain lives in the consuming app |
| OSC 7 cwd | `crosswords/osc_test.go:20-134` (URL/host/%-decode matrix) | medium | render/pane metadata consumers not in scope |
| OSC 8 hyperlinks | `crosswords/osc_test.go:238` | medium | model parsing/reply only; no external oracle arm |
| OSC 133 semantic prompt | `crosswords/osc_test.go:259` | medium | model parsing/reply only; no external oracle arm |
| OSC 52 clipboard | `crosswords/osc_test.go:283` + Surface readback seam `modules/vt/readback_test.go:113` | medium | no oracle arm; real-window `ClipboardWrite` action untested |
| OSC 5522 kitty clipboard | `crosswords/clipboard_5522_seq_test.go:33-400` (18 tests write/read/pad/spool) + Surface stream/storm `modules/vt/clipboard_5522_stress_test.go:31,80,117` | medium | no oracle arm; host writer/reader side relies on inject stubs |
| OSC color family (0/4/5/10-19/104/110-119) | `crosswords/osc_color_test.go:11-319` + palette roundtrip `osc_test.go:507,533` + Surface seam audit `modules/vt/readback_test.go:54,68,83` + `:136`ff | medium | palette changes never exercised against pixel golden (shot golden ships a fixed palette) |
| OSC 7501 program status | `crosswords/program_status_test.go:19-146` + Surface action fan-out `modules/vt/actions_test.go:25` | medium | real-window consumers untested |
| OSC 7577 program resume | `crosswords/program_resume_test.go` (spec goldens + reject/ignore + 0.6 platform path vectors + scanner) + fuzz | medium | restore-to-real-shell untested (machine lane) |
| mode 2031 color-scheme report | `crosswords/terminal_notify_test.go:16,48,63,84` + `crosswords/ghostty_stream_paste_parity_test.go:259` | medium | Surface spool seam crossed only incidentally inside `readback_test.go:487`; no dedicated seam test |
| mode 2048 in-band size report | `crosswords/terminal_notify_test.go:105-193` (8 tests) + Surface seam `modules/vt/readback_test.go:424,459` + ghostty silence `ghostty_stream_core_parity_test.go:45` | medium | cross-layer covered; no real-window e2e arm |
| kitty graphics | the graphics family below — `kitty_parse_test.go`, `kitty_chunked_test.go`, `kitty_placement_test.go`, `kitty_animation_test.go`, `sixel_test.go`, `iterm2_osc_test.go` — plus the Surface seams `graphics_footprint_test.go` / `graphics_readback_test.go` | medium | bytes→model→RenderState pinned; rendered-pixel goldens live in the consuming desktop app |
| kitty transmit/query/delete (a=t/q/d) | `crosswords/kitty_parse_test.go:74-347` + `kitty_delete_test.go:26-110` + query probe reply `kitty_filemedia_test.go:189` | medium | query/delete arms stay model-only; rendered pixels are covered by the consuming app |
| kitty o=z zlib | `crosswords/kitty_parse_test.go:207,250,274,327,347` + `kitty_filemedia_test.go:252` | medium | model decode only; no rendered-pixel arm in this module |
| kitty m=1 chunked | `crosswords/kitty_chunked_test.go:18-314` (stitch/replace/evict/del-abort pairs) | medium | model stitch only; no rendered-pixel arm in this module |
| kitty a=t/p virtual placement | `crosswords/kitty_placement_test.go:94,180,257,287` | medium | placement geometry pinned at the model layer; sub-cell pixel anchoring and real-machine visual checks live in the app |
| kitty a=f/c animation | `crosswords/kitty_animation_test.go:107-328` (frame compose/gaps) + `kitty_animation_advance_test.go` (cadence/gates/`TestKittyFrameSequencePlayback`) + Surface→RenderState landing `modules/vt/graphics_readback_test.go:30,60` | medium | model timing pinned; rendered frames are covered by the consuming app |
| kitty file/shm media | `crosswords/kitty_filemedia_test.go:31-324` (ENOENT/EINVAL/SE2BIG/subranges) + `kitty_shm_test.go` | medium | Windows shm arm is build-tagged, dev-box never runs it |
| graphics ledger byte-pool cap | `crosswords/graphics_ledger_stress_test.go:33,81,108` + `kitty_store_order_test.go` (LRU/charge/keep) | medium | stress tier skips under `-short` |
| sixel | parse/trailer `crosswords/sixel_test.go:18-202` + modes `sixel_modes_test.go:19-79` + DCS hook non-trash `dcs_decrqss_test.go:90` + Surface→RenderState seam `modules/vt/sixel_seam_test.go` (placement geometry, pixel content, DECSDM arm, footprint cursor advance, scroll renumber) | medium | zero corpus entry; rendered composition is covered by the consuming app |
| sixel pixel path | `crosswords/sixel_test.go` (raster decode) + `modules/vt/sixel_seam_test.go` (DCS bytes → RenderState geometry/content) | medium | rendered pixel goldens live in the consuming app |
| iTerm2 1337 | parse `crosswords/iterm2_osc_test.go:17-158` + Surface seam `modules/vt/graphics_footprint_test.go:37-216` + per-placement atlas ID `crosswords/graphics_atlas_id_test.go:16` | medium | coverage scattered: grep `1337` + `iTerm` hits 14 test files (scroll/resize/altscreen/cursor semantics assert it incidentally) with no owner file; rendered pixels are covered by the consuming app |
| DECRQSS replies | `crosswords/dcs_decrqss_test.go:18-135` (incl. ghostty curl parity `:126`) | medium | — |
| XTGETTCAP | `crosswords/xtgettcap_test.go:12-152` (table invariants) + per-cap value pins `xtgettcap_anchor_test.go:12-126` | medium | no real-client (tmux/fish) e2e |
| Glyph protocol (APC 25a1) | `crosswords/glyph_test.go:48-490` + COLRv0/v1 `glyph_colrv0_test.go` + RenderState glossary snapshot `modules/vt/glossary_snapshot_test.go:9` | medium | model glyph decode pinned; rasterized pixels and real-machine icon visuals live in the app |
| grid ring storage / column-reflow resize | `crosswords/resize_reflow_test.go` + `crosswords/resize_reflow_diff_test.go` (live resize == fresh feed at the target size, visible screen + scrollback) + `crosswords/graphics_regrid_test.go` (reflow×graphics coexistence) + `grid/*` | medium | reflow differential at model layer; no oracle corpus entry reflows while graphics pinned |
| Pull model (Engine→Surface→RenderState, per-row dirty) | `modules/vt/surface_pull_test.go:161-348` + `modules/vt/renderstate_test.go:364-439` (incremental==full, resize/scrollback/full-damage) | medium | dirty-row→pixel path is covered by the consuming app |
| Sealed Action fan-out | `modules/vt/actions_test.go:25,91` | medium | crosswords→Surface seam only; no real-window e2e |
| host→PTY key encoder | `modules/vt/key_test.go:33-179` + `modules/vt/keyboard_mode_test.go` (kitty protocol modes across Inject) | medium | encoder↔model pair only; e2e keyboard arm not wired (Xvfb XKB mismatch, on ledger) |
| UTF-8 validation | `modules/vt/utf8_test.go` + corpus `12-malformed-utf8` + metamorphic/fuzz | medium | single corpus entry; no dedicated oracle arm |

Totals: 39 claims — 7 strong / 32 medium / 0 weak. The ledger covers the module's
parse→model→Surface surface; rendered-pixel and GPU checks live in the consuming
desktop app, so they are listed as gaps rather than gates here. Remaining priority
doors drawn from the medium gaps, ranked by agent-workload exposure: ① iTerm2 1337
scattered coverage (the most common image channel in agent environments), ② no
rendered-pixel arm in this module for any image payload (corpus graphics = one empty
1×1 APC), ③ mode 2031's Surface spool seam untested in isolation (color-scheme flip
is a common shell-integration behavior), ④ GPU composition unanchored on any real
backend.
