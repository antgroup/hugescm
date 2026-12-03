// Kitty terminal→client notify family: DEC mode 2031 (color-scheme change reports), the `CSI ? 996 n` query they pair with, and DEC mode 2048 (in-band size reports `CSI 48 ; rows ; cols ; hpx ; wpx t`). ?2031 set/reset only RECORDS the mode; the ?997 report fires on a real host-side flip fed via [Crosswords.SetColorScheme]. ?996 n is answered whenever the scheme is KNOWN regardless of 2031; "unknown" (the host never called SetColorScheme) stays silent rather than guess which side the theme is on.
package crosswords

import (
	"math"
	"strconv"
)

// schemeReportCode maps the scheme to the kitty report value: dark=1, light=2.
func schemeReportCode(dark bool) int {
	if dark {
		return 1
	}
	return 2
}

// writeColorSchemeReport emits the scheme report `CSI ? 997 ; 1|2 n`.
func (t *Crosswords) writeColorSchemeReport() {
	t.writeTTYf("\x1b[?997;%dn", schemeReportCode(t.colorSchemeDark))
}

// SetColorScheme records the host's color scheme; only when mode 2031 is armed AND the value actually flipped does it report `?997;1|2n` — the first observation only arms the shadow, and an unchanged re-feed is a no-op (keeps theme churn from spamming the child).
func (t *Crosswords) SetColorScheme(dark bool) {
	if t.colorSchemeKnown && t.colorSchemeDark == dark {
		return // unchanged: ghostty's "if our scheme didn't change, do nothing"
	}
	changed := t.colorSchemeKnown
	t.colorSchemeKnown = true
	t.colorSchemeDark = dark
	if changed && t.mode.Has(ModeReportColorScheme) {
		t.writeColorSchemeReport()
	}
}

// colorSchemeQuery answers `CSI ? 996 n` with `?997;1|2n` — the current scheme, not a mode toggle (2031 untouched); an unknown scheme stays silent.
func (t *Crosswords) colorSchemeQuery() {
	if !t.colorSchemeKnown {
		return
	}
	t.writeColorSchemeReport()
}

// sizeReportMaxInput is the ceiling (1<<53) above which a computed pixel total is treated as nonsense rather than a real geometry.
const sizeReportMaxInput = float64(9007199254740992) // 1<<53

// pxSaturate converts a rounded pixel total to u64, avoiding Go's implementation-defined float→int out-of-range conversion: non-finite or negative input (a NaN cell size passes the >0 gate — NaN comparisons are all false) returns 0, oversized saturates at [sizeReportMaxInput] (real geometries land far under it).
func pxSaturate(v float64) uint64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v >= sizeReportMaxInput {
		return 9007199254740992 // 1<<53
	}
	return uint64(v)
}

// SizeReport2048 builds the mode-2048 in-band size report for the committed geometry (rounded half-up like the XTWINOPS 14/16 reports), or nil with the mode unarmed or geometry uncommitted (no SetCellSize / zero dims / NaN — don't guess an unknown cell size); callers hold the model lock.
func (t *Crosswords) SizeReport2048() []byte {
	if !t.mode.Has(ModeInBandSizeReports) {
		return nil
	}
	if !(t.cellWPx > 0) || !(t.cellHPx > 0) {
		// >0 on a NaN is false, so this gate covers zero, negative, and NaN cell sizes in one pass.
		return nil
	}
	rows := int(t.grid.ScreenLines())
	cols := t.grid.Columns()
	if rows < 1 {
		rows = 1
	}
	if cols < 1 {
		cols = 1
	}
	// DEVICE pixels: fold the renderer's device scale first, then round the grid product once — the report is the canvas a pixel-protocol client should rasterize at, so a HiDPI scale must reach the child through the handshake (a logical report renders soft, GPU-upscaled). The XTWINOPS 14t answer keeps the host-measured LOGICAL viewport (legacy xterm, unscaled by design); the two intentionally disagree on a scaled display.
	scale := t.gfxScale
	if scale < 1 {
		scale = 1
	}
	cellHDev := t.cellHPx * scale
	cellWDev := t.cellWPx * scale
	// Product first, round second: rounding per-cell then multiplying drifts a fractional cell over a whole grid row.
	hpx := pxSaturate(math.Round(float64(rows) * cellHDev))
	wpx := pxSaturate(math.Round(float64(cols) * cellWDev))
	buf := make([]byte, 0, 40)
	buf = append(buf, "\x1b[48;"...)
	buf = strconv.AppendUint(buf, uint64(rows), 10)
	buf = append(buf, ';')
	buf = strconv.AppendUint(buf, uint64(cols), 10)
	buf = append(buf, ';')
	buf = strconv.AppendUint(buf, hpx, 10)
	buf = append(buf, ';')
	buf = strconv.AppendUint(buf, wpx, 10)
	buf = append(buf, 't')
	return buf
}
