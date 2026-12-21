package git

// remote_manage_test.go covers V4's remote management and push tags:
// remote listing / add / remove on both backends, pushing every tag to
// the publishing remote, and zeta's single-remote limits.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/antgroup/hugescm/modules/plumbing"
	"github.com/antgroup/hugescm/modules/plumbing/format/pktline"
	"github.com/antgroup/hugescm/pkg/transport"
	"github.com/antgroup/hugescm/pkg/zeta"
)

// recordingZetaTransport answers reference discovery like the fake and
// accepts pushes with an "ok" report, recording every command.
type recordingZetaTransport struct {
	fakeZetaTransport
	pushes []*transport.Command
}

func (r *recordingZetaTransport) Push(_ context.Context, body io.Reader, cmd *transport.Command) (transport.SessionReader, error) {
	_, _ = io.Copy(io.Discard, body)
	r.pushes = append(r.pushes, cmd)
	var buf bytes.Buffer
	enc := pktline.NewEncoder(&buf)
	if err := enc.EncodeString(fmt.Sprintf("ok %s %s", cmd.Refname, cmd.NewRev)); err != nil {
		return nil, err
	}
	return &fakeSessionReader{bytes.NewReader(buf.Bytes())}, nil
}

func withRecordingTransport(t *testing.T, refs map[string]plumbing.Hash) *recordingZetaTransport {
	t.Helper()
	tr := &recordingZetaTransport{refs: refs}
	old := zeta.TransportFactory
	zeta.TransportFactory = func(context.Context, *transport.Endpoint, transport.Operation, bool) (transport.Transport, error) {
		return tr, nil
	}
	t.Cleanup(func() { zeta.TransportFactory = old })
	return tr
}

// TestGitRemoteManageAndPushTags drives remote list/add/remove and
// pushing tags over local bare repositories.
func TestGitRemoteManageAndPushTags(t *testing.T) {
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
	if !b.CanRemoteManage() || !b.CanPushTags() {
		t.Fatalf("git capabilities: manage=%v tags=%v", b.CanRemoteManage(), b.CanPushTags())
	}

	origin := gitRun(t, dir, "remote", "get-url", "origin")
	remotes, err := b.RemoteList(ctx)
	if err != nil {
		t.Fatalf("remote list: %v", err)
	}
	if len(remotes) != 1 || remotes[0].Name != "origin" || remotes[0].URL != origin {
		t.Fatalf("remotes = %+v, want origin %s", remotes, origin)
	}

	mirror := dir + "/../mirror.git"
	if err := b.AddRemote(ctx, "mirror", mirror); err != nil {
		t.Fatalf("add remote: %v", err)
	}
	if err := b.AddRemote(ctx, "mirror", mirror); err == nil {
		t.Fatal("duplicate remote add succeeded")
	}
	if err := b.AddRemote(ctx, "bad name", mirror); err == nil {
		t.Fatal("invalid remote name accepted")
	}
	if err := b.AddRemote(ctx, "", mirror); err == nil {
		t.Fatal("empty remote name accepted")
	}
	remotes, err = b.RemoteList(ctx)
	if err != nil {
		t.Fatalf("remote list 2: %v", err)
	}
	if !slices.ContainsFunc(remotes, func(r Remote) bool { return r.Name == "mirror" && r.URL == mirror }) {
		t.Fatalf("mirror missing: %+v", remotes)
	}

	if err := b.CreateTag(ctx, "light", "HEAD", ""); err != nil {
		t.Fatalf("light tag: %v", err)
	}
	if err := b.CreateTag(ctx, "annot", "HEAD", "release note"); err != nil {
		t.Fatalf("annotated tag: %v", err)
	}
	if err := b.PushTags(ctx); err != nil {
		t.Fatalf("push tags: %v", err)
	}
	originTags := gitRun(t, origin, "tag")
	for _, want := range []string{"light", "annot"} {
		if !slices.Contains(strings.Split(originTags, "\n"), want) {
			t.Fatalf("remote tags = %q, want %s", originTags, want)
		}
	}

	// A moved local tag needs a force; the thin push is refused.
	gitRun(t, dir, "commit", "-q", "--allow-empty", "-m", "second")
	gitRun(t, dir, "tag", "-f", "light")
	if err := b.PushTags(ctx); !errors.Is(err, ErrPushRejected) {
		t.Fatalf("moved tag push = %v, want ErrPushRejected", err)
	}

	if err := b.RemoveRemote(ctx, "mirror"); err != nil {
		t.Fatalf("remove remote: %v", err)
	}
	if err := b.RemoveRemote(ctx, "mirror"); err == nil {
		t.Fatal("removing a missing remote succeeded")
	}
	remotes, err = b.RemoteList(ctx)
	if err != nil {
		t.Fatalf("remote list 3: %v", err)
	}
	if slices.ContainsFunc(remotes, func(r Remote) bool { return r.Name == "mirror" }) {
		t.Fatalf("mirror still listed: %+v", remotes)
	}
	if out := gitRun(t, dir, "remote"); out != "origin" {
		t.Fatalf("git remote = %q, want origin", out)
	}

	// A repository without any remote refuses with ErrNoRemote.
	plain := scratchGitRepo(t, map[string]string{"a.txt": "a\n"})
	pb, err := OpenGitBackend(plain)
	if err != nil {
		t.Fatalf("open plain: %v", err)
	}
	defer pb.Close()
	if err := pb.PushTags(ctx); !errors.Is(err, ErrNoRemote) {
		t.Fatalf("push tags without remotes = %v, want ErrNoRemote", err)
	}
}

// TestZetaRemoteManageAndPushTags pins the zeta side: one configured
// origin remote with add/edit/remove management, and one push per tag.
func TestZetaRemoteManageAndPushTags(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
	dir := newTestRepo(t)
	b, err := OpenZetaBackend(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer b.Close()
	ctx := context.Background()
	if !b.CanRemoteManage() || !b.CanPushTags() {
		t.Fatalf("zeta capabilities: manage=%v tags=%v", b.CanRemoteManage(), b.CanPushTags())
	}
	if err := writeRepoFile(dir, "hello.txt", "hello\n"); err != nil {
		t.Fatal(err)
	}
	if err := b.Stage(ctx, "hello.txt"); err != nil {
		t.Fatal(err)
	}
	if err := b.CommitStaged(ctx, "initial"); err != nil {
		t.Fatal(err)
	}

	remotes, err := b.RemoteList(ctx)
	if err != nil {
		t.Fatalf("remote list empty: %v", err)
	}
	if len(remotes) != 0 {
		t.Fatalf("remotes without a URL = %+v", remotes)
	}
	repoURL := "https://example.invalid/repo"
	if err := b.AddRemote(ctx, "x", repoURL); err == nil {
		t.Fatal("zeta accepted a non-origin remote")
	}
	if err := b.AddRemote(ctx, "origin", repoURL); err != nil {
		t.Fatalf("add origin: %v", err)
	}
	if err := b.AddRemote(ctx, "origin", repoURL); err == nil {
		t.Fatal("duplicate origin add succeeded")
	}
	remotes, err = b.RemoteList(ctx)
	if err != nil || len(remotes) != 1 || remotes[0].Name != "origin" || remotes[0].URL != repoURL {
		t.Fatalf("remotes = %+v (%v)", remotes, err)
	}
	newURL := "https://example.invalid/moved"
	if err := b.SetRemoteURL(ctx, "origin", newURL); err != nil {
		t.Fatalf("set remote url: %v", err)
	}
	remotes, err = b.RemoteList(ctx)
	if err != nil || len(remotes) != 1 || remotes[0].URL != newURL {
		t.Fatalf("remotes after edit = %+v (%v)", remotes, err)
	}
	if err := b.RemoveRemote(ctx, "origin"); err != nil {
		t.Fatalf("remove origin: %v", err)
	}
	if err := b.RemoveRemote(ctx, "origin"); err == nil {
		t.Fatal("removing a missing origin succeeded")
	}
	if remotes, err = b.RemoteList(ctx); err != nil || len(remotes) != 0 {
		t.Fatalf("remotes after remove = %+v (%v)", remotes, err)
	}
	if err := b.AddRemote(ctx, "origin", repoURL); err != nil {
		t.Fatalf("re-add origin: %v", err)
	}

	if err := b.CreateTag(ctx, "v1", "HEAD", ""); err != nil {
		t.Fatalf("tag v1: %v", err)
	}
	if err := b.CreateTag(ctx, "v2", "HEAD", ""); err != nil {
		t.Fatalf("tag v2: %v", err)
	}
	tr := withRecordingTransport(t, nil)
	if err := b.PushTags(ctx); err != nil {
		t.Fatalf("push tags: %v", err)
	}
	if len(tr.pushes) != 2 {
		t.Fatalf("pushes = %d, want one per tag", len(tr.pushes))
	}
	got := []string{string(tr.pushes[0].Refname), string(tr.pushes[1].Refname)}
	slices.Sort(got)
	want := []string{"refs/tags/v1", "refs/tags/v2"}
	if !slices.Equal(got, want) {
		t.Fatalf("pushed refs = %v, want %v", got, want)
	}

	if err := b.RemoveRemote(ctx, "origin"); err != nil {
		t.Fatalf("remove origin before tag push: %v", err)
	}
	if err := b.PushTags(ctx); !errors.Is(err, ErrNoRemote) {
		t.Fatalf("push tags without a remote = %v, want ErrNoRemote", err)
	}
}
