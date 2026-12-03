// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package git

// doctor runs read-only health checks over both backends and never
// mutates the repository.

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/antgroup/hugescm/modules/command"
	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/git/stats"
	"github.com/antgroup/hugescm/modules/plumbing"
	"github.com/antgroup/hugescm/modules/strengthen"
	"github.com/antgroup/hugescm/modules/zeta/object"
	"github.com/antgroup/hugescm/pkg/zeta"
	zodb "github.com/antgroup/hugescm/pkg/zeta/odb"
)

// The doctor's size thresholds in one place.
const (
	DoctorLargeInfoBytes = int64(5 << 20)   // largeblobs: listed from 5MB up
	DoctorLargeWarnBytes = int64(100 << 20) // largeblobs: a single file ≥100MB warns
	DoctorLargeTop       = 10               // largeblobs: the info list names at most ten

	DoctorBloatInfoBytes = int64(300 << 20)
	DoctorBloatWarnBytes = int64(1 << 30)
	DoctorBloatPacks     = uint64(50)
	DoctorBloatLoose     = uint64(10000)

	// DoctorMapLimitBytes is the bubble map's per-file visibility floor.
	DoctorMapLimitBytes = int64(1 << 20)

	DoctorIgnoreMinFiles = 20 // ignoredirs: one dir's untracked population floor

	DoctorRemoteDrift = 50 // remote: ahead/behind past 50 warns

	DoctorLFSSmallBytes = int64(1 << 20) // R2: a hit below this counts as small
	DoctorLFSSmallCount = 200            // R2: ≥200 small hits warns outright
	DoctorLFSShareHits  = 10             // R2: the share rule only bites at ≥10 hits

	DoctorZetaWalkDepthCap = 256 // a tree is content-addressed; the cap only seats a corrupt one
)

// DoctorStatus is one finding's voice.
type DoctorStatus int

const (
	DoctorOK DoctorStatus = iota
	DoctorWarn
	DoctorInfo
)

// DoctorCheckID names a check; never rendered raw.
type DoctorCheckID string

const (
	DoctorLargeBlobs DoctorCheckID = "largeblobs"
	DoctorBloat      DoctorCheckID = "bloat"
	DoctorResidue    DoctorCheckID = "residue"
	DoctorIgnoreDirs DoctorCheckID = "ignoredirs"
	DoctorIdent      DoctorCheckID = "ident"
	DoctorRemote     DoctorCheckID = "remote"
	DoctorLFS        DoctorCheckID = "lfs" // git backend only
)

// DoctorAction is a finding's execution affordance.
type DoctorActionKind string

const (
	DoctorActionGC     DoctorActionKind = "gc"
	DoctorActionIgnore DoctorActionKind = "ignore" // Target: the dir to ignore
	DoctorActionAbort  DoctorActionKind = "abort"
	DoctorActionFetch  DoctorActionKind = "fetch"
)

type DoctorAction struct {
	Kind   DoctorActionKind
	Target string // ignore's dir; "" for the whole-repo verbs
}

// DoctorVerbEnv is the verb face's rendering environment.
type DoctorVerbEnv struct {
	Acting   bool
	CanAbort bool
}

// DoctorFinding is a finding's three voices and optional action.
type DoctorFinding struct {
	Severity DoctorStatus
	Title    string
	Detail   string
	Advice   string
	Action   *DoctorAction
}

// DoctorCheck is one check row with its rolled-up status.
type DoctorCheck struct {
	ID       DoctorCheckID
	Status   DoctorStatus
	Findings []DoctorFinding
}

// DoctorSummary carries the ring's du pair and the largest-blob rows.
type DoctorSummary struct {
	StoreBytes    int64        // du of .git / .zeta
	WorktreeBytes int64        // du of the worktree (VCS dirs skipped)
	Blobs         []DoctorBlob // rows ≥5MB, uncapped (the right panel's "Largest" source)
}

// DoctorMapFile is one direct file of a map folder.
type DoctorMapFile struct {
	Name string
	Path string // repository path (slash form), the code tab's open target
	Size int64
	// Ignored is retired with the worktree model; always false.
	Ignored bool
}

// DoctorMapNode is one folder of the bubble map.
type DoctorMapNode struct {
	Name     string
	Path     string // repository path (slash form); "" at the root
	Bytes    int64
	Children []*DoctorMapNode // dirs, size desc
	Files    []*DoctorMapFile // direct files, size desc
	Ignored  bool             // retired with the worktree shape; always false, see DoctorMapFile
}

// DoctorReport is what Doctor hands the view.
type DoctorReport struct {
	Checks  []DoctorCheck
	Summary *DoctorSummary
	Map     *DoctorMapNode
}

// DoctorCheckOK folds a check's findings into its status.
func DoctorCheckOK(id DoctorCheckID, findings []DoctorFinding) DoctorCheck {
	st := DoctorOK
	for _, f := range findings {
		if f.Severity > st {
			st = f.Severity
		}
	}
	return DoctorCheck{ID: id, Status: st, Findings: findings}
}

// DoctorSays stamps one finding so the three voices stay consistent.
func DoctorSays(sev DoctorStatus, title, detail, advice string) DoctorFinding {
	return DoctorFinding{Severity: sev, Title: title, Detail: detail, Advice: advice}
}

// DoctorSwallow turns a probe error into an info finding.
func DoctorSwallow(id DoctorCheckID, title string, err error) DoctorCheck {
	return DoctorCheckOK(id, []DoctorFinding{
		DoctorSays(DoctorInfo, title, err.Error(), "Try again later; this check's failure does not affect the others")})
}

// DoctorAffordSays is DoctorSays with an execution affordance.
func DoctorAffordSays(sev DoctorStatus, action DoctorAction, title, detail, advice string) DoctorFinding {
	f := DoctorSays(sev, title, detail, advice)
	f.Action = &action
	return f
}

// ---- shared helpers ----

// DoctorBlob is one oversized object the largeblobs check reports.
type DoctorBlob struct {
	Path string
	Size int64
}

// DoctorSortBlobs orders a blob report biggest-first, ties by path.
func DoctorSortBlobs(rows []DoctorBlob) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Size != rows[j].Size {
			return rows[i].Size > rows[j].Size
		}
		return rows[i].Path < rows[j].Path
	})
}

// DoctorLargeAdvice returns the backend's advice string.
func DoctorLargeAdvice(kind string) string {
	if kind == "git" {
		return "Move these files into Git LFS (see the LFS check), or remove them from history and rewrite the refs"
	}
	return "Move these files into Fragments (docs/design.md), or remove them from history and rewrite the refs"
}

// DoctorOverFiles names a "files exceed" count with a singular form.
func DoctorOverFiles(n int, limit, total string) string {
	if n == 1 {
		return fmt.Sprintf("1 file exceeds %s (%s total)", limit, total)
	}
	return fmt.Sprintf("%d files exceed %s (%s total)", n, limit, total)
}

// DoctorLargeFindings builds the largeblobs findings.
func DoctorLargeFindings(rows []DoctorBlob, detailMark, advice string) []DoctorFinding {
	DoctorSortBlobs(rows)
	var warnRows []DoctorBlob
	for _, r := range rows {
		if r.Size >= DoctorLargeWarnBytes {
			warnRows = append(warnRows, r)
		}
	}
	var findings []DoctorFinding
	if len(warnRows) > 0 {
		total := int64(0)
		lines := make([]string, 0, len(warnRows))
		for _, r := range warnRows {
			total += r.Size
			lines = append(lines, fmt.Sprintf("%s · %s", r.Path, strengthen.FormatSize(r.Size)))
		}
		findings = append(findings, DoctorSays(DoctorWarn,
			DoctorOverFiles(len(warnRows), strengthen.FormatSize(DoctorLargeWarnBytes), strengthen.FormatSize(total)),
			strings.Join(lines, "\n"), advice))
	}
	if len(rows) > 0 {
		total := int64(0)
		for _, r := range rows {
			total += r.Size
		}
		lines := make([]string, 0, len(rows))
		for i, r := range rows {
			if i >= DoctorLargeTop {
				lines = append(lines, fmt.Sprintf("…%d more not listed", len(rows)-DoctorLargeTop))
				break
			}
			lines = append(lines, fmt.Sprintf("%s · %s%s", r.Path, strengthen.FormatSize(r.Size), detailMark))
		}
		findings = append(findings, DoctorSays(DoctorInfo,
			DoctorOverFiles(len(rows), strengthen.FormatSize(DoctorLargeInfoBytes), strengthen.FormatSize(total)),
			strings.Join(lines, "\n"), advice))
	}
	return findings
}

// DoctorIdentFindings warns when name or email is missing.
func DoctorIdentFindings(name, email string) []DoctorFinding {
	var missing []string
	if name == "" {
		missing = append(missing, "user.name")
	}
	if email == "" {
		missing = append(missing, "user.email")
	}
	if len(missing) == 0 {
		return nil
	}
	return []DoctorFinding{DoctorSays(DoctorWarn,
		fmt.Sprintf("Commit identity missing: %s", strings.Join(missing, " and ")),
		strings.Join([]string{"user.name = " + name, "user.email = " + email}, "\n"),
		"Run git config --global user.name / user.email in a terminal")}
}

// DoctorIgnoreFindings reports untracked crowds per top-level directory.
func DoctorIgnoreFindings(entries []FileEntry) []DoctorFinding {
	counts := map[string]int{}
	for _, e := range entries {
		if !strings.Contains(e.Marks, "?") {
			continue
		}
		dir, _, ok := strings.Cut(e.Path, "/")
		if !ok {
			continue
		}
		counts[dir]++
	}
	var dirs []string
	for dir, n := range counts {
		if n >= DoctorIgnoreMinFiles {
			dirs = append(dirs, dir)
		}
	}
	if len(dirs) == 0 {
		return nil
	}
	sort.Strings(dirs)
	findings := make([]DoctorFinding, 0, len(dirs))
	for _, dir := range dirs {
		findings = append(findings, DoctorFinding{
			Severity: DoctorInfo,
			Title:    fmt.Sprintf("%d untracked files clustered in %s/", counts[dir], dir),
			Detail:   fmt.Sprintf("%s/ · %d files", dir, counts[dir]),
			Advice:   "Keep them on purpose: add the directory to .gitignore (the row's Ignore action); otherwise review and clean it",
			Action:   &DoctorAction{Kind: DoctorActionIgnore, Target: dir},
		})
	}
	return findings
}

// DoctorDuExcluded sums regular files under root, skipping the named
// VCS directory.
func DoctorDuExcluded(root, excluded string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == excluded {
				return filepath.SkipDir
			}
			return nil
		}
		if info, ierr := d.Info(); ierr == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}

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

// ---- the zeta backend (in-process, no CLI) ----

// Doctor runs the report on a zeta repository in-process.
func (b *ZetaBackend) Doctor(ctx context.Context) (DoctorReport, error) {
	scan := b.DoctorZetaHeadScan(ctx)
	large := b.DoctorLargeBlobs(scan)
	bloat, storeBytes := b.DoctorBloat()
	rep := DoctorReport{Checks: []DoctorCheck{
		large,
		bloat,
		b.DoctorResidue(),
		b.DoctorIgnoredirs(ctx),
		b.DoctorIdent(),
		b.DoctorRemote(),
	}}
	// An unborn HEAD leaves Summary nil; a degraded walk keeps Blobs and Map
	// nil.
	if !scan.unborn {
		sum := &DoctorSummary{
			StoreBytes:    storeBytes,
			WorktreeBytes: DoctorDuExcluded(b.root, zeta.ZetaDirName),
		}
		if scan.err == nil {
			sum.Blobs = scan.rows
			rep.Map = DoctorObjectTree(scan.rows)
		}
		rep.Summary = sum
	}
	return rep, nil
}

// DoctorZetaScan carries one HEAD-snapshot walk's answers.
type DoctorZetaScan struct {
	rows   []DoctorBlob
	unborn bool
	title  string
	err    error
}

// DoctorZetaHeadScan walks the HEAD tree once, keeping paths.
func (b *ZetaBackend) DoctorZetaHeadScan(ctx context.Context) DoctorZetaScan {
	entry, err := b.zetaHeadCommit(ctx)
	if err != nil {
		return DoctorZetaScan{title: "HEAD could not be resolved; the large-file scan was skipped", err: err}
	}
	if entry == nil {
		return DoctorZetaScan{unborn: true}
	}
	o := b.repo.ODB()
	sizeByPath := map[string]int64{}
	seenBlob := map[plumbing.Hash]bool{}
	var walkErr error
	var walk func(treeOID plumbing.Hash, prefix string, depth int)
	walk = func(treeOID plumbing.Hash, prefix string, depth int) {
		if walkErr != nil || depth > DoctorZetaWalkDepthCap {
			return
		}
		tree, err := o.Tree(ctx, treeOID)
		if err != nil {
			walkErr = err
			return
		}
		for _, e := range tree.Entries {
			path := prefix + e.Name
			switch e.Type() {
			case object.TreeObject:
				walk(e.Hash, path+"/", depth+1)
			case object.FragmentsObject:
				if seenBlob[e.Hash] {
					continue
				}
				seenBlob[e.Hash] = true
				f, err := o.Fragments(ctx, e.Hash)
				if err != nil {
					walkErr = err
					return
				}
				total := int64(0)
				for _, frag := range f.Entries {
					total += int64(frag.Size)
				}
				sizeByPath[path] = total
			default:
				if len(e.Payload) != 0 || seenBlob[e.Hash] {
					continue
				}
				seenBlob[e.Hash] = true
				sizeByPath[path] = e.Size
			}
		}
	}
	walk(entry.Tree, "", 0)
	if walkErr != nil {
		return DoctorZetaScan{title: "HEAD tree walk failed; the large-file scan was skipped", err: walkErr}
	}
	// The full row set rides back; the largeblobs threshold applies
	// downstream.
	rows := make([]DoctorBlob, 0, len(sizeByPath))
	for path, size := range sizeByPath {
		rows = append(rows, DoctorBlob{Path: path, Size: size})
	}
	return DoctorZetaScan{rows: rows}
}

// DoctorLargeBlobs filters the shared scan's rows at the info threshold.
func (b *ZetaBackend) DoctorLargeBlobs(scan DoctorZetaScan) DoctorCheck {
	if scan.unborn {
		return DoctorCheckOK(DoctorLargeBlobs, nil)
	}
	if scan.err != nil {
		return DoctorSwallow(DoctorLargeBlobs, scan.title, scan.err)
	}
	large := make([]DoctorBlob, 0, len(scan.rows))
	for _, r := range scan.rows {
		if r.Size >= DoctorLargeInfoBytes {
			large = append(large, r)
		}
	}
	return DoctorCheckOK(DoctorLargeBlobs, DoctorLargeFindings(large, "（HEAD）", DoctorLargeAdvice("zeta")))
}

// DoctorBloat sizes the .zeta store; the du rides back for the ring.
func (b *ZetaBackend) DoctorBloat() (DoctorCheck, int64) {
	size, err := strengthen.Du(b.repo.ZetaDir())
	if err != nil {
		return DoctorSwallow(DoctorBloat, ".zeta size could not be measured", err), 0
	}
	switch {
	case size >= DoctorBloatWarnBytes:
		return DoctorCheckOK(DoctorBloat, []DoctorFinding{DoctorAffordSays(DoctorWarn,
			DoctorAction{Kind: DoctorActionGC},
			fmt.Sprintf(".zeta takes %s", strengthen.FormatSize(size)),
			fmt.Sprintf("%s\nover the %s warning line", b.repo.ZetaDir(), strengthen.FormatSize(DoctorBloatWarnBytes)),
			"Most of it is object data. Run the GC action below to pack loose objects; if it still hurts, confirm the remote snapshot is replayable and rebuild the repository locally")}), size
	case size >= DoctorBloatInfoBytes:
		return DoctorCheckOK(DoctorBloat, []DoctorFinding{DoctorSays(DoctorInfo,
			fmt.Sprintf(".zeta takes %s", strengthen.FormatSize(size)),
			fmt.Sprintf("over the %s info line", strengthen.FormatSize(DoctorBloatInfoBytes)),
			"No action needed yet")}), size
	}
	return DoctorCheckOK(DoctorBloat, nil), size
}

// DoctorResidue stats zeta's own in-progress markers.
func (b *ZetaBackend) DoctorResidue() DoctorCheck {
	root := b.repo.ODB().Root()
	var findings []DoctorFinding
	if _, err := os.Stat(filepath.Join(root, zeta.REBASE_MD)); err == nil {
		findings = append(findings, DoctorSays(DoctorWarn, "Leftover rebase",
			filepath.Join(root, zeta.REBASE_MD),
			"Run zeta rebase --continue or --abort in a terminal, then re-run the check"))
	}
	if _, err := b.repo.ODB().ResolveSpecReference(zodb.MERGE_HEAD); err == nil {
		findings = append(findings, DoctorSays(DoctorWarn, "Leftover merge",
			filepath.Join(root, string(zodb.MERGE_HEAD)),
			"Run zeta merge --continue or --abort in a terminal, then re-run the check"))
	}
	return DoctorCheckOK(DoctorResidue, findings)
}

// DoctorIgnoredirs runs the shared helper over the zeta status rows.
func (b *ZetaBackend) DoctorIgnoredirs(ctx context.Context) DoctorCheck {
	_, unstaged, err := b.Status(ctx)
	if err != nil {
		return DoctorSwallow(DoctorIgnoreDirs, "Worktree status could not be read", err)
	}
	return DoctorCheckOK(DoctorIgnoreDirs, DoctorIgnoreFindings(unstaged))
}

// DoctorIdent reads user.name and user.email the way commits do.
func (b *ZetaBackend) DoctorIdent() DoctorCheck {
	name := strings.TrimSpace(b.repo.User.Name)
	if name == "" {
		name = strings.TrimSpace(os.Getenv(zeta.ENV_ZETA_AUTHOR_NAME))
	}
	email := strings.TrimSpace(b.repo.User.Email)
	if email == "" {
		email = strings.TrimSpace(os.Getenv(zeta.ENV_ZETA_AUTHOR_EMAIL))
	}
	return DoctorCheckOK(DoctorIdent, DoctorIdentFindings(name, email))
}

// DoctorRemote reads remote presence only; pkg/zeta has no drift API.
func (b *ZetaBackend) DoctorRemote() DoctorCheck {
	if b.repo.Core.Remote == "" {
		return DoctorCheckOK(DoctorRemote, []DoctorFinding{DoctorSays(DoctorInfo,
			"No remote configured",
			"zeta keeps its remote in config's core.remote, which is empty",
			"No action if you work locally; set a remote before syncing")})
	}
	return DoctorCheckOK(DoctorRemote, nil)
}

// ---- the git backend ----

// Doctor runs the git backend's seven-check report.
func (b *GitBackend) Doctor(ctx context.Context) (DoctorReport, error) {
	scan := b.DoctorHistoryScan(ctx)
	large := b.DoctorLargeBlobs(scan)
	bloat, storeBytes := b.DoctorBloat(ctx)
	rep := DoctorReport{Checks: []DoctorCheck{
		large,
		bloat,
		b.DoctorResidue(ctx),
		b.DoctorIgnoredirs(ctx),
		b.DoctorIdent(ctx),
		b.DoctorRemote(ctx),
		b.DoctorLFS(ctx, scan),
	}}
	// The git side always fills the du pair; a degraded scan keeps Blobs
	// nil.
	sum := &DoctorSummary{
		StoreBytes:    storeBytes,
		WorktreeBytes: DoctorDuExcluded(b.root, ".git"),
	}
	if scan.err == nil {
		sum.Blobs = scan.rows
	}
	rep.Summary = sum
	// The full object rows aggregate into the bubble map; a degraded scan
	// leaves Map nil.
	if scan.err == nil {
		rep.Map = DoctorObjectTree(scan.allRows)
	}
	return rep, nil
}

// gitDirPath resolves this worktree's own .git directory.
func (b *GitBackend) gitDirPath(ctx context.Context) (string, bool) {
	if out, err := b.gitOut(ctx, "rev-parse", "--absolute-git-dir"); err == nil && out != "" {
		return out, true
	}
	if out, err := b.gitOut(ctx, "rev-parse", "--git-dir"); err == nil && out != "" {
		if filepath.IsAbs(out) {
			return out, true
		}
		return filepath.Join(b.root, out), true
	}
	return "", false
}

// gitCommonDir resolves the shared store beside the private git dir.
func (b *GitBackend) gitCommonDir(ctx context.Context) (string, bool) {
	if out, err := b.gitOut(ctx, "rev-parse", "--git-common-dir"); err == nil && out != "" {
		if filepath.IsAbs(out) {
			return out, true
		}
		return filepath.Join(b.root, out), true
	}
	return "", false
}

// DoctorScan carries one full history scan's answers.
type DoctorScan struct {
	rows      []DoctorBlob
	allRows   []DoctorBlob
	sizeOfOID map[string]int64
	err       error
}

// DoctorHistoryScan streams the two-pass history scan.
func (b *GitBackend) DoctorHistoryScan(ctx context.Context) DoctorScan {
	dir, ok := b.gitDirPath(ctx)
	if !ok {
		return DoctorScan{err: fmt.Errorf("git rev-parse --git-dir failed")}
	}
	if !git.IsGitVersionAtLeast(git.NewVersion(2, 35, 0)) {
		return DoctorScan{err: fmt.Errorf("--batch-all-objects requires git ≥ 2.35")}
	}
	sizeOfOID := map[string]int64{}
	args := []string{"cat-file", "--batch-check", "--batch-all-objects"}
	if git.IsGitVersionAtLeast(git.NewVersion(2, 42, 0)) {
		args = append(args, "--unordered")
	}
	r, err := git.NewReader(ctx, &command.RunOpts{RepoPath: dir}, args...)
	if err != nil {
		return DoctorScan{err: err}
	}
	scanErr := DoctorScanLines(r, func(line string) error {
		oid, typ, size, ok := DoctorParseBatchCheckLine(line)
		if ok && typ == "blob" {
			sizeOfOID[oid] = size
		}
		return nil
	})
	_ = r.Close() // Wait()s the child; all output was drained above
	if scanErr != nil {
		return DoctorScan{err: scanErr}
	}
	var rows []DoctorBlob
	byPath := map[string]int64{}
	pr, err := git.NewReader(ctx, &command.RunOpts{RepoPath: dir}, "rev-list", "--objects", "--all")
	if err != nil {
		return DoctorScan{err: err}
	}
	seen := map[string]bool{}
	scanErr = DoctorScanLines(pr, func(line string) error {
		oid, path, _ := strings.Cut(line, " ")
		size, known := sizeOfOID[oid]
		if !known {
			return nil
		}
		payload := strings.TrimSpace(path)
		if size >= DoctorLargeInfoBytes && !seen[oid] {
			seen[oid] = true
			if payload != "" {
				rows = append(rows, DoctorBlob{Path: payload, Size: size})
			}
		}
		// One row per path, largest wins; repeats are normal history rewrites.
		if payload != "" {
			if old, ok := byPath[payload]; !ok || size > old {
				byPath[payload] = size
			}
		}
		return nil
	})
	_ = pr.Close()
	if scanErr != nil {
		return DoctorScan{err: scanErr}
	}
	allRows := make([]DoctorBlob, 0, len(byPath))
	for path, size := range byPath {
		allRows = append(allRows, DoctorBlob{Path: path, Size: size})
	}
	return DoctorScan{rows: rows, allRows: allRows, sizeOfOID: sizeOfOID}
}

// DoctorLargeBlobs rides the shared historical scan.
func (b *GitBackend) DoctorLargeBlobs(scan DoctorScan) DoctorCheck {
	if scan.err != nil {
		return DoctorSwallow(DoctorLargeBlobs, "The history scan for large objects did not run", scan.err)
	}
	return DoctorCheckOK(DoctorLargeBlobs, DoctorLargeFindings(scan.rows, "", DoctorLargeAdvice("git")))
}

// DoctorBloat sizes .git and counts packfiles and loose objects.
func (b *GitBackend) DoctorBloat(ctx context.Context) (DoctorCheck, int64) {
	common, ok := b.gitCommonDir(ctx)
	if !ok {
		return DoctorSwallow(DoctorBloat, ".git could not be located", fmt.Errorf("git rev-parse --git-common-dir failed")), 0
	}
	size, err := strengthen.Du(common)
	if err != nil {
		return DoctorSwallow(DoctorBloat, ".git size could not be measured", err), 0
	}
	packs, err := stats.PackfilesCount(common)
	if err != nil {
		return DoctorSwallow(DoctorBloat, "packfile count failed", err), size
	}
	loose, err := stats.LooseObjects(common)
	if err != nil {
		return DoctorSwallow(DoctorBloat, "loose-object count failed", err), size
	}
	detail := fmt.Sprintf("%s · directory size\n%d · packfiles\n%d · loose objects",
		strengthen.FormatSize(size), packs, loose)
	switch {
	case size >= DoctorBloatWarnBytes || packs > DoctorBloatPacks || loose > DoctorBloatLoose:
		return DoctorCheckOK(DoctorBloat, []DoctorFinding{DoctorAffordSays(DoctorWarn,
			DoctorAction{Kind: DoctorActionGC},
			fmt.Sprintf(".git takes %s (%d packfiles · %d loose objects)", strengthen.FormatSize(size), packs, loose),
			detail+fmt.Sprintf("\nwarning line: %s / %d packfiles / %d loose objects",
				strengthen.FormatSize(DoctorBloatWarnBytes), DoctorBloatPacks, DoctorBloatLoose),
			"Run the GC action below to pack files and drop loose objects; for a large packfile check the large-file section first")}), size
	case size >= DoctorBloatInfoBytes:
		return DoctorCheckOK(DoctorBloat, []DoctorFinding{DoctorSays(DoctorInfo,
			fmt.Sprintf(".git takes %s", strengthen.FormatSize(size)),
			detail, "No action needed yet")}), size
	}
	return DoctorCheckOK(DoctorBloat, nil), size
}

// DoctorResidue probes git's in-progress markers and detached HEAD.
func (b *GitBackend) DoctorResidue(ctx context.Context) DoctorCheck {
	dir, ok := b.gitDirPath(ctx)
	if !ok {
		return DoctorSwallow(DoctorResidue, ".git could not be located", fmt.Errorf("git rev-parse --git-dir failed"))
	}
	findings := []DoctorFinding{}
	probe := func(name string, wantDir bool, what, advice string) {
		p := filepath.Join(dir, name)
		st, err := os.Stat(p)
		if err != nil || st.IsDir() != wantDir {
			return
		}
		findings = append(findings, DoctorAffordSays(DoctorWarn,
			DoctorAction{Kind: DoctorActionAbort}, what, p, advice))
	}
	probe("MERGE_HEAD", false, "Leftover merge",
		"Run git merge --continue or --abort in a terminal, then re-run the check")
	probe("rebase-merge", true, "Leftover rebase",
		"Run git rebase --continue or --abort in a terminal, then re-run the check")
	probe("rebase-apply", true, "git am (mail patch) in progress",
		"Run git am --abort (or --continue) in a terminal, then re-run the check")
	probe("sequencer", true, "cherry-pick / revert sequence in progress",
		"Run git cherry-pick --continue or --abort in a terminal, then re-run the check")
	probe("BISECT_LOG", false, "bisect in progress",
		"Run git bisect reset in a terminal, then re-run the check")
	if branch, err := b.Branch(ctx); err == nil && strings.HasPrefix(branch, "detached") {
		findings = append(findings, DoctorSays(DoctorWarn, "detached HEAD",
			fmt.Sprintf("HEAD %s is not on any branch", strings.TrimPrefix(branch, "detached ")),
			"git switch - returns to the previous branch, or git switch -c makes a new one"))
	}
	return DoctorCheckOK(DoctorResidue, findings)
}

// DoctorIgnoredirs expands collapsed untracked directories, then runs the
// shared helper.
func (b *GitBackend) DoctorIgnoredirs(ctx context.Context) DoctorCheck {
	_, unstaged, err := b.Status(ctx)
	if err != nil {
		return DoctorSwallow(DoctorIgnoreDirs, "Worktree status could not be read", err)
	}
	unstaged = DoctorExpandUntrackedDirs(b.root, unstaged)
	return DoctorCheckOK(DoctorIgnoreDirs, DoctorIgnoreFindings(unstaged))
}

// DoctorExpandUntrackedDirs reopens collapsed untracked directory rows.
func DoctorExpandUntrackedDirs(root string, entries []FileEntry) []FileEntry {
	expanded := make([]FileEntry, 0, len(entries))
	for _, e := range entries {
		if !strings.HasSuffix(e.Path, "/") || !strings.Contains(e.Marks, "?") {
			expanded = append(expanded, e)
			continue
		}
		dir := strings.TrimSuffix(e.Path, "/")
		_ = filepath.WalkDir(filepath.Join(root, filepath.FromSlash(dir)),
			func(p string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil // unreadable fragments silently shrink the fan
				}
				rel, err := filepath.Rel(root, p)
				if err != nil {
					return nil
				}
				expanded = append(expanded, FileEntry{
					Path:  filepath.ToSlash(rel),
					Marks: "??",
				})
				return nil
			})
	}
	return expanded
}

// DoctorGitConfigValue reads one git config key with git's semantics.
func DoctorGitConfigValue(ctx context.Context, root, key string) (string, bool, error) {
	cmd := command.New(ctx, root, "git", "config", "--get", key)
	out, err := cmd.Output()
	if err == nil {
		return strings.TrimSpace(string(out)), true, nil
	}
	if command.FromErrorCode(err) == 1 {
		return "", false, nil
	}
	return "", false, fmt.Errorf("git config --get %s: %v", key, command.FromError(err))
}

// DoctorIdent reads identity through git config and flags autocrlf.
func (b *GitBackend) DoctorIdent(ctx context.Context) DoctorCheck {
	name, _, err := DoctorGitConfigValue(ctx, b.root, "user.name")
	if err != nil {
		return DoctorSwallow(DoctorIdent, "git config could not be read", err)
	}
	email, _, err := DoctorGitConfigValue(ctx, b.root, "user.email")
	if err != nil {
		return DoctorSwallow(DoctorIdent, "git config could not be read", err)
	}
	findings := DoctorIdentFindings(name, email)
	if ac, _, acErr := DoctorGitConfigValue(ctx, b.root, "core.autocrlf"); acErr == nil &&
		strings.EqualFold(ac, "true") && runtime.GOOS != "windows" {
		findings = append(findings, DoctorSays(DoctorInfo,
			"core.autocrlf=true on a non-Windows host",
			"checkout rewrites line endings, so cross-platform work produces whole-file noise diffs",
			"Set core.autocrlf=input, or turn it off"))
	}
	return DoctorCheckOK(DoctorIdent, findings)
}

// DoctorRemote walks the remote row: absence, fetch state, upstream and
// drift.
func (b *GitBackend) DoctorRemote(ctx context.Context) DoctorCheck {
	out, err := b.gitOut(ctx, "remote")
	if err != nil {
		return DoctorSwallow(DoctorRemote, "The remote list could not be read", err)
	}
	remotes := []string{}
	for name := range strings.SplitSeq(out, "\n") {
		if name = strings.TrimSpace(name); name != "" {
			remotes = append(remotes, name)
		}
	}
	if len(remotes) == 0 {
		return DoctorCheckOK(DoctorRemote, []DoctorFinding{DoctorSays(DoctorInfo,
			"No remote configured",
			"`git remote` is empty",
			"No action if you work locally; git remote add before syncing")})
	}
	remoteNames := strings.Join(remotes, ", ")
	if branch, err := b.Branch(ctx); err == nil && branch == "unborn HEAD" {
		return DoctorCheckOK(DoctorRemote, []DoctorFinding{DoctorSays(DoctorInfo,
			"HEAD has no commit yet; upstream cannot be compared",
			fmt.Sprintf("Remotes: %s", remoteNames),
			"Re-run the check after the first commit")})
	}
	if common, ok := b.gitCommonDir(ctx); ok {
		fetchHead := filepath.Join(common, "FETCH_HEAD")
		if _, statErr := os.Stat(fetchHead); statErr != nil {
			return DoctorCheckOK(DoctorRemote, []DoctorFinding{DoctorAffordSays(DoctorInfo,
				DoctorAction{Kind: DoctorActionFetch},
				"Never fetched (or never succeeded)",
				fmt.Sprintf("Remote %s exists, but %s does not", remoteNames, fetchHead),
				"Run the fetch action below to update the remote-tracking refs, or git fetch --all --prune in a terminal, then re-run the check")})
		}
	}
	if _, err := b.gitOut(ctx, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}"); err != nil {
		return DoctorCheckOK(DoctorRemote, []DoctorFinding{DoctorSays(DoctorInfo,
			"The current branch has no upstream",
			fmt.Sprintf("Remotes: %s; @{upstream} does not resolve", remoteNames),
			"Set git branch --set-upstream-to, then re-run the check")})
	}
	out, err = b.gitOut(ctx, "rev-list", "--left-right", "--count", "HEAD...@{upstream}")
	if err != nil {
		return DoctorSwallow(DoctorRemote, "The upstream comparison could not be read", err)
	}
	cols := strings.Split(out, "\t")
	if len(cols) != 2 {
		return DoctorSwallow(DoctorRemote, "The upstream counts could not be parsed", fmt.Errorf("rev-list %q returned fewer than two columns", out))
	}
	ahead, errA := strconv.Atoi(strings.TrimSpace(cols[0]))
	behind, errB := strconv.Atoi(strings.TrimSpace(cols[1]))
	if errA != nil || errB != nil {
		return DoctorSwallow(DoctorRemote, "The upstream counts could not be parsed", fmt.Errorf("rev-list %q could not be parsed", out))
	}
	if ahead > DoctorRemoteDrift || behind > DoctorRemoteDrift {
		verdict := fmt.Sprintf("%d commits ahead of upstream", ahead)
		if behind > 0 {
			verdict = fmt.Sprintf("%d ahead, %d behind", ahead, behind)
		}
		return DoctorCheckOK(DoctorRemote, []DoctorFinding{DoctorAffordSays(DoctorWarn,
			DoctorAction{Kind: DoctorActionFetch},
			verdict,
			fmt.Sprintf("HEAD and @{upstream} differ: %d local / %d remote", ahead, behind),
			"Run the fetch action below to update the remote-tracking refs, then push or pull this branch back in sync")})
	}
	return DoctorCheckOK(DoctorRemote, nil)
}

// DoctorLFSAvailable probes the lfs binary; a var so tests can pin both
// branches.
var DoctorLFSAvailable = func(ctx context.Context, b *GitBackend) bool {
	_, err := b.gitOut(ctx, "lfs", "version")
	return err == nil
}

// DoctorGitattributesDecls lifts LFS declarations from the root file.
func DoctorGitattributesDecls(root string) (map[string]bool, bool) {
	data, err := os.ReadFile(filepath.Join(root, ".gitattributes"))
	if err != nil {
		return nil, false
	}
	patterns := map[string]bool{}
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		for _, attr := range fields[1:] {
			if attr == "filter=lfs" || attr == "lockable" {
				patterns[fields[0]] = true
				break
			}
		}
	}
	return patterns, len(patterns) > 0
}

// DoctorJoinDeclared renders a declared-pattern set deterministically.
func DoctorJoinDeclared(m map[string]bool) string {
	patterns := make([]string, 0, len(m))
	for p := range m {
		patterns = append(patterns, p)
	}
	sort.Strings(patterns)
	return strings.Join(patterns, ", ")
}

// DoctorTrackedFiles lists tracked paths with their blob oids.
func (b *GitBackend) DoctorTrackedFiles(ctx context.Context) (paths []string, oidOf map[string]string, err error) {
	out, err := b.gitOut(ctx, "ls-files", "-s", "-z")
	if err != nil {
		return nil, nil, err
	}
	oidOf = map[string]string{}
	for _, rec := range splitZ(out) {
		// "mode SP oid SP stage TAB path"; the oid is the second field.
		_, rest, ok := strings.Cut(rec, " ") // mode
		if !ok {
			continue
		}
		oid, rest, ok := strings.Cut(rest, " ") // oid
		if !ok {
			continue
		}
		_, p, ok := strings.Cut(rest, "\t") // stage, then path
		if !ok {
			continue
		}
		paths = append(paths, p)
		oidOf[p] = oid
	}
	return paths, oidOf, nil
}

// DoctorPathFilterAttribs runs one authoritative check-attr pass.
func (b *GitBackend) DoctorPathFilterAttribs(ctx context.Context, paths []string) (map[string]string, error) {
	if len(paths) == 0 {
		return map[string]string{}, nil
	}
	stdin := make([]byte, 0, 64)
	for _, p := range paths {
		stdin = append(stdin, p...)
		stdin = append(stdin, 0)
	}
	cmd := command.NewFromOptions(ctx, &command.RunOpts{RepoPath: b.root, Stdin: bytes.NewReader(stdin)},
		"git", "check-attr", "-z", "filter", "--stdin")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git check-attr: %v", command.FromError(err))
	}
	attrs := map[string]string{}
	recs := splitZ(string(out))
	for i := 0; i+2 < len(recs); i += 3 {
		attrs[recs[i]] = recs[i+2]
	}
	return attrs, nil
}

// DoctorHitSizes resolves exact sizes for the LFS-hit set.
func (b *GitBackend) DoctorHitSizes(ctx context.Context, hits []string, oidOf map[string]string, scan DoctorScan) map[string]int64 {
	sizes := make(map[string]int64, len(hits))
	unknown := []string{}
	for _, p := range hits {
		oid, ok := oidOf[p]
		if !ok {
			continue
		}
		if size, ok := scan.sizeOfOID[oid]; ok {
			sizes[p] = size
			continue
		}
		unknown = append(unknown, oid)
	}
	if len(unknown) == 0 {
		return sizes
	}
	stdin := []byte(strings.Join(unknown, "\n") + "\n")
	cmd := command.NewFromOptions(ctx,
		&command.RunOpts{RepoPath: b.root, Stdin: bytes.NewReader(stdin)},
		"git", "cat-file", "--batch-check")
	if out, err := cmd.Output(); err == nil {
		for line := range strings.SplitSeq(string(out), "\n") {
			oid, _, size, ok := DoctorParseBatchCheckLine(line)
			if ok {
				sizes[oid] = size
			}
		}
	}
	for _, p := range hits {
		if _, known := sizes[p]; !known {
			if size, ok := sizes[oidOf[p]]; ok {
				sizes[p] = size
			}
		}
	}
	return sizes
}

// DoctorLFS is the LFS check ladder.
func (b *GitBackend) DoctorLFS(ctx context.Context, scan DoctorScan) DoctorCheck {
	declared, lfsPresent := DoctorGitattributesDecls(b.root)
	if !lfsPresent {
		return DoctorCheckOK(DoctorLFS, nil)
	}
	patterns := DoctorJoinDeclared(declared)
	var findings []DoctorFinding
	r1 := []string{}
	for p := range declared {
		if p == "*" || p == "**" {
			r1 = append(r1, p)
		}
	}
	if len(r1) > 0 {
		sort.Strings(r1)
		findings = append(findings, DoctorSays(DoctorWarn,
			fmt.Sprintf("LFS pattern swallows the whole repository: %s", strings.Join(r1, ", ")),
			fmt.Sprintf(".gitattributes declares: %s", patterns),
			"Narrow the pattern to the large-file subtree (use a directory prefix instead of *)"))
	}
	paths, oidOf, err := b.DoctorTrackedFiles(ctx)
	if err != nil {
		findings = append(findings, DoctorSays(DoctorInfo, "The tracked-file list could not be read", err.Error(),
			"Try again later; this check's failure does not affect the others"))
		return DoctorCheckOK(DoctorLFS, findings)
	}
	attrs, err := b.DoctorPathFilterAttribs(ctx, paths)
	if err != nil {
		findings = append(findings, DoctorSays(DoctorInfo, "Attribute read failed (check-attr)", err.Error(),
			"Try again later; this check's failure does not affect the others"))
		return DoctorCheckOK(DoctorLFS, findings)
	}
	hits := []string{}
	for _, p := range paths {
		if attrs[p] == "lfs" {
			hits = append(hits, p)
		}
	}
	if len(hits) == 0 {
		findings = append(findings, DoctorSays(DoctorInfo,
			"LFS patterns are declared but no tracked file matches",
			fmt.Sprintf(".gitattributes declares %s; check-attr matches no file", patterns),
			"The pattern or the repository is lying: confirm the intent, then align .gitattributes with the worktree"))
		return DoctorCheckOK(DoctorLFS, findings)
	}
	if !DoctorLFSAvailable(ctx, b) {
		findings = append(findings, DoctorSays(DoctorWarn,
			"filter=lfs is declared but git lfs is unavailable",
			fmt.Sprintf("`git lfs version` failed; %d tracked files match, patterns: %s", len(hits), patterns),
			"Install Git LFS; otherwise a clone's smudge filter fails"))
		return DoctorCheckOK(DoctorLFS, findings)
	}
	sizes := b.DoctorHitSizes(ctx, hits, oidOf, scan)
	small := 0
	for _, p := range hits {
		if size, ok := sizes[p]; ok && size < DoctorLFSSmallBytes {
			small++
		}
	}
	verdict := fmt.Sprintf("%d files match, %d of them smaller than %s", len(hits), small,
		strengthen.FormatSize(DoctorLFSSmallBytes))
	switch {
	case small >= DoctorLFSSmallCount:
		findings = append(findings, DoctorSays(DoctorWarn,
			fmt.Sprintf("LFS matches too many small files (%d)", small), verdict,
			"Move small files out of the LFS pattern; LFS should carry only true large files"))
	case small >= DoctorLFSShareHits && 2*small >= len(hits):
		findings = append(findings, DoctorSays(DoctorWarn,
			fmt.Sprintf("Over half of the LFS matches are small (%d / %d)", small, len(hits)), verdict,
			"Move small files out of the LFS pattern; LFS should carry only true large files"))
	}
	return DoctorCheckOK(DoctorLFS, findings)
}

// The action face: one executor per finding affordance behind a confirm.

// DoctorAppendIgnore appends dir rules to the root .gitignore
// idempotently.
func DoctorAppendIgnore(root string, dirs []string) error {
	if len(dirs) == 0 {
		return fmt.Errorf("doctor ignore: no directory named")
	}
	p := filepath.Join(root, ".gitignore")
	existing, readErr := os.ReadFile(p)
	if readErr != nil && !os.IsNotExist(readErr) {
		return fmt.Errorf("doctor ignore: %w", readErr)
	}
	rules := map[string]bool{}
	for line := range strings.SplitSeq(string(existing), "\n") {
		rule := strings.TrimSpace(line)
		if rule == "" || strings.HasPrefix(rule, "#") {
			continue
		}
		rules[strings.TrimSuffix(rule, "/")] = true
	}
	add := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		dir = strings.TrimSpace(dir)
		if dir == "" || dir == "." || dir == ".." ||
			strings.ContainsAny(dir, `/\`) || strings.ContainsRune(dir, 0) {
			return fmt.Errorf("doctor ignore: %q is not a top-level directory name", dir)
		}
		if rules[dir] {
			continue
		}
		rules[dir] = true
		add = append(add, dir)
	}
	if len(add) == 0 {
		return nil
	}
	out := bytes.NewBuffer(existing)
	if n := len(existing); n > 0 && existing[n-1] != '\n' {
		out.WriteByte('\n')
	}
	for _, dir := range add {
		out.WriteString(dir)
		out.WriteString("/\n")
	}
	return os.WriteFile(p, out.Bytes(), 0o644)
}

// DoctorGC runs garbage collection on a zeta store.
func (b *ZetaBackend) DoctorGC(ctx context.Context) error {
	return b.repo.Gc(ctx, nil)
}

// DoctorIgnore appends the named dirs to the root .gitignore.
func (b *ZetaBackend) DoctorIgnore(ctx context.Context, dirs []string) error {
	return DoctorAppendIgnore(b.root, dirs)
}

// DoctorFetch fetches the configured remote's HEAD branch.
func (b *ZetaBackend) DoctorFetch(ctx context.Context) error {
	_, err := b.repo.DoFetch(ctx, &zeta.DoFetchOptions{FetchAlways: true})
	return err
}

// DoctorAbort is git-only; zeta has no exported abort verb.
func (b *ZetaBackend) DoctorAbort(ctx context.Context) error {
	return fmt.Errorf("doctor abort: zeta repositories have no abort verb (spec v0.3 §8)")
}

// CanDoctorAbort reports that zeta cannot abort.
func (b *ZetaBackend) CanDoctorAbort() bool { return false }

func (b *GitBackend) DoctorGC(ctx context.Context) error {
	// git gc is long-running; the UI shows busy.
	_, err := b.gitOut(ctx, "gc")
	return err
}

func (b *GitBackend) DoctorIgnore(ctx context.Context, dirs []string) error {
	return DoctorAppendIgnore(b.root, dirs)
}

// DoctorFetch is git fetch --all --prune.
func (b *GitBackend) DoctorFetch(ctx context.Context) error {
	_, err := b.gitOut(ctx, "fetch", "--all", "--prune")
	return err
}

// DoctorAbort aborts the in-progress state the residue check found.
func (b *GitBackend) DoctorAbort(ctx context.Context) error {
	dir, ok := b.gitDirPath(ctx)
	if !ok {
		return fmt.Errorf("doctor abort: .git could not be located (git rev-parse --git-dir failed)")
	}
	probe := func(name string, wantDir bool) bool {
		st, err := os.Stat(filepath.Join(dir, name))
		return err == nil && st.IsDir() == wantDir
	}
	what, args := "", ([]string)(nil)
	switch {
	case probe("rebase-merge", true), probe("rebase-apply", true):
		what, args = "rebase", []string{"rebase", "--abort"}
	case probe("MERGE_HEAD", false):
		what, args = "merge", []string{"merge", "--abort"}
	case probe("CHERRY_PICK_HEAD", false):
		what, args = "cherry-pick", []string{"cherry-pick", "--abort"}
	case probe("BISECT_LOG", false):
		what, args = "bisect", []string{"bisect", "reset"}
	}
	if args == nil {
		return fmt.Errorf("doctor abort: no operation in progress (no rebase / merge / cherry-pick / bisect)")
	}
	if _, err := b.gitOut(ctx, args...); err != nil {
		return fmt.Errorf("doctor abort (%s): %w", what, err)
	}
	return nil
}

// CanDoctorAbort reports that git can abort.
func (b *GitBackend) CanDoctorAbort() bool { return true }
