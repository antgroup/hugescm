// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package replay

import (
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/git/gitobj"
)

func TestClassifyRef(t *testing.T) {
	cases := []struct {
		name string
		want RefClass
	}{
		{"refs/heads/main", RefClassHeads},
		{"refs/tags/v1", RefClassTags},
		{"refs/remotes/origin/main", RefClassRemotes},
		{"refs/pull/1/head", RefClassReview},
		{"refs/merge-requests/1/head", RefClassReview},
		{"refs/changes/01/1/1", RefClassReview},
		{"refs/notes/commits", RefClassNotes},
		{"refs/replace/abc", RefClassReplace},
		{"refs/original/refs/heads/main", RefClassOriginal},
		{"refs/bisect/bad", RefClassTransient},
		{"refs/rewritten/one", RefClassTransient},
		{"refs/worktree/w", RefClassTransient},
		{"refs/stash", RefClassStash},
		{"refs/meta/config", RefClassOther},
	}
	for _, c := range cases {
		if got := ClassifyRef(c.name); got != c.want {
			t.Fatalf("ClassifyRef(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestNewTargetFrom(t *testing.T) {
	target := NewTargetFrom([]string{"assets/big.bin"}, []string{"deadbeef"})
	if target.Empty() {
		t.Fatal("combined target should not be empty")
	}
	if !target.Match("deadbeef", "") {
		t.Fatal("blob target should match by oid")
	}
	if !target.Match("", "assets/big.bin") {
		t.Fatal("path target should match by path")
	}
	if target.Match("cafe", "other/path") {
		t.Fatal("unrelated path/oid should not match")
	}
}

func TestAuditLFSAndSubmodules(t *testing.T) {
	requireGit(t)
	repo, odb := makeBareRepo(t)
	blob := writeBlob(t, odb, "[submodule \"x\"]\n")
	tree := writeTree(t, odb, &gitobj.TreeEntry{Name: ".gitmodules", Filemode: 0100644, Oid: blob})
	commit := writeCommit(t, odb, tree, nil, "add submodule\n")
	updateRef(t, repo, "refs/heads/main", commit)

	lfsDir := filepath.Join(repo, "lfs", "objects", "aa")
	if err := os.MkdirAll(lfsDir, 0o755); err != nil {
		t.Fatalf("mkdir lfs: %v", err)
	}
	body := []byte("lfs object\n")
	if err := os.WriteFile(filepath.Join(lfsDir, strings.Repeat("a", 64)), body, 0o644); err != nil {
		t.Fatalf("write lfs object: %v", err)
	}

	plan, err := Preflight(context.Background(), repo, Target{})
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	res := Audit(context.Background(), &AuditOptions{RepoPath: repo, Plan: plan})
	if !res.HasSubmodules {
		t.Fatal("submodule marker should be detected")
	}
	if res.LFSCount != 1 || res.LFSBytes != uint64(len(body)) {
		t.Fatalf("lfs = %d/%d, want 1/%d", res.LFSCount, res.LFSBytes, len(body))
	}
	if res.ExternalErr != "" {
		t.Fatalf("unexpected external error: %s", res.ExternalErr)
	}
}

func TestParseRefScope(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "heads,tags"},
		{"heads,tags", "heads,tags"},
		{"heads+tags", "heads+tags"},
		{"all-local", "all-local"},
		{"ALL", "all-local"},
		{"heads,tags,pull", "heads,tags,pull"},
		{"notes", "notes"},
		{"heads tags", "heads tags"},
	}
	for _, c := range cases {
		got, err := ParseRefScope(c.in)
		if err != nil || got.String() != c.want {
			t.Fatalf("ParseRefScope(%q) = (%q,%v), want (%q,nil)", c.in, got.String(), err, c.want)
		}
	}
	for _, bad := range []string{"nope", "remotes", "replace"} {
		if _, err := ParseRefScope(bad); err == nil {
			t.Fatalf("ParseRefScope(%q) should fail", bad)
		}
	}
}

func TestRefScopeIncludes(t *testing.T) {
	heads := RefScopeHeadsTags
	if !heads.Includes(RefClassHeads) || !heads.Includes(RefClassTags) {
		t.Fatal("heads,tags should include heads and tags")
	}
	if heads.Includes(RefClassReview) || heads.Includes(RefClassNotes) || heads.Includes(RefClassRemotes) {
		t.Fatal("heads,tags should skip review/notes/remotes")
	}
	all := RefScopeAllLocal
	if !all.Includes(RefClassReview) || !all.Includes(RefClassNotes) || !all.Includes(RefClassOriginal) {
		t.Fatal("all-local should include non-remote refs")
	}
	if all.Includes(RefClassRemotes) || all.Includes(RefClassReplace) {
		t.Fatal("all-local must not include remotes or replace")
	}
	custom, err := ParseRefScope("heads,pull")
	if err != nil {
		t.Fatalf("parse custom scope: %v", err)
	}
	if !custom.Includes(RefClassHeads) || !custom.Includes(RefClassReview) {
		t.Fatal("custom scope should include heads and review")
	}
	if custom.Includes(RefClassTags) || custom.Includes(RefClassNotes) {
		t.Fatal("custom scope should exclude tags and notes")
	}
}

func TestPreflightRefScope(t *testing.T) {
	requireGit(t)
	repo, odb := makeBareRepo(t)
	blob := writeBlob(t, odb, "scope\n")
	tree := writeTree(t, odb, &gitobj.TreeEntry{Name: "a.txt", Filemode: 0100644, Oid: blob})
	commit := writeCommit(t, odb, tree, nil, "initial\n")
	for _, ref := range []string{"refs/heads/main", "refs/tags/v1", "refs/notes/commits", "refs/pull/1/head"} {
		updateRef(t, repo, ref, commit)
	}

	def, err := Preflight(context.Background(), repo, Target{})
	if err != nil {
		t.Fatalf("preflight default: %v", err)
	}
	if def.Rewrite[RefClassHeads] != 1 || def.Rewrite[RefClassTags] != 1 {
		t.Fatalf("default rewrite = %+v", def.Rewrite)
	}
	if def.Rewrite[RefClassNotes] != 0 || def.Rewrite[RefClassReview] != 0 {
		t.Fatalf("default should skip notes/pull: %+v", def.Rewrite)
	}
	if len(def.Skipped) != 2 {
		t.Fatalf("default skipped = %+v, want notes+pull", def.Skipped)
	}
	for _, rec := range def.Refs {
		switch rec.Class {
		case RefClassHeads, RefClassTags:
			if !rec.Rewritable {
				t.Fatalf("%s should be rewritable", rec.Name)
			}
		default:
			if rec.Rewritable {
				t.Fatalf("%s should be skipped", rec.Name)
			}
		}
	}

	all, err := Preflight(context.Background(), repo, Target{}, RefScopeAllLocal)
	if err != nil {
		t.Fatalf("preflight all-local: %v", err)
	}
	for _, class := range []RefClass{RefClassHeads, RefClassTags, RefClassNotes, RefClassReview} {
		if all.Rewrite[class] != 1 {
			t.Fatalf("all-local rewrite[%s] = %d, want 1", class, all.Rewrite[class])
		}
	}
	if len(all.Skipped) != 0 {
		t.Fatalf("all-local skipped = %+v, want none", all.Skipped)
	}
}

func TestReferencesToRewriteScope(t *testing.T) {
	requireGit(t)
	repo, odb := makeBareRepo(t)
	blob := writeBlob(t, odb, "scope\n")
	tree := writeTree(t, odb, &gitobj.TreeEntry{Name: "a.txt", Filemode: 0100644, Oid: blob})
	commit := writeCommit(t, odb, tree, nil, "initial\n")
	for _, ref := range []string{"refs/heads/main", "refs/tags/v1", "refs/notes/commits", "refs/pull/1/head"} {
		updateRef(t, repo, ref, commit)
	}
	r, err := NewReplayer(context.Background(), repo, 1, false)
	if err != nil {
		t.Fatalf("new replayer: %v", err)
	}
	defer r.Close() // nolint

	r.SetRefScope(RefScopeHeadsTags)
	refs, err := r.referencesToRewrite()
	if err != nil {
		t.Fatalf("references: %v", err)
	}
	if got := refNames(refs); !slicesEqual(got, []string{"refs/heads/main", "refs/tags/v1"}) {
		t.Fatalf("heads,tags refs = %v", got)
	}

	r.SetRefScope(RefScopeAllLocal)
	refs, err = r.referencesToRewrite()
	if err != nil {
		t.Fatalf("references all-local: %v", err)
	}
	want := []string{"refs/heads/main", "refs/notes/commits", "refs/pull/1/head", "refs/tags/v1"}
	if got := refNames(refs); !slicesEqual(got, want) {
		t.Fatalf("all-local refs = %v, want %v", got, want)
	}

	custom, err := ParseRefScope("heads,pull")
	if err != nil {
		t.Fatalf("parse custom scope: %v", err)
	}
	r.SetRefScope(custom)
	refs, err = r.referencesToRewrite()
	if err != nil {
		t.Fatalf("references custom: %v", err)
	}
	if got := refNames(refs); !slicesEqual(got, []string{"refs/heads/main", "refs/pull/1/head"}) {
		t.Fatalf("custom refs = %v", got)
	}
}

func refNames(refs []*git.Reference) []string {
	names := make([]string, 0, len(refs))
	for _, ref := range refs {
		names = append(names, ref.Name.String())
	}
	sort.Strings(names)
	return names
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestNewTargetFromPatterns(t *testing.T) {
	target := NewTargetFromPatterns([]string{"*.env", "assets"}, []string{"deadbeef"})
	if !target.Match("", "prod.env") {
		t.Fatal("wildcard should match prod.env")
	}
	if !target.Match("", "assets/demo.mp4") {
		t.Fatal("prefix should match assets/demo.mp4")
	}
	if target.Match("", "docs/readme.md") {
		t.Fatal("unrelated path should not match")
	}
	if !target.Match("deadbeef", "") {
		t.Fatal("oid should match")
	}
}

func TestRecorderCollectsBlobs(t *testing.T) {
	oid := []byte(strings.Repeat("a", 20))
	rec := Record(NewMatcher([]string{"big.bin"}))
	if !rec.Match(&gitobj.TreeEntry{Name: "big.bin", Filemode: 0100644, Oid: oid}, "big.bin") {
		t.Fatal("matcher should match big.bin")
	}
	blobs := rec.Blobs()
	if len(blobs) != 1 || blobs[0] != hex.EncodeToString(oid) {
		t.Fatalf("recorded blobs = %v, want %s", blobs, hex.EncodeToString(oid))
	}
	paths := rec.Paths()
	if len(paths) != 1 || paths[0] != "big.bin" {
		t.Fatalf("recorded paths = %v, want [big.bin]", paths)
	}
}

// writeTree writes a tree with the given name/oid pairs.
func writeTree(t *testing.T, odb *git.ODB, entries ...*gitobj.TreeEntry) []byte {
	t.Helper()
	oid, err := odb.WriteTree(&gitobj.Tree{Entries: entries})
	if err != nil {
		t.Fatalf("write tree: %v", err)
	}
	return oid
}

func TestPreflightBareClean(t *testing.T) {
	requireGit(t)
	repo, odb := makeBareRepo(t)
	big := writeBlob(t, odb, "big\n")
	keep := writeBlob(t, odb, "keep\n")
	tree := writeTree(t, odb,
		&gitobj.TreeEntry{Name: "big.bin", Filemode: 0100644, Oid: big},
		&gitobj.TreeEntry{Name: "keep.txt", Filemode: 0100644, Oid: keep},
	)
	c1 := writeCommit(t, odb, tree, nil, "initial\n")
	updateRef(t, repo, "refs/heads/main", c1)

	plan, err := Preflight(context.Background(), repo, NewTarget(NewMatcher([]string{"big.bin"})))
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	if !plan.Bare {
		t.Fatal("bare repo should be detected")
	}
	if plan.Blocked() || plan.HardBlocked() {
		t.Fatalf("clean bare repo should not block: %+v", plan)
	}
	if plan.Rewrite[RefClassHeads] != 1 {
		t.Fatalf("heads count = %d, want 1", plan.Rewrite[RefClassHeads])
	}
	if len(plan.Skipped) != 0 {
		t.Fatalf("skipped refs = %v, want none", plan.Skipped)
	}
	if plan.HasReflog {
		t.Fatal("fresh bare repo should have no reflog")
	}
}

func TestPreflightRemoteBlocker(t *testing.T) {
	requireGit(t)
	repo, odb := makeBareRepo(t)
	big := writeBlob(t, odb, "big\n")
	keep := writeBlob(t, odb, "keep\n")
	tree := writeTree(t, odb,
		&gitobj.TreeEntry{Name: "big.bin", Filemode: 0100644, Oid: big},
		&gitobj.TreeEntry{Name: "keep.txt", Filemode: 0100644, Oid: keep},
	)
	c1 := writeCommit(t, odb, tree, nil, "initial\n")
	updateRef(t, repo, "refs/heads/main", c1)
	updateRef(t, repo, "refs/remotes/origin/main", c1)

	plan, err := Preflight(context.Background(), repo, NewTarget(NewMatcher([]string{"big.bin"})))
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	if !plan.Blocked() {
		t.Fatalf("remote-tracking ref should block, plan=%+v", plan)
	}
	if len(plan.Blockers) == 0 || plan.Blockers[0].Kind != "remote" {
		t.Fatalf("blockers = %+v, want remote", plan.Blockers)
	}
}

// A mirror with many skipped refs must name only a bounded number of them;
// the rest collapse into one summary blocker instead of one full-history walk
// per ref.
func TestPreflightBlockerAttributionCap(t *testing.T) {
	requireGit(t)
	repo, odb := makeBareRepo(t)
	big := writeBlob(t, odb, "big\n")
	tree := writeTree(t, odb,
		&gitobj.TreeEntry{Name: "big.bin", Filemode: 0100644, Oid: big},
	)
	c1 := writeCommit(t, odb, tree, nil, "initial\n")
	updateRef(t, repo, "refs/heads/main", c1)
	const refs = maxAttributedRefs + 8
	for i := 0; i < refs; i++ {
		c := writeCommit(t, odb, tree, [][]byte{c1}, fmt.Sprintf("review %d\n", i))
		updateRef(t, repo, fmt.Sprintf("refs/pull/%d/head", i+1), c)
	}

	plan, err := Preflight(context.Background(), repo, NewTarget(NewMatcher([]string{"big.bin"})))
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	if !plan.Blocked() {
		t.Fatalf("review refs should block, plan=%+v", plan)
	}
	named, summaries := 0, 0
	for _, b := range plan.Blockers {
		switch b.Kind {
		case "skipped":
			named++
		case "summary":
			summaries++
			if !strings.Contains(b.String(), "8 more skipped references") {
				t.Fatalf("summary = %q, want 8 omitted refs", b.String())
			}
		}
	}
	if named != maxAttributedRefs {
		t.Fatalf("named blockers = %d, want %d", named, maxAttributedRefs)
	}
	if summaries != 1 {
		t.Fatalf("summary blockers = %d, want 1", summaries)
	}
}

func TestPreflightDetachedHeadBlocker(t *testing.T) {
	requireGit(t)
	repo, odb := makeBareRepo(t)
	big := writeBlob(t, odb, "big\n")
	tree := writeTree(t, odb,
		&gitobj.TreeEntry{Name: "big.bin", Filemode: 0100644, Oid: big},
	)
	c1 := writeCommit(t, odb, tree, nil, "initial\n")
	updateRef(t, repo, "refs/heads/main", c1)
	cmd := exec.Command("git", "--git-dir", repo, "update-ref", "--no-deref", "HEAD", hex.EncodeToString(c1))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("detach HEAD: %v\n%s", err, out)
	}

	plan, err := Preflight(context.Background(), repo, NewTarget(NewMatcher([]string{"big.bin"})))
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	if !plan.DetachedHead {
		t.Fatal("detached HEAD should be detected")
	}
	if !plan.Blocked() {
		t.Fatalf("detached HEAD should block, plan=%+v", plan)
	}
}

func TestPreflightKeepPack(t *testing.T) {
	requireGit(t)
	repo, odb := makeBareRepo(t)
	big := writeBlob(t, odb, "big\n")
	tree := writeTree(t, odb,
		&gitobj.TreeEntry{Name: "big.bin", Filemode: 0100644, Oid: big},
	)
	c1 := writeCommit(t, odb, tree, nil, "initial\n")
	updateRef(t, repo, "refs/heads/main", c1)
	packDir := filepath.Join(repo, "objects", "pack")
	if err := os.MkdirAll(packDir, 0o755); err != nil {
		t.Fatalf("mkdir pack: %v", err)
	}
	if err := os.WriteFile(filepath.Join(packDir, "pack-test.keep"), nil, 0o644); err != nil {
		t.Fatalf("write keep: %v", err)
	}

	plan, err := Preflight(context.Background(), repo, NewTarget(NewMatcher([]string{"big.bin"})))
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	if len(plan.KeepPacks) != 1 {
		t.Fatalf("keep packs = %v, want one", plan.KeepPacks)
	}
	if !plan.NeedsAttention() {
		t.Fatal("keep pack should need attention")
	}
}

func TestAuditCleanAfterDrop(t *testing.T) {
	requireGit(t)
	repo, odb := makeBareRepo(t)
	big := writeBlob(t, odb, "big\n")
	keep := writeBlob(t, odb, "keep\n")
	tree := writeTree(t, odb,
		&gitobj.TreeEntry{Name: "big.bin", Filemode: 0100644, Oid: big},
		&gitobj.TreeEntry{Name: "keep.txt", Filemode: 0100644, Oid: keep},
	)
	c1 := writeCommit(t, odb, tree, nil, "initial\n")
	updateRef(t, repo, "refs/heads/main", c1)

	rec := Record(NewMatcher([]string{"big.bin"}))
	target := rec.Target()
	plan, err := Preflight(context.Background(), repo, target)
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	r, err := NewReplayer(context.Background(), repo, 1, false)
	if err != nil {
		t.Fatalf("new replayer: %v", err)
	}
	defer r.Close() // nolint
	if err := r.Drop(rec, true, false); err != nil {
		t.Fatalf("drop: %v", err)
	}
	res := Audit(context.Background(), &AuditOptions{
		RepoPath: repo,
		Plan:     plan,
		Target:   target,
		Blobs:    rec.Blobs(),
		Prune:    false,
	})
	if res.ReachErr != "" {
		t.Fatalf("reachability error: %s", res.ReachErr)
	}
	if len(res.Reachable) != 0 {
		t.Fatalf("target still reachable: %v", res.Reachable)
	}
	if res.Updated == 0 {
		t.Fatal("expected at least one updated ref")
	}
	if res.PruneRequested {
		t.Fatal("prune should not be requested")
	}
	if res.Status() != "complete" {
		t.Fatalf("status = %q, want complete", res.Status())
	}
}

func TestReplayerExpireReflogs(t *testing.T) {
	requireGit(t)
	repo, odb := makeBareRepo(t)
	blob := writeBlob(t, odb, "reflog\n")
	tree := writeTree(t, odb, &gitobj.TreeEntry{Name: "keep.txt", Filemode: 0100644, Oid: blob})
	commit := writeCommit(t, odb, tree, nil, "initial\n")
	if out, err := exec.Command("git", "--git-dir", repo, "config", "core.logAllRefUpdates", "true").CombinedOutput(); err != nil {
		t.Fatalf("enable reflog: %v\n%s", err, out)
	}
	updateRef(t, repo, "refs/heads/main", commit)
	out, err := exec.Command("git", "--git-dir", repo, "reflog", "show", "main").Output()
	if err != nil || strings.TrimSpace(string(out)) == "" {
		t.Fatalf("expected a reflog entry, err=%v out=%q", err, out)
	}

	r, err := NewReplayer(context.Background(), repo, 1, false)
	if err != nil {
		t.Fatalf("new replayer: %v", err)
	}
	defer r.Close() // nolint
	if err := r.expireReflogs(); err != nil {
		t.Fatalf("expire reflogs: %v", err)
	}
	out, _ = exec.Command("git", "--git-dir", repo, "reflog", "show", "main").Output()
	if strings.TrimSpace(string(out)) != "" {
		t.Fatalf("reflog still present after expire: %q", out)
	}
}

func TestAuditPhysicalResidueWithCheckObjects(t *testing.T) {
	requireGit(t)
	repo, odb := makeBareRepo(t)
	big := writeBlob(t, odb, "big\n")
	tree := writeTree(t, odb,
		&gitobj.TreeEntry{Name: "big.bin", Filemode: 0100644, Oid: big},
	)
	c1 := writeCommit(t, odb, tree, nil, "initial\n")
	updateRef(t, repo, "refs/heads/main", c1)

	rec := Record(NewMatcher([]string{"big.bin"}))
	target := rec.Target()
	plan, err := Preflight(context.Background(), repo, target)
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	r, err := NewReplayer(context.Background(), repo, 1, false)
	if err != nil {
		t.Fatalf("new replayer: %v", err)
	}
	defer r.Close() // nolint
	// prune=false keeps the old object on disk, which is exactly what the
	// physical (L2) audit must notice.
	if err := r.Drop(rec, true, false); err != nil {
		t.Fatalf("drop: %v", err)
	}
	res := Audit(context.Background(), &AuditOptions{
		RepoPath:     repo,
		Plan:         plan,
		Target:       target,
		Blobs:        rec.Blobs(),
		CheckObjects: true,
	})
	if !res.PhysicalChecked {
		t.Fatal("physical check should have run")
	}
	if len(res.PhysicalResidue) == 0 {
		t.Fatal("old blob should still be in the object store without gc")
	}
	if res.Status() != "incomplete" {
		t.Fatalf("status = %q, want incomplete", res.Status())
	}
}
