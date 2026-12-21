package odb

import (
	"bufio"
	"os"
	"path/filepath"

	"github.com/antgroup/hugescm/modules/plumbing/format/index"
)

const (
	indexPath = "index"
)

func (d *ODB) SetIndex(idx *index.Index) (err error) {
	// Write through a sibling temp file and rename it over the index:
	// a reader (another goroutine, or the next process) never sees a
	// half-written index, and a crash leaves the previous one intact.
	target := filepath.Join(d.root, indexPath)
	tmp, err := os.CreateTemp(d.root, indexPath+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	fail := func(e error) error {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return e
	}
	bw := bufio.NewWriter(tmp)
	if e := index.NewEncoder(bw).Encode(idx); e != nil {
		return fail(e)
	}
	if e := bw.Flush(); e != nil {
		return fail(e)
	}
	if e := tmp.Sync(); e != nil {
		return fail(e)
	}
	if e := tmp.Close(); e != nil {
		_ = os.Remove(tmpName)
		return e
	}
	// CreateTemp opens 0600; the index is a shared file like os.Create's.
	if e := os.Chmod(tmpName, 0o644); e != nil {
		_ = os.Remove(tmpName)
		return e
	}
	if e := os.Rename(tmpName, target); e != nil {
		_ = os.Remove(tmpName)
		return e
	}
	return nil
}

func (d *ODB) Index() (i *index.Index, err error) {
	idx := &index.Index{
		Version: index.EncodeVersionSupported,
	}

	fd, err := os.Open(filepath.Join(d.root, indexPath))
	if err != nil {
		if os.IsNotExist(err) {
			return idx, nil
		}
		return nil, err
	}
	defer fd.Close() // nolint
	dec := index.NewDecoder(fd)
	err = dec.Decode(idx)
	return idx, err
}
