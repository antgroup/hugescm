// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package bubble

// scene.go builds the bubble scene: tones and themes, cells, entries,
// hit testing and the condensed family tree.

import (
	"fmt"
	"math"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"

	"github.com/antgroup/hugescm/internal/serow/git"
)

// ---- tone ----

// OKColor is an OKLCH color: lightness 0..1, chroma and hue.
type OKColor struct{ L, C, H float64 }

// RGB converts to sRGB gamma-encoded channels 0..1.
func (c OKColor) RGB() (float64, float64, float64) {
	radians := c.H * math.Pi / 180
	a := c.C * math.Cos(radians)
	b := c.C * math.Sin(radians)
	l_ := c.L + 0.3963377774*a + 0.2158037573*b
	m_ := c.L - 0.1055613458*a - 0.0638541728*b
	s_ := c.L - 0.0894841775*a - 1.2914855480*b
	l3 := l_ * l_ * l_
	m3 := m_ * m_ * m_
	s3 := s_ * s_ * s_
	encode := func(linear float64) float64 {
		v := math.Min(math.Max(linear, 0), 1)
		if v <= 0.0031308 {
			return 12.92 * v
		}
		return 1.055*math.Pow(v, 1/2.4) - 0.055
	}
	return encode(4.0767416621*l3 - 3.3077115913*m3 + 0.2309699292*s3),
		encode(-1.2684380046*l3 + 2.6097574011*m3 - 0.3413193965*s3),
		encode(-0.0041960863*l3 - 0.7034186147*m3 + 1.7076147010*s3)
}

// Style converts the color to mygo's sRGB color.
func (c OKColor) Style() s.Color {
	r, g, b := c.RGB()
	to8 := func(v float64) uint8 { return uint8(math.Round(v * 255)) }
	return s.RGB(to8(r), to8(g), to8(b))
}

// OKColorFromStyle converts a mygo sRGB color to OKLCH.
func OKColorFromStyle(c s.Color) OKColor {
	return OKColorFromRGB(c.R, c.G, c.B)
}

// OKColorFromRGB converts gamma-encoded sRGB channels to OKLCH.
func OKColorFromRGB(r, g, b uint8) OKColor {
	lin := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	lr, lg, lb := lin(r), lin(g), lin(b)
	l := 0.4122214708*lr + 0.5363325363*lg + 0.0514459929*lb
	m := 0.2119034982*lr + 0.6806995451*lg + 0.1073969566*lb
	s := 0.0883024619*lr + 0.2817188376*lg + 0.6299787005*lb
	l_, m_, s_ := math.Cbrt(l), math.Cbrt(m), math.Cbrt(s)
	L := 0.2104542553*l_ + 0.7936177850*m_ - 0.0040720468*s_
	a := 1.9779984951*l_ - 2.4285922050*m_ + 0.4505937099*s_
	bb := 0.0259040371*l_ + 0.7827717662*m_ - 0.8086757660*s_
	h := math.Atan2(bb, a) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return OKColor{L: L, C: math.Sqrt(a*a + bb*bb), H: h}
}

// ToneRole names the theme voice a mark speaks.
type ToneRole uint8

const (
	RoleFamily ToneRole = iota // one of the theme's family slots
	RoleHidden                 // ignored / vcs-hidden, the muted voice
	RoleSmall                  // folded leftovers, the faint voice
)

// Tone is a mark's color slot plus a small shift.
type Tone struct {
	Role      ToneRole
	Family    int // index into Theme.Families, wrapped by the theme
	Lightness float64
	HueShift  float64
	Chroma    float64 // multiplier on colourfulness; below 1 for marks that recede
}

// MakeTone mints an unshifted tone; chroma starts at 1.
func MakeTone(role ToneRole, family int) Tone {
	return Tone{Role: role, Family: family, Chroma: 1}
}

// shifted nudges a tone.
func (t Tone) shifted(lightness, hue, chroma float64) Tone {
	return Tone{Role: t.Role, Family: t.Family, Lightness: t.Lightness + lightness,
		HueShift: t.HueShift + hue, Chroma: t.Chroma * chroma}
}

// Theme is the map's theme side.
type Theme struct {
	Families []OKColor // familyA..familyE; tails wrap
	Hidden   OKColor   // ignored/hidden voice
	Small    OKColor   // folded-leftovers voice
}

// Fill resolves a tone against the theme.
func (t *Theme) Fill(mark Tone) OKColor {
	var base OKColor
	switch mark.Role {
	case RoleFamily:
		base = t.Families[mark.Family%len(t.Families)]
	case RoleHidden:
		base = t.Hidden
	default:
		base = t.Small
	}
	return OKColor{
		L: math.Min(math.Max(base.L+mark.Lightness, 0.08), 0.96),
		H: base.H + mark.HueShift,
		C: base.C * mark.Chroma,
	}
}

// ---- scene ----

// MarkLabel is a name and size prepared for one mark.
type MarkLabel struct {
	Name     string
	Size     string
	FontSize float64
	MaxWidth float64
}

// Cell is one bubble in the bubble view.
type Cell struct {
	Node     *git.DiagnosticMapNode // dir backing this cell
	File     *git.DiagnosticMapFile // file backing this cell
	Small    bool                   // folded bucket of leftovers
	Path     string                 // worktree-relative, what the UI opens or zooms on
	Name     string
	Bytes    int64
	Key      string
	Level    int
	Parent   int // -1 for top level
	Children []int
	Raw      Polygon // the exact cell; hit tests run against this
	Center   Point
	Tone     Tone
	Label    *MarkLabel
	Ignored  bool // matched an ignore rule
}

// Scene is one folder's bubble view at one size.
type Scene struct {
	Cells []Cell
	Top   []int
	size  Rect
}

// Hit walks the containment chain under p, outermost cell first.
func (s *Scene) Hit(p Point) []int {
	var first = -1
	for _, index := range s.Top {
		if polyContains(s.Cells[index].Raw, p) {
			first = index
			break
		}
	}
	if first < 0 {
		return nil
	}
	chain := []int{first}
	for {
		next := -1
		for _, child := range s.Cells[chain[len(chain)-1]].Children {
			if polyContains(s.Cells[child].Raw, p) {
				next = child
				break
			}
		}
		if next < 0 {
			return chain
		}
		chain = append(chain, next)
	}
}

// DeepestCell returns the deepest cell standing for path.
func (s *Scene) DeepestCell(path string) int {
	best := -1
	for index := range s.Cells {
		cell := &s.Cells[index]
		if path != "" && cell.Path != path && !strings.HasPrefix(cell.Path, path+"/") {
			continue
		}
		if best < 0 || cell.Level > s.Cells[best].Level {
			best = index
		}
	}
	return best
}

// style is the per-level gap/wall/corner dress of a bubble.
type style struct {
	gap    float64
	wall   float64
	corner float64
}

// styles dresses levels 1, 2 and 3.
var styles = []style{
	{gap: 11, wall: 4.5, corner: 30},
	{gap: 4.6, wall: 2.2, corner: 13},
	{gap: 1.8, wall: 0, corner: 5},
}

// InnerShifts is the lightness walk a parent hands its inner cells.
var InnerShifts = [][]float64{
	{0.0, -0.045, 0.040, -0.022, 0.060, -0.062, 0.024, -0.036},
	{0.0, -0.016, 0.016, -0.008, 0.024, -0.024},
}

// Entry is one drawable child of a folder.
type Entry struct {
	Path    string
	Name    string
	Bytes   int64
	Node    *git.DiagnosticMapNode // dir, or nil
	File    *git.DiagnosticMapFile // direct file, or nil
	Small   bool                   // folded bucket (StandIn identity)
	Ignored bool
	StandIn int // the folded bucket's identity from the shared counter
}

// EntriesOf gathers a node's drawable children.
func EntriesOf(node *git.DiagnosticMapNode) []Entry {
	if node == nil {
		return nil
	}
	out := make([]Entry, 0, len(node.Children)+len(node.Files))
	for _, kid := range node.Children {
		out = append(out, Entry{
			Path: kid.Path, Name: kid.Name, Bytes: kid.Bytes,
			Node: kid, Ignored: kid.Ignored,
		})
	}
	for _, f := range node.Files {
		out = append(out, Entry{
			Path: f.Path, Name: f.Name, Bytes: f.Size,
			File: f, Ignored: f.Ignored,
		})
	}
	return out
}

// Condensed keeps drawable entries and folds the rest.
func Condensed(items []Entry, minimumShare float64, limit int, standIn *int) []Entry {
	total := 0.0
	for _, item := range items {
		total += float64(item.Bytes)
	}
	if !(total > 0) {
		return nil
	}
	sortedItems := append([]Entry{}, items...)
	sort.SliceStable(sortedItems, func(i, j int) bool { return sortedItems[i].Bytes > sortedItems[j].Bytes })
	var kept, special, folded []Entry
	for _, item := range sortedItems {
		switch {
		case item.Ignored:
			special = append(special, item)
		case item.Small:
			folded = append(folded, item)
		default:
			// two floors decide who stands alone: an absolute byte floor
			// and a relative share floor; folding never loses bytes.
			if len(kept) < limit && (item.Bytes >= git.DiagnosticMapLimitBytes ||
				float64(item.Bytes)/total >= minimumShare) {
				kept = append(kept, item)
			} else {
				folded = append(folded, item)
			}
		}
	}
	if len(kept) == 0 && len(folded) > 0 {
		// Every entry sits below both floors: rescue the largest so a
		// pure-source folder lays out instead of collapsing to one "…"
		// (the biggest item keeps its cell; the rest ride the bucket).
		big := folded[0]
		folded = folded[1:]
		kept = append(kept, big)
	}
	if len(folded) == 1 && folded[0].Small {
		kept = append(kept, folded[0])
	} else if len(folded) > 0 {
		*standIn--
		size := int64(0)
		for _, item := range folded {
			size += item.Bytes
		}
		kept = append(kept, Entry{Path: "", Name: "…", Bytes: size, Small: true, StandIn: *standIn})
	}
	return append(kept, special...)
}

// keyOf builds a stable key for one cell under one parent.
// Strata's catalog.keyOf does the same against its own ids.
func keyOf(item Entry, parentKey string) string {
	if item.Path != "" {
		if parentKey == "" {
			return item.Path
		}
		return parentKey + "/" + item.Path
	}
	return fmt.Sprintf("%s#%d", parentKey, item.StandIn)
}

// BuildScene lays the bubble view for one folder at one size.
func BuildScene(node *git.DiagnosticMapNode, focusPath string, size Rect) *Scene {
	scene := &Scene{size: size}
	if size.W <= 80 || size.H <= 80 || node == nil {
		return scene
	}
	standIn := -100 // scenes.go:141
	focus := Focus(node, focusPath)
	region := roundedRectPoly(Rect{X: 1, Y: 1, W: size.W - 2, H: size.H - 2}, 30, 8)
	topItems := Condensed(EntriesOf(focus), 0.004, 22, &standIn)
	sizes := make([]float64, len(topItems))
	for i, item := range topItems {
		sizes[i] = float64(item.Bytes)
	}
	polygons := ordered(sizes, region)
	family := 0
	for i, raw := range polygons {
		if i >= len(topItems) || len(raw) < 3 {
			continue
		}
		item := topItems[i]
		cell := addSceneCell(scene, item, keyOf(item, ""), 1, -1, raw, topTone(item, &family))
		if cell < 0 {
			continue
		}
		scene.Top = append(scene.Top, cell)
		if item.Node != nil {
			subdivideScene(scene, cell, 2, &standIn)
		}
	}
	return scene
}

// topTone picks one top-level cell's tone family.
func topTone(item Entry, family *int) Tone {
	switch {
	case item.Ignored:
		return MakeTone(RoleHidden, 0) // hidden voice
	case item.Small:
		return MakeTone(RoleSmall, 0) // the folded "…", UI maps to faint
	default:
		t := MakeTone(RoleFamily, *family) // scenes.go:166-167
		*family++
		return t
	}
}

// addSceneCell shapes one cell and appends it to the scene, linking it to
// its parent; it returns the cell index or -1 when the shape is too small.
func addSceneCell(scene *Scene, item Entry, key string, level, parentIdx int, raw Polygon, mark Tone) int {
	style := styles[level-1]
	shape := softenPoly(polyInset(raw, style.gap/2), style.corner, 3)
	if len(shape) < 3 || polyArea(shape) <= 6 {
		return -1
	}
	center := polyCentroid(shape)
	cell := Cell{Node: item.Node, File: item.File, Small: item.Small,
		Path: item.Path, Name: item.Name, Bytes: item.Bytes,
		Key: key, Level: level, Parent: parentIdx, Raw: raw,
		Center: center, Tone: mark, Ignored: item.Ignored}
	cell.Label = fitLabel(item.Name, item.Bytes, shape, center, level,
		labelSizes(level, polyArea(shape)))
	scene.Cells = append(scene.Cells, cell)
	index := len(scene.Cells) - 1
	if parentIdx >= 0 {
		scene.Cells[parentIdx].Children = append(scene.Cells[parentIdx].Children, index)
	}
	return index
}

// subdivideScene lays one folder's children as bubbles inside its own
// cell. Big-enough folders only; the press-fit room comes from insetting
// the parent by the gap plus its own wall thickness.
func subdivideScene(scene *Scene, parentIndex, level int, standIn *int) {
	parent := scene.Cells[parentIndex]
	style := styles[level-2]
	room := softenPoly(polyInset(parent.Raw, style.gap/2+style.wall), style.corner*0.8, 3)
	minArea := 4200.0
	if level == 2 {
		minArea = 7000
	}
	if len(room) < 3 || polyArea(room) <= minArea {
		return
	}
	minShare, limit := 0.045, 9
	if level == 2 {
		minShare, limit = 0.02, 16
	}
	kids := Condensed(EntriesOf(parent.Node), minShare, limit, standIn)
	if len(kids) <= 1 {
		return
	}
	shifts := InnerShifts[level-2]
	sizes := make([]float64, len(kids))
	for i, kid := range kids {
		sizes[i] = float64(kid.Bytes)
	}
	polygons := ordered(sizes, room)
	for index, raw := range polygons {
		if len(raw) < 3 || index >= len(kids) {
			continue
		}
		kid := kids[index]
		mark := kidTone(parent.Tone, kid, level, index, shifts)
		if cell := addSceneCell(scene, kid, keyOf(kid, parent.Key), level, parentIndex, raw, mark); cell >= 0 && level == 2 && kid.Node != nil {
			subdivideScene(scene, cell, 3, standIn) // third level: labels only, the size line is dropped
		}
	}
}

// kidTone picks one child bubble's tone off its parent's.
func kidTone(parent Tone, kid Entry, level, index int, shifts []float64) Tone {
	if kid.Small {
		return parent.shifted(-0.05, 0, 0.8) // scenes.go:200-201
	}
	hue := 0.0
	if level == 2 {
		hue = float64(index%3-1) * 4
	}
	return parent.shifted(shifts[index%len(shifts)], hue, 1)
}

// Focus walks to the folder the focus path names.
func Focus(root *git.DiagnosticMapNode, focusPath string) *git.DiagnosticMapNode {
	if root == nil || focusPath == "" || root.Path == focusPath {
		return root
	}
	for _, kid := range root.Children {
		if hit := Focus(kid, focusPath); hit != nil {
			return hit
		}
	}
	return nil
}

// CellPolygon is the paint-side dress every cell wears: inset by the
// level's gap/2, softened with 3 Chaikin passes at the style's corner cap
// (the rasterizer wants the polygon itself; the painter wraps it).
func CellPolygon(cell *Cell) Polygon {
	style := styles[min(cell.Level, len(styles))-1]
	return softenPoly(polyInset(cell.Raw, style.gap/2), style.corner, 3)
}

// CellHidden reports whether a cell speaks the hidden voice — it or any
// ancestor matched an ignore rule.
func CellHidden(scene *Scene, idx int) bool {
	for i := idx; i >= 0; i = scene.Cells[i].Parent {
		cell := &scene.Cells[i]
		if cell.Ignored {
			return true
		}
		if cell.File != nil && cell.File.Ignored {
			return true
		}
		if cell.Node != nil && cell.Node.Ignored {
			return true
		}
	}
	return false
}
