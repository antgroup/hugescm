// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package zeta

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// initAddDeletedRepo opens a throwaway repository with one commit, so the
// cases below can delete tracked paths and stage them back.
func initAddDeletedRepo(t *testing.T) (*Worktree, string) {
	t.Helper()
	raw := t.TempDir()
	dir, err := filepath.EvalSymlinks(raw)
	if err != nil {
		t.Fatalf("resolve temp dir %s: %v", raw, err)
	}
	t.Chdir(dir)
	t.Setenv(ENV_ZETA_AUTHOR_NAME, "tester")
	t.Setenv(ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
	r, err := Init(context.Background(), &InitOptions{Branch: "mainline", Worktree: dir})
	if err != nil {
		t.Fatalf("init repository: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r.Worktree(), dir
}

// writeAndCommit stages paths, commits them and returns the worktree.
func writeAddDeletedFiles(t *testing.T, w *Worktree, dir string, paths ...string) {
	t.Helper()
	ctx := context.Background()
	for _, p := range paths {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir for %s: %v", p, err)
		}
		if err := os.WriteFile(full, []byte(p+"\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}
	if err := w.Add(ctx, paths, false); err != nil {
		t.Fatalf("add %v: %v", paths, err)
	}
	if _, err := w.Commit(ctx, &CommitOptions{Message: []string{"seed"}}); err != nil {
		t.Fatalf("commit: %v", err)
	}
}

// indexed reports whether the index still holds path.
func indexed(t *testing.T, w *Worktree, path string) bool {
	t.Helper()
	idx, err := w.odb.Index()
	if err != nil {
		t.Fatalf("read index: %v", err)
	}
	_, err = idx.Entry(path)
	return err == nil
}

// TestAddWithOptionsStagesDeletedFile pins the fix that let a tracked
// file removed from the worktree be staged by path: lstat fails, yet the
// status knows the deletion and doAddFile must record it.
func TestAddWithOptionsStagesDeletedFile(t *testing.T) {
	w, dir := initAddDeletedRepo(t)
	writeAddDeletedFiles(t, w, dir, "gone.txt")
	if err := os.Remove(filepath.Join(dir, "gone.txt")); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if err := w.AddWithOptions(context.Background(), &AddOptions{Path: "gone.txt"}); err != nil {
		t.Fatalf("stage deleted file: %v", err)
	}
	if indexed(t, w, "gone.txt") {
		t.Errorf("the deleted file is still in the index")
	}
}

// TestAddWithOptionsStagesPartialDirectoryDeletion stages a directory
// that survives with one of its files removed.
func TestAddWithOptionsStagesPartialDirectoryDeletion(t *testing.T) {
	w, dir := initAddDeletedRepo(t)
	writeAddDeletedFiles(t, w, dir, "d/gone.txt", "d/kept.txt")
	if err := os.Remove(filepath.Join(dir, "d/gone.txt")); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if err := w.AddWithOptions(context.Background(), &AddOptions{Path: "d"}); err != nil {
		t.Fatalf("stage partial directory deletion: %v", err)
	}
	if indexed(t, w, "d/gone.txt") {
		t.Errorf("d/gone.txt is still in the index")
	}
	if !indexed(t, w, "d/kept.txt") {
		t.Errorf("d/kept.txt fell out of the index")
	}
}

// TestAddWithOptionsStagesWholeDirectoryDeletion stages a directory whose
// path no longer answers lstat: the status still lists its files, so the
// add walks it as a directory and records each deletion.
func TestAddWithOptionsStagesWholeDirectoryDeletion(t *testing.T) {
	w, dir := initAddDeletedRepo(t)
	writeAddDeletedFiles(t, w, dir, "d/a.txt", "d/sub/b.txt")
	if err := os.RemoveAll(filepath.Join(dir, "d")); err != nil {
		t.Fatalf("remove all: %v", err)
	}
	if err := w.AddWithOptions(context.Background(), &AddOptions{Path: "d"}); err != nil {
		t.Fatalf("stage whole directory deletion: %v", err)
	}
	for _, p := range []string{"d/a.txt", "d/sub/b.txt"} {
		if indexed(t, w, p) {
			t.Errorf("%s is still in the index", p)
		}
	}
}
