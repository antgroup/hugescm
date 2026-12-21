// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package bubble

// layout.go implements the squarified press-fit layout and label sizing.

import (
	"math"

	"github.com/antgroup/hugescm/modules/strengthen"
)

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
