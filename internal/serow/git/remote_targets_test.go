package git

// remote_targets_test.go covers V4.1's per-remote/per-branch verbs:
// fetching one remote, pushing/pulling explicit targets, setting a
// tracking upstream and editing a remote URL, plus zeta's honest
// single-remote limits.

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// dualRemoteRepo builds a git worktree with two bare remotes, main
// tracking origin and a feature branch pushed to mirror.
func dualRemoteRepo(t *testing.T) (dir, origin, mirror string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir = t.TempDir()
	origin = filepath.Join(t.TempDir(), "origin.git")
	mirror = filepath.Join(t.TempDir(), "mirror.git")
	gitRun(t, dir, "init", "-q", "--bare", "--initial-branch=main", origin)
	gitRun(t, dir, "init", "-q", "--bare", "--initial-branch=main", mirror)
	gitRun(t, dir, "init", "-q", "--initial-branch=main")
	gitRun(t, dir, "config", "user.name", "Tester")
	gitRun(t, dir, "config", "user.email", "tester@example.com")
	gitRun(t, dir, "config", "commit.gpgsign", "false")
	if err := writeWorktreeFile(dir+"/a.txt", "a\n"); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "base")
	gitRun(t, dir, "remote", "add", "origin", origin)
	gitRun(t, dir, "remote", "add", "mirror", mirror)
	gitRun(t, dir, "push", "-q", "-u", "origin", "main")
	gitRun(t, dir, "push", "-q", "mirror", "main")
	gitRun(t, dir, "checkout", "-qb", "feature")
	gitRun(t, dir, "push", "-q", "mirror", "feature")
	gitRun(t, dir, "checkout", "-q", "main")
	gitRun(t, dir, "fetch", "-q", "mirror")
	return dir, origin, mirror
}

func TestGitRemoteTargets(t *testing.T) {
	dir, origin, mirror := dualRemoteRepo(t)
	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	ctx := context.Background()

	// FetchRemote targets one remote and refuses unknown ones.
	if err := b.FetchRemote(ctx, "origin"); err != nil {
		t.Fatalf("fetch origin: %v", err)
	}
	if err := b.FetchRemote(ctx, "nope"); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("fetch unknown remote = %v", err)
	}
	if err := b.FetchRemote(ctx, ""); err == nil {
		t.Fatal("fetch with empty remote succeeded")
	}

	// SetUpstream points a local branch at a remote branch.
	if err := b.SetUpstream(ctx, "feature", "mirror", "feature"); err != nil {
		t.Fatalf("set upstream: %v", err)
	}
	if got := gitRun(t, dir, "rev-parse", "--abbrev-ref", "feature@{upstream}"); got != "mirror/feature" {
		t.Fatalf("feature upstream = %q, want mirror/feature", got)
	}
	for _, tc := range []struct {
		name   string
		branch string
		remote string
		rbr    string
	}{
		{"missing branch", "nope", "mirror", "feature"},
		{"missing remote", "feature", "nope", "feature"},
		{"missing remote branch", "feature", "mirror", "nope"},
	} {
		if err := b.SetUpstream(ctx, tc.branch, tc.remote, tc.rbr); err == nil {
			t.Errorf("%s: SetUpstream succeeded", tc.name)
		}
	}

	// PushToRemote publishes the named branch to the named remote and
	// starts tracking it.
	gitRun(t, dir, "checkout", "-q", "feature")
	gitRun(t, dir, "commit", "-q", "--allow-empty", "-m", "feature one")
	if err := b.PushToRemote(ctx, "mirror", "feature"); err != nil {
		t.Fatalf("push feature to mirror: %v", err)
	}
	if local, remote := gitRun(t, dir, "rev-parse", "feature"), gitRun(t, mirror, "rev-parse", "feature"); local != remote {
		t.Fatalf("mirror feature = %s, want local %s", remote, local)
	}

	// PullFromRemote integrates the named remote branch after mirror
	// moves ahead.
	sibling := filepath.Join(t.TempDir(), "sibling")
	gitRun(t, dir, "clone", "-q", mirror, sibling)
	gitRun(t, sibling, "config", "user.name", "Other")
	gitRun(t, sibling, "config", "user.email", "other@example.com")
	gitRun(t, sibling, "checkout", "-q", "feature")
	gitRun(t, sibling, "commit", "-q", "--allow-empty", "-m", "mirror one")
	gitRun(t, sibling, "push", "-q", "origin", "feature")
	if err := b.PullFromRemote(ctx, "mirror", "feature"); err != nil {
		t.Fatalf("pull mirror/feature: %v", err)
	}
	mirrorTip := gitRun(t, mirror, "rev-parse", "feature")
	gitRun(t, dir, "merge-base", "--is-ancestor", mirrorTip, "HEAD")
	if err := b.PullFromRemote(ctx, "nope", "feature"); err == nil {
		t.Error("pull from unknown remote succeeded")
	}

	// PushToRemote with an empty remote/branch keeps the default path.
	if err := b.PushToRemote(ctx, "", ""); err != nil {
		t.Fatalf("default push: %v", err)
	}
	if err := b.PushToRemote(ctx, "mirror", "nope"); err == nil {
		t.Error("push of an unknown local branch succeeded")
	}

	// SetRemoteURL rewrites the remote URL.
	newURL := "https://example.invalid/mirror.git"
	if err := b.SetRemoteURL(ctx, "mirror", newURL); err != nil {
		t.Fatalf("set remote url: %v", err)
	}
	remotes, err := b.RemoteList(ctx)
	if err != nil {
		t.Fatalf("remote list: %v", err)
	}
	if !slices.ContainsFunc(remotes, func(r Remote) bool { return r.Name == "mirror" && r.URL == newURL }) {
		t.Fatalf("mirror URL = %+v", remotes)
	}
	if err := b.SetRemoteURL(ctx, "nope", newURL); err == nil {
		t.Error("set url on unknown remote succeeded")
	}
	if err := b.SetRemoteURL(ctx, "mirror", "  "); err == nil {
		t.Error("set empty url succeeded")
	}
	_ = origin
}

func TestZetaRemoteTargets(t *testing.T) {
	t.Setenv("ZETA_AUTHOR_NAME", "Tester")
	t.Setenv("ZETA_AUTHOR_EMAIL", "tester@example.com")
	dir := newTestRepo(t)
	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	ctx := context.Background()
	if b.CanSetUpstream() {
		t.Fatal("zeta claimed SetUpstream support")
	}
	if err := b.SetUpstream(ctx, "", "origin", "main"); err == nil {
		t.Error("zeta SetUpstream succeeded")
	}
	if err := b.SetRemoteURL(ctx, "origin", "https://example.invalid/x"); err == nil {
		t.Error("zeta SetRemoteURL succeeded without a configured remote")
	}
	if err := b.AddRemote(ctx, "origin", "https://example.invalid/repo"); err != nil {
		t.Fatalf("zeta AddRemote: %v", err)
	}
	if err := b.SetRemoteURL(ctx, "origin", "https://example.invalid/x"); err != nil {
		t.Errorf("zeta SetRemoteURL: %v", err)
	}
	if err := b.SetRemoteURL(ctx, "mirror", "https://example.invalid/x"); err == nil {
		t.Error("zeta SetRemoteURL accepted a non-origin remote")
	}
	if remotes, err := b.RemoteList(ctx); err != nil || len(remotes) != 1 || remotes[0].URL != "https://example.invalid/x" {
		t.Errorf("zeta remotes = %+v (%v)", remotes, err)
	}
	if err := b.FetchRemote(ctx, "mirror"); err == nil {
		t.Error("zeta fetched an arbitrary remote")
	}
	if err := b.PushToRemote(ctx, "mirror", ""); err == nil {
		t.Error("zeta pushed to an arbitrary remote")
	}
	if err := b.PushToRemote(ctx, "origin", "other"); err == nil {
		t.Error("zeta pushed an arbitrary branch")
	}
	if err := b.PullFromRemote(ctx, "origin", "other"); err == nil {
		t.Error("zeta pulled an arbitrary branch")
	}
	if err := b.RemoveRemote(ctx, "origin"); err != nil {
		t.Fatalf("zeta RemoveRemote: %v", err)
	}
	if err := b.Push(ctx); !errors.Is(err, ErrNoRemote) {
		t.Errorf("push without remote = %v, want ErrNoRemote", err)
	}
}
