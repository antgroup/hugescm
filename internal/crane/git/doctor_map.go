// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package git

import (
	"bufio"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
)

// ---- the bubble map's data face ----

// DoctorMapNodeCap is the map's entry budget; a var so tests can lower
// it.
var DoctorMapNodeCap = 50_000

// DoctorMapFoldName is the fold placeholder.
const DoctorMapFoldName = "…"

// DoctorObjectTree aggregates the backends' (path,size) rows into the
// map tree.
func DoctorObjectTree(rows []DoctorBlob) *DoctorMapNode {
	if len(rows) == 0 {
		return nil
	}
	// Sort first so the dedupe keeps the largest row per path.
	DoctorSortBlobs(rows)
	seenPath := map[string]bool{}
	root := &DoctorObjectGroup{dirs: map[string]*DoctorObjectGroup{}, files: map[string]int64{}}
	for _, r := range rows {
		if r.Path == "" || seenPath[r.Path] {
			continue
		}
		seenPath[r.Path] = true
		parts := strings.Split(r.Path, "/")
		g := root
		// A segment filed as a blob becomes the directory its deeper row needs.
		for _, seg := range parts[:len(parts)-1] {
			sub, ok := g.dirs[seg]
			if !ok {
				sub = &DoctorObjectGroup{dirs: map[string]*DoctorObjectGroup{}, files: map[string]int64{}}
				g.dirs[seg] = sub
				delete(g.files, seg)
			}
			g = sub
		}
		tail := parts[len(parts)-1]
		if _, isDir := g.dirs[tail]; isDir {
			continue // a tree already owns this name; the blob row loses
		}
		g.files[tail] = r.Size
	}
	b := &DoctorObjectBuilder{cap: DoctorMapNodeCap}
	node, _ := b.build(root, "", "")
	return node
}

// DoctorObjectGroup is one directory of the bucketing pass.
type DoctorObjectGroup struct {
	dirs  map[string]*DoctorObjectGroup
	files map[string]int64
}

// total folds the group's byte mass.
func (g *DoctorObjectGroup) total() int64 {
	sum := int64(0)
	for _, s := range g.files {
		sum += s
	}
	for _, sub := range g.dirs {
		sum += sub.total()
	}
	return sum
}

// DoctorObjectBuilder carries one assembly's budget state.
type DoctorObjectBuilder struct {
	cap     int
	used    int  // entries placed; folds spend no budget
	discard bool // budget blown: keep summing Bytes, stop building nodes
}

// build assembles one group into its map node, folding past the budget.
func (b *DoctorObjectBuilder) build(g *DoctorObjectGroup, name, path string) (*DoctorMapNode, int64) {
	if b.discard {
		return nil, g.total() // totals still travel; no nodes fold shut
	}
	dirs := make([]string, 0, len(g.dirs))
	for n := range g.dirs {
		dirs = append(dirs, n)
	}
	sort.Slice(dirs, func(i, j int) bool {
		bi, bj := g.dirs[dirs[i]].total(), g.dirs[dirs[j]].total()
		if bi != bj {
			return bi > bj
		}
		return dirs[i] < dirs[j]
	})
	files := make([]DoctorBlob, 0, len(g.files))
	for n, s := range g.files {
		files = append(files, DoctorBlob{Path: n, Size: s})
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].Size != files[j].Size {
			return files[i].Size > files[j].Size
		}
		return files[i].Path < files[j].Path
	})

	var node *DoctorMapNode
	if !b.discard {
		node = &DoctorMapNode{Name: name, Path: path}
	}
	var total int64
	var foldedDirs, foldedFiles int64
	var foldDirs, foldFiles bool

	for _, n := range dirs {
		sub := g.dirs[n]
		childPath := path
		if childPath != "" {
			childPath += "/"
		}
		childPath += n
		child, childBytes := b.build(sub, n, childPath)
		total += childBytes
		switch {
		case b.discard || b.used >= b.cap:
			// Past the budget the subtree's mass lands in this level's fold.
			b.discard = true
			foldedDirs += childBytes
			foldDirs = true
		default:
			b.used++
			node.Children = append(node.Children, child)
		}
	}
	for _, f := range files {
		total += f.Size
		switch {
		case b.discard || b.used >= b.cap:
			b.discard = true
			foldedFiles += f.Size
			foldFiles = true
		default:
			b.used++
			node.Files = append(node.Files, &DoctorMapFile{
				Name: f.Path,
				Path: joinMapPath(path, f.Path),
				Size: f.Size,
			})
		}
	}

	if node == nil {
		return nil, total
	}
	// The folds append LAST — an ellipsis is not a contestant even when
	// its hidden mass dwarfs the visible entries.
	if foldDirs {
		node.Children = append(node.Children, &DoctorMapNode{Name: DoctorMapFoldName, Bytes: foldedDirs})
	}
	if foldFiles {
		node.Files = append(node.Files, &DoctorMapFile{Name: DoctorMapFoldName, Size: foldedFiles})
	}
	// The parent's Bytes are its own files plus its children's totals.
	node.Bytes = total
	return node, total
}

// joinMapPath stitches one repository path segment onto its folder.
func joinMapPath(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

// DoctorSquarifyRows groups treemap rows into flush bands.
func DoctorSquarifyRows(values []float64, aspect float64) [][]int {
	if len(values) == 0 {
		return nil
	}
	if aspect <= 0 {
		aspect = 4 // the map face's declared 4:1 shape
	}
	total := 0.0
	for _, v := range values {
		total += v
	}
	if !(total > 0) {
		return nil
	}
	// Nominal container: W = aspect, H = 1.
	scale := aspect / total
	areas := make([]float64, len(values))
	for i, v := range values {
		areas[i] = math.Max(v*scale, 1e-9)
	}

	var rows [][]int
	var row []int
	rowArea := 0.0
	// remaining container, drained band by band as flush() advances it
	w, h := aspect, 1.0
	flush := func() {
		if len(row) == 0 {
			return
		}
		horizontal := w >= h
		side := h
		if !horizontal {
			side = w
		}
		thickness := rowArea / side
		rows = append(rows, append([]int{}, row...))
		row = row[:0]
		rowArea = 0
		if horizontal {
			w = math.Max(0, w-thickness)
		} else {
			h = math.Max(0, h-thickness)
		}
	}
	// worst is the band's worst aspect ratio.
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
		side := math.Min(w, h)
		withIndex := append(append([]int{}, row...), index)
		if len(row) > 0 && worst(withIndex, rowArea+areas[index], side) > worst(row, rowArea, side) {
			flush()
		}
		row = append(row, index)
		rowArea += areas[index]
	}
	flush()
	return rows
}

// DoctorScanLines drains one streaming git answer.
func DoctorScanLines(r io.Reader, feed func(line string) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		if err := feed(sc.Text()); err != nil {
			return err
		}
	}
	return sc.Err()
}

// DoctorParseBatchCheckLine reads one cat-file row.
func DoctorParseBatchCheckLine(line string) (oid, typ string, size int64, ok bool) {
	oid, rest, ok := strings.Cut(line, " ")
	if !ok {
		return "", "", 0, false
	}
	typ, rest, ok = strings.Cut(rest, " ")
	if !ok {
		return "", "", 0, false
	}
	size, err := strconv.ParseInt(rest, 10, 64)
	if err != nil {
		return "", "", 0, false
	}
	return oid, typ, size, true
}
