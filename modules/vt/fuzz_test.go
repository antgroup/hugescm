package vt

import (
	"os"
	"testing"
)

// fuzz_test.go: the fuzz seam through the real parser + model;
// seeds also run as regression tests.

func newFuzzSurface(t testing.TB, cols, rows, scrollback int) *Surface {
	t.Helper()
	e := NewEngine(DefaultSurfaceDelegate{})
	s, err := e.CreateSurface(&SurfaceDesc{Cols: uint16(cols), Rows: uint16(rows), Scrollback: scrollback})
	if err != nil {
		t.Fatalf("CreateSurface: %v", err)
	}
	return s
}

// fuzzCorpusSeeds loads the testdata/corpus seeds,
// re-wrapped per the corpus README.
func fuzzCorpusSeeds(f *testing.F) {
	f.Helper()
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
			if err != nil || len(raw) == 0 {
				continue
			}
			switch sub {
			case "stream-initial":
				f.Add(raw[1:])
			case "osc-initial":
				if len(raw) > 1 {
					body := append([]byte{'\x1b', ']'}, raw[1:]...)
					switch raw[0] % 3 {
					case 0:
						body = append(body, '\x07')
					case 1:
						body = append(body, '\x9c')
					}
					f.Add(body)
				}
			default:
				f.Add(raw)
			}
		}
	}
}

func FuzzInjectSurface(f *testing.F) {
	fuzzCorpusSeeds(f)
	for _, seed := range [][]byte{
		[]byte("hello world"),
		[]byte("\x1b[31mhi\x1b[0m bye"),
		[]byte("abc\r\ndef\r\nghi"),
		[]byte("\x1b]8;;https://alt.example\x07\x1b[?1049hx"),
		[]byte("\xF0\x9F\x87\xA6\xF0\x9F\x87\xA7\xF0\x9F\x87\xA8"),
		[]byte("\xE0\xA4\x95\xE0\xA5\x8D\xE0\xA4\xB7"),
		[]byte("\xE2\x98\x9D\xF0\x9F\x8F\xBB\xEF\xB8\x8F"),
		[]byte("\xF0\x9F\x84\x8D\xEF\xB8\x8E"),
		[]byte("\xF0\x9F\x8E\x9F\xEF\xB8\x8F"),
		[]byte("\x1b[?2027l\xF0\x9F\x8C\x88\xEF\xB8\x8F"),
		// Glue-class heaps at run/cluster seams: CJK bulk, RI tails,
		// lone VS, GB9c chains.
		[]byte("汉汉汉\U0001F468\u200d\U0001F469\u200d\U0001F467汉汉汉\ufe0f汉汉汉"),
		[]byte("中🇨🇳🇨🇳🇨🇳国国国"),
		[]byte("汉\ufe0f文汉\ufe0f文"),
		[]byte("क्\xE0\xA4\x95\xE0\xA4\x96汉"),
		[]byte("\x1b[?47h汉́\ufe0f\x1b[?47l汉❤\ufe0f\u200d\U0001F525"),
		[]byte("\x1b[?47hX\x1b[?47lY"),
		// parser-pressure shapes
		[]byte("\x1b]52;c;" + "QUJD" + "\x07"),
		[]byte("\x1b[?2026h\x1b[?2026l"),
		[]byte("\x1bP$qm\x1b\\"),
		[]byte("\x1b_Ga=q,\x1b\\"),
		[]byte("\xff\xfe\x80\x80"),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		s := newFuzzSurface(t, 24, 8, 40)
		s.Inject(data) // panic/hang guard: the model must swallow anything
		rs := s.NewRenderState()
		rs.Update()
		for _, o := range rs.Overlays() {
			validateFuzzGraphic(t, "overlay", o.Data)
		}
		for _, v := range rs.VirtualImages() {
			validateFuzzGraphic(t, "virtual", v.Data)
		}
	})
}

// FuzzRenderStateIncremental: after every op the incremental snapshot
// must equal a fresh full one.
func FuzzRenderStateIncremental(f *testing.F) {
	fuzzCorpusSeeds(f)
	for _, seed := range [][]byte{
		[]byte("\x00\x01\x05\x02\x02"),
		[]byte("\x01\x03\x08\x0b\x02\x05"),
		[]byte("\x02\x06\x07\x09"),
		[]byte("\x04\x05\x0a\x0b"),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		s := newFuzzSurface(t, 16, 6, 24)
		inc := s.NewRenderState()
		inc.Update()
		for _, b := range data {
			switch b % 12 {
			case 0:
				s.Inject([]byte("plain text line\r\n"))
			case 1:
				s.Inject([]byte("wide 世 pair + combining é\r\n"))
			case 2:
				s.Inject([]byte("\x1b[31;1mred\x1b[0m"))
			case 3:
				s.Inject([]byte("\x1bM")) // RI
			case 4:
				s.Inject([]byte("\x1b#8")) // DECALN
			case 5:
				s.Inject([]byte("\x1b[2J"))
			case 6:
				s.Inject([]byte("\x1b[?1049h"))
			case 7:
				s.Inject([]byte("\x1b[?1049l"))
			case 8:
				s.Resize(uint16(8+int(b)%24), uint16(2+int(b)%8), 0, 0)
			case 9:
				s.Scroll(int(b)%7 - 3)
			case 10:
				s.SelectionBegin(int(b)%6, int(b)%16, SelectionSimple, SideLeft)
			case 11:
				s.SelectionClear()
			}
			inc.Update()
			full := s.NewRenderState()
			full.Update()
			requireSameRows(t, inc, full, "fuzz step")
		}
	})
}
