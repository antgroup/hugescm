// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package replay

import (
	"bufio"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/antgroup/hugescm/cmd/hot/pkg/stat"
	"github.com/antgroup/hugescm/cmd/hot/pkg/tr"
	"github.com/antgroup/hugescm/modules/command"
	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/git/gitobj"
	"github.com/antgroup/hugescm/modules/git/stats"
	"github.com/antgroup/hugescm/modules/strengthen"
)

// ---- reference classes ----

// RefClass groups references by what a rewrite can safely do with them, not by
// where they live. The scope of referencesToRewrite is unchanged; the class is
// what the governance report uses to explain the blast radius.
type RefClass string

const (
	RefClassHeads     RefClass = "heads"
	RefClassTags      RefClass = "tags"
	RefClassReview    RefClass = "review"
	RefClassNotes     RefClass = "notes"
	RefClassReplace   RefClass = "replace"
	RefClassOriginal  RefClass = "original"
	RefClassRemotes   RefClass = "remotes"
	RefClassTransient RefClass = "transient"
	RefClassStash     RefClass = "stash"
	RefClassOther     RefClass = "other"
)

// ClassifyRef maps a full reference name onto its governance class.
func ClassifyRef(name string) RefClass {
	switch {
	case strings.HasPrefix(name, "refs/heads/"):
		return RefClassHeads
	case strings.HasPrefix(name, "refs/tags/"):
		return RefClassTags
	case strings.HasPrefix(name, "refs/remotes/"):
		return RefClassRemotes
	case strings.HasPrefix(name, "refs/pull/"),
		strings.HasPrefix(name, "refs/merge-requests/"),
		strings.HasPrefix(name, "refs/changes/"):
		return RefClassReview
	case strings.HasPrefix(name, "refs/notes/"):
		return RefClassNotes
	case strings.HasPrefix(name, "refs/replace/"):
		return RefClassReplace
	case strings.HasPrefix(name, "refs/original/"):
		return RefClassOriginal
	case strings.HasPrefix(name, "refs/bisect/"),
		strings.HasPrefix(name, "refs/rewritten/"),
		strings.HasPrefix(name, "refs/worktree/"):
		return RefClassTransient
	case name == "refs/stash":
		return RefClassStash
	default:
		return RefClassOther
	}
}

// nonHistoryClasses are rewritten by the current scope but are not branch or
// tag history; the report calls them out so users know what else changed.
var nonHistoryClasses = []RefClass{
	RefClassReview, RefClassNotes, RefClassOriginal, RefClassTransient,
	RefClassStash, RefClassOther,
}

func isNonHistory(c RefClass) bool {
	for _, x := range nonHistoryClasses {
		if x == c {
			return true
		}
	}
	return false
}

// RefRecord is one reference read before the rewrite.
type RefRecord struct {
	Name       string
	OID        string
	Class      RefClass
	Rewritable bool
}

// Blocker is an entry that this rewrite cannot govern.
type Blocker struct {
	Kind   string // remote, detached-head
	Ref    string
	Detail string
}

func (b Blocker) String() string {
	switch b.Kind {
	case "remote":
		return fmt.Sprintf("%s still reaches %s", b.Ref, b.Detail)
	case "detached-head":
		return fmt.Sprintf("detached HEAD still reaches %s", b.Detail)
	case "skipped":
		return fmt.Sprintf("%s is outside the rewrite scope but still reaches %s", b.Ref, b.Detail)
	case "summary":
		return fmt.Sprintf("%s still reach %s", b.Ref, b.Detail)
	default:
		return strings.TrimSpace(b.Ref + " " + b.Detail)
	}
}

// ---- target matching ----

// PathMatcher matches a repository path (a rev-list path) without needing a
// tree entry.
type PathMatcher interface {
	MatchPath(string) bool
}

// OIDMatcher matches a blob object id.
type OIDMatcher interface {
	MatchOID(string) bool
}

// Target is the set of paths or blob ids a governance run is supposed to
// remove from history.
type Target struct {
	paths PathMatcher
	oids  OIDMatcher
}

// NewTarget derives a target from a matcher. A matcher may implement either
// side (or both); empty targets skip reachability scans.
func NewTarget(m Matcher) Target {
	t := Target{}
	if m == nil {
		return t
	}
	if p, ok := m.(PathMatcher); ok {
		t.paths = p
	}
	if o, ok := m.(OIDMatcher); ok {
		t.oids = o
	}
	return t
}

// NewTargetFromPatterns builds a target from path prefixes/wildcards and/or
// blob object ids. It is the CLI-facing constructor for `hot audit --pattern`.
func NewTargetFromPatterns(patterns, oids []string) Target {
	t := Target{}
	if len(patterns) > 0 {
		t.paths = NewMatcher(patterns).(PathMatcher)
	}
	if len(oids) > 0 {
		t.oids = newOIDSet(oids)
	}
	return t
}

// NewTargetFrom builds a target from exact paths and/or blob object ids.
func NewTargetFrom(paths, oids []string) Target {
	t := Target{}
	if len(paths) > 0 {
		t.paths = NewEqualer(paths).(PathMatcher)
	}
	if len(oids) > 0 {
		t.oids = newOIDSet(oids)
	}
	return t
}

func newOIDSet(oids []string) oidSet {
	set := make(oidSet, len(oids))
	for _, oid := range oids {
		set[oid] = struct{}{}
	}
	return set
}

// oidSet matches a fixed set of blob object ids.
type oidSet map[string]struct{}

func (s oidSet) MatchOID(oid string) bool {
	_, ok := s[oid]
	return ok
}

// Empty reports whether there is nothing to check.
func (t Target) Empty() bool { return t.paths == nil && t.oids == nil }

// Match reports whether oid/path belongs to the target.
func (t Target) Match(oid, path string) bool {
	if t.oids != nil && oid != "" && t.oids.MatchOID(oid) {
		return true
	}
	return t.paths != nil && path != "" && t.paths.MatchPath(path)
}

// Recorder wraps a matcher and records the blobs and paths the rewrite
// actually removes. The blob set is what the physical (L2) audit checks with
// cat-file, without a second tree walk.
type Recorder struct {
	inner Matcher
	mu    sync.Mutex
	blobs map[string]struct{}
	paths map[string]struct{}
}

// Record wraps m with a recorder.
func Record(m Matcher) *Recorder {
	return &Recorder{
		inner: m,
		blobs: map[string]struct{}{},
		paths: map[string]struct{}{},
	}
}

// Match implements Matcher.
func (r *Recorder) Match(entry *gitobj.TreeEntry, absPath string) bool {
	ok := r.inner.Match(entry, absPath)
	if !ok {
		return false
	}
	r.mu.Lock()
	if entry != nil && entry.Type() == gitobj.BlobObjectType && len(entry.Oid) != 0 {
		r.blobs[hex.EncodeToString(entry.Oid)] = struct{}{}
	}
	if absPath != "" {
		r.paths[absPath] = struct{}{}
	}
	r.mu.Unlock()
	return true
}

// Target returns the matcher's target set (not the recorded results).
func (r *Recorder) Target() Target { return NewTarget(r.inner) }

// Blobs returns the recorded blob object ids, sorted.
func (r *Recorder) Blobs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.blobs))
	for oid := range r.blobs {
		out = append(out, oid)
	}
	sort.Strings(out)
	return out
}

// Paths returns the recorded matched paths, sorted.
func (r *Recorder) Paths() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.paths))
	for p := range r.paths {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// ---- preflight plan ----

// Plan is the read-only snapshot taken before a rewrite. It records what will
// be rewritten, what will be skipped, and which roots cannot be governed by
// this command.
type Plan struct {
	RepoPath     string
	Bare         bool
	Scope        RefScope
	Refs         []RefRecord
	Rewrite      map[RefClass]int
	Skipped      []RefRecord
	Blockers     []Blocker
	ReplaceRefs  []string
	DetachedHead bool
	HeadOID      string
	HasReflog    bool
	KeepPacks    []string
	Alternates   bool
	Shallow      bool
	BeforeSize   int64
}

// Preflight reads the repository and (when target is non-empty) checks the
// roots this command will deliberately leave behind.
func Preflight(ctx context.Context, repoPath string, target Target, scopes ...RefScope) (*Plan, error) {
	scope := RefScopeHeadsTags
	if len(scopes) > 0 {
		scope = scopes[0]
	}
	refs, err := git.ParseReferences(ctx, repoPath, git.OrderNone)
	if err != nil {
		return nil, fmt.Errorf("list references: %w", err)
	}
	p := &Plan{
		RepoPath:   repoPath,
		Scope:      scope,
		Rewrite:    map[RefClass]int{},
		BeforeSize: objectsSize(repoPath),
	}
	p.Bare = git.IsBareRepository(ctx, repoPath)
	for _, ref := range refs {
		name := ref.Name.String()
		class := ClassifyRef(name)
		rec := RefRecord{Name: name, OID: ref.Target, Class: class, Rewritable: scope.Includes(class)}
		p.Refs = append(p.Refs, rec)
		if class == RefClassReplace {
			p.ReplaceRefs = append(p.ReplaceRefs, name)
		}
		if !rec.Rewritable {
			p.Skipped = append(p.Skipped, rec)
			continue
		}
		p.Rewrite[class]++
	}
	p.HasReflog = reflogPresent(ctx, repoPath, p.Bare)
	p.KeepPacks = keepPacks(repoPath)
	p.Alternates = fileExists(filepath.Join(repoPath, "objects", "info", "alternates"))
	p.Shallow = fileExists(filepath.Join(repoPath, "shallow"))
	if refname, hash, err := git.RevParseCurrent(ctx, nil, repoPath); err == nil && refname == "HEAD" {
		p.DetachedHead = true
		p.HeadOID = hash
	}
	if target.Empty() {
		return p, nil
	}
	if len(p.Skipped) > 0 {
		remotes := make([]RefRecord, 0, len(p.Skipped))
		others := make([]RefRecord, 0, len(p.Skipped))
		for _, rec := range p.Skipped {
			if rec.Class == RefClassRemotes {
				remotes = append(remotes, rec)
			} else {
				others = append(others, rec)
			}
		}
		if len(remotes) > 0 {
			p.blockSkipped(ctx, target, "remote", "remote-tracking references", remotes, []string{"--remotes"})
		}
		if len(others) > 0 {
			names := make([]string, 0, len(others))
			for _, ref := range others {
				names = append(names, ref.Name)
			}
			p.blockSkipped(ctx, target, "skipped", "skipped references", others, names)
		}
	}
	if p.DetachedHead && p.HeadOID != "" {
		if hits, _ := scanReach(ctx, repoPath, target, p.HeadOID); len(hits) > 0 {
			p.Blockers = append(p.Blockers, Blocker{Kind: "detached-head", Ref: "HEAD", Detail: hits[0]})
		}
	}
	return p, nil
}

// Blocked reports whether a non-governable entry still reaches the target.
func (p *Plan) Blocked() bool { return len(p.Blockers) > 0 }

// blockSkipped records the skipped refs that still reach target. A union scan
// decides whether any of them does; attribution then names a bounded number of
// them and summarizes the rest.
func (p *Plan) blockSkipped(ctx context.Context, target Target, kind, label string, refs []RefRecord, unionArgs []string) {
	hits, err := scanReach(ctx, p.RepoPath, target, unionArgs...)
	if err != nil || len(hits) == 0 {
		return
	}
	detail, omitted := attributeReach(ctx, p.RepoPath, target, refs)
	attributed := 0
	for _, rec := range refs {
		if d := detail[rec.Name]; d != "" {
			p.Blockers = append(p.Blockers, Blocker{Kind: kind, Ref: rec.Name, Detail: d})
			attributed++
		}
	}
	if omitted > 0 {
		p.Blockers = append(p.Blockers, Blocker{
			Kind:   "summary",
			Ref:    fmt.Sprintf("%d more %s", omitted, label),
			Detail: hits[0],
		})
	} else if attributed == 0 {
		// The union scan found a hit but per-ref attribution did not (a scan
		// error, for example). Keep the block even with a coarse detail.
		p.Blockers = append(p.Blockers, Blocker{
			Kind:   "summary",
			Ref:    fmt.Sprintf("%d %s", len(refs), label),
			Detail: hits[0],
		})
	}
}

// HardBlocked reports a rewrite whose result cannot be trusted at all.
func (p *Plan) HardBlocked() bool { return len(p.ReplaceRefs) > 0 }

// NeedsAttention reports whether the plan should be printed without -V.
func (p *Plan) NeedsAttention() bool {
	if p.Blocked() || p.HardBlocked() || p.DetachedHead {
		return true
	}
	if len(p.KeepPacks) > 0 || p.Alternates || p.Shallow {
		return true
	}
	for c, n := range p.Rewrite {
		if n > 0 && isNonHistory(c) {
			return true
		}
	}
	for _, rec := range p.Skipped {
		if rec.Class != RefClassRemotes {
			return true
		}
	}
	return false
}

// Render prints the preflight plan. It stays quiet on a clean bare repository
// unless verbose is requested.
func (p *Plan) Render(verbose bool) {
	if !verbose && !p.NeedsAttention() {
		return
	}
	fmt.Fprintf(os.Stderr, "\n%s\n", tr.W("Governance plan"))
	if len(p.Rewrite) > 0 {
		fmt.Fprintf(os.Stderr, "  %s: %s\n", tr.W("will rewrite"), formatCounts(p.Rewrite, nil))
	}
	if skipped := skippedCounts(p.Skipped, nil); skipped != "" {
		fmt.Fprintf(os.Stderr, "  %s: %s\n", tr.W("skipped"), skipped)
	}
	if p.DetachedHead {
		fmt.Fprintf(os.Stderr, "  ! detached HEAD @ %s\n", shortOID(p.HeadOID))
	}
	if nh := formatCounts(p.Rewrite, isNonHistory); nh != "" {
		fmt.Fprintf(os.Stderr, "  ! %s: %s\n", tr.W("non-history references will also be rewritten"), nh)
	}
	if nh := skippedCounts(p.Skipped, isNonHistory); nh != "" {
		fmt.Fprintf(os.Stderr, "  ! %s: %s\n", tr.W("non-history references will be skipped"), nh)
	}
	for _, b := range p.Blockers {
		fmt.Fprintf(os.Stderr, "  ! %s\n", b.String())
	}
	if len(p.ReplaceRefs) > 0 {
		fmt.Fprintf(os.Stderr, "  ! refs/replace is present (%d): %s\n", len(p.ReplaceRefs), strings.Join(p.ReplaceRefs, ", "))
	}
	if len(p.KeepPacks) > 0 {
		fmt.Fprintf(os.Stderr, "  ! .keep pack(s) present: %s\n", strings.Join(baseNames(p.KeepPacks), ", "))
	}
	if p.Alternates {
		fmt.Fprintf(os.Stderr, "  ! objects/info/alternates is present; gc cannot reclaim the shared store\n")
	}
	if p.Shallow {
		fmt.Fprintf(os.Stderr, "  ! shallow repository; history beyond the boundary is not local\n")
	}
	if verbose {
		fmt.Fprintf(os.Stderr, "  %s: %s\n", tr.W("object store"), strengthen.FormatSize(p.BeforeSize))
		if p.HasReflog {
			fmt.Fprintf(os.Stderr, "  ! reflog is present; old commits can still be recovered\n")
		}
	}
}

// ---- postflight audit ----

// AuditOptions carries the plan and the recorder results into the audit.
type AuditOptions struct {
	RepoPath     string
	Plan         *Plan
	Target       Target
	Blobs        []string
	Paths        []string
	Prune        bool
	CheckObjects bool
	Limit        int64
}

// AuditResult is the post-rewrite report. It never blocks; the command layer
// only renders it.
type AuditResult struct {
	Plan *Plan

	RefCounts map[RefClass]int
	Updated   int
	Unchanged int
	Deleted   int
	Added     int
	RefErr    string

	ReachChecked  bool
	ReachErr      string
	Reachable     []string
	ReflogOnly    []string
	ReflogErr     string
	ReachableRefs []string
	DetachedHits  []string

	PruneRequested  bool
	PhysicalChecked bool
	PhysicalResidue []string
	KeepPacks       []string
	Alternates      bool

	IndexChecked    bool
	IndexResidue    []string
	WorktreeResidue []string

	LFSCount      uint64
	LFSBytes      uint64
	LFSKnown      bool
	HasSubmodules bool
	ExternalErr   string

	RemainingLargeCount int
	RemainingLargeTotal int64
	RemainingLargeTop   []string
	LargeScanErr        string

	BeforeSize int64
	AfterSize  int64
}

// Audit verifies the local result of a rewrite. Failures are reported, never
// returned: the command has already changed the repository by this point.
func Audit(ctx context.Context, o *AuditOptions) *AuditResult {
	res := &AuditResult{Plan: o.Plan, RefCounts: map[RefClass]int{}}
	if o.Plan == nil {
		o.Plan = &Plan{RepoPath: o.RepoPath}
		res.Plan = o.Plan
	}
	res.BeforeSize = o.Plan.BeforeSize
	if refs, err := git.ParseReferences(ctx, o.RepoPath, git.OrderNone); err != nil {
		res.RefErr = err.Error()
	} else {
		res.compareRefs(refs)
	}
	res.checkReach(ctx, o)
	res.checkPhysical(ctx, o)
	res.checkIndex(ctx, o)
	res.checkExternal(ctx, o)
	res.checkRemaining(ctx, o)
	res.AfterSize = objectsSize(o.RepoPath)
	return res
}

func (r *AuditResult) compareRefs(refs []*git.Reference) {
	old := make(map[string]RefRecord, len(r.Plan.Refs))
	for _, rec := range r.Plan.Refs {
		old[rec.Name] = rec
	}
	seen := make(map[string]bool, len(refs))
	for _, ref := range refs {
		name := ref.Name.String()
		seen[name] = true
		r.RefCounts[ClassifyRef(name)]++
		rec, ok := old[name]
		if !ok {
			r.Added++
			continue
		}
		if !rec.Rewritable {
			continue
		}
		if rec.OID == ref.Target {
			r.Unchanged++
		} else {
			r.Updated++
		}
	}
	for name, rec := range old {
		if seen[name] || !rec.Rewritable {
			continue
		}
		r.Deleted++
	}
}

func (r *AuditResult) checkReach(ctx context.Context, o *AuditOptions) {
	if o.Target.Empty() {
		return
	}
	r.ReachChecked = true
	hits, err := scanReach(ctx, o.RepoPath, o.Target, "--all")
	if err != nil {
		r.ReachErr = err.Error()
		return
	}
	r.Reachable = hits
	if r.Plan.HasReflog || reflogPresent(ctx, o.RepoPath, r.Plan.Bare) {
		allHits, err := scanReach(ctx, o.RepoPath, o.Target, "--all", "--reflog")
		if err != nil {
			r.ReflogErr = err.Error()
		} else {
			r.ReflogOnly = subtractSets(allHits, hits)
		}
	}
	if len(hits) == 0 {
		return
	}
	detail, _ := attributeReach(ctx, o.RepoPath, o.Target, r.Plan.Skipped)
	for _, rec := range r.Plan.Skipped {
		if detail[rec.Name] != "" {
			r.ReachableRefs = append(r.ReachableRefs, rec.Name)
		}
	}
	if r.Plan.DetachedHead {
		if h, err := scanReach(ctx, o.RepoPath, o.Target, "HEAD"); err == nil && len(h) > 0 {
			r.DetachedHits = h
		}
	}
}

func (r *AuditResult) checkPhysical(ctx context.Context, o *AuditOptions) {
	r.PruneRequested = o.Prune
	if !o.Prune && !o.CheckObjects {
		return
	}
	r.PhysicalChecked = len(o.Blobs) > 0
	for _, oid := range o.Blobs {
		if objectExists(ctx, o.RepoPath, oid) {
			r.PhysicalResidue = append(r.PhysicalResidue, oid)
		}
	}
	r.KeepPacks = r.Plan.KeepPacks
	r.Alternates = r.Plan.Alternates
}

func (r *AuditResult) checkIndex(ctx context.Context, o *AuditOptions) {
	if r.Plan.Bare || len(o.Paths) == 0 {
		return
	}
	worktree := filepath.Dir(o.RepoPath)
	r.IndexChecked = true
	for _, p := range o.Paths {
		if fileExists(filepath.Join(worktree, filepath.FromSlash(p))) {
			r.WorktreeResidue = append(r.WorktreeResidue, p)
		}
		if indexHasPath(ctx, o.RepoPath, worktree, p) {
			r.IndexResidue = append(r.IndexResidue, p)
		}
	}
}

func (r *AuditResult) checkExternal(ctx context.Context, o *AuditOptions) {
	r.LFSKnown = true
	if fileExists(filepath.Join(o.RepoPath, "lfs", "objects")) {
		lfs, err := stats.LFSObjectsStatus(o.RepoPath)
		if err != nil {
			r.LFSKnown = false
			r.ExternalErr = err.Error()
		} else {
			r.LFSCount, r.LFSBytes = lfs.Count, lfs.Size
		}
	}
	r.HasSubmodules = pathInHead(ctx, o.RepoPath, ".gitmodules")
}

func pathInHead(ctx context.Context, repoPath, name string) bool {
	r, err := git.NewReader(ctx, &command.RunOpts{RepoPath: repoPath, Stderr: io.Discard}, "cat-file", "-e", "HEAD:"+name)
	if err != nil {
		return false
	}
	return r.Close() == nil
}

func (r *AuditResult) checkRemaining(ctx context.Context, o *AuditOptions) {
	if o.Limit <= 0 {
		return
	}
	e := stat.NewSizeExecutor(o.Limit, false).Quiet(true)
	if err := e.Run(ctx, o.RepoPath, false); err != nil {
		r.LargeScanErr = err.Error()
		return
	}
	rep := e.Report()
	if rep == nil {
		return
	}
	r.RemainingLargeCount = rep.AllRefs.Count
	r.RemainingLargeTotal = rep.AllRefs.Total
	for i, item := range rep.AllRefs.Items {
		if i >= 3 {
			break
		}
		r.RemainingLargeTop = append(r.RemainingLargeTop,
			fmt.Sprintf("%s %s", item.Path, strengthen.FormatSize(item.Total)))
	}
}

// Render prints the audit. It always returns normally; residue is information,
// not an error.
func (r *AuditResult) Render() {
	fmt.Fprintf(os.Stderr, "\n%s\n", tr.W("Governance audit"))
	r.renderRefs()
	r.renderReach()
	r.renderPhysical()
	r.renderIndex()
	r.renderExternal()
	r.renderRemaining()
	r.renderSize()
	fmt.Fprintf(os.Stderr, "  [i] %s\n", tr.W("external copies (clones, forks, backups, LFS) are not verified (L3)"))
	fmt.Fprintf(os.Stderr, "  %s\n", r.Conclusion())
}

func (r *AuditResult) renderRefs() {
	icon := "ok"
	if r.RefErr != "" {
		icon = "!"
	}
	fmt.Fprintf(os.Stderr, "  [%s] %s: %d updated, %d unchanged, %d added, %d deleted\n",
		icon, tr.W("references"), r.Updated, r.Unchanged, r.Added, r.Deleted)
	if r.RefErr != "" {
		fmt.Fprintf(os.Stderr, "        %s\n", r.RefErr)
	}
	if nh := formatCounts(r.RefCounts, isNonHistory); nh != "" {
		fmt.Fprintf(os.Stderr, "        ! %s: %s\n", tr.W("non-history references present"), nh)
	}
	if len(r.Plan.Skipped) > 0 {
		remotes, others := 0, 0
		for _, rec := range r.Plan.Skipped {
			if rec.Class == RefClassRemotes {
				remotes++
			} else {
				others++
			}
		}
		if remotes > 0 {
			fmt.Fprintf(os.Stderr, "        i %s: %d\n", tr.W("refs/remotes left untouched"), remotes)
		}
		if others > 0 {
			fmt.Fprintf(os.Stderr, "        i %s: %d\n", tr.W("skipped references"), others)
		}
	}
}

func (r *AuditResult) renderReach() {
	if !r.ReachChecked {
		fmt.Fprintf(os.Stderr, "  [i] %s\n", tr.W("reachability not checked (no file target)"))
		return
	}
	if r.ReachErr != "" {
		fmt.Fprintf(os.Stderr, "  [!] %s: %s\n", tr.W("reachability check failed"), r.ReachErr)
		return
	}
	if len(r.Reachable) > 0 {
		fmt.Fprintf(os.Stderr, "  [!] %s: %s\n", tr.W("target is still reachable from references"), joinLimit(r.Reachable, 3))
		for _, name := range r.ReachableRefs {
			fmt.Fprintf(os.Stderr, "        %s\n", name)
		}
		if len(r.DetachedHits) > 0 {
			fmt.Fprintf(os.Stderr, "        HEAD\n")
		}
	} else {
		fmt.Fprintf(os.Stderr, "  [ok] %s\n", tr.W("target is not reachable from any reference (L1)"))
	}
	if len(r.ReflogOnly) > 0 {
		fmt.Fprintf(os.Stderr, "  [!] %s: %s\n", tr.W("target is still reachable from reflog"), joinLimit(r.ReflogOnly, 3))
	}
	if r.ReflogErr != "" {
		fmt.Fprintf(os.Stderr, "  [!] %s: %s\n", tr.W("reflog check failed"), r.ReflogErr)
	}
}

func (r *AuditResult) renderPhysical() {
	if !r.PruneRequested && !r.PhysicalChecked {
		fmt.Fprintf(os.Stderr, "  [i] %s\n", tr.W("prune not requested; physical reclaim not checked (L2)"))
		return
	}
	if !r.PhysicalChecked {
		if !r.ReachChecked {
			fmt.Fprintf(os.Stderr, "  [i] %s\n", tr.W("no file target; physical reclaim not applicable (L2)"))
		} else {
			fmt.Fprintf(os.Stderr, "  [i] %s\n", tr.W("physical check limited to file-level targets (L2)"))
		}
		return
	}
	if len(r.PhysicalResidue) == 0 {
		fmt.Fprintf(os.Stderr, "  [ok] %s\n", tr.W("target objects are gone from the object store (L2)"))
	} else {
		fmt.Fprintf(os.Stderr, "  [!] %s: %d\n", tr.W("target objects are still in the object store"), len(r.PhysicalResidue))
		if len(r.KeepPacks) > 0 {
			fmt.Fprintf(os.Stderr, "        .keep: %s\n", strings.Join(baseNames(r.KeepPacks), ", "))
		}
		if r.Alternates {
			fmt.Fprintf(os.Stderr, "        objects/info/alternates\n")
		}
	}
}

func (r *AuditResult) renderIndex() {
	if !r.IndexChecked {
		return
	}
	if len(r.IndexResidue) > 0 {
		fmt.Fprintf(os.Stderr, "  [!] %s: %s\n",
			tr.W("index still contains the target; the next commit can re-add it"),
			joinLimit(r.IndexResidue, 3))
	}
	if len(r.WorktreeResidue) > 0 {
		fmt.Fprintf(os.Stderr, "  [!] %s: %s\n",
			tr.W("working tree still contains the target"),
			joinLimit(r.WorktreeResidue, 3))
	}
}

func (r *AuditResult) renderExternal() {
	if r.LFSCount > 0 {
		fmt.Fprintf(os.Stderr, "  [i] %s: %d (%s)\n",
			tr.W("LFS objects"), r.LFSCount, strengthen.FormatSizeU(r.LFSBytes))
	}
	if r.HasSubmodules {
		fmt.Fprintf(os.Stderr, "  [!] %s\n", tr.W("submodules present; govern each submodule separately"))
	}
	if r.ExternalErr != "" {
		fmt.Fprintf(os.Stderr, "  [!] %s: %s\n", tr.W("LFS scan failed"), r.ExternalErr)
	}
}

func (r *AuditResult) renderRemaining() {
	if r.LargeScanErr != "" {
		fmt.Fprintf(os.Stderr, "  [!] %s: %s\n", tr.W("remaining large-file scan failed"), r.LargeScanErr)
		return
	}
	if r.RemainingLargeCount == 0 {
		return
	}
	fmt.Fprintf(os.Stderr, "  [i] %s: %d (%s)\n",
		tr.W("other large files still present"), r.RemainingLargeCount,
		strengthen.FormatSize(r.RemainingLargeTotal))
	for _, item := range r.RemainingLargeTop {
		fmt.Fprintf(os.Stderr, "        %s\n", item)
	}
}

func (r *AuditResult) renderSize() {
	fmt.Fprintf(os.Stderr, "  [i] %s: %s -> %s\n",
		tr.W("object store"), strengthen.FormatSize(r.BeforeSize), strengthen.FormatSize(r.AfterSize))
}

// Status returns a stable machine-readable verdict: complete, incomplete,
// no_target, or error.
func (r *AuditResult) Status() string {
	if r.RefErr != "" || r.ReachErr != "" || r.ReflogErr != "" {
		return "error"
	}
	if !r.ReachChecked && !r.PhysicalChecked {
		return "no_target"
	}
	l1 := !r.ReachChecked || (len(r.Reachable) == 0 && len(r.ReflogOnly) == 0)
	l2 := !r.PhysicalChecked || len(r.PhysicalResidue) == 0
	if l1 && l2 {
		return "complete"
	}
	return "incomplete"
}

// Conclusion returns the human-readable audit verdict.
func (r *AuditResult) Conclusion() string {
	switch r.Status() {
	case "no_target":
		return tr.W("conclusion: audit complete (no file target)")
	case "complete":
		switch {
		case r.PhysicalChecked && !r.ReachChecked:
			return tr.W("conclusion: audit complete (L2 only)")
		case r.PhysicalChecked:
			return tr.W("conclusion: local governance complete (L1+L2)")
		case r.PruneRequested:
			return tr.W("conclusion: local governance complete (L1; L2 not applicable)")
		default:
			return tr.W("conclusion: local governance complete (L1; L2 not checked)")
		}
	default:
		return tr.W("conclusion: local governance incomplete")
	}
}

// ---- helpers ----

func objectsSize(repoPath string) int64 {
	size, err := strengthen.Du(filepath.Join(repoPath, "objects"))
	if err != nil {
		return 0
	}
	return size
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func keepPacks(repoPath string) []string {
	matches, _ := filepath.Glob(filepath.Join(repoPath, "objects", "pack", "*.keep"))
	sort.Strings(matches)
	return matches
}

func baseNames(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, filepath.Base(p))
	}
	return out
}

func shortOID(oid string) string {
	if len(oid) > 9 {
		return oid[:9]
	}
	return oid
}

func reflogPresent(ctx context.Context, repoPath string, bare bool) bool {
	if st, err := os.Stat(filepath.Join(repoPath, "logs")); err == nil && st.IsDir() {
		return true
	}
	cmd := command.New(ctx, command.NoDir, "git", "--git-dir", repoPath, "config", "--get", "core.logAllRefUpdates")
	v, err := cmd.OneLine()
	if err != nil {
		return !bare
	}
	v = strings.ToLower(strings.TrimSpace(v))
	switch v {
	case "true", "always":
		return true
	case "false":
		return false
	default:
		return !bare
	}
}

func objectExists(ctx context.Context, repoPath, oid string) bool {
	r, err := git.NewReader(ctx, &command.RunOpts{RepoPath: repoPath, Stderr: io.Discard}, "cat-file", "-e", oid)
	if err != nil {
		return false
	}
	return r.Close() == nil
}

// indexHasPath reports whether path is still tracked in the index. A staged
// path keeps its blob alive through gc and would be re-added by the next
// commit, so it is part of the local governance audit for worktree clones.
func indexHasPath(ctx context.Context, gitDir, worktree, path string) bool {
	cmd := command.New(ctx, command.NoDir, "git", "--git-dir", gitDir, "--work-tree", worktree, "ls-files", "--", path)
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) != ""
}

// maxAttributedRefs bounds how many distinct reference tips a single
// attribution pass walks. Mirrors commonly carry thousands of refs/pull/*
// refs plus dozens of remote refs; one full-history rev-list per ref looks
// indistinguishable from a hang. The union scan that precedes attribution
// already decides whether the target is reachable, so the cap only limits
// per-ref detail.
const maxAttributedRefs = 32

// attributeReach maps target reachability back to individual references.
// References sharing a tip share one walk. When more than maxAttributedRefs
// distinct tips remain, omitted counts the refs left unattributed.
func attributeReach(ctx context.Context, repoPath string, target Target, refs []RefRecord) (detail map[string]string, omitted int) {
	detail = make(map[string]string, len(refs))
	tips := make(map[string]string, len(refs))
	walked := 0
	for _, rec := range refs {
		key := rec.OID
		if key == "" {
			key = rec.Name
		}
		if d, ok := tips[key]; ok {
			detail[rec.Name] = d
			continue
		}
		if walked >= maxAttributedRefs {
			omitted++
			continue
		}
		walked++
		d := ""
		if hits, err := scanReach(ctx, repoPath, target, rec.Name); err == nil && len(hits) > 0 {
			d = hits[0]
		}
		tips[key] = d
		detail[rec.Name] = d
	}
	return detail, omitted
}

// scanReach walks rev-list --objects with the given revision arguments and
// returns the paths (or object ids) that match the target.
func scanReach(ctx context.Context, repoPath string, target Target, revArgs ...string) ([]string, error) {
	if target.Empty() {
		return nil, nil
	}
	args := append([]string{"-c", "core.quotePath=false", "rev-list", "--objects"}, revArgs...)
	r, err := git.NewReader(ctx, &command.RunOpts{RepoPath: repoPath}, args...)
	if err != nil {
		return nil, err
	}
	var hits []string
	seen := map[string]struct{}{}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		oid, path, _ := strings.Cut(scanner.Text(), " ")
		if !target.Match(oid, path) {
			continue
		}
		key := path
		if key == "" {
			key = oid
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		hits = append(hits, key)
	}
	if err := scanner.Err(); err != nil {
		_ = r.Close()
		return hits, err
	}
	if err := r.Close(); err != nil {
		return hits, err
	}
	return hits, nil
}

func subtractSets(all, base []string) []string {
	if len(all) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(base))
	for _, s := range base {
		seen[s] = struct{}{}
	}
	var out []string
	for _, s := range all {
		if _, ok := seen[s]; ok {
			continue
		}
		out = append(out, s)
	}
	return out
}

func joinLimit(items []string, n int) string {
	if len(items) <= n {
		return strings.Join(items, ", ")
	}
	return strings.Join(items[:n], ", ") + fmt.Sprintf(" (+%d)", len(items)-n)
}

func skippedCounts(recs []RefRecord, filter func(RefClass) bool) string {
	counts := map[RefClass]int{}
	for _, rec := range recs {
		if filter != nil && !filter(rec.Class) {
			continue
		}
		counts[rec.Class]++
	}
	return formatCounts(counts, nil)
}

func formatCounts(counts map[RefClass]int, filter func(RefClass) bool) string {
	classes := make([]string, 0, len(counts))
	for c, n := range counts {
		if n == 0 {
			continue
		}
		if filter != nil && !filter(c) {
			continue
		}
		classes = append(classes, fmt.Sprintf("%s %d", c, n))
	}
	sort.Strings(classes)
	return strings.Join(classes, " · ")
}
