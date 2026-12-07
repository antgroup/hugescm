package doctor

// bubble.go paints the doctor bubble map: scene derivation, cell truth,
// labels, hit targets and the map/family tree helpers.

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/antgroup/hugescm/internal/crane/bubble"
	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/internal/crane/tokens"
	"github.com/egoist/mygo/ui"
)

// bubbleMap paints the cached scene and runs hover and click verbs.
func bubbleMap(c *ui.Context, ch Chrome, h *Host, root *git.DoctorMapNode, focus string) {
	tk, sz := ch.Theme, ch.Metrics
	st := h.State
	// The scene rides the last draw's cache; the first frame seeds it.
	scene, hot := sceneHot(st, root, focus)
	// The crossfade runs on the paint's wall clock, not a Transition.
	fade := focusFade(st)
	stage := ui.ButtonBase(c.Key("doctor-bubble")).
		Fill().Grow(1).MinWidth(0).MinHeight(0).
		Radius(sz.RadiusL).Background(tk.Sunken).Clip().
		Label("Doctor map")
	// Sample the pointer through the scene's hit chain each frame.
	hovered := -1
	if hot {
		if x, y, over := stage.PointerPosition(); over {
			if chain := scene.Hit(bubble.Point{X: float64(x), Y: float64(y)}); len(chain) > 0 {
				hovered = chain[len(chain)-1]
			}
		}
	}
	if hovered >= 0 {
		st.HoverPath = scene.Cells[hovered].Path
	} else {
		st.HoverPath = ""
	}

	// A dir click zooms the focus; a file click opens the code tab.
	if stage.Clicked() {
		if hot {
			if x, y, over := stage.PointerPosition(); over {
				if chain := scene.Hit(bubble.Point{X: float64(x), Y: float64(y)}); len(chain) > 0 {
					idx := chain[len(chain)-1]
					cell := &scene.Cells[idx]
					if cell.Path != "" && !bubble.CellHidden(scene, idx) {
						if cell.Node != nil {
							st.FocusAt = time.Now()
							h.SetFocus(cell.Path)
						} else if cell.File != nil {
							h.OpenFile(cell.Path)
						}
					}
				}
			}
		}
		h.Invalidate()
	}

	stage.Draw(func(p *ui.Painter, r ui.Rect) {
		sc := sceneFor(st, root, focus, r)
		if sc == nil {
			return
		}
		scenePaint(st, p, r, sc, hovered, fade, ch, c.Theme().Dark)
	})
}

// focusFade returns the focus crossfade value.
func focusFade(st *State) float32 {
	at := st.FocusAt
	if at.IsZero() {
		return 1
	}
	v := float32(time.Since(at)) / float32(focusAnim)
	return min(v, 1)
}

// fadeColor dims a paint voice toward transparent.
func fadeColor(c ui.Color, fade float32) ui.Color {
	if fade >= 1 {
		return c
	}
	c.A = uint8(float32(c.A) * max(fade, 0))
	return c
}

// sceneFor returns the cached scene for (map, focus, box).
func sceneFor(st *State, root *git.DoctorMapNode, focus string, r ui.Rect) *bubble.Scene {
	k := sceneKey{root: root, focus: focus,
		w: float32(math.Round(float64(r.W))), h: float32(math.Round(float64(r.H)))}
	if s, ok := st.sceneCache[k]; ok {
		return s
	}
	if st.sceneCache == nil {
		st.sceneCache = make(map[sceneKey]*bubble.Scene)
	}
	scene := bubble.BuildScene(root, focus, bubble.Rect{W: float64(r.W), H: float64(r.H)})
	// Retire predecessors: old boxes and a dead root's scenes.
	for key := range st.sceneCache {
		if key.root != root || (key.focus == focus && (key.w != k.w || key.h != k.h)) {
			delete(st.sceneCache, key)
		}
	}
	st.sceneCache[k] = scene
	return scene
}

// sceneHot returns the cached scene for the build pass's pointer lane.
func sceneHot(st *State, root *git.DoctorMapNode, focus string) (*bubble.Scene, bool) {
	for k, s := range st.sceneCache {
		if k.root == root && k.focus == focus {
			return s, true
		}
	}
	return nil, false
}

// cellShape returns a cell's inset and softened paint path.
func cellShape(cell *bubble.Cell, ox, oy float32) *ui.Path {
	return cellPath(bubble.CellPolygon(cell), ox, oy)
}

func scenePaint(st *State, p *ui.Painter, r ui.Rect, scene *bubble.Scene, hovered int, fade float32, ch Chrome, dark bool) {
	tk, sz := ch.Theme, ch.Metrics
	th := ch.MapTheme(dark)
	fills := make([]ui.Color, len(scene.Cells))
	// The static layer is one baked bitmap.
	if bmp := rasterFor(st, scene, r.W, r.H, p.Scale(), tk, sz.HairlineW, th, dark); bmp != nil {
		p.Image(bmp, r, ui.FillBox)
	}
	// The hovered leaf lifts and takes an accent ring.
	if hovered >= 0 && hovered < len(scene.Cells) {
		cell := &scene.Cells[hovered]
		if len(cell.Children) == 0 {
			hidden := bubble.CellHidden(scene, hovered)
			tone := cell.Tone
			if hidden {
				tone = bubble.MakeTone(bubble.RoleHidden, 0)
			}
			path := cellShape(cell, r.X, r.Y)
			p.FillPath(path, fadeColor(cellFill(&th, cell, tone, true), fade))
			if hidden {
				p.StrokePath(path, sz.HairlineW, fadeColor(tk.HairlineStrong, fade))
			} else {
				p.StrokePath(path, sz.HairlineW, fadeColor(tk.AccentBorder, fade))
			}
		}
	}
	// The crossfade dims the whole map toward the stage's face.
	if fade < 1 {
		bg := tk.Sunken
		bg.A = uint8(float32(bg.A) * (1 - max(fade, 0)))
		p.Fill(r, bg, 0)
	}
	// Compute label fills here; labels themselves paint later.
	for idx := range scene.Cells {
		cell := &scene.Cells[idx]
		if len(cell.Raw) < 3 {
			continue
		}
		tone := cell.Tone
		if bubble.CellHidden(scene, idx) {
			tone = bubble.MakeTone(bubble.RoleHidden, 0)
		}
		if len(cell.Children) > 0 {
			fills[idx] = cellWall(fadeColor(cellFill(&th, cell, tone, false), fade))
		} else {
			fills[idx] = fadeColor(cellFill(&th, cell, tone, idx == hovered), fade)
		}
	}
	// Labels paint largest first; a label that would collide is skipped.
	type labelAt struct {
		idx  int
		area float64
	}
	order := make([]labelAt, 0, len(scene.Cells))
	for idx := range scene.Cells {
		cell := &scene.Cells[idx]
		if cell.Label == nil {
			continue
		}
		order = append(order, labelAt{idx, bubble.Area(cell.Raw)})
	}
	sort.Slice(order, func(i, j int) bool { return order[i].area > order[j].area })
	var taken []ui.Rect
	for _, at := range order {
		cell := &scene.Cells[at.idx]
		// Measure in the hovered weight so the rect matches the paint.
		rect := cellLabelRect(p, r, cell, at.idx == hovered, tk)
		if rect.W <= 0 {
			continue
		}
		if rectsOverlap(rect, taken) {
			continue
		}
		taken = append(taken, rect)
		cellLabel(p, r, at.idx, cell, fills[at.idx], at.idx == hovered, fade, tk)
	}
}

// rectsOverlap reports a hit against any taken label rect.
func rectsOverlap(rect ui.Rect, taken []ui.Rect) bool {
	for _, tr := range taken {
		if rect.X < tr.X+tr.W+2 && rect.X+rect.W+2 > tr.X &&
			rect.Y < tr.Y+tr.H+2 && rect.Y+rect.H+2 > tr.Y {
			return true
		}
	}
	return false
}

// cellFill resolves a cell's fill, lifted only under the pointer.
func cellFill(th *bubble.Theme, cell *bubble.Cell, tone bubble.Tone, hovered bool) ui.Color {
	col := th.Fill(tone)
	lift := 0.0
	if hovered {
		lift = 0.05
	}
	return oklchColor(bubble.OKColor{
		L: math.Min(col.L+lift, 0.96),
		C: col.C,
		H: col.H,
	})
}

// cellWall darkens a fill one step toward the floor.
func cellWall(fill ui.Color) ui.Color {
	ok := oklchFromColor(fill)
	return oklchColor(bubble.OKColor{L: math.Max(ok.L*0.925, 0.04), C: ok.C, H: ok.H})
}

// cellPath builds a cell polygon's painter path.
func cellPath(poly bubble.Polygon, ox, oy float32) *ui.Path {
	path := &ui.Path{}
	for i, pt := range poly {
		x, y := ox+float32(pt.X), oy+float32(pt.Y)
		if i == 0 {
			path.MoveTo(x, y)
		} else {
			path.LineTo(x, y)
		}
	}
	return path.Close()
}

// labelInk picks a label's ink from its fill's lightness.
func labelInk(fill ui.Color, tk tokens.Theme) ui.Color {
	L := oklchFromColor(fill).L
	if L >= 0.55 {
		// pale fill: dark-anchor ink
		if tk.Dark {
			return tk.Sunken
		}
		return tk.Ink
	}
	// deep fill: light-anchor ink
	if tk.Dark {
		return tk.Ink
	}
	return tk.Sunken
}

func labelGeometry(p *ui.Painter, cell *bubble.Cell, fill ui.Color, tk tokens.Theme, hovered bool) labelBlock {
	spSize := float32(cell.Label.FontSize)
	nameInk := labelInk(fill, tk)
	nameSpan := ui.Span{Text: cell.Label.Name, Size: spSize, Color: nameInk}
	if hovered {
		nameSpan.Weight = 600
	}
	name := trimText(p, cell.Label.Name, nameSpan, float64(cell.Label.MaxWidth))
	if name == "" {
		return labelBlock{}
	}
	nameSpan.Text = name
	nw, nh := p.MeasureText(0, nameSpan)
	block := labelBlock{nameSpan: nameSpan, name: name, nameW: nw, nameH: nh, w: nw, h: nh}
	if cell.Label.Size != "" {
		sizeSize := float32(math.Max(float64(spSize-2), 9))
		sizeInk := fill.Mix(nameInk, 0.6)
		sizeSpan := ui.Span{Text: cell.Label.Size, Size: sizeSize, Color: sizeInk}
		sw, _ := p.MeasureText(0, sizeSpan)
		block.sizeSpan, block.sizeW, block.hasSize = sizeSpan, sw, true
		if sw > block.w {
			block.w = sw
		}
		block.h = nh + 2 + sizeSize
	}
	return block
}

// labelBlock is a cell label's measured block; labelGeometry measures
// it for both paint and collision.
type labelBlock struct {
	nameSpan ui.Span // trimmed, steady ink; draw adds nothing on top
	name     string
	nameW    float32
	nameH    float32
	sizeSpan ui.Span // valid when hasSize; unfaded ink (fading is paint-side)
	sizeW    float32
	hasSize  bool
	w, h     float32 // block bounds: the two lines' union box
}

// cellLabelRect returns the block's rect, anchored on the name.
func cellLabelRect(p *ui.Painter, r ui.Rect, cell *bubble.Cell, hovered bool, tk tokens.Theme) ui.Rect {
	b := labelGeometry(p, cell, tk.Muted, tk, hovered)
	if b.name == "" {
		return ui.Rect{}
	}
	cx, cy := r.X+float32(cell.Center.X), r.Y+float32(cell.Center.Y)
	return ui.Rect{X: cx - b.w/2, Y: cy - b.nameH/2, W: b.w, H: b.h}
}

func cellLabel(p *ui.Painter, r ui.Rect, idx int, cell *bubble.Cell, fill ui.Color, hovered bool, fade float32, tk tokens.Theme) {
	// The fill's fade carries the label; no second fade pass.
	b := labelGeometry(p, cell, fill, tk, hovered)
	if b.name == "" {
		return
	}
	nameInk := b.nameSpan.Color
	cx, cy := r.X+float32(cell.Center.X), r.Y+float32(cell.Center.Y)
	y := cy - b.nameH/2
	p.Text(cx-b.nameW/2, y, b.name, b.nameSpan.Size, nameInk)
	// The size line rides under the name, recessed but readable.
	if b.hasSize {
		p.Text(cx-b.sizeW/2, y+b.nameH+2, b.sizeSpan.Text, b.sizeSpan.Size, fadeColor(b.sizeSpan.Color, fade))
	}
}

// trimText clips a label to maxW with an ellipsis.
func trimText(p *ui.Painter, s string, span ui.Span, maxW float64) string {
	if maxW <= 0 {
		return ""
	}
	w, _ := p.MeasureText(0, span)
	if w <= float32(maxW) {
		return s
	}
	runes := []rune(s)
	for i := len(runes) - 1; i > 0; i-- {
		span.Text = string(runes[:i]) + "…"
		w, _ = p.MeasureText(0, span)
		if w <= float32(maxW) {
			return span.Text
		}
	}
	return ""
}

// Pure helpers for the panel's map-tree figures.

// familyIndex mirrors the scene's family slot for a path's root
// ancestor.
func familyIndex(root *git.DoctorMapNode, path string) (int, bool) {
	if root == nil || path == "" {
		return 0, false
	}
	// The top-level ancestor is the first path segment.
	seg := path
	if before, _, ok := strings.Cut(path, "/"); ok {
		seg = before
	}
	var dir *git.DoctorMapNode
	var file *git.DoctorMapFile
	for _, ch := range root.Children {
		if ch.Name == seg {
			dir = ch
			break
		}
	}
	if dir == nil && !strings.Contains(path, "/") {
		for _, f := range root.Files {
			if f.Name == seg || f.Path == seg {
				file = f
				break
			}
		}
	}
	if dir == nil && file == nil {
		return 0, false
	}
	// Replay the scene's root pass; ignored and folded entries take no slot.
	var standIn int
	kept := bubble.Condensed(bubble.EntriesOf(root), 0.004, 22, &standIn)
	slot := 0
	for _, item := range kept {
		if item.Ignored || item.Small {
			continue
		}
		if (dir != nil && item.Node == dir) || (file != nil && item.File == file) {
			return slot, true
		}
		slot++
	}
	// A folded ancestor has no slot.
	return 0, false
}

// familyColor maps a slot onto the theme's family colors.
func familyColor(tk tokens.Theme, slot int) ui.Color {
	switch slot % 5 {
	case 0:
		return tk.FamilyA
	case 1:
		return tk.FamilyB
	case 2:
		return tk.FamilyC
	case 3:
		return tk.FamilyD
	default:
		return tk.FamilyE
	}
}

// mapNodeAt walks the map to the focus folder, or nil.
func mapNodeAt(root *git.DoctorMapNode, focus string) *git.DoctorMapNode {
	if root == nil {
		return nil
	}
	node := root
	if focus == "" {
		return node
	}
	for seg := range strings.SplitSeq(focus, "/") {
		var next *git.DoctorMapNode
		for _, ch := range node.Children {
			if ch.Name == seg {
				next = ch
				break
			}
		}
		if next == nil {
			return nil
		}
		node = next
	}
	return node
}

// mapCountFiles counts the folder's real files recursively.
func mapCountFiles(n *git.DoctorMapNode) int {
	if n == nil {
		return 0
	}
	count := 0
	for _, f := range n.Files {
		if f.Name != git.DoctorMapFoldName {
			count++
		}
	}
	for _, ch := range n.Children {
		count += mapCountFiles(ch)
	}
	return count
}

// mapLargestFile returns the subtree's biggest real file.
func mapLargestFile(n *git.DoctorMapNode) *git.DoctorMapFile {
	if n == nil {
		return nil
	}
	var best *git.DoctorMapFile
	for _, f := range n.Files {
		if f.Name != git.DoctorMapFoldName {
			if best == nil || f.Size > best.Size {
				best = f
			}
		}
	}
	for _, ch := range n.Children {
		if sub := mapLargestFile(ch); sub != nil && (best == nil || sub.Size > best.Size) {
			best = sub
		}
	}
	return best
}

// hotShare returns the share of bytes at or above the hot floor.
func hotShare(root *git.DoctorMapNode) float32 {
	if root == nil || root.Bytes <= 0 {
		return 0
	}
	var hot int64
	var down func(n *git.DoctorMapNode)
	down = func(n *git.DoctorMapNode) {
		for _, f := range n.Files {
			if f.Name != git.DoctorMapFoldName && f.Size >= git.DoctorMapLimitBytes {
				hot += f.Size
			}
		}
		for _, ch := range n.Children {
			down(ch)
		}
	}
	down(root)
	return float32(hot) / float32(root.Bytes)
}

// hotShareText formats the share; zero stays a bare zero.
func hotShareText(share float32) string {
	if share <= 0 {
		return "0%"
	}
	return fmt.Sprintf("%.1f%%", float64(share)*100)
}

// oklchColor converts an OKLCH triple to sRGB.
func oklchColor(c bubble.OKColor) ui.Color {
	r, g, b := c.RGB()
	to8 := func(v float64) uint8 {
		return uint8(math.Round(v * 255))
	}
	return ui.RGB(to8(r), to8(g), to8(b))
}

// oklchFromColor converts an sRGB color to OKLCH.
func oklchFromColor(c ui.Color) bubble.OKColor {
	return bubble.OKColorFromRGB(c.R, c.G, c.B)
}
