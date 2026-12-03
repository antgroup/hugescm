package files

import (
	"testing"

	"github.com/antgroup/hugescm/internal/crane/git"
)

// TestHumanSize checks the banner's byte voice.
func TestHumanSize(t *testing.T) {
	cases := map[int64]string{
		0: "0 B", 1: "1 B", 999: "999 B",
		1024: "1.0 KB", 1500: "1.5 KB",
		1024 * 1024:              "1.0 MB",
		24300000:                 "23.2 MB",
		git.MaxReaderBytes + 512: "10.0 MB",
	}
	for in, want := range cases {
		if got := HumanSize(in); got != want {
			t.Errorf("HumanSize(%d) = %q, want %q", in, got, want)
		}
	}
}
