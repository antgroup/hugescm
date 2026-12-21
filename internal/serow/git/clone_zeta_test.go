package git

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/antgroup/hugescm/modules/crc"
	"github.com/antgroup/hugescm/modules/plumbing"
	"github.com/antgroup/hugescm/pkg/transport"
	"github.com/antgroup/hugescm/pkg/zeta"
	"github.com/antgroup/hugescm/pkg/zeta/odb"
)

// cloneFakeTransport serves one local zeta repository over the clone
// protocol: a reference, its metadata stream and the requested blobs.
type cloneFakeTransport struct {
	odb  *odb.ODB
	head plumbing.Hash
	po   *odb.PushObjects
}

func (f *cloneFakeTransport) FetchReference(_ context.Context, ref plumbing.ReferenceName) (*transport.Reference, error) {
	if ref != plumbing.HEAD && ref != plumbing.NewBranchReferenceName("main") {
		return nil, transport.ErrReferenceNotExist
	}
	return &transport.Reference{
		Name: plumbing.NewBranchReferenceName("main"), Hash: f.head.String(),
		CompressionALGO: odb.DefaultCompressionALGO,
	}, nil
}

func (f *cloneFakeTransport) metaStream(oids []plumbing.Hash) ([]byte, error) {
	var buf bytes.Buffer
	cw := crc.NewCrc64Writer(&buf)
	_, _ = cw.Write([]byte{'Z', 'M', 0x00, 0x01})
	_, _ = cw.Write(make([]byte, 4))
	_, _ = cw.Write(make([]byte, 16))
	for _, oid := range oids {
		sr, err := f.odb.SizeReader(oid, true)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(sr)
		_ = sr.Close()
		if err != nil {
			return nil, err
		}
		if err := binary.Write(cw, binary.BigEndian, uint32(len(data)+plumbing.HASH_HEX_SIZE)); err != nil {
			return nil, err
		}
		_, _ = cw.Write([]byte(oid.String()))
		_, _ = cw.Write(data)
	}
	if err := binary.Write(cw, binary.BigEndian, uint32(0)); err != nil {
		return nil, err
	}
	if _, err := cw.Finish(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (f *cloneFakeTransport) blobStream(oids []plumbing.Hash) ([]byte, error) {
	var buf bytes.Buffer
	cw := crc.NewCrc64Writer(&buf)
	_, _ = cw.Write([]byte{'Z', 'B', 0x00, 0x02})
	_, _ = cw.Write(make([]byte, 4))
	_, _ = cw.Write(make([]byte, 16))
	for _, oid := range oids {
		sr, err := f.odb.SizeReader(oid, false)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(sr)
		_ = sr.Close()
		if err != nil {
			return nil, err
		}
		if err := binary.Write(cw, binary.BigEndian, uint32(len(data)+plumbing.HASH_HEX_SIZE)); err != nil {
			return nil, err
		}
		_, _ = cw.Write([]byte(oid.String()))
		_, _ = cw.Write(data)
	}
	if err := binary.Write(cw, binary.BigEndian, uint32(0)); err != nil {
		return nil, err
	}
	if _, err := cw.Finish(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (f *cloneFakeTransport) FetchMetadata(context.Context, plumbing.Hash, *transport.MetadataOptions) (transport.SessionReader, error) {
	data, err := f.metaStream(f.po.Metadata)
	if err != nil {
		return nil, err
	}
	return &fakeSessionReader{bytes.NewReader(data)}, nil
}

func (f *cloneFakeTransport) BatchMetadata(context.Context, []plumbing.Hash, int) (transport.SessionReader, error) {
	return nil, errors.New("fake clone: metadata batch not expected")
}

func (f *cloneFakeTransport) BatchObjects(_ context.Context, oids []plumbing.Hash) (transport.SessionReader, error) {
	data, err := f.blobStream(oids)
	if err != nil {
		return nil, err
	}
	return &fakeSessionReader{bytes.NewReader(data)}, nil
}

func (f *cloneFakeTransport) GetObject(context.Context, plumbing.Hash, int64) (transport.SizeReader, error) {
	return nil, errors.New("fake clone: get object not expected")
}

func (f *cloneFakeTransport) Share(context.Context, []*transport.WantObject) ([]*transport.Representation, error) {
	return nil, errors.New("fake clone: share not expected")
}

func (f *cloneFakeTransport) Push(context.Context, io.Reader, *transport.Command) (transport.SessionReader, error) {
	return nil, errors.New("fake clone: push not expected")
}

func (f *cloneFakeTransport) BatchCheck(context.Context, plumbing.ReferenceName, []*transport.HaveObject) ([]*transport.HaveObject, error) {
	return nil, errors.New("fake clone: check not expected")
}

func (f *cloneFakeTransport) PutObject(context.Context, plumbing.ReferenceName, plumbing.Hash, io.Reader, int64) error {
	return errors.New("fake clone: put not expected")
}

// TestCloneRepositoryZeta clones a local zeta repository through a fake
// transport and opens the result as a zeta backend.
func TestCloneRepositoryZeta(t *testing.T) {
	t.Setenv(zeta.ENV_ZETA_AUTHOR_NAME, "Tester")
	t.Setenv(zeta.ENV_ZETA_AUTHOR_EMAIL, "tester@example.com")
	ctx := context.Background()
	srcDir := filepath.Join(t.TempDir(), "source")
	if err := InitRepository(ctx, "zeta", srcDir); err != nil {
		t.Fatalf("init source: %v", err)
	}
	srcB, err := OpenZetaBackend(srcDir)
	if err != nil {
		t.Fatalf("open source: %v", err)
	}
	defer srcB.Close()
	if err := writeWorktreeFile(filepath.Join(srcDir, "hello.txt"), "hello\n"); err != nil {
		t.Fatal(err)
	}
	if err := srcB.Stage(ctx, "hello.txt"); err != nil {
		t.Fatal(err)
	}
	if err := srcB.CommitStaged(ctx, "initial"); err != nil {
		t.Fatal(err)
	}
	rows, err := srcB.Commits(ctx, CommitQuery{Limit: 1})
	if err != nil || len(rows) != 1 {
		t.Fatalf("source commits = %+v (%v)", rows, err)
	}
	head := plumbing.NewHash(rows[0].Hash)
	po, err := srcB.repo.ODB().Delta(ctx, head, plumbing.ZeroHash, plumbing.ZeroHash)
	if err != nil {
		t.Fatalf("source delta: %v", err)
	}
	fake := &cloneFakeTransport{odb: srcB.repo.ODB(), head: head, po: po}
	old := zeta.TransportFactory
	zeta.TransportFactory = func(context.Context, *transport.Endpoint, transport.Operation, bool) (transport.Transport, error) {
		return fake, nil
	}
	t.Cleanup(func() { zeta.TransportFactory = old })

	dest := filepath.Join(t.TempDir(), "cloned")
	if err := CloneRepository(ctx, "zeta", "https://example.invalid/repo", dest); err != nil {
		t.Fatalf("zeta clone: %v", err)
	}
	cloned, err := OpenZetaBackend(dest)
	if err != nil {
		t.Fatalf("open cloned: %v", err)
	}
	defer cloned.Close()
	rows2, _ := cloned.Commits(ctx, CommitQuery{Limit: 5})
	if len(rows2) != 1 || rows2[0].Message != "initial" {
		t.Fatalf("cloned commits = %+v, want initial", rows2)
	}
	body, err := os.ReadFile(filepath.Join(dest, "hello.txt"))
	if err != nil || string(body) != "hello\n" {
		t.Fatalf("cloned hello.txt = %q (%v)", body, err)
	}
	if got := mustBranch(t, cloned); got != "main" {
		t.Errorf("cloned branch = %q, want main", got)
	}
	rows, err = cloned.Commits(ctx, CommitQuery{Limit: 1})
	if err != nil || len(rows) != 1 || rows[0].Message != "initial" {
		t.Fatalf("cloned commits = %+v (%v)", rows, err)
	}
	remotes, err := cloned.RemoteList(ctx)
	if err != nil || len(remotes) != 1 || remotes[0].Name != "origin" || remotes[0].URL != "https://example.invalid/repo" {
		t.Errorf("cloned remotes = %+v (%v)", remotes, err)
	}
}
