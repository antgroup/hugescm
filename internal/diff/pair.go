package diff

// pair.go folds a blob pair into a diff-ready value.

import (
	"context"

	"github.com/antgroup/hugescm/modules/diferenco"
)

// MaxStatBytes caps the line-diff counting pass.
const MaxStatBytes = 2 << 20

// Pair is one file's diff as the texts at its two revisions.
type Pair struct {
	Old, New               string // full texts at both revisions
	OldMissing, NewMissing bool   // the path is absent from that revision
	Binary                 bool   // either side is not text
	Truncated              bool   // a side hit the read cap
	TooLarge               bool   // a side hit the counting cap
	Adds, Dels             int    // the header's counters
}

// NoDifferences reports both sides present and byte-identical.
func (p *Pair) NoDifferences() bool {
	return !p.Binary && !p.Truncated && !p.OldMissing && !p.NewMissing && p.Old == p.New
}

// Side is one revision's read: the bytes and the flags the backend
// reported.
type Side struct {
	Content   []byte
	Missing   bool
	Binary    bool
	Truncated bool
	Size      int64
}

// NewPair folds one revision pair into a Pair.
func NewPair(oldSide, newSide Side) *Pair {
	p := &Pair{
		OldMissing: oldSide.Missing,
		NewMissing: newSide.Missing,
		Binary:     oldSide.Binary || newSide.Binary,
		Truncated:  oldSide.Truncated || newSide.Truncated,
	}
	if !p.Binary && !p.Truncated {
		p.Old, p.New = string(oldSide.Content), string(newSide.Content)
	}
	if !p.Binary && !p.Truncated && oldSide.Size <= MaxStatBytes && newSide.Size <= MaxStatBytes {
		// missing sides pass as empty strings, as git's numstat does
		if st, err := diferenco.Stat(context.Background(), &diferenco.Options{S1: p.Old, S2: p.New}); err == nil {
			p.Adds, p.Dels = st.Addition, st.Deletion
		}
	} else {
		p.TooLarge = true
	}
	return p
}
