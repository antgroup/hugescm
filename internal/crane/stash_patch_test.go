package crane

import (
	"testing"

	"github.com/antgroup/hugescm/internal/crane/git"
)

func TestParseStashPatch(t *testing.T) {
	// one stash: two files, additions and deletions across both
	text := "diff --git a/one.txt b/one.txt\nindex 111..222 100644\n--- a/one.txt\n+++ b/one.txt\n@@ -1,2 +1,4 @@\n a\n+b1\n+b2\n b\ndiff --git a/two.txt b/two.txt\nindex 333..444 100644\n--- a/two.txt\n+++ b/two.txt\n@@ -1,2 +1,1 @@\n-x\n-y\n+z\n"
	files, adds, dels, err := git.ParseStashPatch(text)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("files = %d, want 2", len(files))
	}
	if files[0].Path != "one.txt" || files[1].Path != "two.txt" {
		t.Errorf("paths = %q/%q", files[0].Path, files[1].Path)
	}
	if adds != 3 || dels != 2 {
		t.Errorf("totals = +%d −%d, want +3 −2", adds, dels)
	}
	if files[1].Adds != 1 || files[1].Dels != 2 {
		t.Errorf("per-file tallies wrong: %+v", files[1])
	}
}

func TestParseStashPatchEdgeCases(t *testing.T) {
	if files, _, _, err := git.ParseStashPatch(""); err != nil || len(files) != 0 {
		t.Errorf("an empty patch = %d files, err %v", len(files), err)
	}
	binFiles, _, _, err := git.ParseStashPatch("diff --git a/p.png b/p.png\nindex 111..222 100644\nBinary files a/p.png and b/p.png differ\n")
	if err != nil || len(binFiles) != 1 || !binFiles[0].Binary {
		t.Errorf("a binary file slice = %+v, %v", binFiles, err)
	}
}
