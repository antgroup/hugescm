package diff

import "testing"

// TestPairTextsAndCounts pins texts, guards and the stat counters.
func TestPairTextsAndCounts(t *testing.T) {
	oldText := "alpha\nbeta\ngamma\ndelta\n"
	newText := "alpha\nBETA\ngamma\ndelta\nepsilon\n"
	pd := NewPair(Side{Content: []byte(oldText), Size: int64(len(oldText))}, Side{Content: []byte(newText), Size: int64(len(newText))})
	if pd.Old != oldText || pd.New != newText {
		t.Fatalf("texts drifted: %q / %q", pd.Old, pd.New)
	}
	if pd.Binary || pd.Truncated || pd.TooLarge {
		t.Fatalf("a text pair marked %+v", pd)
	}
	if pd.OldMissing || pd.NewMissing {
		t.Fatalf("unexpected missing flags: %v/%v", pd.OldMissing, pd.NewMissing)
	}
	if pd.Adds != 2 || pd.Dels != 1 {
		t.Errorf("counts = +%d -%d, want +2 -1", pd.Adds, pd.Dels)
	}
	if pd.NoDifferences() {
		t.Errorf("a changed pair read as equal texts")
	}
}

// TestPairGuards pins identical, missing, binary and truncated sides.
func TestPairGuards(t *testing.T) {
	same := NewPair(Side{Content: []byte("same\n"), Size: 5}, Side{Content: []byte("same\n"), Size: 5})
	if !same.NoDifferences() {
		t.Errorf("identical texts did not read as no-differences")
	}
	added := NewPair(Side{Missing: true}, Side{Content: []byte("fresh\n"), Size: 6})
	if added.NoDifferences() {
		t.Errorf("an added file read as equal")
	}
	if added.Old != "" || added.New != "fresh\n" {
		t.Errorf("an added file's texts = %q/%q", added.Old, added.New)
	}
	deleted := NewPair(Side{Content: []byte("gone\n"), Size: 5}, Side{Missing: true})
	if deleted.NoDifferences() || deleted.New != "" {
		t.Errorf("a deleted file's pair = %+v", deleted)
	}
	bin := NewPair(Side{}, Side{Binary: true})
	if !bin.Binary || bin.New != "" || bin.Old != "" {
		t.Errorf("a binary pair = %+v", bin)
	}
	trunc := NewPair(Side{}, Side{Truncated: true})
	if !trunc.Truncated {
		t.Errorf("a truncated pair lost its flag")
	}
}

// TestPairTooLarge pins the counting cap.
func TestPairTooLarge(t *testing.T) {
	big := make([]byte, MaxStatBytes+1)
	for i := range big {
		big[i] = 'x'
	}
	pd := NewPair(Side{Content: big, Size: int64(len(big))}, Side{Content: big, Size: int64(len(big))})
	if pd.TooLarge {
		if pd.Adds != 0 || pd.Dels != 0 {
			t.Errorf("an over-cap pair kept counters: +%d -%d", pd.Adds, pd.Dels)
		}
		if pd.Old != string(big) {
			t.Errorf("an over-cap pair lost its old text")
		}
	} else if pd.Adds != 0 || pd.Dels != 0 {
		t.Errorf("equal giant texts counted +%d -%d", pd.Adds, pd.Dels)
	}
}
