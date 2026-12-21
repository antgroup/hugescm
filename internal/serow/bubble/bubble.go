// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package bubble implements the diagnostics map's bubble geometry: the
// squarified press-fit layout, tone resolution and scene building.
// Geometry is ported from basco/strata, the author's own terminal
// project; its GPU and I/O code is left out. Painting and the baked
// raster cache live in the app.
package bubble

import (
	"math"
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

// Area returns a polygon's winding-free area.
func Area(p Polygon) float64 { return polyArea(p) }

// Bounds returns a polygon's axis-aligned bounds.
func Bounds(p Polygon) Rect { return polyBounds(p) }
