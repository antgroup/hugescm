package crane

// terminal_test.go covers the terminal panel: rendering, input,
// appearance, kitty placement and OSC events.

import (
	"image"
	"math"
	"os/exec"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/crane/term"
	"github.com/antgroup/hugescm/modules/vt"
	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

// szTermCardMin is the drawn card's smallest honest height: the 24px
// head, its floor hairline and a floor of viewport — anything skinnier
// means the plate never grew (termMin's 120 is the split's clamp; the
// card's own body rides under it).
const szTermCardMin = 40

// newTermActionSurface builds a bare TermView + a real Surface whose
// delegate is the host's own termDelegate, so Inject fans the Actions
// straight into the TermView under the Surface lock — exactly the
// production wiring minus the PTY.
func newTermActionSurface(t *testing.T) (*term.View, *vt.Surface) {
	t.Helper()
	tv := &term.View{Theme: term.ThemeByName("default")}
	e := vt.NewEngine(&term.Delegate{TV: tv})
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 8, Rows: 4, Scrollback: 20})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	surf.SetCellSize(8, 16, 64, 64, 1)
	return tv, surf
}

// kitty_virtual_test.go pins placeholder merging and aspect fit.

// blobContent checks the drawn band's pale head, pink body and tail.
func blobContent(t *testing.T, img *image.RGBA, site term.Draw, what string) {
	t.Helper()
	if site.SrcTop() > 0.5 {
		t.Logf("%s: the sheet's top starts at V=%.1f (one row into the fold)", what, site.SrcTop())
	}
	clip := image.Rect(int(site.Clip.X), int(site.Clip.Y), int(site.Clip.X+site.Clip.W), int(site.Clip.Y+site.Clip.H))
	h := clip.Dy()
	if h <= 0 {
		t.Fatalf("%s: empty clip %v", what, site.Clip)
	}
	paleHead, _, headTotal := blobBandCanvas(img, image.Rect(clip.Min.X, clip.Min.Y, clip.Max.X, clip.Min.Y+h/10))
	if headTotal == 0 {
		t.Fatalf("%s: the head strip sampled nothing (clip %v offscreen?)", what, site.Clip)
	}
	if float64(paleHead)/float64(headTotal) < 0.25 {
		t.Errorf("%s: the band's head lost the pale sheet: %d/%d pale", what, paleHead, headTotal)
	}
	pinkTail, _, tailTotal := blobBandCanvas(img, image.Rect(clip.Min.X, clip.Max.Y-h/10, clip.Max.X, clip.Max.Y))
	if float64(pinkTail)/float64(tailTotal) < 0.01 {
		t.Errorf("%s: the band's tail has no pink (the footer band's neighbor) — %d/%d", what, pinkTail, tailTotal)
	}
	_, pinkAll, allTotal := blobBandCanvas(img, clip)
	if float64(pinkAll)/float64(allTotal) < 0.10 {
		t.Errorf("%s: the pink box thinned to %d/%d", what, pinkAll, allTotal)
	}
	ratio := float64(site.Dst.W) / float64(site.Dst.H)
	if math.Abs(ratio-1720.0/1508.0) > 0.02 {
		t.Errorf("%s: the drawn aspect %.3f drifted from the sheet's %.3f", what, ratio, 1720.0/1508.0)
	}
}

// blockInkSpan measures the band's ink vertical span (first ink pixel
// row through the last): a scaled block's glyph is several cell rows
// of ink, the plain 11pt glyph a few pixels inside one row.
func blockInkSpan(img *image.RGBA, band image.Rectangle) (top, bottom int) {
	top, bottom = -1, -1
	for y := band.Min.Y; y < band.Max.Y; y++ {
		for x := band.Min.X; x < band.Max.X; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			// Luminance mean over 85: the terminal's fg ink in either
			// appearance clears it by a mile, the bodies' backgrounds
			// (dark #0F1216, light paper) never do.
			if int(r>>8)+int(g>>8)+int(b>>8) > 3*85 {
				if top < 0 {
					top = y
				}
				bottom = y
				break
			}
		}
	}
	return top, bottom
}

// blockLead finds the first block lead in the snapshot: its viewport
// row, column and the block's own params.
func blockLead(tv *term.View) (vRow, vCol int, tb grid.TextBlock, ok bool) {
	for v := 0; v < tv.RS.Lines(); v++ {
		for col, c := range tv.RS.Row(v) {
			if c.Block.Role == grid.BlockLead && c.Extra != nil &&
				c.Extra.TextBlock.Scale != 0 {
				return v, col, c.Extra.TextBlock, true
			}
		}
	}
	return 0, 0, grid.TextBlock{}, false
}

// injectOSC99 streams one assembled OSC 99 notification through the
// parser (the wire format vt's osc99_test drives) and pumps a frame.
func injectOSC99(t *testing.T, tr *ui.Tester, tv *term.View, seq string, pumps int) {
	t.Helper()
	tv.Surf.Inject([]byte(seq))
	pump(tr, pumps)
}

// firstText samples the first n runes of a snapshot row.
func firstText(row []grid.RenderCell, n int) string {
	s := make([]rune, 0, n)
	for _, c := range row {
		s = append(s, c.C)
		if len(s) >= n {
			break
		}
	}
	return string(s)
}

func cellInk(img *image.RGBA, y0, y1 int) int {
	ink := 0
	for y := y0; y < y1 && y < img.Bounds().Max.Y; y++ {
		for x := range 1100 {
			rr, gg, bb, _ := img.At(x, y).RGBA()
			if absII(int(rr>>8), 30)+absII(int(gg>>8), 30)+absII(int(bb>>8), 30) > 40 {
				ink++
			}
		}
	}
	return ink
}

func absII(q, w int) int {
	d := q - w
	if d < 0 {
		return -d
	}
	return d
}

// absF prices one channel's distance in the ink test.
func absF(q, w uint8) float32 {
	d := int(q) - int(w)
	if d < 0 {
		return float32(-d)
	}
	return float32(d)
}

// trmProbeSetup: 1100x720 dpr1 over dumpGitRepo, a code tab open so the
// working card above the terminal is the reader pane.
func trmProbeSetup(t *testing.T, w, h int, dark bool, term bool) *ui.Tester {
	t.Helper()
	tr, _ := pSetup(t, w, h, dark)
	app.openCodeTab(app.tab(), "main.go")
	if term {
		app.termOpen = true
	}
	pump(tr, 10)
	return tr
}

// trmLog prints one labeled rect.
func trmLog(t *testing.T, tag string, r ui.Rect) {
	t.Logf("%s: %s", tag, pRect(r))
}

// trmMatch reports whether two values agree within eps.
func trmEq(t *testing.T, tag string, a, b, eps float64) bool {
	d := a - b
	if d < -eps || d > eps {
		t.Logf("%s FAIL: %.2f vs %.2f (delta %.2f)", tag, a, b, d)
		return false
	}
	t.Logf("%s ok: %.2f vs %.2f", tag, a, b)
	return false || d <= eps
}

// openTermCanvas boots the shell panel, focuses the canvas and hands the
// view to the caller with a known line on screen.
func openTermCanvas(t *testing.T) (*ui.Tester, *term.View) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no shell on this machine")
	}
	resetAppState()
	t.Cleanup(resetAppState)
	app.termOpen = true
	tr := ui.NewTester(app.view, 1100, 720)
	pump(tr, 10)
	tv := app.ensureTermView()
	if tv.Surf == nil || tv.Exited.Load() {
		t.Skip("the shell could not start here")
	}
	pump(tr, 4)
	r, ok := tr.Find("Terminal")
	if !ok {
		t.Skip("the canvas is not on screen")
	}
	tr.ClickAt(r.X+100, r.Y+100)
	pump(tr, 2)
	tv.Surf.Inject([]byte("hello-clipboard\r\n"))
	pump(tr, 4)
	tv.RS.Update()
	return tr, tv
}

// The content-level doctrine: judge the drawn band by pixels.

// blobBandCanvas samples band colors inside rect: pale pixels, pink
// pixels, and the total (for fractions).
func blobBandCanvas(img *image.RGBA, rect image.Rectangle) (pale, pink, total int) {
	paleish := func(r, g, b uint8) bool { return r >= 175 && g >= 185 && b >= 190 && b >= r }
	pinkish := func(r, g, b uint8) bool { return r > 200 && g > 100 && g < 205 && b > 100 && b < 205 }
	for y := rect.Min.Y; y < rect.Max.Y && y < img.Bounds().Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X && x < img.Bounds().Max.X; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			r8, g8, b8 := uint8(r>>8), uint8(g>>8), uint8(b>>8)
			if pinkish(r8, g8, b8) {
				pink++
			} else if paleish(r8, g8, b8) {
				pale++
			}
			total++
		}
	}
	return pale, pink, total
}
