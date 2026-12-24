package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := WriteFileAtomic(path, []byte("one"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	body, err := os.ReadFile(path)
	if err != nil || string(body) != "one" {
		t.Fatalf("content = %q (%v), want one", body, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o, want 600", info.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "state.json" {
			t.Errorf("leftover temp file %q", e.Name())
		}
	}

	if err := WriteFileAtomic(path, []byte("two"), 0); err != nil {
		t.Fatalf("replace: %v", err)
	}
	body, err = os.ReadFile(path)
	if err != nil || string(body) != "two" {
		t.Errorf("replaced content = %q (%v), want two", body, err)
	}
	info, err = os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("zero mode replacement = %o, want 644", info.Mode().Perm())
	}
}

func TestWriteFileAtomicChecked(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := WriteFileAtomic(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	stop := errors.New("stop")
	calls := 0
	sawOld := false
	sawTemp := false
	err := WriteFileAtomicChecked(path, []byte("new"), 0o600, func() error {
		calls++
		body, _ := os.ReadFile(path)
		sawOld = string(body) == "old"
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".state.json.serow-") {
				sawTemp = true
			}
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatalf("guard error = %v, want stop", err)
	}
	if calls != 1 || !sawOld || !sawTemp {
		t.Errorf("guard calls=%d sawOld=%v sawTemp=%v", calls, sawOld, sawTemp)
	}
	body, err := os.ReadFile(path)
	if err != nil || string(body) != "old" {
		t.Errorf("refused replacement changed target: %q (%v)", body, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "state.json" {
			t.Errorf("refused write left %q", e.Name())
		}
	}

	calls = 0
	if err := WriteFileAtomicChecked(path, []byte("new"), 0o600, func() error {
		calls++
		return nil
	}); err != nil {
		t.Fatalf("accepted guard write: %v", err)
	}
	if calls != 1 {
		t.Errorf("guard calls = %d, want 1", calls)
	}
	body, err = os.ReadFile(path)
	if err != nil || string(body) != "new" {
		t.Errorf("accepted content = %q (%v), want new", body, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("accepted mode = %o, want 600", info.Mode().Perm())
	}
}

func TestWriteFileAtomicMissingDir(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "state.json")
	if err := WriteFileAtomic(path, []byte("x"), 0o644); err == nil {
		t.Fatal("write into a missing directory succeeded")
	}
}
