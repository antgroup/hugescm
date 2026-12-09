// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package doctor

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/antgroup/hugescm/modules/git"
	"github.com/antgroup/hugescm/modules/git/gitobj"
	"github.com/antgroup/hugescm/modules/pathmatch"
)

func TestClassifierRules(t *testing.T) {
	c := &Classifier{rules: []compiledRule{
		{pattern: pathmatch.New("assets/**"), kind: KindModel},
		{pattern: pathmatch.New("*.mp4"), origin: OriginVendored},
	}}
	kind, origin := c.Classify("assets/demo.mp4")
	if kind != KindModel || origin != OriginNormal {
		t.Fatalf("first rule = %s/%s, want model/normal", kind, origin)
	}
	kind, origin = c.Classify("demo.mp4")
	if kind != KindMedia || origin != OriginVendored {
		t.Fatalf("second rule = %s/%s, want media/vendored", kind, origin)
	}
	if c.Len() != 2 {
		t.Fatalf("len = %d, want 2", c.Len())
	}
}

func TestParseRules(t *testing.T) {
	data := []byte(`
[[rule]]
glob = "assets/**"
kind = "model"

[[rule]]
glob = "vendor/"
origin = "vendored"

[[rule]]
glob = "*.log"
kind = "not-a-kind"
`)
	c, source, err := parseRules(data, "test")
	if err != nil {
		t.Fatalf("parseRules: %v", err)
	}
	if source != "test" || c.Len() != 2 {
		t.Fatalf("source=%s len=%d, want test/2", source, c.Len())
	}
	if kind, _ := c.Classify("assets/weights.bin"); kind != KindModel {
		t.Fatalf("assets rule kind = %s", kind)
	}
	if _, origin := c.Classify("vendor/lib.so"); origin != OriginVendored {
		t.Fatalf("vendor rule origin = %s", origin)
	}
	// The invalid third rule is dropped, so the built-in log kind survives.
	if kind, _ := c.Classify("logs/app.log"); kind != KindLog {
		t.Fatalf("invalid rule should be dropped, kind = %s", kind)
	}
}

func TestLoadClassifierFromWorktree(t *testing.T) {
	requireGit(t)
	dir := filepath.Join(t.TempDir(), "repo")
	if err := git.NewRepo(context.Background(), dir, "main", false, git.HashSHA1); err != nil {
		t.Fatalf("init repo: %v", err)
	}
	path := filepath.Join(dir, ruleFileName)
	if err := os.WriteFile(path, []byte("[[rule]]\nglob = \"assets/**\"\nkind = \"model\"\n"), 0o644); err != nil {
		t.Fatalf("write rules: %v", err)
	}
	c, source, err := LoadClassifier(context.Background(), filepath.Join(dir, ".git"))
	if err != nil {
		t.Fatalf("LoadClassifier: %v", err)
	}
	if source != path || c.Len() != 1 {
		t.Fatalf("source=%s len=%d, want %s/1", source, c.Len(), path)
	}
	if kind, _ := c.Classify("assets/weights.bin"); kind != KindModel {
		t.Fatalf("classify = %s, want model", kind)
	}
}

func TestLoadClassifierFromHead(t *testing.T) {
	requireGit(t)
	repo, odb := makeBareRepo(t)
	rules := writeBlob(t, odb, "[[rule]]\nglob = \"assets/**\"\nkind = \"model\"\n")
	tree := writeTree(t, odb, &gitobj.TreeEntry{Name: ruleFileName, Filemode: 0100644, Oid: rules})
	commit := writeCommit(t, odb, tree, nil, "add doctor rules\n")
	updateRef(t, repo, "refs/heads/main", commit)

	c, source, err := LoadClassifier(context.Background(), repo)
	if err != nil {
		t.Fatalf("LoadClassifier: %v", err)
	}
	if source != "HEAD:"+ruleFileName || c.Len() != 1 {
		t.Fatalf("source=%s len=%d", source, c.Len())
	}
	if kind, _ := c.Classify("assets/weights.bin"); kind != KindModel {
		t.Fatalf("classify = %s, want model", kind)
	}
}
