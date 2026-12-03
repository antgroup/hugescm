# pkg/vt — pure-Go VT terminal core

A dependency-light, pure-Go terminal core: a Williams state-machine parser, a full
terminal model (grid / modes / charsets / selection / scrollback), the kitty graphics
protocol, and an embedder-facing pull-model API. Zero external module dependencies —
everything below the `pkg/vt` tree is stdlib-only.

## Layout

| Package | Role |
|---|---|
| `pkg/vt` (root) | Embedder API: `Engine` → `Surface` → `RenderState` pull model, sealed `Action` event sum-type, host→PTY key encoder, UTF-8 validation |
| `pkg/vt/parser` | Paul Williams' ANSI parser state machine (16 states × 256 entries) with batched bulk-run fast paths; stdlib-only |
| `pkg/vt/crosswords` | The terminal model: grid + cursor + SGR, ANSI/DEC modes, scroll region, tab stops, charsets, selection, OSC (0/4/7/8/10-19/52/104/110-119/133/5522/7501/7577), kitty graphics (transmit/placement/animation/chunked/file/shm), sixel, iTerm2 1337, DECRQSS/XTGETTCAP replies, glyph protocol (session glossary over APC `25a1`; borrowed from rio's specs/glyph-protocol.md v1.12, behavior pinned to ghostty's implementation) |
| `pkg/vt/crosswords/grid` | Row/ring storage, packed 8-byte cells, column-reflow resize |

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

The complete, self-contained set is **four packages** (all stdlib-only, no external
modules):

```
pkg/vt/                    (this tree, incl. parser + crosswords)
pkg/graphics/              image decode for kitty/sixel/iTerm2 payloads (colrv1/ subtree excluded — RFC 0043 future lane, carries golang.org/x/image)
modules/displaywidth/      east-asian width + grapheme width table (internal/ codegen excluded — carries golang.org/x/text)
modules/uax29/graphemes/   UAX #29 grapheme cluster segmentation
```

plus three companions the gate or the suite itself needs: `modules/uax29/testdata/`
(test package used by graphemes tests), `docs/perf/crane-cluster-smoke.txt` (pinned by
`pkg/vt/crosswords/smoke_corpus_test.go`), and `tools/vt-oracle/` (the stdio
conformance fixture, `docs/vt/vt-conformance.md`). The relative layout (`pkg/` +
`modules/` + `tools/`) must be preserved verbatim and the module path stays
`code.alipay.com/code-dev/basco` — a bare `go.mod` with no `require` lines is enough
for every import to resolve. `tools/vtexport` materializes this set and is the
executable gate: `make vt-copyout-check` builds + short-tests the copy as an isolated
module. The copy excludes the color-lane subtrees, the displaywidth codegen, and a
pinned set of three out-of-set files (each importing or living outside the set:
examples_corpus_test.go pulls pkg/font, glyph_vtrex_test.go pulls the glyphspan
addendum, terminal-test is a manual dev harness) — the gate prints every exclusion
with its reason.

In this repository `pkg/graphics` and `modules/displaywidth` are shared with
`pkg/render/terminal` and `pkg/ui`, so they cannot move under `pkg/vt` here — a
standalone copy takes all of the above together. Everything under `pkg/vt` imports
nothing outside this set (pinned per package by `deps_pin_test.go` over the non-test
closure; the test lane is covered by `tools/vtexport`'s own build gate, where a
straying test import turns red). The glyph
color-delivery pieces — `pkg/graphics/colrv1` (COLRv1 paint engine) and
`pkg/graphics/glyphspan` (wire glyf decode + §8.5 span raster) — ship as a separate
addendum taking both together; they count `golang.org/x/*` as quasi-stdlib and from
there import nothing but themselves.

## API map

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
  encoders return caller-frame scratch; upstream must copy before retaining — the
  in-tree `pkg/app` write lane chunk-copies on enqueue).

## Tests

- `go test ./pkg/vt/...` — the full suite (unit + corpus + metamorphic + stress; stress
  tiers skip under `-short`).
- Corpus fingerprint ledger: `testdata/corpus/` + `fingerprints.txt` — any behavior
  change shows up as a fingerprint drift in `corpus_e2e_test.go`. Refresh with
  `CRANE_CORPUS_WRITE_GOLDEN=1 go test ./pkg/vt/ -run TestCorpusE2E` **only** after an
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
verification gate. Strength: **strong** = oracle full-matrix or machine-checked; **medium**
= dedicated unit/seam tests (parse→model→Surface, no rendered pixels); **weak** =
scattered / indirect / incidental coverage only. (RFC 0050 M0.)

| Claim (as stated above) | Gate | Strength | Gap |
|---|---|---|---|
| Williams FSM 16 states × 256 entries | `parser/fsm_matrix_test.go` (`TestFSMMatrixWhole/PerByte/RandomSplit:170-179`, exhaustive + probe soundness `:196`) + parser corpus | strong | — |
| Batched bulk-run fast paths | `parser/fsm_matrix_test.go` arms sliced per cut (`:170-179` semantics identical vs. whole advance) | strong | — |
| Metamorphic ≤2-byte space + chunk invariance | `pkg/vt/verify_metamorphic_test.go:317` | strong | — |
| Corpus fingerprint ledger | `pkg/vt/corpus_e2e_test.go` + `testdata/corpus/` (96 fingerprints) | strong | graphics family reduced to `08-apc` (one 1×1 empty `_G` frame) + two no-ink 1337 fixtures (`14-osc1337-file-inline`, `15-osc1337-invalid`); zero real image/sixel payload locked |
| grid + cursor + SGR core | ghostty parity suite (`crosswords/ghostty_sgr_parity_test.go:12` + 6 more parity files) + corpus ledger | strong | — |
| ANSI/DEC modes | `crosswords/dispatch_matrix_test.go:95-206` (CSI/ESC/DCS/OSC dispatch matrices) + `crosswords/esctest_semantics_test.go` | strong | per-mode subfamilies uneven (see 2031/2048 rows) |
| Scroll region | `crosswords/ghostty_scroll_region_parity_test.go:12-65` + corpus `15-scroll-region` | strong | — |
| Tab stops | `crosswords/tabstops_test.go` (dedicated unit) | medium | no corpus/oracle entry lights tabs directly; exposure only via incidental contents |
| Charsets (G0/G1/single shift) | `crosswords/charset_single_shift_test.go:11-111` (SS2/SS3 cluster path dedicated) | medium | corpus has no charset entry; locking-shift glyph mapping not snapshot-oracle-locked |
| Selection | `crosswords/selection_test.go` + `selection_hooks_test.go` + render-side `pkg/render/terminal/selection_corners_test.go` etc. | medium | selection→highlight pixel chain per-layer only, no cross-layer pin |
| OSC 7 cwd | `crosswords/osc_test.go:20-134` (URL/host/%-decode matrix) | medium | render/pane metadata consumers not in scope |
| OSC 8 hyperlinks | `crosswords/osc_test.go:238` + oracle extras link spans (`tools/vt-oracle/extras_oracle_test.go:33,104`) | strong | — |
| OSC 133 semantic prompt | `crosswords/osc_test.go:259` + oracle extras `sem=...` (`tools/vt-oracle/extras_oracle_test.go:65`) | strong | — |
| OSC 52 clipboard | `crosswords/osc_test.go:283` + Surface readback seam `pkg/vt/readback_test.go:113` | medium | no oracle arm; real-window `ClipboardWrite` action untested |
| OSC 5522 kitty clipboard | `crosswords/clipboard_5522_seq_test.go:33-400` (18 tests write/read/pad/spool) + Surface stream/storm `pkg/vt/clipboard_5522_stress_test.go:31,80,117` | medium | no oracle arm; host writer/reader side relies on inject stubs |
| OSC color family (0/4/5/10-19/104/110-119) | `crosswords/osc_color_test.go:11-319` + palette roundtrip `osc_test.go:507,533` + Surface seam audit `pkg/vt/readback_test.go:54,68,83` + `:136`ff | medium | palette changes never exercised against pixel golden (shot golden ships a fixed palette) |
| OSC 7501 program status | `crosswords/program_status_test.go:19-146` + Surface action fan-out `pkg/vt/actions_test.go:25` | medium | real-window consumers untested |
| OSC 7577 program resume | `crosswords/program_resume_test.go` (spec goldens + reject/ignore vectors + scanner) + fuzz + a real bubbletea v2.2.0 capture | medium | host lane (record store, liveness, restore) not ported |
| mode 2031 color-scheme report | `crosswords/terminal_notify_test.go:16,48,63,84` + `crosswords/ghostty_stream_paste_parity_test.go:259` | medium | Surface spool seam crossed only incidentally inside `readback_test.go:487`; no dedicated seam test |
| mode 2048 in-band size report | `crosswords/terminal_notify_test.go:105-193` (8 tests) + Surface seam `pkg/vt/readback_test.go:424,459` + ghostty silence `ghostty_stream_core_parity_test.go:45` | medium | cross-layer covered; no real-window e2e arm |
| kitty graphics | | | **family gap narrowed (RFC 0050 M1 + RFC 0052 ⑥):** iTerm2 1337 / kitty a=t+a=p direct / sixel now cross bytes→model→pixels on the CPU SoftDevice (`pkg/render/terminal/grid_graphics_golden_test.go` + `pkg/render/terminal/vt_driven_golden_test.go`); real-backend GPU composition and the remaining kitty arms (o=z / m=1 / U=1 virtual / a=f animation) stay below the pixel line |
| kitty transmit/query/delete (a=t/q/d) | `crosswords/kitty_parse_test.go:74-347` + `kitty_delete_test.go:26-110` + query probe reply `kitty_filemedia_test.go:189` | medium | query/delete arms stay model-only; the a=t transmit half now reaches pixels through the a=p direct golden (`pkg/render/terminal/vt_driven_golden_test.go`, RFC 0052 ⑥) |
| kitty o=z zlib | `crosswords/kitty_parse_test.go:207,250,274,327,347` + `kitty_filemedia_test.go:252` | medium | no pixel golden |
| kitty m=1 chunked | `crosswords/kitty_chunked_test.go:18-314` (stitch/replace/evict/del-abort pairs) | medium | no pixel golden |
| kitty a=t/p virtual placement | `crosswords/kitty_placement_test.go:94,180,257,287` + render-side geometry `pkg/render/terminal/kitty_virtual_test.go:263` (CPU rects, not pixels) | medium | U+10EEEE placeholder visibility unanchored by any golden frame |
| kitty a=f/c animation | `crosswords/kitty_animation_test.go:107-328` (frame compose/gaps) + `kitty_animation_advance_test.go` (cadence/gates) + Surface→RenderState landing `pkg/vt/graphics_readback_test.go:30,60` | medium | display timing locked at model layer; rendered frames unanchored |
| kitty file/shm media | `crosswords/kitty_filemedia_test.go:31-324` (ENOENT/EINVAL/SE2BIG/subranges) + `kitty_shm_test.go` | medium | Windows shm arm is build-tagged, dev-box never runs it |
| graphics ledger byte-pool cap | `crosswords/graphics_ledger_stress_test.go:33,81,108` + `kitty_store_order_test.go` (LRU/charge/keep) | medium | stress tier skips under `-short` |
| sixel | parse/trailer `crosswords/sixel_test.go:18-202` + modes `sixel_modes_test.go:19-79` + DCS hook non-trash `dcs_decrqss_test.go:90` + Surface→RenderState seam `pkg/vt/sixel_seam_test.go` (placement geometry, pixel content, DECSDM arm, footprint cursor advance, scroll renumber) | medium | zero corpus entry; real-backend GPU composition unanchored |
| sixel pixel path | `pkg/render/terminal/vt_driven_golden_test.go` (`TestSoftGridVTDrivenSixelGolden`: DCS bytes → RenderState → grid Render → SoftDevice RGBA frame golden, RFC 0052 ⑥) | medium | CPU SoftDevice only — no real-backend GPU golden |
| iTerm2 1337 | parse `crosswords/iterm2_osc_test.go:17-158` + Surface seam `pkg/vt/graphics_footprint_test.go:37-216` + per-placement atlas ID `crosswords/graphics_atlas_id_test.go:16` | medium | coverage scattered: grep `1337` + `iTerm` hits 14 test files (scroll/resize/altscreen/cursor semantics assert it incidentally) with no owner file; render side has a CPU pixel golden (`pkg/render/terminal/grid_graphics_golden_test.go`, RFC 0050 M1); real-backend GPU composition unanchored |
| DECRQSS replies | `crosswords/dcs_decrqss_test.go:18-135` (incl. ghostty curl parity `:126`) | medium | — |
| XTGETTCAP | `crosswords/xtgettcap_test.go:12-152` (table invariants) + per-cap value pins `xtgettcap_anchor_test.go:12-126` | medium | no real-client (tmux/fish) e2e |
| Glyph protocol (APC 25a1) | `crosswords/glyph_test.go:48-490` + COLRv0/v1 `glyph_colrv0_test.go` + RenderState glossary snapshot `pkg/vt/glossary_snapshot_test.go:9` + renderer lane `pkg/render/terminal/glossary_lane_test.go:109` | medium | CPU rasterize seam pinned; GPU sprite color unanchored (lane under separate RFC — out of this ledger's priority list) |
| grid ring storage / column-reflow resize | `crosswords/resize_reflow_test.go` + `crosswords/graphics_regrid_test.go` (reflow×graphics coexistence) + `crosswords/grid/*` | medium | reflow matrix at model layer; no oracle corpus entry reflows while graphics pinned |
| Pull model (Engine→Surface→RenderState, per-row dirty) | `pkg/vt/surface_pull_test.go:161-348` + `pkg/vt/renderstate_test.go:364-439` (incremental==full, resize/scrollback/full-damage) + render consumer `pkg/render/terminal/dirty_test.go` | medium | dirty-row→pixel path in the live frame loop has no oracle |
| Sealed Action fan-out | `pkg/vt/actions_test.go:25,91` | medium | crosswords→Surface seam only; no real-window e2e |
| host→PTY key encoder | `pkg/vt/key_test.go:33-179` + `pkg/vt/keyboard_mode_test.go` (kitty protocol modes across Inject) | medium | encoder↔model pair only; e2e keyboard arm not wired (Xvfb XKB mismatch, on ledger) |
| UTF-8 validation | `pkg/vt/utf8_test.go` + corpus `12-malformed-utf8` + metamorphic/fuzz | medium | single corpus entry; no dedicated oracle arm |

Totals: 36 claims — 9 strong / 27 medium / 0 weak. The former weak pin (sixel) and the
no-pixel-golden door closed via RFC 0050 M1 + RFC 0052 ⑥ (CPU SoftDevice goldens for iTerm2
1337 / kitty a=t+a=p direct / sixel); remaining priority doors drawn from the medium gaps,
ranked by agent-workload exposure: ① iTerm2 1337 scattered coverage (most common image channel
in agent environments), ② graphics GPU composition unanchored on any real backend (the ⑥
goldens ride the CPU SoftDevice), ③ no oracle arm exists for any image payload (corpus
graphics = one empty 1×1 APC), ④ mode
2031's Surface spool seam untested in isolation (color-scheme flip is a common shell-integration
behavior). Oracle arms are structurally absent: `vt-oracle` contents/extras snapshots cannot see
pixels — a graphics-aware oracle arm or a VT-driven crane-shot scene is the prerequisite repair.
