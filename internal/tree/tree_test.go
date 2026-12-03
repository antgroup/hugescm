package tree

import "testing"

func TestFlattenNested(t *testing.T) {
	listings := map[string][]Entry{
		"":          {{Name: "src", Dir: true}, {Name: "top.go"}},
		"src":       {{Name: "inner", Dir: true}, {Name: "a.go"}},
		"src/inner": {{Name: "b.go"}},
	}
	loaded := map[string]bool{"": true, "src": true, "src/inner": true}
	open := map[string]bool{"src": true, "src/inner": true}
	var rows []Row
	Flatten("", listings[""], 0,
		func(dir string) ([]Entry, bool, bool, bool) {
			return listings[dir], loaded[dir], false, false
		},
		func(dir string) bool { return open[dir] },
		func(dir string, v bool) { open[dir] = v },
		func(r Row) { rows = append(rows, r) })
	want := []string{"src", "src/inner", "src/inner/b.go", "src/a.go", "top.go"}
	if len(rows) != len(want) {
		t.Fatalf("rows = %+v", rows)
	}
	for i, path := range want {
		if rows[i].Path != path {
			t.Fatalf("row %d = %q, want %q", i, rows[i].Path, path)
		}
	}
	if rows[1].Level != 1 || rows[2].Level != 2 {
		t.Fatalf("levels = %d,%d", rows[1].Level, rows[2].Level)
	}
}

func TestFlattenFailedDirCloses(t *testing.T) {
	var closed string
	var rows []Row
	Flatten("", []Entry{{Name: "bad", Dir: true}}, 0,
		func(dir string) ([]Entry, bool, bool, bool) {
			return nil, false, false, true
		},
		func(string) bool { return true },
		func(dir string, open bool) {
			if !open {
				closed = dir
			}
		},
		func(r Row) { rows = append(rows, r) })
	if closed != "bad" {
		t.Fatalf("failed dir not closed: %q", closed)
	}
	if len(rows) != 1 || rows[0].Busy {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestFlattenBusyDir(t *testing.T) {
	var rows []Row
	Flatten("", []Entry{{Name: "loading", Dir: true}}, 0,
		func(dir string) ([]Entry, bool, bool, bool) {
			if dir == "loading" {
				return nil, false, true, false
			}
			return nil, true, false, false
		},
		func(string) bool { return true },
		func(string, bool) {},
		func(r Row) { rows = append(rows, r) })
	if len(rows) != 1 || !rows[0].Busy {
		t.Fatalf("rows = %+v", rows)
	}
}
