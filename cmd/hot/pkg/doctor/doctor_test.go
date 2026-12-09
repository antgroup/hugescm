// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package doctor

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/git/gitobj"
)

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH; skip integration test")
	}
}

func makeBareRepo(t *testing.T) (string, *git.ODB) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo.git")
	if err := git.NewRepo(context.Background(), dir, "main", true, git.HashSHA1); err != nil {
		t.Fatalf("init bare repo: %v", err)
	}
	odb, err := git.NewODB(dir, git.HashSHA1)
	if err != nil {
		t.Fatalf("open odb: %v", err)
	}
	t.Cleanup(func() { _ = odb.Close() })
	return dir, odb
}

func writeBlob(t *testing.T, odb *git.ODB, body string) []byte {
	t.Helper()
	oid, err := odb.WriteBlob(&gitobj.Blob{Size: int64(len(body)), Contents: strings.NewReader(body)})
	if err != nil {
		t.Fatalf("write blob: %v", err)
	}
	return oid
}

func writeTree(t *testing.T, odb *git.ODB, entries ...*gitobj.TreeEntry) []byte {
	t.Helper()
	oid, err := odb.WriteTree(&gitobj.Tree{Entries: entries})
	if err != nil {
		t.Fatalf("write tree: %v", err)
	}
	return oid
}

func writeCommit(t *testing.T, odb *git.ODB, tree []byte, parents [][]byte, msg string) []byte {
	t.Helper()
	oid, err := odb.WriteCommit(&gitobj.Commit{
		Author:    "Test <test@example.com> 1700000000 +0000",
		Committer: "Test <test@example.com> 1700000000 +0000",
		ParentIDs: parents,
		TreeID:    tree,
		Message:   msg,
	})
	if err != nil {
		t.Fatalf("write commit: %v", err)
	}
	return oid
}

func updateRef(t *testing.T, repo, ref string, oid []byte) {
	t.Helper()
	cmd := exec.Command("git", "--git-dir", repo, "update-ref", ref, hex.EncodeToString(oid))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("update-ref %s: %v\n%s", ref, err, out)
	}
}

func TestAnalyzeBareRepo(t *testing.T) {
	requireGit(t)
	repo, odb := makeBareRepo(t)

	blob := func(seed string) []byte {
		return writeBlob(t, odb, seed+strings.Repeat("x", 200))
	}
	assets := writeTree(t, odb,
		&gitobj.TreeEntry{Name: "demo.mp4", Filemode: 0100644, Oid: blob("demo")},
		&gitobj.TreeEntry{Name: "logo.png", Filemode: 0100644, Oid: blob("logo")},
	)
	vendor := writeTree(t, odb,
		&gitobj.TreeEntry{Name: "lib.so", Filemode: 0100644, Oid: blob("lib")},
	)
	docs := writeTree(t, odb,
		&gitobj.TreeEntry{Name: "readme.md", Filemode: 0100644, Oid: blob("readme")},
	)
	cmdDir := writeTree(t, odb,
		&gitobj.TreeEntry{Name: "main.go", Filemode: 0100644, Oid: blob("main")},
	)
	dist := writeTree(t, odb,
		&gitobj.TreeEntry{Name: "app.tar", Filemode: 0100644, Oid: blob("app")},
	)
	root := writeTree(t, odb,
		&gitobj.TreeEntry{Name: "assets", Filemode: 040000, Oid: assets},
		&gitobj.TreeEntry{Name: "vendor", Filemode: 040000, Oid: vendor},
		&gitobj.TreeEntry{Name: "docs", Filemode: 040000, Oid: docs},
		&gitobj.TreeEntry{Name: "cmd", Filemode: 040000, Oid: cmdDir},
		&gitobj.TreeEntry{Name: "dist", Filemode: 040000, Oid: dist},
	)
	commit := writeCommit(t, odb, root, nil, "initial\n")
	updateRef(t, repo, "refs/heads/main", commit)

	rep, err := Analyze(context.Background(), &Options{RepoPath: repo, Limit: 100, Top: 1})
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if !rep.Bare || rep.ObjectFormat != "sha1" {
		t.Fatalf("repo header = bare:%v format:%s", rep.Bare, rep.ObjectFormat)
	}
	if rep.Refs.Total != 1 || rep.Refs.Counts[string("heads")] != 1 {
		t.Fatalf("refs = %+v", rep.Refs)
	}
	if rep.AllRefs.Count != 6 {
		t.Fatalf("all refs count = %d, want 6", rep.AllRefs.Count)
	}
	if rep.AllRefs.Total == 0 {
		t.Fatal("all refs total should be non-zero")
	}
	if rep.Head == nil || rep.Head.Count != 6 {
		t.Fatalf("head scope = %+v", rep.Head)
	}
	if !hasCategory(rep.AllRefs.Kinds, KindMedia) ||
		!hasCategory(rep.AllRefs.Kinds, KindBinary) ||
		!hasCategory(rep.AllRefs.Kinds, KindDocs) ||
		!hasCategory(rep.AllRefs.Kinds, KindCode) ||
		!hasCategory(rep.AllRefs.Kinds, KindArchive) {
		t.Fatalf("kinds = %+v", rep.AllRefs.Kinds)
	}
	if !hasCategory(rep.AllRefs.Origins, OriginVendored) ||
		!hasCategory(rep.AllRefs.Origins, OriginGenerated) ||
		!hasCategory(rep.AllRefs.Origins, OriginNormal) {
		t.Fatalf("origins = %+v", rep.AllRefs.Origins)
	}
	// top=1 keeps one file per kind, so six files across five kinds become five.
	if len(rep.AllRefs.Files) != 5 {
		t.Fatalf("top files = %d, want 5: %+v", len(rep.AllRefs.Files), rep.AllRefs.Files)
	}
	if media := categoryOf(rep.AllRefs.Kinds, KindMedia); media == nil || media.Count != 2 {
		t.Fatalf("media category = %+v, want count 2", media)
	}
	for _, f := range rep.AllRefs.AllFiles {
		if !f.InHead {
			t.Fatalf("file %q should be in HEAD", f.Path)
		}
	}
	if _, err := json.Marshal(rep); err != nil {
		t.Fatalf("marshal report: %v", err)
	}
}

func hasCategory(cats []Category, name string) bool {
	return categoryOf(cats, name) != nil
}

func TestFileDetailOf(t *testing.T) {
	requireGit(t)
	repo, odb := makeBareRepo(t)
	writeFile := func(seed, body string) []byte {
		return writeBlob(t, odb, seed+body)
	}
	makeTree := func(blob []byte) []byte {
		docs := writeTree(t, odb, &gitobj.TreeEntry{Name: "readme.md", Filemode: 0100644, Oid: blob})
		return writeTree(t, odb, &gitobj.TreeEntry{Name: "docs", Filemode: 040000, Oid: docs})
	}
	c1 := writeCommit(t, odb, makeTree(writeFile("one", strings.Repeat("a", 100))), nil, "add readme\n")
	c2 := writeCommit(t, odb, makeTree(writeFile("two", strings.Repeat("b", 100))), [][]byte{c1}, "update readme\n")
	updateRef(t, repo, "refs/heads/main", c2)

	d, err := fileDetailOf(context.Background(), repo, File{
		Path: "docs/readme.md", Size: 200, Count: 2, InHead: true, Kind: KindDocs, Origin: OriginNormal,
	})
	if err != nil {
		t.Fatalf("fileDetailOf: %v", err)
	}
	if d.Revisions != 2 {
		t.Fatalf("revisions = %d, want 2", d.Revisions)
	}
	if d.First.OID != hex.EncodeToString(c1) || d.Last.OID != hex.EncodeToString(c2) {
		t.Fatalf("first/last = %s/%s, want %x/%x", d.First.OID, d.Last.OID, c1, c2)
	}
	if len(d.Sources) != 1 || d.Sources[0] != "refs/heads/main" {
		t.Fatalf("sources = %v", d.Sources)
	}
	if !d.InHead {
		t.Fatal("detail should keep the InHead flag")
	}
}

func categoryOf(cats []Category, name string) *Category {
	for i := range cats {
		if cats[i].Name == name {
			return &cats[i]
		}
	}
	return nil
}
