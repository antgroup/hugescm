package git

// backend_remote_test.go covers the remote and ref verbs both backends
// expose: fetch, pull, push, remote-branch checkout and tag management.
// Git runs against local bare remotes; zeta uses its transport seam.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/crc64"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/plumbing"
	"github.com/antgroup/hugescm/pkg/transport"
	"github.com/antgroup/hugescm/pkg/zeta"
)

// fakeSessionReader is the closeable stream the transport returns.
type fakeSessionReader struct{ *bytes.Reader }

func (f *fakeSessionReader) Close() error     { return nil }
func (f *fakeSessionReader) LastError() error { return nil }

// emptyMetadataStream is one valid, empty ZM metadata pack: magic,
// version, reserved, a zero record count, and the CRC64 trailer.
func emptyMetadataStream() []byte {
	var buf bytes.Buffer
	buf.Write([]byte{'Z', 'M', 0x00, 0x01})
	buf.Write(make([]byte, 4))  // version
	buf.Write(make([]byte, 16)) // reserved
	buf.Write(make([]byte, 4))  // zero length ends the record loop
	sum := crc64.Checksum(buf.Bytes(), crc64.MakeTable(crc64.ISO))
	fmt.Fprintf(&buf, "%016x", sum)
	return buf.Bytes()
}

// fakeZetaTransport answers reference discovery for one repository and
// an empty metadata pack; the no-op fetch/pull paths need nothing else.
type fakeZetaTransport struct {
	refs map[string]plumbing.Hash
}

func (f *fakeZetaTransport) FetchReference(_ context.Context, ref plumbing.ReferenceName) (*transport.Reference, error) {
	if h, ok := f.refs[string(ref)]; ok {
		return &transport.Reference{Name: ref, Hash: h.String()}, nil
	}
	return nil, transport.ErrReferenceNotExist
}

func (f *fakeZetaTransport) FetchMetadata(context.Context, plumbing.Hash, *transport.MetadataOptions) (transport.SessionReader, error) {
	return &fakeSessionReader{bytes.NewReader(emptyMetadataStream())}, nil
}

func (f *fakeZetaTransport) BatchMetadata(context.Context, []plumbing.Hash, int) (transport.SessionReader, error) {
	return nil, errors.New("fake transport: metadata batch not expected")
}

func (f *fakeZetaTransport) BatchObjects(context.Context, []plumbing.Hash) (transport.SessionReader, error) {
	return nil, errors.New("fake transport: object batch not expected")
}

func (f *fakeZetaTransport) GetObject(context.Context, plumbing.Hash, int64) (transport.SizeReader, error) {
	return nil, errors.New("fake transport: object get not expected")
}

func (f *fakeZetaTransport) Share(context.Context, []*transport.WantObject) ([]*transport.Representation, error) {
	return nil, errors.New("fake transport: share not expected")
}

func (f *fakeZetaTransport) Push(context.Context, io.Reader, *transport.Command) (transport.SessionReader, error) {
	return nil, errors.New("fake transport: push denied")
}

func (f *fakeZetaTransport) BatchCheck(context.Context, plumbing.ReferenceName, []*transport.HaveObject) ([]*transport.HaveObject, error) {
	return nil, errors.New("fake transport: check not expected")
}

func (f *fakeZetaTransport) PutObject(context.Context, plumbing.ReferenceName, plumbing.Hash, io.Reader, int64) error {
	return errors.New("fake transport: put not expected")
}

func withFakeTransport(t *testing.T, refs map[string]plumbing.Hash) {
	t.Helper()
	old := zeta.TransportFactory
	zeta.TransportFactory = func(context.Context, *transport.Endpoint, transport.Operation, bool) (transport.Transport, error) {
		return &fakeZetaTransport{refs: refs}, nil
	}
	t.Cleanup(func() { zeta.TransportFactory = old })
}

// TestGitRemoteVerbs drives fetch, remote-branch checkout, rename,
// delete, tags and detached checkout over a local bare remote.
func TestGitRemoteVerbs(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := syncGitRepo(t)
	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	ctx := context.Background()

	if err := b.Fetch(ctx); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if err := b.CreateTag(ctx, "light", "HEAD", ""); err != nil {
		t.Fatalf("light tag: %v", err)
	}
	if err := b.CreateTag(ctx, "annot", "HEAD", "release note"); err != nil {
		t.Fatalf("annotated tag: %v", err)
	}
	tags, err := b.Tags(ctx)
	if err != nil {
		t.Fatalf("tags: %v", err)
	}
	if !slices.ContainsFunc(tags, func(tag TagInfo) bool { return tag.Name == "light" }) ||
		!slices.ContainsFunc(tags, func(tag TagInfo) bool { return tag.Name == "annot" }) {
		t.Fatalf("tags = %+v", tags)
	}
	if err := b.DeleteTag(ctx, "annot"); err != nil {
		t.Fatalf("delete tag: %v", err)
	}
	tags, _ = b.Tags(ctx)
	if slices.ContainsFunc(tags, func(tag TagInfo) bool { return tag.Name == "annot" }) {
		t.Fatalf("deleted tag still listed: %+v", tags)
	}
	if err := b.CheckoutRef(ctx, "light"); err != nil {
		t.Fatalf("detach at tag: %v", err)
	}
	if got, _ := b.Branch(ctx); !strings.HasPrefix(got, "detached") {
		t.Fatalf("branch after tag checkout = %q", got)
	}
	if err := b.CheckoutBranch(ctx, "main"); err != nil {
		t.Fatalf("back to main: %v", err)
	}

	// A remote-only branch becomes a local tracking branch.
	gitRun(t, dir, "branch", "feature")
	gitRun(t, dir, "push", "-q", "origin", "feature")
	gitRun(t, dir, "branch", "-D", "feature")
	if err := b.Fetch(ctx); err != nil {
		t.Fatalf("fetch feature: %v", err)
	}
	remotes, err := b.RemoteBranches(ctx)
	if err != nil {
		t.Fatalf("remote branches: %v", err)
	}
	if !slices.ContainsFunc(remotes, func(r RemoteBranch) bool { return r.Remote == "origin" && r.Name == "feature" }) {
		t.Fatalf("remote branches = %+v", remotes)
	}
	if err := b.CheckoutRemoteBranch(ctx, "origin", "feature"); err != nil {
		t.Fatalf("checkout remote: %v", err)
	}
	if got := mustBranch(t, b); got != "feature" {
		t.Fatalf("branch = %q, want feature", got)
	}
	if err := b.RenameBranch(ctx, "feature", "feature2"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if got := mustBranch(t, b); got != "feature2" {
		t.Fatalf("branch after rename = %q", got)
	}
	if err := b.CheckoutBranch(ctx, "main"); err != nil {
		t.Fatalf("main: %v", err)
	}
	if err := b.DeleteBranch(ctx, "feature2"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	list, _ := b.BranchList(ctx)
	if slices.Contains(list, "feature2") {
		t.Fatalf("deleted branch still listed: %v", list)
	}
}

// TestGitPullFollowsConfig pins the policy: pull.ff=only refuses a
// divergence, and the default merge policy then integrates it.
func TestGitPullFollowsConfig(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := syncGitRepo(t)
	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	ctx := context.Background()

	gitRun(t, dir, "config", "pull.ff", "only")
	if err := b.Pull(ctx); err == nil {
		t.Fatal("a diverged ff-only pull succeeded")
	}
	gitRun(t, dir, "config", "pull.ff", "true")
	if err := b.Pull(ctx); err != nil {
		t.Fatalf("merge pull: %v", err)
	}
	up, err := b.UpstreamStatus(ctx)
	if err != nil {
		t.Fatalf("upstream: %v", err)
	}
	if up.Behind != 0 {
		t.Fatalf("behind after pull = %d", up.Behind)
	}
	if err := b.Push(ctx); err != nil {
		t.Fatalf("push: %v", err)
	}
	up, _ = b.UpstreamStatus(ctx)
	if up.Ahead != 0 {
		t.Fatalf("ahead after push = %d", up.Ahead)
	}
}

// TestGitPullRebaseConfig proves pull.rebase is honored too.
func TestGitPullRebaseConfig(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := syncGitRepo(t)
	b, err := OpenGitBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	ctx := context.Background()
	gitRun(t, dir, "config", "pull.rebase", "true")
	if err := b.Pull(ctx); err != nil {
		t.Fatalf("rebase pull: %v", err)
	}
	if merges := gitRun(t, dir, "rev-list", "--merges", "HEAD"); merges != "" {
		t.Fatalf("rebase pull made a merge commit: %q", merges)
	}
}

// TestZetaRemoteVerbsLocal covers the ref verbs that need no transport
// and the no-remote guards.
func TestZetaRemoteVerbsLocal(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
	dir := newTestRepo(t)
	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	ctx := context.Background()
	if err := writeRepoFile(dir, "hello.txt", "hello\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, "hello.txt"); err != nil {
		t.Fatal(err)
	}
	if err := b.CommitStaged(ctx, "initial"); err != nil {
		t.Fatal(err)
	}

	if err := b.Fetch(ctx); err == nil {
		t.Fatal("fetch without a remote succeeded")
	}
	if err := b.Push(ctx); !errors.Is(err, ErrNoRemote) {
		t.Fatalf("push without a remote = %v", err)
	}

	if err := b.CreateTag(ctx, "light", "HEAD", ""); err != nil {
		t.Fatalf("light tag: %v", err)
	}
	if err := b.CreateTag(ctx, "annot", "HEAD", "release note"); err != nil {
		t.Fatalf("annotated tag: %v", err)
	}
	tags, err := b.Tags(ctx)
	if err != nil {
		t.Fatalf("tags: %v", err)
	}
	if !slices.ContainsFunc(tags, func(tag TagInfo) bool { return tag.Name == "annot" }) {
		t.Fatalf("tags = %+v", tags)
	}
	if err := b.DeleteTag(ctx, "annot"); err != nil {
		t.Fatalf("delete tag: %v", err)
	}
	if err := b.CheckoutRef(ctx, "light"); err != nil {
		t.Fatalf("detach: %v", err)
	}
	if got, _ := b.Branch(ctx); !strings.HasPrefix(got, "detached") {
		t.Fatalf("branch after tag checkout = %q", got)
	}
	if err := b.CheckoutBranch(ctx, "main"); err != nil {
		t.Fatalf("main: %v", err)
	}
	if err := b.RenameBranch(ctx, "main", "trunk"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if got := mustBranch(t, b); got != "trunk" {
		t.Fatalf("branch after rename = %q", got)
	}

	// A manually written remote ref lists as a remote branch.
	head, err := b.repo.Current()
	if err != nil {
		t.Fatal(err)
	}
	remoteRef := plumbing.NewRemoteReferenceName(plumbing.Origin, "feature")
	if err := b.repo.Update(plumbing.NewHashReference(remoteRef, head.Hash()), nil); err != nil {
		t.Fatalf("write remote ref: %v", err)
	}
	remotes, err := b.RemoteBranches(ctx)
	if err != nil {
		t.Fatalf("remote branches: %v", err)
	}
	if !slices.ContainsFunc(remotes, func(r RemoteBranch) bool { return r.Remote == "origin" && r.Name == "feature" }) {
		t.Fatalf("remote branches = %+v", remotes)
	}
}

// TestZetaFetchPullThroughTransport pins the success paths through the
// transport seam: a no-op fetch and an already-up-to-date pull.
func TestZetaFetchPullThroughTransport(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
	dir := newTestRepo(t)
	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	ctx := context.Background()
	if err := writeRepoFile(dir, "hello.txt", "hello\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, "hello.txt"); err != nil {
		t.Fatal(err)
	}
	if err := b.CommitStaged(ctx, "initial"); err != nil {
		t.Fatal(err)
	}
	current, err := b.repo.Current()
	if err != nil {
		t.Fatal(err)
	}
	b.repo.Core.Remote = "https://example.invalid/repo"
	withFakeTransport(t, map[string]plumbing.Hash{
		"refs/heads/main":    current.Hash(),
		"refs/heads/feature": current.Hash(),
	})

	if err := b.Fetch(ctx); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if err := b.Pull(ctx); err != nil {
		t.Fatalf("pull: %v", err)
	}
	// The fake also serves a remote-only branch: checkout tracks it.
	if err := b.CheckoutRemoteBranch(ctx, "origin", "feature"); err != nil {
		t.Fatalf("checkout remote: %v", err)
	}
	if got := mustBranch(t, b); got != "feature" {
		t.Fatalf("branch after remote checkout = %q", got)
	}
}

// TestZetaPushSurfacesTransportError keeps the push error path honest:
// the transport's failure reaches the caller.
func TestZetaPushSurfacesTransportError(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
	dir := newTestRepo(t)
	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	ctx := context.Background()
	if err := writeRepoFile(dir, "hello.txt", "hello\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, "hello.txt"); err != nil {
		t.Fatal(err)
	}
	if err := b.CommitStaged(ctx, "initial"); err != nil {
		t.Fatal(err)
	}
	b.repo.Core.Remote = "https://example.invalid/repo"
	withFakeTransport(t, nil)
	if err := b.Push(ctx); err == nil {
		t.Fatal("push through a refusing transport succeeded")
	}
}
