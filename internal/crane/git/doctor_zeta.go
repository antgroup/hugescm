// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/antgroup/hugescm/modules/plumbing"
	"github.com/antgroup/hugescm/modules/strengthen"
	"github.com/antgroup/hugescm/modules/zeta/object"
	"github.com/antgroup/hugescm/pkg/zeta"
	zodb "github.com/antgroup/hugescm/pkg/zeta/odb"
)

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
