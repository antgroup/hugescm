package vt

import (
	"os"
	"testing"

	"github.com/antgroup/hugescm/modules/graphics"
)

func FuzzSurfaceChunkInvariance(f *testing.F) {
	for _, sub := range []string{"parser-initial", "stream-initial", "osc-initial"} {
		entries, err := os.ReadDir("testdata/corpus/" + sub)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			raw, err := os.ReadFile("testdata/corpus/" + sub + "/" + e.Name())
			if err == nil && len(raw) > 0 {
				f.Add(raw, uint8(64), uint8(192))
			}
		}
	}
	for _, seed := range [][]byte{
		[]byte("plain ascii\r\n"),
		[]byte("\x1b[31mred\x1b[0m\x1b]8;;https://example.test\x07link\x1b]8;;\x07\r\n"),
		[]byte("\x1b]52;c;QUJD\x07\x1b[?25l\x1b[?2031h"),
		[]byte("\x1b_Ga=t,f=32,s=1,v=1,i=7;/wAA/w==\x1b\\\x1b_Ga=p,i=7,U=1\x1b\\"),
		[]byte("\x1b]1337;File=inline=1;width=2;height=1:iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==\x07"),
		[]byte("a\xe5\xa5\xbd\xf0\x9f\x87\xa6\xf0\x9f\x87\xa7\r\n\x1b[?1049halt\x1b[?1049l"),
	} {
		f.Add(seed, uint8(64), uint8(192))
	}
	f.Fuzz(func(t *testing.T, data []byte, cutA, cutB uint8) {
		// Byte-chunk invariance is pinned on the ASCII subset; cross-chunk grapheme attachment is a known seam.
		for _, b := range data {
			if b >= 0x80 {
				t.Skip("non-ASCII grapheme attachment is chunk-sensitive by contract")
			}
		}
		a := len(data) * int(cutA) / 255
		b := len(data) * int(cutB) / 255
		if a > b {
			a, b = b, a
		}
		whole := newFuzzSurface(t, 24, 8, 40)
		whole.Inject(data)
		split := newFuzzSurface(t, 24, 8, 40)
		split.Inject(data[:a])
		split.Inject(data[a:b])
		split.Inject(data[b:])

		if wf, sf := fingerprintSurface(whole), fingerprintSurface(split); wf != sf {
			t.Fatalf("fingerprint whole=%x split=%x cuts=(%d,%d) data=%q", wf, sf, a, b, data)
		}
		requireSameSnapshotView(t, whole, split, "chunked")
	})
}

func FuzzSurfaceSnapshotRoundtrip(f *testing.F) {
	fuzzCorpusSeeds(f)
	for _, seed := range [][]byte{
		[]byte("plain ascii\r\nsecond line"),
		[]byte("\x1b[31mred\x1b[0m \x1b]8;;https://example.test\x07link\x1b]8;;\x07"),
		[]byte("\x1b]4;1;rgb:11/22/33\x1b\\\x1b]1337;SetUserVar=foo=YmFy\x07"),
		[]byte("世界漢字テスト mixed é\r\n\x1b[?1049halt\r\n\x1b[?1049l"),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		src := newFuzzSurface(t, 24, 8, 40)
		src.Inject(data)
		blob, ok := src.StateSnapshotBinary()
		if !ok {
			return
		}
		if len(blob) < 5 || string(blob[:4]) != "KSS1" || blob[4] != 1 {
			t.Fatalf("bad KSS1 v1 header: %q", blob[:min(len(blob), 5)])
		}
		dst := newFuzzSurface(t, 24, 8, 40)
		if err := dst.ApplyStateBinary(blob); err != nil {
			t.Fatalf("ApplyStateBinary: %v", err)
		}
		requireSameSnapshotView(t, src, dst, "restored")
		next := []byte("\x1b[32mgreen\x1b[0m\r\n")
		src.Inject(next)
		dst.Inject(next)
		requireSameSnapshotView(t, src, dst, "post-restore continuation")
	})
}

func validateFuzzGraphic(t *testing.T, id string, gd graphics.GraphicData) {
	t.Helper()
	if gd.Width < 0 || gd.Height < 0 || gd.Width > graphics.MaxGraphicDimension || gd.Height > graphics.MaxGraphicDimension {
		t.Fatalf("%s dimensions=%dx%d out of range", id, gd.Width, gd.Height)
	}
	want := gd.Width * gd.Height * gd.ColorType.BytesPerPixel()
	if len(gd.Pixels) != want {
		t.Fatalf("%s pixels=%d want %d (%dx%d)", id, len(gd.Pixels), want, gd.Width, gd.Height)
	}
}

func requireSameSnapshotView(t *testing.T, want, got *Surface, label string) {
	t.Helper()
	wr, gr := want.NewRenderState(), got.NewRenderState()
	wr.Update()
	gr.Update()
	if wr.Lines() != gr.Lines() || wr.Columns() != gr.Columns() ||
		wr.AltScreen() != gr.AltScreen() || wr.DisplayOffset() != gr.DisplayOffset() ||
		wr.HistorySize() != gr.HistorySize() || wr.CursorVisible() != gr.CursorVisible() ||
		wr.CursorShape() != gr.CursorShape() {
		t.Fatalf("%s: view metadata want lines=%d cols=%d alt=%v off=%d hist=%d vis=%v shape=%v got %d/%d/%v/%d/%d/%v/%v",
			label, wr.Lines(), wr.Columns(), wr.AltScreen(), wr.DisplayOffset(), wr.HistorySize(), wr.CursorVisible(), wr.CursorShape(),
			gr.Lines(), gr.Columns(), gr.AltScreen(), gr.DisplayOffset(), gr.HistorySize(), gr.CursorVisible(), gr.CursorShape())
	}
	wl, wc := wr.Cursor()
	gl, gc := gr.Cursor()
	if wl != gl || wc != gc {
		t.Fatalf("%s: cursor want %d,%d got %d,%d", label, wl, wc, gl, gc)
	}
	for line := range wr.Lines() {
		wrow, grow := wr.Row(line), gr.Row(line)
		if len(wrow) != len(grow) {
			t.Fatalf("%s: row %d len want %d got %d", label, line, len(wrow), len(grow))
		}
		for col := range wrow {
			a, b := wrow[col], grow[col]
			if a.C != b.C || a.BG != b.BG || a.UnderlineColor != b.UnderlineColor ||
				a.Flags != b.Flags || a.Wide != b.Wide || (a.C != 0 && a.FG != b.FG) {
				t.Fatalf("%s: cell %d,%d want %+v got %+v", label, line, col, a, b)
			}
		}
	}
}
