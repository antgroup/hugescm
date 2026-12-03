// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package bubble implements the doctor map's bubble geometry: the
// squarified press-fit layout, tone resolution and scene building.
// Geometry is ported from basco/strata; its GPU and I/O code is left out.
// Painting and the baked raster cache live in the app.
package bubble

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/antgroup/hugescm/internal/crane/git"
	"github.com/antgroup/hugescm/modules/strengthen"
)

// ---------------------------------------------------------------------------
// primitives — geometry.go:5-19

// Point is a point.
type Point struct{ X, Y float64 }

// Rect is a pixel rectangle.
type Rect struct{ X, Y, W, H float64 }

func (r Rect) MinX() float64 { return r.X }
func (r Rect) MinY() float64 { return r.Y }
func (r Rect) MaxX() float64 { return r.X + r.W }
func (r Rect) MaxY() float64 { return r.Y + r.H }
func (r Rect) MidX() float64 { return r.X + r.W/2 }
func (r Rect) MidY() float64 { return r.Y + r.H/2 }

// Polygon is a convex polygon as a corner list.
type Polygon []Point

// signedArea is the shoelace sum over 2; sign encodes winding.
func signedArea(p Polygon) float64 {
	sum := 0.0
	for i := range p {
		a, b := p[i], p[(i+1)%len(p)]
		sum += a.X*b.Y - b.X*a.Y
	}
	return sum / 2
}

// polyArea is the winding-free corner area.
func polyArea(p Polygon) float64 { return math.Abs(signedArea(p)) }

// polyCentroid is the corner-weighted centroid.
func polyCentroid(p Polygon) Point {
	var x, y, k float64
	for i := range p {
		a, b := p[i], p[(i+1)%len(p)]
		cross := a.X*b.Y - b.X*a.Y
		x += (a.X + b.X) * cross
		y += (a.Y + b.Y) * cross
		k += cross * 3
	}
	if math.Abs(k) <= 1e-12 {
		if len(p) == 0 {
			return Point{}
		}
		for i := range p {
			x += p[i].X
			y += p[i].Y
		}
		return Point{X: x / float64(len(p)), Y: y / float64(len(p))}
	}
	return Point{X: x / k, Y: y / k}
}

// polyBounds is the corner bounding box.
func polyBounds(p Polygon) Rect {
	if len(p) == 0 {
		return Rect{}
	}
	minX, maxX, minY, maxY := p[0].X, p[0].X, p[0].Y, p[0].Y
	for _, q := range p[1:] {
		minX = math.Min(minX, q.X)
		maxX = math.Max(maxX, q.X)
		minY = math.Min(minY, q.Y)
		maxY = math.Max(maxY, q.Y)
	}
	return Rect{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}
}

// polyContains reports whether a point lies inside a convex polygon.
func polyContains(p Polygon, point Point) bool {
	if len(p) < 3 {
		return false
	}
	sign := 0.0
	for i := range p {
		a, b := p[i], p[(i+1)%len(p)]
		cross := (b.X-a.X)*(point.Y-a.Y) - (b.Y-a.Y)*(point.X-a.X)
		if math.Abs(cross) < 1e-9 {
			continue
		}
		if sign != 0 && (cross > 0) != (sign > 0) {
			return false
		}
		sign = cross
	}
	return true
}

// polyClip returns the part of p where nx·x + ny·y ≤ c.
func polyClip(p Polygon, nx, ny, c float64) Polygon {
	if len(p) < 3 {
		return nil
	}
	var out Polygon
	previous := p[len(p)-1]
	previousSide := nx*previous.X + ny*previous.Y - c
	for _, current := range p {
		side := nx*current.X + ny*current.Y - c
		if (side <= 0) != (previousSide <= 0) {
			t := previousSide / (previousSide - side)
			out = append(out,
				Point{previous.X + (current.X-previous.X)*t, previous.Y + (current.Y-previous.Y)*t})
		}
		if side <= 0 {
			out = append(out, current)
		}
		previous = current
		previousSide = side
	}
	if len(out) < 3 {
		return nil
	}
	return out
}

// polyClipInset clips subject to the inset convex clip.
func polyClipInset(subject, cl Polygon, inset float64) Polygon {
	if len(cl) < 3 {
		return nil
	}
	orientation := 1.0
	if signedArea(cl) < 0 {
		orientation = -1.0
	}
	result := subject
	for i := range cl {
		if len(result) < 3 {
			break
		}
		a, b := cl[i], cl[(i+1)%len(cl)]
		dx, dy := b.X-a.X, b.Y-a.Y
		length := math.Sqrt(dx*dx + dy*dy)
		if length < 1e-9 {
			continue
		}
		nx, ny := dy/length*orientation, -dx/length*orientation
		result = polyClip(result, nx, ny, nx*a.X+ny*a.Y-inset)
	}
	if len(result) < 3 {
		return nil
	}
	return result
}

// polyInset shrinks a convex polygon by a distance on every side.
func polyInset(p Polygon, distance float64) Polygon {
	return polyClipInset(p, p, distance)
}

// roundedRectPoly builds a rounded rectangle as a polygon.
func roundedRectPoly(r Rect, radius float64, steps int) Polygon {
	if steps < 1 {
		steps = 1
	}
	rad := math.Min(radius, math.Min(r.W, r.H)/2)
	corners := []struct{ cx, cy, start float64 }{
		{r.MaxX() - rad, r.MinY() + rad, -math.Pi / 2},
		{r.MaxX() - rad, r.MaxY() - rad, 0},
		{r.MinX() + rad, r.MaxY() - rad, math.Pi / 2},
		{r.MinX() + rad, r.MinY() + rad, math.Pi},
	}
	var points Polygon
	for _, c := range corners {
		for step := 0; step <= steps; step++ {
			angle := c.start + math.Pi/2*float64(step)/float64(steps)
			points = append(points, Point{c.cx + rad*math.Cos(angle), c.cy + rad*math.Sin(angle)})
		}
	}
	return points
}

// softenPoly rounds corners via Chaikin cutting.
func softenPoly(p Polygon, capPx float64, passes int) Polygon {
	current := p
	limit := capPx
	if passes < 1 {
		passes = 1
	}
	for pass := 0; pass < passes && len(current) >= 3; pass++ {
		next := make(Polygon, 0, len(current)*2)
		for i := range current {
			a, b := current[i], current[(i+1)%len(current)]
			dx, dy := b.X-a.X, b.Y-a.Y
			length := math.Sqrt(dx*dx + dy*dy)
			if length < 0.5 {
				next = append(next, Point{(a.X + b.X) / 2, (a.Y + b.Y) / 2})
				continue
			}
			cut := math.Min(length*0.25, limit) / length
			next = append(next, Point{a.X + dx*cut, a.Y + dy*cut}, Point{b.X - dx*cut, b.Y - dy*cut})
		}
		current = next
		limit /= 2
	}
	return current
}

// horizontalSpan returns the y line's crossing of a convex polygon.
func horizontalSpan(p Polygon, y float64) (lo, hi float64, ok bool) {
	lo, hi = math.Inf(1), math.Inf(-1)
	for i := range p {
		a, b := p[i], p[(i+1)%len(p)]
		if (a.Y <= y) == (b.Y <= y) {
			continue
		}
		x := a.X + (b.X-a.X)*(y-a.Y)/(b.Y-a.Y)
		lo = math.Min(lo, x)
		hi = math.Max(hi, x)
	}
	return lo, hi, lo <= hi
}

// verticalSpan returns the x line's crossing of a convex polygon.
func verticalSpan(p Polygon, x float64) (lo, hi float64, ok bool) {
	swapped := make(Polygon, len(p))
	for i, q := range p {
		swapped[i] = Point{X: q.Y, Y: q.X}
	}
	return horizontalSpan(swapped, x)
}

// sum sums sizes.
func sum(values []float64) float64 {
	total := 0.0
	for _, v := range values {
		total += v
	}
	return total
}

// ---------------------------------------------------------------------------
// pixel squarify — squarify.go:8-86

// squarify fills a rect with near-square cells for values.
func squarify(values []float64, r Rect) []Rect {
	total := 0.0
	for _, v := range values {
		total += v
	}
	if !(total > 0) || r.W <= 0 || r.H <= 0 {
		out := make([]Rect, len(values))
		for i := range out {
			out[i] = Rect{X: r.X, Y: r.Y, W: 0, H: 0}
		}
		return out
	}
	scale := r.W * r.H / total
	areas := make([]float64, len(values))
	for i, v := range values {
		areas[i] = math.Max(v*scale, 1e-9)
	}

	result := make([]Rect, len(values))
	remaining := r
	var row []int
	rowArea := 0.0
	flush := func() {
		if len(row) == 0 {
			return
		}
		horizontal := remaining.W >= remaining.H
		side := remaining.H
		if !horizontal {
			side = remaining.W
		}
		thickness := rowArea / side
		offset := 0.0
		for _, index := range row {
			length := areas[index] / thickness
			if horizontal {
				result[index] = Rect{X: remaining.MinX(), Y: remaining.MinY() + offset, W: thickness, H: length}
			} else {
				result[index] = Rect{X: remaining.MinX() + offset, Y: remaining.MinY(), W: length, H: thickness}
			}
			offset += length
		}
		if horizontal {
			remaining = Rect{X: remaining.MinX() + thickness, Y: remaining.MinY(),
				W: math.Max(0, remaining.W-thickness), H: remaining.H}
		} else {
			remaining = Rect{X: remaining.MinX(), Y: remaining.MinY() + thickness,
				W: remaining.W, H: math.Max(0, remaining.H-thickness)}
		}
		row = row[:0]
		rowArea = 0
	}
	worst := func(indices []int, sum, side float64) float64 {
		if len(indices) == 0 || sum <= 0 {
			return math.Inf(1)
		}
		thickness := sum / side
		ratio := 0.0
		for _, index := range indices {
			length := areas[index] / thickness
			ratio = math.Max(ratio, math.Max(length/thickness, thickness/length))
		}
		return ratio
	}

	for index := range areas {
		side := math.Min(remaining.W, remaining.H)
		withIndex := append(append([]int{}, row...), index)
		if len(row) > 0 && worst(withIndex, rowArea+areas[index], side) > worst(row, rowArea, side) {
			flush()
		}
		row = append(row, index)
		rowArea += areas[index]
	}
	flush()
	return result
}

// ---------------------------------------------------------------------------
// the power diagram press-fit — squarify.go:88-183

// powerCells computes the power diagram of weighted sites.
func powerCells(sites []Point, weights []float64, region Polygon) []Polygon {
	cells := make([]Polygon, len(sites))
	for i := range sites {
		cell := region
		sx, sy := sites[i].X, sites[i].Y
		own := sx*sx + sy*sy - weights[i]
		for j := range sites {
			if j == i || len(cell) < 3 {
				continue
			}
			tx, ty := sites[j].X, sites[j].Y
			cell = polyClip(cell, tx-sx, ty-sy, (tx*tx+ty*ty-weights[j]-own)/2)
		}
		cells[i] = cell
	}
	return cells
}

// press-fit constants
const (
	tolerance         = 0.01   // stop under 1% area error
	maximumIterations = 240    // refinement ceiling
	minimumShare      = 0.0015 // 0.15% sliver still gets a cell
)

// ordered lays one press-fit cell per size, in reading order.
func ordered(sizes []float64, region Polygon) []Polygon {
	count := len(sizes)
	regionArea := polyArea(region)
	if count == 0 || regionArea <= 0 {
		out := make([]Polygon, count)
		return out
	}
	if count == 1 {
		return []Polygon{region}
	}

	total := math.Max(sum(sizes), math.SmallestNonzeroFloat64)
	shares := make([]float64, count)
	shareSum := 0.0
	for i, s := range sizes {
		shares[i] = math.Max(s/total, minimumShare)
		shareSum += shares[i]
	}
	for i := range shares {
		shares[i] /= shareSum
	}
	targets := make([]float64, count)
	for i := range targets {
		targets[i] = shares[i] * regionArea
	}

	box := polyBounds(region)
	middle := polyCentroid(region)
	rects := squarify(shares, box)
	sites := make([]Point, count)
	for i := range sites {
		point := Point{rects[i].MidX(), rects[i].MidY()}
		for steps := 0; !polyContains(region, point) && steps < 24; steps++ {
			point = Point{point.X + (middle.X-point.X)*0.15, point.Y + (middle.Y-point.Y)*0.15}
		}
		sites[i] = point
	}
	weights := make([]float64, count)
	for i := range weights {
		weights[i] = targets[i] / math.Pi
	}

	var best []Polygon
	bestError := math.Inf(1)
	areas := make([]float64, count)
	for range maximumIterations {
		cells := powerCells(sites, weights, region)
		worst := 0.0
		for i := range count {
			areas[i] = polyArea(cells[i])
			if targets[i] > 0 {
				worst = math.Max(worst, math.Abs(areas[i]-targets[i])/targets[i])
			}
		}
		if worst < bestError {
			bestError = worst
			best = cells
		}
		if worst < tolerance {
			break
		}
		for i := range count {
			if areas[i] > 0 {
				sites[i] = polyCentroid(cells[i])
			}
			weights[i] += (targets[i] - areas[i]) / math.Pi * 0.9
		}
	}
	return best
}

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
	Node     *git.DoctorMapNode // dir backing this cell
	File     *git.DoctorMapFile // file backing this cell
	Small    bool               // folded bucket of leftovers
	Path     string             // worktree-relative, what the UI opens or zooms on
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
	Node    *git.DoctorMapNode // dir, or nil
	File    *git.DoctorMapFile // direct file, or nil
	Small   bool               // folded bucket (StandIn identity)
	Ignored bool
	StandIn int // the folded bucket's identity from the shared counter
}

// EntriesOf gathers a node's drawable children.
func EntriesOf(node *git.DoctorMapNode) []Entry {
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
			if len(kept) < limit && (item.Bytes >= git.DoctorMapLimitBytes ||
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

// fitLabel prepares a cell's label from its area and clear box.
// untrimmed name, and judges the width itself.
func fitLabel(name string, byteSize int64, shape Polygon, center Point, level int, sizes []float64) *MarkLabel {
	if len(shape) < 3 {
		return nil
	}
	acrossLo, acrossHi, aOk := horizontalSpan(shape, center.Y)
	downLo, downHi, dOk := verticalSpan(shape, center.X)
	if !aOk || !dOk {
		return nil
	}
	width := math.Min(center.X-acrossLo, acrossHi-center.X) * 2
	if level == 1 {
		width -= 24
	} else {
		width -= 12
	}
	height := math.Min(center.Y-downLo, downHi-center.Y) * 2
	nameSize := 0.0
	for _, s := range sizes { // largest-first
		if height >= s+8 {
			nameSize = s
			break
		}
	}
	if width < 26 || nameSize == 0 {
		return nil
	}
	out := &MarkLabel{Name: name, FontSize: nameSize, MaxWidth: width}
	if level < 3 && height >= nameSize*2+14 {
		// the size line uses the app's one size formatter
		out.Size = strengthen.FormatSize(byteSize)
	}
	return out
}

// labelSizes is the per-level font-size ladder, capped by area.
func labelSizes(level int, area float64) []float64 {
	switch level {
	case 1:
		if area > 46000 {
			return []float64{15}
		}
		return []float64{13, 11.5, 10.5}
	case 2:
		return []float64{11.5, 10.5}
	default:
		return []float64{10}
	}
}

// BuildScene lays the bubble view for one folder at one size.
func BuildScene(node *git.DoctorMapNode, focusPath string, size Rect) *Scene {
	scene := &Scene{size: size}
	if size.W <= 80 || size.H <= 80 || node == nil {
		return scene
	}
	standIn := -100 // scenes.go:141
	focus := Focus(node, focusPath)

	addCell := func(item Entry, key string, level, parentIdx int, raw Polygon, mark Tone) int {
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

	// subdivide lays one folder's children as bubbles inside its own cell
	//. Big-enough folders only; the press-fit room comes from
	// insetting the parent by the gap plus its own wall thickness.
	var subdivide func(parentIndex, level int)
	subdivide = func(parentIndex, level int) {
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
		kids := Condensed(EntriesOf(parent.Node), minShare, limit, &standIn)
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
			var mark Tone
			if kid.Small {
				mark = parent.Tone.shifted(-0.05, 0, 0.8) // scenes.go:200-201
			} else {
				hue := 0.0
				if level == 2 {
					hue = float64(index%3-1) * 4
				}
				mark = parent.Tone.shifted(shifts[index%len(shifts)], hue, 1)
			}
			if cell := addCell(kid, keyOf(kid, parent.Key), level, parentIndex, raw, mark); cell >= 0 && level == 2 && kid.Node != nil {
				subdivide(cell, 3) // third level: labels only, the size line is dropped
			}
		}
	}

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
		var mark Tone
		switch {
		case item.Ignored:
			mark = MakeTone(RoleHidden, 0) // hidden voice
		case item.Small:
			mark = MakeTone(RoleSmall, 0) // the folded "…", UI maps to faint
		default:
			mark = MakeTone(RoleFamily, family) // scenes.go:166-167
			family++
		}
		cell := addCell(item, keyOf(item, ""), 1, -1, raw, mark)
		if cell < 0 {
			continue
		}
		scene.Top = append(scene.Top, cell)
		if item.Node != nil {
			subdivide(cell, 2)
		}
	}
	return scene
}

// Focus walks to the folder the focus path names.
func Focus(root *git.DoctorMapNode, focusPath string) *git.DoctorMapNode {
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

// Area returns a polygon's winding-free area.
func Area(p Polygon) float64 { return polyArea(p) }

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

// Bounds returns a polygon's axis-aligned bounds.
func Bounds(p Polygon) Rect { return polyBounds(p) }
