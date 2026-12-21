package serow

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/antgroup/hugescm/internal/icons"
	"github.com/antgroup/hugescm/internal/serow/chrome"
)

// TestIconSlotsPin pins every vendored icon slot.
func TestIconSlotsPin(t *testing.T) {
	for _, rv := range railViews {
		if s := chrome.Icon(rv.icon); s == nil {
			t.Errorf("rail icon %s did not parse", rv.icon)
		}
	}
	// The Files view's six type slots plus its fallback must resolve.
	for _, name := range []string{"folder-01", "file-code", "document-code",
		"book-02", "image-01", "file-archive", "file-02"} {
		if s := chrome.Icon(name); s == nil {
			t.Errorf("files icon %s did not parse", name)
		}
	}
	// Every extension-map slot resolves against the vendored set.
	seen := map[string]bool{"file-02": true}
	for _, slot := range icons.Extensions {
		seen[slot] = true
	}
	for slot := range seen {
		if s := chrome.Icon(slot); s == nil {
			t.Errorf("map slot %s did not parse", slot)
		}
	}
	// The fold chevrons come in sidebar and terminal pairs.
	for _, name := range []string{"chevron-left", "chevron-right", "chevron-up", "chevron-down"} {
		if s := chrome.Icon(name); s == nil {
			t.Errorf("R4 chevron %s did not parse", name)
		}
	}
	for _, name := range []string{"command-line", "arrow-reload-horizontal", "folder-01", "git-branch", "arrow-expand-02", "arrow-shrink-01", "search-01",
		"edit-02", "arrow-turn-backward", "clipboard-copy", "float-pane"} {
		if s := chrome.Icon(name); s == nil {
			t.Errorf("shell icon %s did not parse", name)
		}
	}
	// An unknown icon name falls back to a spacer without panicking.
	if s := chrome.Icon("no-such-icon"); s != nil {
		t.Errorf("unknown icon name parsed: %v", s)
	}
	// The extension map routes types, documents, images and archives.
	for path, want := range map[string]string{
		"a.go": "file-code", "b.yaml": "document-code", "c.md": "book-02",
		"d.png": "image-01", "e.zip": "file-archive", "f.mkv": "file-02",
		".gitignore":       "file-02",
		"src/nihon.MD":     "book-02", // the match folds case
		"dir with space/x": "file-02",
	} {
		if got := icons.Slot(path); got != want {
			t.Errorf("icons.Slot(%q) = %q, want %q", path, got, want)
		}
	}
}

// TestRepoWidgetPin pins the repository widget's geometry and glyph.
func TestRepoWidgetPin(t *testing.T) {
	resetAppState()
	dir := dumpGitRepo(t)
	if err := app.openTab(dir); err != nil {
		t.Fatalf("open: %v", err)
	}
	tr := ui.NewTester(app.view, float32(1100), float32(720))
	tr.SetDark(true)
	pump(tr, 10)
	sz := sizes()

	// The status bar is a card; the item seats one rim plus sectionPad
	// inside.
	statusRect, _ := tr.Find("status card")
	r, ok := tr.Find("Switch repository")
	if !ok {
		t.Fatalf("the repo item never showed: %v", tr.Texts())
	}
	if d := int(r.X) - int(statusRect.X+sz.HairlineW+sz.SectionPad); d < -1 || d > 1 {
		t.Errorf("the repo item starts at %.1f, want the status card's content line %.1f",
			r.X, statusRect.X+sz.HairlineW+sz.SectionPad)
	}
	// The item is a full-height chip, not a floating pill.
	if r.H != sz.StatusH {
		t.Errorf("the repo widget is %.1f tall, want the %vpx full-height chip", r.H, sz.StatusH)
	}
	// The item ignores the title bar and uses the status band's
	// centerline.
	tr.SetTitleBar(ui.TitleBar{Height: 38, Left: 64})
	pump(tr, 4)
	r, ok = tr.Find("Switch repository")
	if !ok {
		t.Fatalf("the repo item never showed under the mac title bar: %v", tr.Texts())
	}
	if d := int(r.X) - int(statusRect.X+sz.HairlineW+sz.SectionPad); d < -1 || d > 1 {
		t.Errorf("mac: the repo item starts at %.1f, want the status card's content line %.1f",
			r.X, statusRect.X+sz.HairlineW+sz.SectionPad)
	}
	if !within(r.Y+r.H/2, statusRect.Y+statusRect.H/2, 1) {
		t.Errorf("mac: the repo item's mid %.1f off the status card's %.1f",
			r.Y+r.H/2, statusRect.Y+statusRect.H/2)
	}
	if r.Y < statusRect.Y-0.5 || r.Y+r.H > statusRect.Y+statusRect.H+0.5 {
		t.Errorf("mac: the repo item rode past its card (y %.1f..%.1f of %.1f..%.1f)", r.Y, r.Y+r.H, statusRect.Y, statusRect.Y+statusRect.H)
	}

	// The folder glyph paints in the widget — the icon leads its row.
	img := tr.Image()
	iconX0, iconX1 := int(r.X)+2, int(r.X)+int(sz.Icon)
	bestCol, bestRows := 0, 0
	for x := iconX0; x <= iconX1; x++ {
		rows := 0
		for y := int(r.Y); y < int(r.Y+r.H); y++ {
			c := img.RGBAAt(x, y)
			if c.R >= 110 && c.R <= 205 && c.G >= 115 && c.G <= 205 && c.B >= 125 && c.B <= 210 {
				rows++
			}
		}
		if rows > bestRows {
			bestCol, bestRows = x, rows
		}
	}
	if bestCol == 0 || bestRows < 6 {
		t.Fatalf("the folder glyph never painted in the icon zone x=%d..%d", iconX0, iconX1)
	}
	// The glyph's ink midpoint matches the widget's midpoint within 2px.
	top, bottom := -1, -1
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		c := img.RGBAAt(bestCol, y)
		if c.R >= 110 && c.R <= 205 && c.G >= 115 && c.G <= 205 && c.B >= 125 && c.B <= 210 {
			if top < 0 {
				top = y
			}
			bottom = y
		}
	}
	if top < 0 {
		t.Fatalf("the glyph's ink column went dark between frames")
	}
	mid := (top + bottom) / 2
	if d := mid - int(r.Y+r.H/2); d < -2 || d > 2 {
		t.Errorf("the glyph is not centered in the widget band: ink %d..%d (mid %d) of band mid %.1f",
			top, bottom, mid, r.Y+r.H/2)
	}
	// The chevron's ink midline matches the band within 1px.
	tk := tokens(true)
	chevZone := ui.Rect{X: r.X + r.W - sz.Icon - 2, Y: r.Y, W: sz.Icon + 1, H: r.H}
	cTop, cBot, _, _ := inkBox(img, chevZone, voice3(tk.Muted))
	if cTop < 0 {
		t.Fatalf("the chevron never painted in its slot x=%d..%d", int(chevZone.X), int(chevZone.X+chevZone.W))
	}
	if d := midOf(cTop, cBot) - int(r.Y+r.H/2); d < -1 || d > 1 {
		t.Errorf("the chevron is not on the widget band's midline: ink %d..%d (mid %d) of band mid %.1f",
			cTop, cBot, midOf(cTop, cBot), r.Y+r.H/2)
	}
	// The band seats flush and the centerline pin holds it.
	if r.Y < statusRect.Y-0.5 || r.Y+r.H > statusRect.Y+statusRect.H+0.5 {
		t.Errorf("the item rode past its card (y %.1f..%.1f of %.1f..%.1f)", r.Y, r.Y+r.H, statusRect.Y, statusRect.Y+statusRect.H)
	}
}

// TestFloatShadowCast pins the two cast shadows on a flat field.
func TestFloatShadowCast(t *testing.T) {
	for _, dark := range []bool{true, false} {
		tr := ui.NewTester(func() {
			c := ui.Current()
			build := func() {
				tk := tokens(dark)
				sz := sizes()
				ui.Column().Style(style.Background(tk.Sunken), style.Padding(80)).Children(func() {
					chrome.FloatShell(tk, sz, "Probe float").Style(style.Width(200), style.Height(96), style.NoShrink(true))
				})
			}
			// The appearance is read once at build; remount when it flips so
			// FloatShell's own theme-derived shadow ink follows SetDark.
			ui.Show(func() bool { return c.Theme().Dark }, build, build)
		}, float32(400), float32(300))
		tr.SetDark(dark)
		pump(tr, 6)
		p, ok := tr.Find("Probe float")
		if !ok {
			t.Fatalf("dark=%v: the probe float never showed", dark)
		}
		img := tr.Image()
		x0 := int(p.X)
		lum := func(x, y int) float64 {
			c := img.RGBAAt(x, y)
			return 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
		}
		near, far, light := 0.0, 0.0, 0.0
		rows := 0
		for y := int(p.Y) + 12; y < int(p.Y+p.H)-12; y++ {
			near += lum(x0-8, y)
			far += lum(x0-48, y)
			light += lum(x0+12, y)
			rows++
		}
		near, far, light = near/float64(rows), far/float64(rows), light/float64(rows)
		if near >= far*0.98 {
			t.Errorf("dark=%v: the near edge reads %.2f light, far %.2f — the cast is not there", dark, near, far)
		}
		// The cast's near<far read proves elevation; the face sample only
		// checks its ink.
		if light <= 0 {
			t.Errorf("dark=%v: the panel's face reads %.2f — the plate lost its ink", dark, light)
		}
	}
}
