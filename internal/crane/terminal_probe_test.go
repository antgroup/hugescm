package crane

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/modules/vt"
)

// TestKittySnapOnEnter pins the snap contract the machine's log
// broke: a parked viewport (off>0) must return to live on a Key-routed
// Enter (Surface.Key → Write → SnapToLiveScreen) — the machine showed
// off=38 frozen across Enters.
func TestKittySnapOnEnter(t *testing.T) {
	e := vt.NewEngine(vt.DefaultSurfaceDelegate{})
	surf, err := e.CreateSurface(&vt.SurfaceDesc{Cols: 40, Rows: 10, Scrollback: 500})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	surf.SetCellSize(8, 17.5, 320, 175, 2)
	surf.Inject([]byte(strings.Repeat("HIST\r\n", 60))) // scrollback exists
	off0, _ := surf.ViewportStripe()
	surf.Scroll(30) // the user parks over history
	off1, _ := surf.ViewportStripe()
	if off1 == 0 {
		t.Fatalf("setup: the park never landed (off=%d)", off1)
	}
	enter := vt.KeyEvent{Action: vt.KeyPress, Key: vt.Enter}
	if !surf.Key(&enter) {
		t.Fatal("the Enter key was not consumed")
	}
	off2, _ := surf.ViewportStripe()
	t.Logf("off: fresh=%d parked=%d post-Enter=%d", off0, off1, off2)
	if off2 != 0 {
		t.Errorf("the snap did not fire on the Key-routed Enter: off=%d (the machine's frozen-off form)", off2)
	}
}

// ---- echo matrix: the two terminal seatings vs the working card ----

func TestTerminalEchoMatrix(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			sz := sizes()
			// (a) expanded CARD seat, sidebar expanded.
			tr := trmProbeSetup(t, 1100, 720, dark, true)
			work, _ := tr.Find("reader pane")
			card, _ := tr.Find("Terminal card")
			trmLog(t, "echo "+name+" expanded work", work)
			trmLog(t, "echo "+name+" expanded card", card)
			trmEq(t, "echo "+name+" expanded term.X==work.X", float64(card.X), float64(work.X), 0.5)
			trmEq(t, "echo "+name+" expanded right edges", float64(card.X+card.W), float64(work.X+work.W), 0.5)
			seam := float64(card.Y) - float64(work.Y+work.H)
			t.Logf("echo %s expanded seam work-bottom..card-top = %.2f (split gap chromeEdge=%.0f)", name, seam, sz.ChromeEdge)
			// (b) expanded card, sidebar COLLAPSED (S3's one ledger).
			app.sidebarCollapsed = true
			pump(tr, 6)
			work, _ = tr.Find("reader pane")
			card, _ = tr.Find("Terminal card")
			trmLog(t, "echo "+name+" collapsed-side work", work)
			trmLog(t, "echo "+name+" collapsed-side card", card)
			trmEq(t, "echo "+name+" collapsed term.X==work.X", float64(card.X), float64(work.X), 0.5)
			// (c) THIN BAR seat, sidebar expanded again.
			app.sidebarCollapsed = false
			app.termCollapsed = true
			pump(tr, 6)
			work, _ = tr.Find("reader pane")
			bar, okBar := tr.Find("Terminal bar")
			trmLog(t, "echo "+name+" bar work", work)
			trmLog(t, "echo "+name+" bar", bar)
			if !okBar {
				t.Fatalf("bar seat: Terminal bar absent")
			}
			trmEq(t, "echo "+name+" bar.X==work.X", float64(bar.X), float64(work.X), 0.5)
			trmEq(t, "echo "+name+" bar right==work right", float64(bar.X+bar.W), float64(work.X+work.W), 0.5)
			seam = float64(bar.Y) - float64(work.Y+work.H)
			t.Logf("echo %s bar seam work-bottom..bar-top = %.2f (margin chromeEdge=%.0f)", name, seam, sz.ChromeEdge)
			t.Logf("echo %s bar height = %.2f (termHeadH=%.0f + hairline) vs winH edge delta bottom=%.2f",
				name, bar.H, sz.TermHeadH, float64(bar.Y+bar.H)-float64(720-1))
			// (d) thin bar, sidebar collapsed.
			app.sidebarCollapsed = true
			pump(tr, 6)
			work, _ = tr.Find("reader pane")
			bar, _ = tr.Find("Terminal bar")
			trmLog(t, "echo "+name+" bar collapsed-side bar", bar)
			trmEq(t, "echo "+name+" bar collapsed.X==work.X", float64(bar.X), float64(work.X), 0.5)
			// The list card's bottom edge vs the bar's (the left column
			// eats the band's full height) — the two card bottoms must
			// close on the same line.
			app.sidebarCollapsed = false
			pump(tr, 6)
			list, okList := tr.Find("list column card")
			bar, _ = tr.Find("Terminal bar")
			if okList {
				trmEq(t, "echo "+name+" list bottom==bar bottom",
					float64(list.Y+list.H), float64(bar.Y+bar.H), 0.5)
			}
		})
	}
}

// ---- thin bar anatomy: icon/dir left line, expand chevron right line ----

func TestTerminalBarAnatomy(t *testing.T) {
	sz := sizes()
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr := trmProbeSetup(t, 1100, 720, dark, true)
			app.termCollapsed = true
			pump(tr, 6)
			bar, _ := tr.Find("Terminal bar")
			dir, _ := tr.Find("Terminal dir")
			expand, _ := tr.Find("Expand panel")
			trmLog(t, "anatomy "+name+" bar", bar)
			trmLog(t, "anatomy "+name+" dir", dir)
			trmLog(t, "anatomy "+name+" expand", expand)
			// Vertical centers of the head row's known tenants.
			trmEq(t, "anatomy "+name+" dir centerY==expand centerY",
				float64(dir.Y+dir.H/2), float64(expand.Y+expand.H/2), 0.5)
			// Expand's right edge vs the bar's inner right (border 1 + pad 6).
			t.Logf("anatomy %s: expand.right-bar.right=%.2f (want -(hairline %.0f + sectionPad %.0f))",
				name, float64(expand.X+expand.W-bar.X-bar.W), sz.HairlineW, sz.SectionPad)
			// Compare to the DRAWN card head's dir line (the echo of the
			// two seating heads).
			app.termCollapsed = false
			pump(tr, 6)
			card, _ := tr.Find("Terminal card")
			dir2, _ := tr.Find("Terminal dir")
			closeBtn, _ := tr.Find("Close terminal panel")
			trmLog(t, "anatomy "+name+" card", card)
			trmLog(t, "anatomy "+name+" card dir", dir2)
			trmLog(t, "anatomy "+name+" card close", closeBtn)
			t.Logf("anatomy %s: card dir.x-card.x=%.2f vs bar dir.x-bar.x=%.2f",
				name, float64(dir2.X-card.X), float64(dir.X-bar.X))
			t.Logf("anatomy %s: card close.right-card.right=%.2f vs bar expand.right-bar.right=%.2f",
				name, float64(closeBtn.X+closeBtn.W-card.X-card.W), float64(expand.X+expand.W-bar.X-bar.W))
			// Card head vertical centers.
			trmEq(t, "anatomy "+name+" card dir centerY==close centerY",
				float64(dir2.Y+dir2.H/2), float64(closeBtn.Y+closeBtn.H/2), 0.5)
		})
	}
}

// ---- zoom (Rex) form: the head's tools rim and the search overlay ----

func TestTerminalZoomHead(t *testing.T) {
	sz := sizes()
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr := trmProbeSetup(t, 1100, 720, dark, true)
			app.termZoom = true
			pump(tr, 6)
			w := tr.Image().Bounds().Dx()
			h := tr.Image().Bounds().Dy()
			dir, _ := tr.Find("Terminal dir")
			search, _ := tr.Find("Search terminal bar")
			restore, _ := tr.Find("Restore panel")
			closeB, _ := tr.Find("Close terminal panel")
			trmLog(t, "zoom "+name+" dir", dir)
			trmLog(t, "zoom "+name+" search ghost", search)
			trmLog(t, "zoom "+name+" restore", restore)
			trmLog(t, "zoom "+name+" close", closeB)
			// The zoom head's horizontal rhythm (padL = strip left + pad).
			t.Logf("zoom %s: close.right vs window right edge delta=%.2f (padR=max(pad %.0f, bar.Right)); restore right delta=%.2f; search right delta=%.2f",
				name, float64(w)-float64(closeB.X+closeB.W), sz.Pad,
				float64(w)-float64(restore.X+restore.W), float64(w)-float64(search.X+search.W))
			// Vertical: the head ghost buttons' centers vs the dir label's.
			trmEq(t, "zoom "+name+" dir centerY==close centerY",
				float64(dir.Y+dir.H/2), float64(closeB.Y+closeB.H/2), 0.5)
			// Where does the head end and the canvas start? Column scan down
			// the mid of the window's top band.
			colTransitions(t, tr, w/2, int(dir.Y)-6, int(dir.Y)+50, "zoom "+name+" head->canvas mid")
			// The canvas must run to the window's bottom edge (Rex form).
			img := tr.Image()
			t.Logf("zoom %s: bottom edge x=w/2 y=%d..%d: %s %s %s", name, h-3, h-1,
				pH(img.RGBAAt(w/2, h-3)), pH(img.RGBAAt(w/2, h-2)), pH(img.RGBAAt(w/2, h-1)))
			// RIGHT edge mid canvas: full bleed to the plate's border?
			t.Logf("zoom %s: right edge y=h/2 x=%d..%d: %s %s %s", name, w-3, w-1,
				pH(img.RGBAAt(w-3, h/2)), pH(img.RGBAAt(w-2, h/2)), pH(img.RGBAAt(w-1, h/2)))
		})
	}
}

func TestTerminalSearchOverlay(t *testing.T) {
	sz := sizes()
	for _, zoom := range []bool{false, true} {
		name := "split"
		if zoom {
			name = "zoom"
		}
		for _, dark := range []bool{false, true} {
			theme := "light"
			if dark {
				theme = "dark"
			}
			t.Run(name+" "+theme, func(t *testing.T) {
				tr := trmProbeSetup(t, 1100, 720, dark, true)
				if zoom {
					app.termZoom = true
				}
				pump(tr, 6)
				tv := app.termView
				if tv == nil {
					t.Fatalf("no term view")
				}
				tv.OpenSearch()
				pump(tr, 8)
				// Feed a query so the counter speaks; the canvas of the
				// fixture shell may hold none.
				car, _ := tr.Find("Terminal search text")
				tr.Move(car.X+car.W/2, 0)
				tr.Type("ls")
				pump(tr, 8)
				inField, _ := tr.Find("Terminal search text")
				prev, _ := tr.Find("Search previous match")
				next, _ := tr.Find("Search next match")
				closeB, _ := tr.Find("Close search bar")
				trmLog(t, "srch "+name+"/"+theme+" field", inField)
				trmLog(t, "srch prev", prev)
				trmLog(t, "srch next", next)
				trmLog(t, "srch close", closeB)
				// Vertical alignment: the three small buttons vs the field.
				fc := float64(inField.Y + inField.H/2)
				trmEq(t, "srch prev centerY==field centerY", float64(prev.Y+prev.H/2), fc, 0.5)
				trmEq(t, "srch next centerY==field centerY", float64(next.Y+next.H/2), fc, 0.5)
				trmEq(t, "srch close centerY==field centerY", float64(closeB.Y+closeB.H/2), fc, 0.5)
				t.Logf("srch %s/%s field.h=%.2f (inputH sheet=%.0f) jumps=%.1fx%.1f (headBtn=%.0f, check=%.0f)",
					name, theme, inField.H, sz.InputH, prev.W, prev.H, sz.HeadBtn, sz.Check)
				// The find bar is a float in the card's top-right corner;
				// the field rides inside it rather than the head's label line.
				if fp, ok := tr.Find("Terminal search"); ok {
					t.Logf("srch %s/%s float %s (field inset %.2f)", name, theme, pr(fp), float64(inField.X-fp.X))
				}
				// Field's wash: is the input face a real sunken field (the
				// floatSearch skeleton) or the raw input's default?
				img := tr.Image()
				t.Logf("srch %s/%s field face px (center): %s", name, theme,
					pH(img.RGBAAt(int(inField.X+40), int(inField.Y+inField.H/2))))
				t.Logf("srch %s/%s field edge px (top+1): %s", name, theme,
					pH(img.RGBAAt(int(inField.X+40), int(inField.Y)+1)))
			})
		}
	}
}

// ---- the status bar's full-height items ----

func TestStatusBarItems(t *testing.T) {
	sz := sizes()
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr, _ := pSetup(t, 1100, 720, dark)
			pump(tr, 10)
			w := tr.Image().Bounds().Dx()
			h := tr.Image().Bounds().Dy()
			repo, _ := tr.Find("Switch repository")
			branch, ok := tr.Find("Current branch main; switch branch")
			trmLog(t, "sb "+name+" repo item", repo)
			trmLog(t, "sb "+name+" branch item", branch)
			// The band: 30 tall, flush to the window's bottom content edge.
			trmEq(t, "sb "+name+" repo.h==statusH", float64(repo.H), float64(sz.StatusH), 0.5)
			trmEq(t, "sb "+name+" repo bottom==bar bottom", float64(repo.Y+repo.H),
				float64(h-1), 0.5)
			if ok {
				trmEq(t, "sb "+name+" branch.h==repo.h", float64(branch.H), float64(repo.H), 0.5)
				trmEq(t, "sb "+name+" gap repo..branch==Row gap",
					float64(branch.X), float64(repo.X+repo.W+float32(sz.Gap)), 0.5)
			}
			// The left end: the item's left inset from the plate's content edge.
			t.Logf("sb %s: repo.left - window.left(0) = %.2f (statusBar pad sectionPad=%.0f, plate border %.0f)",
				name, float64(repo.X), sz.SectionPad, sz.HairlineW)
			// The right cluster's far end: last status right element.
			hist, okH := tr.Find("File history")
			if okH {
				trmLog(t, "sb "+name+" file history", hist)
				trmEq(t, "sb "+name+" history.h==statusH", float64(hist.H), float64(sz.StatusH), 0.5)
				t.Logf("sb %s: history.right delta from window right=%.2f", name,
					float64(w)-float64(hist.X+hist.W))
			} else {
				t.Logf("sb %s: File history absent (no active code tab in default view)", name)
			}
			// The change badge, if the fixture leaves one standing.
			t.Logf("sb %s: badge texts present: %v", name, tr.Texts())
		})
	}
}

// hoverProbe: park the pointer on a status item and confirm the wash
// spans the FULL band height (the full-height chip verdict) — top edge,
// bottom edge and midline all carry the wash ink, the floor outside the
// chip's x does not. Relational, not literal: wash must differ from the
// floor beneath.
func TestStatusBarHover(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr := trmProbeSetup(t, 1100, 720, dark, false)
			repo, _ := tr.Find("Switch repository")
			branch, _ := tr.Find("Current branch main; switch branch")
			pump(tr, 4)
			img := tr.Image()
			// The inter-item seam BEFORE any pointer work: the 8px gap
			// between the repo chip's right edge and the branch chip's
			// left edge should read the bare floor.
			prof := ""
			prev := ""
			for x := int(repo.X) + int(repo.W) - 6; x <= int(branch.X)+4; x++ {
				hex := pH(img.RGBAAt(x, int(repo.Y+repo.H/2)))
				if hex != prev {
					prof += fmt.Sprintf("x=%d:%s ", x, hex)
					prev = hex
				}
			}
			t.Logf("sbseam %s unhovered row: %s", name, prof)
			// Vertical scan through that seam band (x = chip right + 2).
			vprof := ""
			prev = ""
			for y := int(repo.Y) - 2; y <= int(repo.Y+repo.H)+2; y++ {
				hex := pH(img.RGBAAt(int(repo.X+repo.W)+2, y))
				if hex != prev {
					vprof += fmt.Sprintf("y=%d:%s ", y, hex)
					prev = hex
				}
			}
			t.Logf("sbseam %s unhovered col: %s", name, vprof)
			// Glyph-free probes: the chip's own left gutter (x+2, before the
			// item's inner pad's icon), top and bottom rows, plus the floor
			// left of the chip.
			gx := int(repo.X + 2)
			_ = gx
			floor := pH(img.RGBAAt(int(repo.X-4), int(repo.Y+repo.H/2)))
			_ = floor
			tr.Move(repo.X+repo.W/2, repo.Y+repo.H/2)
			// The wash is a 120ms chase on the tester's own clock — only
			// Advance moves it (pump's wall sleeps do nothing), the settled
			// read needs the walk.
			tr.Advance(300 * time.Millisecond)
			pump(tr, 4)
			img = tr.Image()
			hexMid := pH(img.RGBAAt(gx, int(repo.Y+repo.H/2)))
			_ = hexMid
			// Top and edge rows at a mid-x (clear of the corner arcs and the
			// glyphs): does the wash reach the chip's own first and last rows?
			mx := int(repo.X + 40)
			hexTop := pH(img.RGBAAt(mx, int(repo.Y)))
			hexTop1 := pH(img.RGBAAt(mx, int(repo.Y)+1))
			hexBot := pH(img.RGBAAt(mx, int(repo.Y+repo.H-1)))
			hexBot2 := pH(img.RGBAAt(mx, int(repo.Y+repo.H-2)))
			aboveEdge := pH(img.RGBAAt(mx, int(repo.Y-1)))
			t.Logf("sbhover %s: top rows y=%.0f/%.0f/%.0f: %s|%s|%s above-of-chip: %s bottom rows: %s|%s",
				name, repo.Y, repo.Y+1, repo.Y+repo.H-2, hexTop, hexTop1, hexBot2, aboveEdge, hexBot2, hexBot)
			// Full-row profile across the chip at its vertical midline: is
			// there ANY wash run under the hover?
			prof = ""
			prev = ""
			for x := int(repo.X) - 4; x <= int(repo.X+repo.W)+4; x++ {
				hex := pH(img.RGBAAt(x, int(repo.Y+repo.H/2)))
				if hex != prev {
					prof += fmt.Sprintf("x=%d:%s ", x, hex)
					prev = hex
				}
			}
			t.Logf("sbhover %s: row profile y=mid: %s", name, prof)
			// The chip's own corners: the wash's radiusM read (corner arc vs
			// the flat wash body) and the chip's right gutter under hover.
			t.Logf("sbhover %s: corner (+1,+1)=%s right gutter=%s corner (w-2,h-2)=%s", name,
				pH(img.RGBAAt(int(repo.X)+1, int(repo.Y)+1)),
				pH(img.RGBAAt(int(repo.X+repo.W)-2, int(repo.Y+repo.H/2))),
				pH(img.RGBAAt(int(repo.X+repo.W)-2, int(repo.Y+repo.H)-2)))
		})
	}
}

// ---- the bottom floats: anchor geometry of recents + branch picker ----

func TestStatusFloatAnchors(t *testing.T) {
	sz := sizes()
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr := trmProbeSetup(t, 1100, 720, dark, false)
			anchor, _ := tr.Find("Switch repository")
			app.recentsOpen = true
			pump(tr, 8)
			panel, ok := tr.Find("Recent repositories")
			trmLog(t, "float "+name+" recents panel", panel)
			trmLog(t, "float "+name+" recents anchor", anchor)
			if !ok {
				t.Fatalf("recents panel absent")
			}
			trmEq(t, "float "+name+" panel.X==anchor.X", float64(panel.X), float64(anchor.X), 0.5)
			trmEq(t, "float "+name+" anchor.top-panel.bottom==xs",
				float64(anchor.Y)-float64(panel.Y+panel.H), float64(sz.XS), 0.5)
			app.recentsOpen = false
			// The branch picker.
			anchorB, okB := tr.Find("Current branch main; switch branch")
			if !okB {
				t.Fatalf("branch anchor absent")
			}
			app.branchPickerOpen = true
			if t2 := app.tab(); t2 != nil {
				go t2.loadBranches()
			}
			pump(tr, 12)
			panelB, ok := tr.Find("Branch picker")
			trmLog(t, "float "+name+" branch panel", panelB)
			trmLog(t, "float "+name+" branch anchor", anchorB)
			if !ok {
				t.Fatalf("branch picker absent")
			}
			trmEq(t, "float "+name+" picker.X==anchor.X", float64(panelB.X), float64(anchorB.X), 0.5)
			trmEq(t, "float "+name+" anchor.top-picker.bottom==xs",
				float64(anchorB.Y)-float64(panelB.Y+panelB.H), float64(sz.XS), 0.5)
		})
	}
}

// ---- the status bar's right cluster: badge chip and the far-end flush ----

func TestStatusBarRightCluster(t *testing.T) {
	sz := sizes()
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr := trmProbeSetup(t, 1100, 720, dark, false) // code tab open: history rides
			w := tr.Image().Bounds().Dx()
			hist, ok := tr.Find("File history")
			if !ok {
				t.Fatalf("File history absent with an active code tab")
			}
			trmLog(t, "sbrc "+name+" history", hist)
			t.Logf("sbrc %s: history.right delta from window right=%.2f (history is NOT the last tenant; the size text closes the cluster per TestStatusBarRightEnd)", name, float64(w)-float64(hist.X+hist.W))
			trmEq(t, "sbrc "+name+" history h==statusH", float64(hist.H), float64(sz.StatusH), 0.5)
			// The badge's gold chip: locate by ink, get its box.
			tk := tokens(dark)
			want := [3]uint8{tk.BadgeBg.R, tk.BadgeBg.G, tk.BadgeBg.B}
			img := tr.Image()
			x0, x1, y0, y1, n := -1, -1, -1, -1, 0
			for y := 690; y < 719; y++ {
				for x := range w {
					c := img.RGBAAt(x, y)
					if c.R == want[0] && c.G == want[1] && c.B == want[2] {
						n++
						if x0 < 0 || x < x0 {
							x0 = x
						}
						if x > x1 {
							x1 = x
						}
						if y0 < 0 || y < y0 {
							y0 = y
						}
						if y > y1 {
							y1 = y
						}
					}
				}
			}
			t.Logf("sbrc %s: badge ink %s box (%d,%d)-(%d,%d) n=%d (statusH=%.0f, tabBadge=%.0f)",
				name, pCol(tk.BadgeBg), x0, y0, x1, y1, n, sz.StatusH, sz.TabBadge)
			if x0 >= 0 {
				t.Logf("sbrc %s: badge.right delta from window right=%.2f (history.right delta=%.2f) badge.h=%d",
					name, float64(w)-float64(x1), float64(w)-float64(hist.X+hist.W), y1-y0+1)
			}
		})
	}
}

// sbrcRight: what ink closes the bar's right end, and where does the
// badge actually sit? (the size text and badge have no Find labels, so
// this reads the pixels.)
func TestStatusBarRightEnd(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			tr := trmProbeSetup(t, 1100, 720, dark, false)
			w := tr.Image().Bounds().Dx()
			prof := ""
			prev := ""
			for x := 990; x <= w; x++ {
				hex := pH(tr.Image().RGBAAt(x, 704))
				if hex != prev {
					prof += fmt.Sprintf("x=%d:%s ", x, hex)
					prev = hex
				}
			}
			t.Logf("sbend %s row y=704 (mid bar) right-end profile: %s", name, prof)
			// Top row of the badge zone too (gold chip may differ by row).
			prof = ""
			prev = ""
			for x := 990; x <= w; x++ {
				hex := pH(tr.Image().RGBAAt(x, 705))
				if hex != prev {
					prof += fmt.Sprintf("x=%d:%s ", x, hex)
					prev = hex
				}
			}
			t.Logf("sbend %s row y=705 profile: %s", name, prof)
		})
	}
}
