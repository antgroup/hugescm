# modules/vt — pure-Go VT terminal core

A dependency-light, pure-Go terminal core: a Williams state-machine parser, a full
terminal model (grid / modes / charsets / selection / scrollback), the kitty graphics
protocol, and an embedder-facing pull-model API. The core copy-out set is stdlib-only;
optional capability subpackages (`modules/vt/codec/zstd`, `modules/graphics/colrv1`,
`modules/graphics/glyph`) carry their own dependencies and are shipped as separate
addenda (`vtexport -zstd` / `vtexport -color`).

## Layout

| Package | Role |
|---|---|
| `modules/vt` (root) | Embedder API: `Engine` → `Surface` → `RenderState` pull model, sealed `Action` event sum-type, host→PTY key encoder, UTF-8 validation |
| `modules/vt/parser` | Paul Williams' ANSI parser state machine (16 states × 256 entries) with batched bulk-run fast paths; stdlib-only |
| `modules/vt/crosswords` | The terminal model: grid + cursor + SGR, ANSI/DEC modes, scroll region, tab stops, charsets, selection, OSC (0/4/7/8/9/10-19/21/22/50/52/104/110-119/133/777/1337/5522/7501/7577), kitty graphics (transmit/placement/animation/chunked; inline `t=d` only — `t=f`/`t=t`/`t=s` reply `EBADF` so clients fall back), sixel, iTerm2 1337, DECRQSS/XTGETTCAP replies, glyph protocol (session glossary over APC `25a1`, rio specs/glyph-protocol.md v1.22: reserved block `U+100000–U+1003FF`, `glyf`/`colrv0`/`colrv1`/`vg`, `q;grapheme=`) |
| `modules/vt/grid` | Shared screen storage: row/ring storage, packed 8-byte cells, styles/extras, column-reflow resize; idle pages use the registered `modules/vt/codec` codec |
| `modules/vt/codec` | Compression capability leaf (`Codec`, stable IDs, registry, `Best`); core imports only this stdlib leaf and has no built-in codec |
| `modules/vt/codec/flate` | Optional stdlib flate codec (ID 1, KSS1 tag 1 compatibility) |
| `modules/vt/codec/zstd` | Optional community zstd codec (ID 2, klauspost/compress) for page packing and sosta wire frames |
| `modules/vt/console` | Console semantics over `grid`: legacy 16-color `Attr` ↔ style projection (Win32 ingress, phase 2) |
| `modules/vt/terminfo` | In-process compiler for the XTGETTCAP capability table → ncurses binary terminfo entry (`Install(dir)` returns the TERMINFO path; no `tic`) |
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

The complete, self-contained core set is **four packages** (stdlib-only; optional
capability subpackages are excluded and bring their own dependencies):

```
modules/vt/                    (this tree, incl. parser + crosswords + codec leaf/flate; codec/zstd excluded — carries klauspost/compress)
modules/graphics/              image decode + shared glyph model/registry (colrv1/ and glyph/ subtrees excluded — color addendum)
modules/displaywidth/      east-asian width + grapheme width table (internal/ codegen excluded — carries golang.org/x/text)
modules/graphemes/   UAX #29 grapheme cluster segmentation
```

plus three companions the gate or the suite itself needs: `modules/graphemes/testdata/`
(test package used by graphemes tests), `docs/perf/serow-cluster-smoke.txt` (pinned by
`modules/vt/crosswords/smoke_corpus_test.go`), and `tools/vt-oracle/` (the stdio
conformance fixture, `docs/vt/vt-conformance.md`). The relative layout (`pkg/` +
`modules/` + `tools/`) must be preserved verbatim and the module path stays
`github.com/antgroup/hugescm` — a bare `go.mod` with no `require` lines is enough
for every import to resolve. `tools/vtexport` materializes this set and is the
executable gate: `make vt-copyout-check` builds + short-tests the core copy plus the
`-color` and `-zstd` addenda as isolated modules. The copy excludes the color-lane subtrees, the optional zstd codec, the
displaywidth codegen, and a pinned set of three out-of-set files (each importing or
living outside the set: examples_corpus_test.go pulls pkg/font, glyph_vtrex_test.go
pulls the glyph addendum, terminal-test is a manual dev harness) — the gate prints
every exclusion with its reason.

In this repository `modules/graphics` and `modules/displaywidth` are shared with
`pkg/render/terminal` and `pkg/ui`, so they cannot move under `modules/vt` here — a
standalone copy takes all of the above together. Everything under `modules/vt` imports
nothing outside this set (the test lane is covered by `tools/vtexport`'s own
build gate, where a straying test import turns red). The glyph color-delivery pieces —
`modules/graphics/colrv1` (COLRv1 paint engine) and `modules/graphics/glyph` (wire glyf decode
+ §8.5 span raster for glyf/colrv0/colrv1, registering them with `modules/graphics`) — ship
as a separate addendum together with the `modules/graphics` root files; they count
`golang.org/x/*` as quasi-stdlib and from there import nothing but themselves. `fmt=vg`
rasterization is host-registered through `graphics.RegisterGlyphRasterizer(GlyphFormatVG, ...)`:
without a registered backend the protocol does not advertise or accept `vg`. This repo's
native backend lives in `pkg/render/terminal` (`!js`, built on `pkg/vector`); wasm hosts
declare their capabilities to `modules/vt` (`Surface.SetGlyphFormats`) and render projected
glyph data in the browser without linking `pkg/vector` or `modules/graphics/glyph`.

## API map

The `Example` functions in `example_test.go` are the external-consumer entry (create →
inject → snapshot; key encode) and compile in the copied-out module.

- `crosswords.New(rows, cols, scrollback, cursorShape)` and
  `Crosswords.SetSize(rows, cols)` are **rows-first**. The engine-level `SurfaceDesc`
  and `Surface.Resize` are cols-first; the swap lives in `surface.go`. Don't write it
  backwards.
- `Engine`/`Surface`/`RenderState`/`SurfaceDelegate` (root): creation, feeding VT bytes
  (`Inject`), key encoding (`Encode`), snapshot pulls (`RenderState.Update`, per-row
  dirty reset), paste encoding (`Paste`/`EncodePaste`), OSC 133 command-output
  lookups (`LastCommandOutput`/`CommandOutputAt`/`CommandOutputText`), and event fan-out.
- `Crosswords.SetUnclaimedAPC(max, hook)` hands APC bodies no built-in protocol claimed
  (off by default; bodies are cut at `max` with a truncated flag).
- `Surface.CompressScrollback()` / `CompressScrollbackIfIdle(minIdle)` pack idle scrollback pages (byte planes + `codec.Best()` from `modules/vt/codec`; no registered codec means no compression, so hosts import `modules/vt/codec/zstd` or `modules/vt/codec/flate`) and decode on access; `Surface.SetGlyphGraphemeProbe` enables `cap=grapheme`.
- `Surface.SetGlyphFormats(formats)` overrides the glyph-protocol `s/r` format set for external renderers (nil restores `graphics.SupportedGlyphFormats()`, non-nil empty declares none); `Surface.CompressScrollback` uses codec IDs so mixed/historical pages decode with their recorded codec.
- `parser.Parser.Advance(perform, bytes)`: drive any `parser.Perform` implementor; the
  `crosswords` terminal model is one consumer.
- Host→child bytes handed to `SurfaceDelegate.Output` are **transient** (key/mouse
  encoders return caller-frame scratch; upstream must copy before retaining — the
  in-tree `pkg/app` write lane chunk-copies on enqueue).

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
- Fuzz: `FuzzInjectSurface`, `FuzzRenderStateIncremental`, `FuzzSurfaceChunkInvariance`
  (whole vs arbitrary split + semantic view), `FuzzSurfaceSnapshotRoundtrip` (KSS1 v1),
  `parser.FuzzChunkInvariance` / `FuzzContinuation`, crosswords `FuzzDamageSoundness` /
  `FuzzResizeStorm` / `FuzzStateBinaryRoundTrip` / `FuzzApplyStateBinary`; committed seeds
  under `testdata/fuzz/`. Smoke gate: `make vt-fuzz` (default 5s per target; `FUZZTIME=60s`
  for longer runs). Benchmarks: `make bench-vt` runs root + parser + crosswords suites
  (`BENCH='-bench ...'` filters).

## Claim ↔ pin ledger (2026-11-19)

Every capability claim this README / the layout table makes above, mapped to its actual
verification gate. Strength: **strong** = oracle full-matrix or machine-checked; **medium**
= dedicated unit/seam tests (parse→model→Surface, no rendered pixels); **weak** =
scattered / indirect / incidental coverage only. (RFC 0050 M0.)

| Claim (as stated above) | Gate | Strength | Gap |
|---|---|---|---|
| Williams FSM 16 states × 256 entries | `parser/fsm_matrix_test.go` (`TestFSMMatrixWhole/PerByte/RandomSplit:170-179`, exhaustive + probe soundness `:196`) + parser corpus | strong | — |
| Batched bulk-run fast paths | `parser/fsm_matrix_test.go` arms sliced per cut (`:170-179` semantics identical vs. whole advance) | strong | — |
| Metamorphic ≤2-byte space + chunk invariance | `modules/vt/verify_metamorphic_test.go:317` | strong | — |
| Corpus fingerprint ledger | `modules/vt/corpus_e2e_test.go` + `testdata/corpus/` (126 fingerprints) | strong | graphics vectors cover a real kitty 1×1 pixel payload (`feature-initial/07-kitty-graphics.vt`), a 4×12 sixel raster (`08-sixel.vt`), and a 1×1 iTerm2 PNG (`09-iterm2-image.vt`) plus invalid 1337; no pixel oracle arm (accepted: vt-oracle snapshots text only, pixels pinned by SoftDevice/GL goldens) |
| grid + cursor + SGR core | ghostty parity suite (`crosswords/ghostty_sgr_parity_test.go:12` + 6 more parity files) + corpus ledger | strong | — |
| ANSI/DEC modes | `crosswords/dispatch_matrix_test.go:95-206` (CSI/ESC/DCS/OSC dispatch matrices) + `crosswords/esctest_semantics_test.go` | strong | per-mode subfamilies uneven (see 2031/2048 rows) |
| Scroll region | `crosswords/ghostty_scroll_region_parity_test.go:12-65` + corpus `15-scroll-region` | strong | — |
| Tab stops | `crosswords/tabstops_test.go` (dedicated unit) + corpus `feature-initial/13-tab-charset.vt` (HTS/CHT/TBC) | medium | oracle extras do not dump tab stops; corpus covers the fixed-stop commands |
| Charsets (G0/G1/single shift) | `crosswords/charset_single_shift_test.go:11-111` (SS2/SS3 cluster path dedicated) + corpus `feature-initial/13-tab-charset.vt` (G0 line-drawing swap) | medium | locking-shift glyph mapping not snapshot-oracle-locked; corpus covers G0 designator swap only |
| Selection | `crosswords/selection_test.go` + `selection_hooks_test.go` + render-side `selection_corners_test.go`, `fillcells_aux_test.go`, `dirty_test.go` + end-to-end SoftDevice pin `pkg/render/terminal/selection_paint_test.go` (selection changes only the selected cell's pixels) | strong | — |
| OSC 7 cwd | `crosswords/osc_test.go:20-134` (URL/host/%-decode matrix) + `osc_conformance_test.go` (verbatim semicolons, quoted drives) | medium | render/pane metadata consumers not in scope |
| OSC 8 hyperlinks | `crosswords/osc_test.go:238` + `osc_conformance_test.go` (semicolon URI, id rules, 2047 cap) + oracle extras link spans (`tools/vt-oracle/extras_oracle_test.go:33,104`) | strong | — |
| OSC 133 semantic prompt | `crosswords/osc_test.go:259` + oracle extras `sem=...` (`tools/vt-oracle/extras_oracle_test.go:65`) | strong | — |
| OSC 133 ShellStatus | `crosswords/shell_status_test.go` + `modules/vt/shell_status_test.go` | strong | — |
| OSC 52 clipboard | `crosswords/osc_test.go:283` + Surface readback seam `modules/vt/readback_test.go:113` | medium | no oracle arm; real-window `ClipboardWrite` action untested |
| OSC 5522 kitty clipboard | `crosswords/clipboard_5522_seq_test.go:33-400` (18 tests write/read/pad/spool) + Surface stream/storm `modules/vt/clipboard_5522_stress_test.go:31,80,117` | medium | no oracle arm; host writer/reader side relies on inject stubs |
| OSC color family (0/4/5/10-19/104/110-119) | `crosswords/osc_color_test.go:11-319` + palette roundtrip `osc_test.go:507,533` + Surface seam audit `modules/vt/readback_test.go:54,68,83` + `:136`ff | medium | palette changes never exercised against pixel golden (shot golden ships a fixed palette) |
| OSC 21 kitty color protocol | `crosswords/osc21_test.go` (parser vectors, RGB grammar, replies, resolver, snapshot/FormatState) + ghostty parity `ghostty_stream_effects_parity_test.go` | medium | X11 name table pinned to ghostty rgb.txt; no pixel/theme golden arm |
| OSC 7501 program status | `crosswords/program_status_test.go:19-146` + Surface action fan-out `modules/vt/actions_test.go:25` | medium | real-window consumers untested |
| OSC 7577 program resume | `crosswords/program_resume_test.go` (spec goldens + reject/ignore + 0.6 platform path vectors + scanner) + fuzz; host lane `pkg/resume` | medium | restore-to-real-shell untested (machine lane) |
| mode 2031 color-scheme report | `crosswords/terminal_notify_test.go:16,48,63,84` + `crosswords/ghostty_stream_paste_parity_test.go:259` + Surface seam `readback_test.go` (`TestSetColorSchemeReportThroughSurface`) | medium | — |
| mode 2048 in-band size report | `crosswords/terminal_notify_test.go:105-193` (8 tests) + Surface seam `modules/vt/readback_test.go:424,459` + ghostty silence `ghostty_stream_core_parity_test.go:45` | medium | cross-layer covered; no real-window e2e arm |
| kitty graphics | | | **family gap narrowed (RFC 0050 M1 + RFC 0052 ⑥):** iTerm2 1337 / kitty a=t+a=p direct / sixel / kitty o=z / m=1 / U=1 virtual / a=f animation now cross bytes→model→pixels on the CPU SoftDevice (`pkg/render/terminal/grid_graphics_golden_test.go` + `pkg/render/terminal/vt_driven_golden_test.go` + `pkg/render/terminal/vt_driven_golden_kitty_test.go`); the GL PBuffer lane compares the direct/sixel/1337 streams against those goldens (`vt_driven_gl_golden_test.go`, display-bound), the remaining kitty arms stay SoftDevice-only |
| kitty transmit/query/delete (a=t/q/d) | `crosswords/kitty_parse_test.go:74-347` + `kitty_delete_test.go:26-110` + query probe reply `kitty_parse_test.go:159` | medium | query/delete arms stay model-only; the a=t transmit half now reaches pixels through the a=p direct golden (`pkg/render/terminal/vt_driven_golden_test.go`, RFC 0052 ⑥) |
| kitty o=z zlib | `crosswords/kitty_parse_test.go:207,250,274,327,347` + `kitty_filemedia_test.go` (`TestKittyZlibCapBoundary`) | medium | SoftDevice pixel golden `vt_driven_golden_kitty_test.go` (matches the direct-transmit golden); GL PBuffer arm `TestGLGridVTDrivenKittyGolden` verified on Xvfb/llvmpipe; no real-GPU arm |
| kitty m=1 chunked | `crosswords/kitty_chunked_test.go:18-314` (stitch/replace/evict/del-abort pairs) | medium | SoftDevice pixel golden `vt_driven_golden_kitty_test.go` (stitched body matches direct); GL PBuffer arm `TestGLGridVTDrivenKittyGolden` verified on Xvfb/llvmpipe; no real-GPU arm |
| kitty a=t/p virtual placement | `crosswords/kitty_placement_test.go:94,180,257,287` + render-side geometry `pkg/render/terminal/kitty_virtual_test.go:263` + SoftDevice goldens `vt_driven_golden_kitty_test.go` (`TestSoftGridVTDrivenKittyVirtualGolden`, `TestSoftGridVTDrivenKittyFormBGolden`) | medium | form-B hover chip + `X=/Y=` sub-cell offsets pixel-anchored on SoftDevice; real-machine visual check remains |
| kitty a=f/c animation | `crosswords/kitty_animation_test.go:107-328` (frame compose/gaps) + `kitty_animation_advance_test.go` (cadence/gates/`TestKittyFrameSequencePlayback`) + Surface→RenderState landing `modules/vt/graphics_readback_test.go:30,60` + SoftDevice goldens `vt_driven_golden_kitty_test.go` (`TestSoftGridVTDrivenKittyAnimGolden`) | medium | model timing + CPU pixels pinned; real-backend GPU arm remains |
| kitty non-direct media (t=f/t=t/t=s) | `crosswords/kitty_filemedia_test.go` (`TestKittyNonDirectMediaDisabled`, `TestKittyShmMediaNotUnlinked`) | strong | disabled by design: identical `EBADF:Failed to read image file` reply for existing/missing targets, no fs/shm access (file-existence oracle closure) |
| graphics ledger byte-pool cap | `crosswords/graphics_ledger_stress_test.go:33,81,108` + `kitty_store_order_test.go` (LRU/charge/keep) | medium | stress tier skips under `-short` |
| sixel | parse/trailer `crosswords/sixel_test.go:18-202` + modes `sixel_modes_test.go:19-79` + DCS hook non-trash `dcs_decrqss_test.go:90` + Surface→RenderState seam `modules/vt/sixel_seam_test.go` (placement geometry, pixel content, DECSDM arm, footprint cursor advance, scroll renumber) + cross-seam pixel golden `pkg/render/terminal/sixel_cross_seam_golden_test.go` (a 6-band raster scrolled into history: the viewport shows rows 13..35 and none of bands 0/1) | medium | corpus entry `feature-initial/08-sixel.vt`; real-backend GPU composition unanchored |
| sixel pixel path | `pkg/render/terminal/vt_driven_golden_test.go` (`TestSoftGridVTDrivenSixelGolden`: DCS bytes → RenderState → grid Render → SoftDevice RGBA frame golden, RFC 0052 ⑥) + cross-backend GL arm `pkg/render/terminal/vt_driven_gl_golden_test.go` (display-bound, Δ-cap compare) | medium | CPU golden + GL PBuffer compare; no darwin/Windows real-backend arm |
| iTerm2 1337 | owner tests: parse `crosswords/iterm2_osc_test.go:17-158` + Surface seam `modules/vt/iterm2_seam_test.go` and `modules/vt/graphics_footprint_test.go:37-216` + per-placement atlas ID `crosswords/graphics_atlas_id_test.go:16` | medium | render side has a CPU pixel golden (`pkg/render/terminal/grid_graphics_golden_test.go`, RFC 0050 M1); real-backend GPU composition unanchored (accepted: no shared GPU oracle; SoftDevice golden + GL PBuffer arm are the gates) |
| DECRQSS replies | `crosswords/dcs_decrqss_test.go:18-135` (incl. ghostty curl parity `:126`) | medium | — |
| XTGETTCAP | `crosswords/xtgettcap_test.go:12-152` (table invariants) + per-cap value pins `xtgettcap_anchor_test.go:12-126` | medium | no real-client (tmux/fish) e2e |
| Glyph protocol (APC 25a1) | `crosswords/glyph_test.go:48-490` + COLRv0/v1 `glyph_colrv0_test.go` + examples corpus `crosswords/examples_corpus_test.go` + RenderState glossary snapshot `modules/vt/glossary_snapshot_test.go:9` + renderer lane `pkg/render/terminal/glossary_lane_test.go:109` + end-to-end pixel golden `pkg/render/terminal/glossary_golden_test.go` (colrv1 APC → RenderState → GridRenderer → SoftDevice) | medium | CPU rasterize + SoftDevice color pixel pinned; real-machine icon visual remains |
| grid ring storage / column-reflow resize | `crosswords/resize_reflow_test.go` + `crosswords/resize_reflow_diff_test.go` (live resize == fresh feed at the target size, visible screen + scrollback) + `crosswords/graphics_regrid_test.go` (reflow×graphics coexistence) + `grid/*` | medium | reflow differential at model layer; no oracle corpus entry reflows while graphics pinned |
| Pull model (Engine→Surface→RenderState, per-row dirty) | `modules/vt/surface_pull_test.go:161-348` + `modules/vt/renderstate_test.go:364-439` (incremental==full, resize/scrollback/full-damage) + render consumer `pkg/render/terminal/dirty_test.go` + machine-checked dirty→pixel parity `pkg/render/terminal/grid_parity_test.go` (`TestGridIncrementalMatchesFullRepaint`, `TestSoftGridCursorBlinkPixelParity`) | strong | live frame loop itself not oracle-driven (parity compares incremental vs forced full repaint byte-for-byte) |
| Sealed Action fan-out | `modules/vt/actions_test.go:25,91` | medium | crosswords→Surface seam only; no real-window e2e |
| host→PTY key encoder | `modules/vt/key_test.go:33-179` + `modules/vt/keyboard_mode_test.go` (kitty protocol modes across Inject) | medium | encoder↔model pair only; e2e keyboard arm not wired (Xvfb XKB mismatch, on ledger) |
| UTF-8 validation | `modules/vt/utf8_test.go` + corpus `12-malformed-utf8` + metamorphic/fuzz | medium | single corpus entry; no dedicated oracle arm |

Totals: 41 ledger rows — 13 strong / 27 medium / 0 weak (plus one family-summary row). The former weak pin (sixel) and the
no-pixel-golden door closed via RFC 0050 M1 + RFC 0052 ⑥ (CPU SoftDevice goldens for iTerm2
1337 / kitty a=t+a=p direct / sixel). The priority doors are settled: iTerm2 1337 has owner
files (`crosswords/iterm2_osc_test.go`, `modules/vt/iterm2_seam_test.go`), mode 2031 has a dedicated
Surface seam (`TestSetColorSchemeReportThroughSurface`), and corpus graphics lock real payloads
(kitty 1×1 pixels, 4×12 sixel, 1×1 1337 PNG). Remaining graphics gaps are accepted wontfix:
GPU pixel composition has no shared oracle (SoftDevice goldens + display-bound GL PBuffer arm
are the gates), and `vt-oracle` snapshots cannot see pixels (text/extras only) — a graphics
oracle arm or VT-driven serow-shot real-machine scene is the prerequisite if that changes.
