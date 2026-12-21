// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package doctor

import (
	"bufio"
	"context"
	"fmt"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/antgroup/hugescm/cmd/hot/pkg/replay"
	"github.com/antgroup/hugescm/cmd/hot/pkg/stat"
	"github.com/antgroup/hugescm/cmd/hot/pkg/tr"
	"github.com/antgroup/hugescm/modules/command"
	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/git/stats"
	"github.com/antgroup/hugescm/modules/strengthen"
	"golang.org/x/term"
)

// Options controls one repository analysis.
type Options struct {
	RepoPath string
	Limit    int64 // blobs below this size are not classified; 0 means all
	Top      int   // max files kept per kind; <=0 means all
}

// Report is the headless data layer behind `hot doctor` and its future TUI.
type Report struct {
	RepoPath     string            `json:"repo_path"`
	Bare         bool              `json:"bare"`
	ObjectFormat string            `json:"object_format"`
	RefBackend   string            `json:"ref_backend"`
	RuleSource   string            `json:"rule_source,omitempty"`
	RuleCount    int               `json:"rule_count,omitempty"`
	Limit        int64             `json:"limit"`
	Refs         RefSummary        `json:"refs"`
	Storage      StorageSummary    `json:"storage"`
	Governance   GovernanceSummary `json:"governance"`
	AllRefs      Scope             `json:"all_refs"`
	Head         *Scope            `json:"head,omitempty"`
	Errors       []string          `json:"errors,omitempty"`
}

// Ref is one reference with its governance class.
type Ref struct {
	Name  string `json:"name"`
	OID   string `json:"oid"`
	Class string `json:"class"`
}

// RefSummary is the repository's reference inventory.
type RefSummary struct {
	Total  int            `json:"total"`
	Counts map[string]int `json:"counts"`
	Refs   []Ref          `json:"refs"`
}

// StorageSummary is the object-store breakdown.
type StorageSummary struct {
	ObjectBytes  int64  `json:"object_bytes"`
	LooseCount   uint64 `json:"loose_count"`
	LooseBytes   uint64 `json:"loose_bytes"`
	PackCount    uint64 `json:"pack_count"`
	PackBytes    uint64 `json:"pack_bytes"`
	KeepCount    uint64 `json:"keep_count"`
	KeepBytes    uint64 `json:"keep_bytes"`
	CruftCount   uint64 `json:"cruft_count"`
	CruftBytes   uint64 `json:"cruft_bytes"`
	GarbageCount uint64 `json:"garbage_count"`
	GarbageBytes uint64 `json:"garbage_bytes"`
	LFSCount     uint64 `json:"lfs_count"`
	LFSBytes     uint64 `json:"lfs_bytes"`
}

// GovernanceSummary is what the audit/preflight knows without a removal target.
type GovernanceSummary struct {
	DetachedHead   bool     `json:"detached_head"`
	HasReflog      bool     `json:"has_reflog"`
	Alternates     bool     `json:"alternates"`
	Shallow        bool     `json:"shallow"`
	KeepPacks      []string `json:"keep_packs,omitempty"`
	ReplaceRefs    []string `json:"replace_refs,omitempty"`
	SkippedRemotes []string `json:"skipped_remotes,omitempty"`
	NonHistoryRefs []string `json:"non_history_refs,omitempty"`
}

// Category is one kind or origin bucket.
type Category struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
	Total int64  `json:"total"`
}

// File is one classified path.
type File struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"` // cumulative across history
	Count  int    `json:"count"`
	Kind   string `json:"kind"`
	Origin string `json:"origin"`
	InHead bool   `json:"in_head"`
}

// Scope is one reachability scope (all refs or HEAD).
type Scope struct {
	Total    int64      `json:"total"`
	Count    int        `json:"count"`
	Kinds    []Category `json:"kinds"`
	Origins  []Category `json:"origins"`
	Files    []File     `json:"files"`
	AllFiles []File     `json:"-"` // complete list for the TUI
}

// Analyze builds one repository report. Reference inventory and governance
// state are mandatory; the size scan and storage walk are best-effort and
// append to Errors instead of failing the whole report.
func Analyze(ctx context.Context, o *Options) (*Report, error) {
	if o == nil {
		return nil, fmt.Errorf("nil doctor options")
	}
	plan, err := replay.Preflight(ctx, o.RepoPath, replay.Target{})
	if err != nil {
		return nil, err
	}
	hash, refFormat := git.ExtensionsFormat(o.RepoPath)
	rep := &Report{
		RepoPath:     o.RepoPath,
		Bare:         plan.Bare,
		ObjectFormat: hash.String(),
		RefBackend:   refFormat,
		Limit:        o.Limit,
		Refs:         buildRefs(plan),
		Governance:   buildGovernance(plan),
	}
	classifier, source, ruleErr := LoadClassifier(ctx, o.RepoPath)
	if ruleErr != nil {
		rep.Errors = append(rep.Errors, ruleErr.Error())
	}
	if source != "" {
		rep.RuleSource = source
		rep.RuleCount = classifier.Len()
	}
	storage, err := buildStorage(ctx, o.RepoPath, refFormat)
	if err != nil {
		rep.Errors = append(rep.Errors, err.Error())
	}
	rep.Storage = storage

	e := stat.NewSizeExecutor(o.Limit, true).Quiet(true)
	if err := e.Run(ctx, o.RepoPath, true); err != nil {
		rep.Errors = append(rep.Errors, err.Error())
		return rep, nil
	}
	sr := e.Report()
	if sr == nil {
		return rep, nil
	}
	headPaths := headPathSet(ctx, o.RepoPath)
	rep.AllRefs = buildScope(sr.AllRefs, o.Top, headPaths, classifier)
	if sr.DefaultBranch != nil {
		head := buildScope(*sr.DefaultBranch, o.Top, nil, classifier)
		rep.Head = &head
	}
	return rep, nil
}

// headPathSet lists every path in HEAD, independent of the size limit, so the
// report can say whether a historical large file still exists on the default
// branch. An unborn HEAD simply yields an empty set.
func headPathSet(ctx context.Context, repoPath string) map[string]bool {
	set := map[string]bool{}
	r, err := git.NewReader(ctx, &command.RunOpts{RepoPath: repoPath, Stderr: io.Discard},
		"-c", "core.quotePath=false", "ls-tree", "-r", "--name-only", "HEAD")
	if err != nil {
		return set
	}
	defer r.Close() // nolint
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		if p := strings.TrimSpace(scanner.Text()); p != "" {
			set[p] = true
		}
	}
	return set
}

func buildRefs(plan *replay.Plan) RefSummary {
	out := RefSummary{Counts: map[string]int{}}
	for _, rec := range plan.Refs {
		out.Counts[string(rec.Class)]++
		out.Refs = append(out.Refs, Ref{Name: rec.Name, OID: rec.OID, Class: string(rec.Class)})
	}
	out.Total = len(out.Refs)
	sort.Slice(out.Refs, func(i, j int) bool { return out.Refs[i].Name < out.Refs[j].Name })
	return out
}

func buildGovernance(plan *replay.Plan) GovernanceSummary {
	g := GovernanceSummary{
		DetachedHead: plan.DetachedHead,
		HasReflog:    plan.HasReflog,
		Alternates:   plan.Alternates,
		Shallow:      plan.Shallow,
	}
	for _, p := range plan.KeepPacks {
		g.KeepPacks = append(g.KeepPacks, filepath.Base(p))
	}
	g.ReplaceRefs = append(g.ReplaceRefs, plan.ReplaceRefs...)
	for _, rec := range plan.Refs {
		switch rec.Class {
		case replay.RefClassRemotes:
			g.SkippedRemotes = append(g.SkippedRemotes, rec.Name)
		case replay.RefClassHeads, replay.RefClassTags, replay.RefClassReplace:
			// branch/tag history is the normal governance surface; replace is
			// reported separately
		default:
			g.NonHistoryRefs = append(g.NonHistoryRefs, rec.Name)
		}
	}
	sort.Strings(g.KeepPacks)
	sort.Strings(g.ReplaceRefs)
	sort.Strings(g.SkippedRemotes)
	sort.Strings(g.NonHistoryRefs)
	return g
}

func buildStorage(ctx context.Context, repoPath, refFormat string) (StorageSummary, error) {
	var s StorageSummary
	si, err := stats.Status(ctx, repoPath, refFormat)
	if err != nil {
		return s, fmt.Errorf("storage scan: %w", err)
	}
	s.LooseCount = si.LooseObjects.Count
	s.LooseBytes = si.LooseObjects.Size
	s.PackCount = si.Packfiles.Count
	s.PackBytes = si.Packfiles.Size
	s.KeepCount = si.Packfiles.KeepCount
	s.KeepBytes = si.Packfiles.KeepSize
	s.CruftCount = si.Packfiles.CruftCount
	s.CruftBytes = si.Packfiles.CruftSize
	s.GarbageCount = si.LooseObjects.GarbageCount + si.Packfiles.GarbageCount
	s.GarbageBytes = si.LooseObjects.GarbageSize + si.Packfiles.GarbageSize
	s.LFSCount = si.LFS.Count
	s.LFSBytes = si.LFS.Size
	s.ObjectBytes = int64(si.LooseObjects.Size + si.Packfiles.Size)
	return s, nil
}

func buildScope(in stat.SizeScope, top int, headPaths map[string]bool, classifier *Classifier) Scope {
	out := Scope{Total: in.Total, Count: in.Count}
	kinds := map[string]*Category{}
	origins := map[string]*Category{}
	files := make([]File, 0, len(in.Items))
	for _, item := range in.Items {
		kind, origin := classifier.Classify(item.Path)
		addCategory(kinds, kind, item.Total)
		addCategory(origins, origin, item.Total)
		inHead := headPaths == nil || headPaths[item.Path]
		files = append(files, File{
			Path:   item.Path,
			Size:   item.Total,
			Count:  item.Count,
			Kind:   kind,
			Origin: origin,
			InHead: inHead,
		})
	}
	out.Kinds = sortedCategories(kinds)
	out.Origins = sortedCategories(origins)
	sort.Slice(files, func(i, j int) bool {
		if files[i].Size != files[j].Size {
			return files[i].Size > files[j].Size
		}
		return files[i].Path < files[j].Path
	})
	out.AllFiles = files
	out.Files = topPerKind(files, top)
	return out
}

func addCategory(m map[string]*Category, name string, size int64) {
	c, ok := m[name]
	if !ok {
		c = &Category{Name: name}
		m[name] = c
	}
	c.Count++
	c.Total += size
}

func sortedCategories(m map[string]*Category) []Category {
	out := make([]Category, 0, len(m))
	for _, c := range m {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Total != out[j].Total {
			return out[i].Total > out[j].Total
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// topPerKind keeps the largest top files of every kind. A non-positive top
// keeps everything.
func topPerKind(files []File, top int) []File {
	if top <= 0 {
		return files
	}
	seen := map[string]int{}
	out := make([]File, 0, len(files))
	for _, f := range files {
		if seen[f.Kind] >= top {
			continue
		}
		seen[f.Kind]++
		out = append(out, f)
	}
	return out
}

// Render writes the human-readable report.
func (r *Report) Render(w io.Writer) {
	t := newTextTheme(w)
	kind := tr.W("bare")
	if !r.Bare {
		kind = tr.W("worktree")
	}
	_, _ = fmt.Fprintf(w, "%s: %s (%s)\n", t.title(tr.W("Repository")), r.RepoPath, t.muted(kind))
	_, _ = fmt.Fprintf(w, "%s: %s · refs %s\n", t.title(tr.W("Format")), r.ObjectFormat, tr.W(r.RefBackend))
	_, _ = fmt.Fprintf(w, "%s: %s\n", t.title(tr.W("Classification")),
		t.muted(tr.W("name-based heuristics; override with .hot-doctor.toml")))
	if r.RuleSource != "" {
		_, _ = fmt.Fprintf(w, "%s: %s (%d)\n", t.title(tr.W("rules")), r.RuleSource, r.RuleCount)
	}
	_, _ = fmt.Fprintf(w, "%s: %s (%s %d / %s · %s %d / %s · %s %d / %s · %s %d / %s · %s %d / %s)\n",
		t.title(tr.W("Storage")), strengthen.FormatSize(r.Storage.ObjectBytes),
		tr.W("packs"), r.Storage.PackCount, strengthen.FormatSizeU(r.Storage.PackBytes),
		tr.W("loose"), r.Storage.LooseCount, strengthen.FormatSizeU(r.Storage.LooseBytes),
		tr.W("keep"), r.Storage.KeepCount, strengthen.FormatSizeU(r.Storage.KeepBytes),
		tr.W("cruft"), r.Storage.CruftCount, strengthen.FormatSizeU(r.Storage.CruftBytes),
		tr.W("lfs"), r.Storage.LFSCount, strengthen.FormatSizeU(r.Storage.LFSBytes))
	_, _ = fmt.Fprintf(w, "%s: %d (%s)\n", t.title(tr.W("Refs")), r.Refs.Total, formatCounts(r.Refs.Counts))
	gov := fmt.Sprintf("%s: %s %s · %s %d · %s %d · .keep %d · %s %s · %s %s · %s %d",
		tr.W("Governance"), tr.W("reflog"), yesNo(r.Governance.HasReflog),
		tr.W("non-governable remotes"), len(r.Governance.SkippedRemotes),
		tr.W("non-history references"), len(r.Governance.NonHistoryRefs),
		len(r.Governance.KeepPacks),
		tr.W("alternates"), yesNo(r.Governance.Alternates), tr.W("shallow"), yesNo(r.Governance.Shallow),
		tr.W("replace"), len(r.Governance.ReplaceRefs))
	if !r.Governance.DetachedHead && len(r.Governance.ReplaceRefs) == 0 &&
		len(r.Governance.KeepPacks) == 0 && len(r.Governance.NonHistoryRefs) == 0 &&
		!r.Governance.Alternates && !r.Governance.Shallow {
		_, _ = fmt.Fprintln(w, gov)
	} else {
		_, _ = fmt.Fprintln(w, t.warn(gov))
	}
	if r.Governance.DetachedHead {
		_, _ = fmt.Fprintf(w, "%s: %s\n", t.title(tr.W("Governance")), t.warn(tr.W("detached HEAD")))
	}
	renderScope(w, t, tr.W("all refs"), r.Limit, r.AllRefs)
	if r.Head != nil {
		renderScope(w, t, "HEAD", r.Limit, *r.Head)
	}
	for _, e := range r.Errors {
		_, _ = fmt.Fprintf(w, "%s\n", t.err("! "+e))
	}
}

type textTheme struct {
	color bool
}

func newTextTheme(w io.Writer) textTheme {
	if f, ok := w.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		return textTheme{color: true}
	}
	return textTheme{}
}

func (t textTheme) paint(s string, c color.Color, bold bool) string {
	if !t.color {
		return s
	}
	style := lipgloss.NewStyle().Foreground(c)
	if bold {
		style = style.Bold(true)
	}
	return style.Render(s)
}

func (t textTheme) title(s string) string  { return t.paint(s, lipgloss.Color("#7DD3FC"), true) }
func (t textTheme) muted(s string) string  { return t.paint(s, lipgloss.Color("#94A3B8"), false) }
func (t textTheme) warn(s string) string   { return t.paint(s, lipgloss.Color("#FBBF24"), true) }
func (t textTheme) err(s string) string    { return t.paint(s, lipgloss.Color("#F87171"), true) }
func (t textTheme) accent(s string) string { return t.paint(s, lipgloss.Color("#F472B6"), true) }

func (t textTheme) kind(kind, s string) string {
	return t.paint(s, kindColor(kind), false)
}

func (t textTheme) origin(origin, s string) string {
	switch origin {
	case OriginVendored:
		return t.paint(s, lipgloss.Color("#FBBF24"), false)
	case OriginGenerated:
		return t.paint(s, lipgloss.Color("#60A5FA"), false)
	default:
		return t.paint(s, lipgloss.Color("#94A3B8"), false)
	}
}

func kindColor(kind string) color.Color {
	switch kind {
	case KindMedia:
		return lipgloss.Color("#F472B6")
	case KindArchive:
		return lipgloss.Color("#FBBF24")
	case KindData:
		return lipgloss.Color("#60A5FA")
	case KindConfig:
		return lipgloss.Color("#22D3EE")
	case KindDocs:
		return lipgloss.Color("#34D399")
	case KindCode:
		return lipgloss.Color("#A78BFA")
	case KindBinary:
		return lipgloss.Color("#F87171")
	case KindModel:
		return lipgloss.Color("#C084FC")
	case KindDisk:
		return lipgloss.Color("#FB923C")
	case KindLog:
		return lipgloss.Color("#94A3B8")
	default:
		return lipgloss.Color("#94A3B8")
	}
}

func renderScope(w io.Writer, t textTheme, name string, limit int64, s Scope) {
	limitLabel := "all"
	if limit > 0 {
		limitLabel = "≥" + strengthen.FormatSize(limit)
	}
	_, _ = fmt.Fprintf(w, "\n%s (%s, %s): %d · %s\n", t.title(name), limitLabel,
		tr.W("cumulative size"), s.Count, strengthen.FormatSize(s.Total))
	header := "  " + t.muted(fit(tr.W("kind"), 12)) + " " + t.muted(fitRight(tr.W("count"), 5)) + " " + t.muted(fitRight(tr.W("size"), 10))
	_, _ = fmt.Fprintln(w, header)
	for _, c := range s.Kinds {
		row := fit(tr.W(c.Name), 12) + " " + fitRight(fmt.Sprintf("%d", c.Count), 5) + " " + fitRight(strengthen.FormatSize(c.Total), 10)
		_, _ = fmt.Fprintln(w, "  "+t.kind(c.Name, row))
	}
	_, _ = fmt.Fprintln(w, "  "+t.muted(fit(tr.W("origin"), 12))+" "+t.muted(fitRight(tr.W("count"), 5))+" "+t.muted(fitRight(tr.W("size"), 10)))
	for _, c := range s.Origins {
		row := fit(tr.W(c.Name), 12) + " " + fitRight(fmt.Sprintf("%d", c.Count), 5) + " " + fitRight(strengthen.FormatSize(c.Total), 10)
		_, _ = fmt.Fprintln(w, "  "+t.origin(c.Name, row))
	}
	if len(s.Files) == 0 {
		return
	}
	_, _ = fmt.Fprintf(w, "  %s:\n", t.accent(tr.W("top files")))
	for _, f := range s.Files {
		size := t.paint(fitRight(strengthen.FormatSize(f.Size), 9), lipgloss.Color("#22D3EE"), true)
		_, _ = fmt.Fprintf(w, "    %s  %s  (%s/%s)\n", size, f.Path, t.kind(f.Kind, tr.W(f.Kind)), t.origin(f.Origin, tr.W(f.Origin)))
	}
}

func formatCounts[T ~string](counts map[T]int) string {
	parts := make([]string, 0, len(counts))
	for name, n := range counts {
		if n == 0 {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %d", tr.W(string(name)), n))
	}
	sort.Strings(parts)
	return strings.Join(parts, " · ")
}

func yesNo(v bool) string {
	if v {
		return tr.W("yes")
	}
	return tr.W("no")
}
