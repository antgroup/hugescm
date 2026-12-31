package readmax

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadMaxCapsAtN(t *testing.T) {
	got, err := ReadMax(strings.NewReader("hello world"), 5)
	if err != nil || string(got) != "hello" {
		t.Fatalf("ReadMax: %q %v", got, err)
	}
}

func TestGrowReadMaxGrowHint(t *testing.T) {
	got, err := GrowReadMax(strings.NewReader("abc"), 100, 8)
	if err != nil || string(got) != "abc" {
		t.Fatalf("GrowReadMax: %q %v", got, err)
	}
}

func TestReadFileMaxCapsAndPassesThrough(t *testing.T) {
	dir := t.TempDir()
	small := filepath.Join(dir, "small.txt")
	if err := os.WriteFile(small, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ReadFileMax(small, 1<<10)
	if err != nil || string(got) != "ok" {
		t.Fatalf("small: %q %v", got, err)
	}
	big := filepath.Join(dir, "big.txt")
	if err := os.WriteFile(big, make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFileMax(big, 1<<10); err == nil {
		t.Fatal("cap hit must error")
	}
	if _, err := ReadFileMax(filepath.Join(dir, "absent"), 1<<10); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing: %v", err)
	}
}
