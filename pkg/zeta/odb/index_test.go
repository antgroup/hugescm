// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package odb

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/antgroup/hugescm/modules/plumbing/filemode"
	"github.com/antgroup/hugescm/modules/plumbing/format/index"
)

// testIndex builds an index with n synthetic entries.
func testIndex(n int) *index.Index {
	idx := &index.Index{Version: index.EncodeVersionSupported}
	for i := range n {
		e := idx.Add(fmt.Sprintf("file-%02d.txt", i))
		e.Mode = filemode.Regular
		e.Size = uint64(i + 1)
		e.CreatedAt = time.Unix(1700000000, 0)
		e.ModifiedAt = time.Unix(1700000000, 0)
	}
	return idx
}

// TestSetIndexRoundTrip pins the atomic writer's basic contract: the
// index reads back whole, with no temp file left beside it.
func TestSetIndexRoundTrip(t *testing.T) {
	d, err := NewODB(t.TempDir())
	if err != nil {
		t.Fatalf("new odb: %v", err)
	}
	if err := d.SetIndex(testIndex(3)); err != nil {
		t.Fatalf("set index: %v", err)
	}
	idx, err := d.Index()
	if err != nil {
		t.Fatalf("read index: %v", err)
	}
	if len(idx.Entries) != 3 {
		t.Errorf("entries = %d, want 3", len(idx.Entries))
	}
	// os.CreateTemp names the scratch index.*.tmp-*; a renamed-away one
	// must leave nothing behind.
	leftovers, err := filepath.Glob(filepath.Join(d.root, indexPath+".tmp-*"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(leftovers) != 0 {
		t.Errorf("temp files left behind: %v", leftovers)
	}
}

// TestSetIndexAtomicUnderConcurrentReads pins the rename: a reader
// racing the writer sees either the old index or the new one, never a
// truncated or empty file (the os.Create version answered decode errors
// and empty indexes here).
func TestSetIndexAtomicUnderConcurrentReads(t *testing.T) {
	d, err := NewODB(t.TempDir())
	if err != nil {
		t.Fatalf("new odb: %v", err)
	}
	if err := d.SetIndex(testIndex(2)); err != nil {
		t.Fatalf("seed index: %v", err)
	}

	var wg sync.WaitGroup
	stop := make(chan struct{})
	errCh := make(chan error, 2)
	report := func(err error) {
		select {
		case errCh <- err:
		default:
		}
	}

	wg.Go(func() {
		defer close(stop)
		for i := range 200 {
			if err := d.SetIndex(testIndex(1 + i%2)); err != nil {
				report(fmt.Errorf("write: %w", err))
				return
			}
		}
	})

	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			idx, err := d.Index()
			if err != nil {
				report(fmt.Errorf("read: %w", err))
				return
			}
			if n := len(idx.Entries); n != 1 && n != 2 {
				report(fmt.Errorf("torn read: %d entries", n))
				return
			}
		}
	})

	wg.Wait()
	select {
	case err := <-errCh:
		t.Fatal(err)
	default:
	}
}
