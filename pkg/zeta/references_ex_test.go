// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package zeta

import (
	"context"
	"path/filepath"
	"testing"
)

// initUnbornRepo initializes an empty repository. With no branch, no HEAD
// file is written at all; with one, HEAD is symbolic to a branch that
// does not exist yet. Both are the unborn states ReferencesEx must read
// without a commit to point at.
func initUnbornRepo(t *testing.T, branch string) *Repository {
	t.Helper()
	raw := t.TempDir()
	dir, err := filepath.EvalSymlinks(raw)
	if err != nil {
		t.Fatalf("resolve temp dir %s: %v", raw, err)
	}
	t.Chdir(dir)
	r, err := Init(context.Background(), &InitOptions{Branch: branch, Worktree: dir})
	if err != nil {
		t.Fatalf("init repository: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

// TestReferencesExWithoutHead pins the nil guard: a fresh DB with no HEAD
// file used to be dereferenced when ReferencesEx built its map.
func TestReferencesExWithoutHead(t *testing.T) {
	r := initUnbornRepo(t, "")
	// The test only bites while References' DB really has no HEAD.
	rdb, err := r.References()
	if err != nil {
		t.Fatalf("references db: %v", err)
	}
	if rdb.HEAD() != nil {
		t.Fatalf("HEAD = %v, want nil for the guard case", rdb.HEAD())
	}
	ex, err := r.ReferencesEx(context.Background())
	if err != nil {
		t.Fatalf("references on a HEAD-less repo: %v", err)
	}
	if ex == nil {
		t.Fatal("references on a HEAD-less repo returned nil")
	}
	if len(ex.M) != 0 {
		t.Errorf("references on a HEAD-less repo = %+v, want none", ex.M)
	}
}

// TestReferencesExUnbornSymbolicHead covers the other unborn shape: HEAD
// names a branch that has no commit, so resolving it misses instead of
// panicking.
func TestReferencesExUnbornSymbolicHead(t *testing.T) {
	r := initUnbornRepo(t, "mainline")
	ex, err := r.ReferencesEx(context.Background())
	if err != nil {
		t.Fatalf("references on an unborn branch: %v", err)
	}
	if ex == nil {
		t.Fatal("references on an unborn branch returned nil")
	}
	if len(ex.M) != 0 {
		t.Errorf("references on an unborn branch = %+v, want none", ex.M)
	}
}
