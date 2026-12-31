# corpus/

Byte-level VT corpus committed as the corpus-e2e regression set.

- `parser-initial/`, `stream-initial/`, `osc-initial/` — seed files copied
  verbatim from ghostty's fuzz corpus
  (`test/fuzz-libghostty/corpus/*-initial`, commit a60e9e2a5; MIT license).
  94 files, hand-curated byte seeds (plain text, crlf, tab-bs, C0 cooks,
  OSC payloads, escape sequences). They are INPUTS ONLY: the e2e runner
  (`modules/vt/corpus_e2e_test.go`) feeds each file through the real
  `Surface.Inject` ingress under several chunkings and asserts
  chunk-invariance + the committed fingerprint ledger.
- `fingerprints.txt` — one line per corpus file:
  `<file> <fnv1a-64 hex> <unknown-seq-count>`. The runner fails on any
  mismatch (screen drift or unknown-drift). Regenerate deliberately with:

  SEROW_CORPUS_WRITE_GOLDEN=1 go test ./modules/vt/ -run 'TestCorpusE2EFingerprints' -v

Any code change that rewrites the ledger must say why in the commit message
and the bench-ledger doc (docs/serow-vt-roadmap.md).

## capture-initial/ — real-session captures (2026-11-23)

Five scripted real-session pty captures, recorded with `tools/vtcap`
(creack/pty fork, TERM=xterm-256color, COLORTERM=truecolor, LANG=C.UTF-8,
20x8 window = the corpus gate dims) and converted with `tools/vtfix`.
Provenance per fixture, all captured 2026-11-23 on the dev box; raw byte
streams are the pinned inputs, final screen states are OUR behavior's
goldens (kicked once through the rio differential, q.v. the RFC 0052
review ticket):

- `shell-basic.vt` (1253 B) — bash 4.4.19 `--norc --noprofile -i`, PS1=$ ;
  keys: echo / cd /tmp / `ls --color=auto -l | head -12` / clear /
  200-char digit line (wrap) / exit. Ends on the exited shell.
- `shell-cjk.vt` (350 B) — same bash; keys: three echo lines (CJK, CJK+digit
  fill, JP/EN mixed long wrap). Ends on the exited shell.
- `vim-edit.vt` (862 B) — vim 8.0 `-u NONE -N -i NONE` on a 3-line file in a
  private tempdir; keys: jji, insert CJK text, ESC, `o` + long wrapped line,
  ESC, caret/line-end hops. Ends mid-session with the alt screen up.
- `less-search.vt` (1354 B) — less 530 on a generated 60-line file (targets
  every 17th line); keys: space, jj, /search, n. Ends on the second hit page.
- `top-quit.vt` (932 B) — procps-ng top 3.3.15 `-d 1`; keys: two 1.2 s
  waits, q. Ends one frame after the first refresh.
- `agent-claude.vt` (11.7 KB, 2026-12-05) — a REAL agent TUI session,
  Claude Code 2.1.293 under a throwaway HOME: onboarding theme + folder-trust
  accepted, one prompt (`Reply with exactly the word OK and nothing else.`),
  captured to the response's settled frame (40 s cap). Recorded at 100x30
  (the TUI's realistic minimum), not the 20x8 gate dims; the gate replays it
  at 20x8 and the rio differential also covers 80x24 — all three agree.
  This stream exposed the formatter's styled-blank trim gap (row tails that
  are spaces with background/underline/strikeout/inverse were dropped; rio's
  `renders_on_blank` keeps them); the fix landed with the vector, and the
  ledger regeneration only ADDED this line — the five earlier fingerprints
  are unchanged.

Capture scripts live in `tools/vtcap/main.go` (`scripts` map); neither the
tool nor the fixture-byte provenance is regenerated automatically — recapture
is a deliberate ledger rewrite.
