package parser

// ParamsIter must be a byte-exact in-place twin of Groups — the two decode the same RLE (subparams==0→1 stale fallback included), and the iterator is what the hot CsiDispatch path consumes.
import (
	"fmt"
	"math/rand"
	"testing"
)

func fillRandParams(p *Params, rng *rand.Rand) {
	p.Clear()
	groups := rng.Intn(6)
	for g := 0; g < groups && !p.IsFull(); g++ {
		p.push(uint16(rng.Intn(300)))
		subs := rng.Intn(4)
		for s := 0; s < subs && !p.IsFull(); s++ {
			p.extend(uint16(rng.Intn(300)))
		}
	}
}

// TestParamsIterMatchesGroups pins the twin decode across randomized push / extend / full-buffers / Clear-stale shapes.
func TestParamsIterMatchesGroups(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for trial := range 2000 {
		var p Params
		fillRandParams(&p, rng)
		want := p.Groups()
		it := p.Iter()
		var got [][]uint16
		for {
			g, ok := it.Next()
			if !ok {
				break
			}
			got = append(got, g)
		}
		if it.Remaining() != 0 {
			t.Fatalf("trial %d: iterator not drained: %d left", trial, it.Remaining())
		}
		if len(got) != len(want) {
			t.Fatalf("trial %d: %d groups vs %d", trial, len(got), len(want))
		}
		for gi := range want {
			if fmt.Sprint(got[gi]) != fmt.Sprint(want[gi]) {
				t.Fatalf("trial %d group %d: %v vs %v", trial, gi, got[gi], want[gi])
			}
		}
	}
}

// TestParamsIterGroupFullBail pins the IsFull saturation shape: a group that filled mid-subparam run decodes identically through both paths.
func TestParamsIterGroupFullBail(t *testing.T) {
	var p Params
	for i := range MaxParams {
		p.extend(uint16(i)) // saturates into one giant subparam group
	}
	it := p.Iter()
	g, ok := it.Next()
	if !ok || len(g) != MaxParams {
		t.Fatalf("full-buffer group: ok=%v len=%d want %d", ok, len(g), MaxParams)
	}
	if _, more := it.Next(); more {
		t.Fatal("iterator must be drained after the single giant group")
	}
}

// TestParamsIterStaleSubparams pins the stale-array fallback: Clear resets only the counters, so a fresh push into reused storage must still decode.
func TestParamsIterStaleSubparams(t *testing.T) {
	var p Params
	p.push(9)
	p.extend(8)
	p.extend(7)
	p.Clear() // counters only — subparams[] keeps the old run-lengths
	p.push(5)
	want := [][]uint16{{5}}
	got := p.Groups()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("Groups after stale Clear: %v want %v", got, want)
	}
	it := p.Iter()
	g, ok := it.Next()
	if !ok || len(g) != 1 || g[0] != 5 || it.Remaining() != 0 {
		t.Fatalf("Iter after stale Clear: %v ok=%v remaining=%d", g, ok, it.Remaining())
	}
}
