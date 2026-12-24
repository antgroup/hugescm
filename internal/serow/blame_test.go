package serow

// blame_test.go pins inline blame column formatting.

import (
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/git"
)

func TestBlameFields(t *testing.T) {
	stamp := time.Date(2024, 5, 6, 12, 0, 0, 0, time.UTC)
	bl := git.BlameLine{Hash: "abcdef1234567890", Author: "Alice", When: stamp}
	if got := blameFieldHash(bl); got != "abcdef1" {
		t.Errorf("short hash = %q, want abcdef1", got)
	}
	if got := blameFieldDate(bl); got != "2024-05-06" {
		t.Errorf("date = %q, want 2024-05-06", got)
	}
	if got := blameAuthorName(bl); got != "Alice" {
		t.Errorf("author = %q, want Alice", got)
	}

	uncommitted := git.BlameLine{Uncommitted: true, Author: "ignored", When: stamp}
	if got := blameFieldHash(uncommitted); got != "0000000" {
		t.Errorf("uncommitted hash = %q, want 0000000", got)
	}
	if got := blameFieldDate(uncommitted); got != "" {
		t.Errorf("uncommitted date = %q, want blank", got)
	}
	if got := blameAuthorName(uncommitted); got != "Uncommitted" {
		t.Errorf("uncommitted author = %q", got)
	}
	if got := blameFieldHash(git.BlameLine{}); got != "0000000" {
		t.Errorf("empty hash = %q", got)
	}
	if got := blameFieldDate(git.BlameLine{Hash: "abc"}); got != "" {
		t.Errorf("zero date = %q, want blank", got)
	}
	if got := blameAuthorName(git.BlameLine{Hash: "abc"}); got != "Unknown" {
		t.Errorf("empty author = %q, want Unknown", got)
	}
}

func TestBlameOneLine(t *testing.T) {
	if got := blameOneLine("  Alice\nBob\t ", 60); got != "Alice Bob" {
		t.Errorf("flattened = %q, want Alice Bob", got)
	}
	if got := blameOneLine("abcdef", 5); got != "abcde…" {
		t.Errorf("truncated = %q, want abcde…", got)
	}
	if got := blameOneLine(strings.Repeat("a", 120), 60); len([]rune(got)) != 61 || !strings.HasSuffix(got, "…") {
		t.Errorf("long line = %d runes, want 61 with ellipsis", len([]rune(got)))
	}
}

func TestBlameCacheKey(t *testing.T) {
	if blameCacheKey("a.go", 1) == blameCacheKey("a.go", 2) {
		t.Error("cache keys collide across buffer versions")
	}
	if blameCacheKey("a.go", 1) == blameCacheKey("b.go", 1) {
		t.Error("cache keys collide across paths")
	}
}
