package grid

import "testing"

func checkStyleTableInvariants(t *testing.T, st *StyleTable) {
	t.Helper()
	var zero Style
	freeSet := make(map[uint32]bool, len(st.free))
	for _, id := range st.free {
		if id == 0 || int(id) >= len(st.slots) {
			t.Fatalf("free id %d out of range (slots=%d)", id, len(st.slots))
		}
		if freeSet[id] {
			t.Fatalf("duplicate free id %d", id)
		}
		freeSet[id] = true
		if st.slots[id] != zero {
			t.Fatalf("free slot %d holds %+v", id, st.slots[id])
		}
	}
	for i, e := range st.index {
		id := uint16(e)
		if id == 0 {
			continue
		}
		if int(id) >= len(st.slots) || st.slots[id] == zero {
			t.Fatalf("index[%d] points at dead id %d", i, id)
		}
		key := packStyle(st.slots[id])
		if uint16(e>>16) != uint16(styleHash(key)>>48) {
			t.Fatalf("index[%d] stale fingerprint for id %d", i, id)
		}
		got, ok := st.lookupKey(key)
		if !ok || got != uint32(id) {
			t.Fatalf("lookupKey(%+v) = %d,%v want %d", key, got, ok, id)
		}
	}
	for id := 1; id < len(st.slots); id++ {
		s := st.slots[id]
		if s == zero {
			continue
		}
		key := packStyle(s)
		got, ok := st.lookupKey(key)
		if !ok || got != uint32(id) {
			t.Fatalf("lookupKey for live id %d: %d,%v", id, got, ok)
		}
		if got := st.get(uint32(id)); got != s {
			t.Fatalf("get(%d) = %+v want %+v", id, got, s)
		}
	}
}

func FuzzStyleTableModel(f *testing.F) {
	f.Add([]byte{3, 1, 2, 3, 4, 5, 6, 7, 8})
	f.Add([]byte{8, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12})
	f.Fuzz(func(t *testing.T, data []byte) {
		at := func(i int) int {
			if len(data) == 0 {
				return 0
			}
			return int(data[i%len(data)])
		}
		var st StyleTable
		for step := range 48 {
			switch at(step*3) % 6 {
			case 0, 1, 2:
				s := Style{
					FG:    IndexedColor(byte(at(step*3+1) % 6)),
					BG:    IndexedColor(byte(at(step*3+2) % 5)),
					Flags: CellFlags(at(step*3+1) % 8),
				}
				if at(step*3+2)%7 == 0 {
					s = Style{}
				}
				id := st.Alloc(s)
				if s == (Style{}) {
					if id != 0 {
						t.Fatalf("zero style interned to %d", id)
					}
				} else {
					if id == 0 {
						t.Fatalf("nonzero style dropped at step %d", step)
					}
					if got := st.get(id); packStyle(got) != packStyle(s) {
						t.Fatalf("id %d content %+v want %+v", id, got, s)
					}
					if again := st.Alloc(s); again != id {
						t.Fatalf("reintern id mismatch: %d vs %d", again, id)
					}
				}
			case 3:
				// Production contract: a sweep runs only after the free list drains.
				for n := 0; len(st.free) > 0 && n < 64; n++ {
					st.Alloc(Style{FG: RGBColor(byte(200+n), byte(n), byte(n+1))})
				}
				if len(st.free) != 0 {
					break
				}
				if len(st.slots) == 0 {
					break
				}
				live := make([]bool, len(st.slots))
				for id := 1; id < len(live); id++ {
					live[id] = at(step*3+id+1)&1 != 0
				}
				saved := append([]Style(nil), st.slots...)
				st.SweepUnmarked(live, 0)
				for id := 1; id < len(saved); id++ {
					if !live[id] || saved[id] == (Style{}) {
						continue
					}
					if id >= len(st.slots) {
						t.Fatalf("live style %d trimmed", id)
					}
					if st.slots[id] != saved[id] {
						t.Fatalf("live style %d changed after sweep", id)
					}
				}
			case 4:
				s := Style{FG: RGBColor(byte(at(step*3+1)), byte(at(step*3+2)), byte(at(step)))}
				if id, ok := st.lookupKey(packStyle(s)); ok {
					if got := st.get(id); packStyle(got) != packStyle(s) {
						t.Fatalf("lookupKey hit wrong content %+v", got)
					}
				}
			case 5:
				if st.slots != nil {
					_ = st.Len()
				}
			}
			checkStyleTableInvariants(t, &st)
		}
	})
}
