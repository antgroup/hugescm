package serow

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The status items ride the band's centerline.
func TestTitleWidgetsOnLightsLine(t *testing.T) {
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	tr.SetTitleBar(ui.TitleBar{Height: 38, Left: 64})
	statusRect, _ := tr.Find("status card")
	bandMid := statusRect.Y + statusRect.H/2
	for _, sc := range []float32{1, 2} {
		if sc != 1 {
			tr.SetScale(sc)
		}
		pump(tr, 6)
		img := tr.Image()
		tk := tokens(true)
		for _, label := range []string{"Switch repository", "Current branch main; switch branch"} {
			r, ok := tr.Find(label)
			if !ok {
				t.Fatalf("dpr%v: %q missing: %v", sc, label, tr.Texts())
			}
			// The box mid on the band's centerline: the flush seat hands
			// the band its 22 and the paper edge its own (the window's
			// bottom hairline) — 720−1−11 = 708 in DIPs at BOTH scales
			// (rects read DIPs; the ink below answers in device px).
			mid := r.Y + r.H/2
			if !within(mid, bandMid, 1) {
				t.Errorf("dpr%v: %s mid %.2f off the band's centerline %.1f (box %.1f..%.1f)", sc, label, mid, bandMid, r.Y, r.Y+r.H)
			}
			// The ink mid rule-1 close behind: the drawn face (icon +
			// name + chevron) answers in device pixels at the same line.
			txTop, txBot, _, _ := inkBox(img, ui.Rect{X: r.X * sc, Y: r.Y * sc, W: r.W * sc, H: r.H * sc}, voice3(tk.Ink), voice3(tk.Muted))
			if txTop < 0 {
				t.Fatalf("dpr%v: %s ink never painted", sc, label)
			}
			if d := midOf(txTop, txBot) - int(bandMid*float32(sc)); d < -2 || d > 2 {
				t.Errorf("dpr%v: %s ink mid %d..%d (%d) off the band's line %.1f", sc, label, txTop, txBot, midOf(txTop, txBot), bandMid)
			}
		}
	}
}
