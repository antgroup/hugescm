package vt

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"github.com/antgroup/hugescm/modules/vt/parser"
	"strconv"
	"strings"
	"testing"
)

// bench_test.go: the ingest/scan benches the gates read.

// newBenchSurface builds a cols×rows surface pre-filled with
// mixed-script rows already in history.
func newBenchSurface(cols, rows, scrollback, lines int) *Surface {
	e := NewEngine(DefaultSurfaceDelegate{})
	s, err := e.CreateSurface(&SurfaceDesc{Cols: uint16(cols), Rows: uint16(rows), Scrollback: scrollback})
	if err != nil {
		panic(err)
	}
	var b strings.Builder
	for i := range lines {
		fmt.Fprintf(&b,
			"[%s] %05d serow %06d some ascii log line with 世 and more words\r\n",
			"INFO", i, i*7)
		if i%23 == 0 {
			fmt.Fprintf(&b, "  warn: filtered=%d total=%d テスト %d\r\n", i, i*3, i*11)
		}
	}
	s.Inject([]byte(b.String()))
	return s
}

func BenchmarkIngestASCII(b *testing.B) {
	// One shell-echo burst per iteration: enough rows that the parse,
	// not surface construction, dominates.
	var sb strings.Builder
	const lines = 40
	for i := range lines {
		fmt.Fprintf(&sb, "serow: compiling module %02d and echoing this plain ASCII line out\r\n", i)
	}
	payload := []byte(sb.String())
	b.ReportAllocs()
	b.SetBytes(int64(len(payload) * lines))

	for b.Loop() {
		b.StopTimer()
		s := newBenchSurface(120, 40, 2000, 1)
		b.StartTimer()
		for range lines {
			s.Inject(payload)
		}
	}
}

// BenchmarkCrosswordsPrintSliceASCII isolates the printer via PrintStr.
func BenchmarkCrosswordsPrintSliceASCII(b *testing.B) {
	const paragraphs = 20
	text := strings.Repeat(
		"The terminal core prints this printable-ASCII paragraph as one bulk run; "+
			"every cell takes the template and the row takes one fill. ", 3)
	s := newBenchSurface(120, 40, 0, 0)
	b.ReportAllocs()
	b.SetBytes(int64(paragraphs * len(text)))

	for b.Loop() {
		s.mu.Lock()
		for range paragraphs {
			s.term.PrintStr(text)
		}
		s.mu.Unlock()
	}
}

// BenchmarkCrosswordsPrintSliceASCII_seamFallback forces the seam gate
// to refuse the bulk path.
func BenchmarkCrosswordsPrintSliceASCII_seamFallback(b *testing.B) {
	s := newBenchSurface(120, 40, 0, 0)
	// 20 wide chars → seam cells under the fill
	const seed = "世界漢字テスト世界漢字テスト"
	text := strings.Repeat("printing into rows that already hold wide pairs ", 6)
	b.ReportAllocs()
	b.SetBytes(int64(len(text)))

	for b.Loop() {
		s.mu.Lock()
		s.term.PrintStr(seed)
		s.term.PrintStr(text)
		s.mu.Unlock()
	}
}

// BenchmarkCrosswordsPrintSliceASCII_seamRefused: per-cell Print path.
func BenchmarkCrosswordsPrintSliceASCII_seamRefused(b *testing.B) {
	s := newBenchSurface(120, 40, 0, 0)
	// 20 wide chars → seam cells under the fill
	const seed = "世界漢字テスト世界漢字テスト"
	// 45 chars, all over seam cells
	const text = "printing into rows that hold wide pairs here."
	b.ReportAllocs()
	b.SetBytes(int64(len(text)))

	for b.Loop() {
		s.mu.Lock()
		s.term.PrintStr(seed)
		s.term.PrintStr(text)
		s.mu.Unlock()
	}
}

// BenchmarkUpdate_200x50 is the dead-frame pull cost on a clean grid.
func BenchmarkUpdate_200x50(b *testing.B) {
	s := newBenchSurface(200, 50, 2000, 50)
	rs := s.NewRenderState()
	b.ReportAllocs()

	for b.Loop() {
		rs.Update()
	}
}

// BenchmarkUpdate_200x50_Busy is the churn leg:
// every Update follows one dirtying Inject.
func BenchmarkUpdate_200x50_Busy(b *testing.B) {
	s := newBenchSurface(200, 50, 2000, 50)
	rs := s.NewRenderState()
	line := []byte("serow: compiling module 07 and echoing this plain ASCII line out\r\n")
	b.ReportAllocs()

	for b.Loop() {
		s.Inject(line)
		rs.Update()
	}
}

func BenchmarkSearchGrid_FullScrollback(b *testing.B) {
	s := newBenchSurface(80, 24, 2000, 3000)

	b.ReportAllocs()
	for b.Loop() {
		hits := s.SearchGrid("serow", SearchOptions{})
		if len(hits) == 0 {
			b.Fatal("no hits")
		}
	}
}

func BenchmarkSearchGrid_FullScrollback_Regex(b *testing.B) {
	s := newBenchSurface(80, 24, 2000, 3000)

	b.ReportAllocs()
	for b.Loop() {
		hits := s.SearchGrid(`serow \d+`, SearchOptions{Regex: true})
		if len(hits) == 0 {
			b.Fatal("no hits")
		}
	}
}

// BenchmarkSearchGrid_FullScrollback_CJK: the multi-byte offset path.
func BenchmarkSearchGrid_FullScrollback_CJK(b *testing.B) {
	s := newBenchSurface(80, 24, 2000, 3000)

	b.ReportAllocs()
	for b.Loop() {
		hits := s.SearchGrid("テスト", SearchOptions{})
		if len(hits) == 0 {
			b.Fatal("no hits")
		}
	}
}

// newBenchCJKPayload builds `lines` CJK-heavy log rows exercising
// the clustering path.
func newBenchCJKPayload(lines int) []byte {
	var b strings.Builder
	for i := range lines {
		fmt.Fprintf(&b, "世界漢字テスト %05d ログ行 日本語のテキスト 世 写真 taken at 渋谷\r\n", i)
		if i%7 == 0 {
			fmt.Fprintf(&b, "  注意: 漢字=%d ファイル=%d チェック完了\r\n", i, i*3)
		}
	}
	return []byte(b.String())
}

// BenchmarkIngestCJK is the CJK twin of BenchmarkIngestASCII.
func BenchmarkIngestCJK(b *testing.B) {
	payload := newBenchCJKPayload(40)
	const lines = 40
	b.ReportAllocs()
	b.SetBytes(int64(len(payload) * lines))

	for b.Loop() {
		b.StopTimer()
		s := newBenchSurface(120, 40, 2000, 1)
		b.StartTimer()
		for range lines {
			s.Inject(payload)
		}
	}
}

// BenchmarkIngestCJK_Grapheme: the VS16 zero-width-attachment leg.
func BenchmarkIngestCJK_Grapheme(b *testing.B) {
	var bld strings.Builder
	for i := range 40 {
		fmt.Fprintf(&bld, "絵文字👍️ 漢字%d 御花🌸️付き 世\r\n", i)
	}
	payload := []byte(bld.String())
	b.ReportAllocs()
	b.SetBytes(int64(len(payload) * 40))

	for b.Loop() {
		b.StopTimer()
		s := newBenchSurface(120, 40, 2000, 1)
		b.StartTimer()
		for range 40 {
			s.Inject(payload)
		}
	}
}

// BenchmarkIngestNFD is the alternating-glue canary:
// one glue onset every 2 codepoints.
func BenchmarkIngestNFD(b *testing.B) {
	var bld strings.Builder
	for range 40 {
		// Explicitly decomposed base+U+0301 pairs; precomposed e-acute
		// is the plain wide path.
		fmt.Fprintf(&bld, "cafe\u0301 menu %05d \u2014 de\u0301ja\u0300 vu re\u0301su\u0301me\u0301 file\u0301 done\r\n", 42)
	}
	payload := []byte(bld.String())
	b.SetBytes(int64(len(payload) * 40))

	for b.Loop() {
		b.StopTimer()
		s := newBenchSurface(120, 40, 2000, 1)
		b.StartTimer()
		for range 40 {
			s.Inject(payload)
		}
	}
}

// BenchmarkIngestSGRMix is the SGR-dense leg: colored log rows.
func BenchmarkIngestSGRMix(b *testing.B) {
	var bld strings.Builder
	for i := range 40 {
		fmt.Fprintf(&bld,
			"\x1b[1m\x1b[38;5;203m[serow]\x1b[0m %05d \x1b[32mbuild \x1b[38;5;81mmodule %02d\x1b[0m"+
				" elapsed=%dms \x1b[4;4mwarn tail\x1b[0m done\r\n", i, i%13, i*7)
	}
	payload := []byte(bld.String())
	b.ReportAllocs()
	b.SetBytes(int64(len(payload) * 40))

	for b.Loop() {
		b.StopTimer()
		s := newBenchSurface(120, 40, 2000, 1)
		b.StartTimer()
		for range 40 {
			s.Inject(payload)
		}
	}
}

// BenchmarkIngestScrollburst: 1 MiB of "y\n" into a 105×35 ring.
func BenchmarkIngestScrollburst(b *testing.B) {
	payload := bytes.Repeat([]byte("y\n"), 1<<19) // 1 MiB
	const chunk = 64 << 10                        // pty.Pump read size
	s := newBenchSurface(105, 35, 2000, 0)
	warm := payload[:len(payload)/2] // 512 KiB warm-up pre-scrolled into the ring
	for off := 0; off < len(warm); off += chunk {
		s.Inject(warm[off:min(off+chunk, len(warm))])
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(payload)))

	for b.Loop() {
		for off := 0; off < len(payload); off += chunk {
			end := min(off+chunk, len(payload))
			s.Inject(payload[off : end : off+chunk])
		}
	}
}

// newReflowSurface pre-fills lines wider than any benched column,
// so both widths reflow.
func newReflowSurface(cols, rows int) *Surface {
	e := NewEngine(DefaultSurfaceDelegate{})
	s, err := e.CreateSurface(&SurfaceDesc{Cols: uint16(cols), Rows: uint16(rows), Scrollback: 2000})
	if err != nil {
		panic(err)
	}
	var b strings.Builder
	for i := range 200 {
		fmt.Fprintf(&b, "%05d %s\r\n", i, strings.Repeat("reflow bait wrap text ", 12))
	}
	s.Inject([]byte(b.String()))
	return s
}

// BenchmarkResizeReflow{Grow,Shrink}: column reflow on a 200×50 grid.
func BenchmarkResizeReflow_Grow(b *testing.B) {
	s := newReflowSurface(100, 50)
	b.ReportAllocs()
	for b.Loop() {
		s.Resize(200, 50, 0, 0) // wrap → unwrap leg
		s.Resize(100, 50, 0, 0) // restore leg
	}
}

func BenchmarkResizeReflow_Shrink(b *testing.B) {
	s := newReflowSurface(200, 50)
	b.ReportAllocs()
	for b.Loop() {
		s.Resize(100, 50, 0, 0) // unwrap → wrap leg
		s.Resize(200, 50, 0, 0) // restore leg
	}
}

// newExtrasPayload: 50 rows of OSC 8 hyperlinks + combining diacritics.
func newExtrasPayload(lines int) []byte {
	var b strings.Builder
	for i := range lines {
		fmt.Fprintf(&b,
			"\x1b]8;;https://example.org/row/%d\x07link \x1b]8;;\x07%05d"+
				" accents é̂ ã é done\r\n", i, i)
	}
	return []byte(b.String())
}

// BenchmarkUpdate_200x50_FullDamage: each Update re-marks all rows.
func BenchmarkUpdate_200x50_FullDamage(b *testing.B) {
	s := newBenchSurface(200, 50, 2000, 50)
	s.Inject(newExtrasPayload(50))
	rs := s.NewRenderState()
	b.ReportAllocs()

	for b.Loop() {
		s.term.MarkFullyDamaged()
		rs.Update()
	}
}

// 4 MiB ingest payload shapes (fresh surface per iteration;
// construction excluded from timing).

const benchPayloadBytes = 4 << 20

func benchPayloadRepeat(line string) []byte {
	return []byte(strings.Repeat(line, benchPayloadBytes/len(line)+1))
}

func benchPayloadPlain() []byte {
	return benchPayloadRepeat("the quick brown fox jumps over the lazy dog 0123456789 lorem ipsum dolor sit amet\r\n")
}

func benchPayloadAnsiMixed() []byte {
	var line strings.Builder
	for i := range 10 {
		fmt.Fprintf(&line, "\x1b[38;5;%dm\x1b[48;5;%dmword%d\x1b[0m ", (i*37)%256, (i*53+8)%256, i)
		fmt.Fprintf(&line, "\x1b[1;38;2;%d;%d;%dmbold\x1b[0m ", (i*31)%256, (i*67)%256, (i*13)%256)
		if i%2 == 1 {
			line.WriteString("\x1b[3mital\x1b[0m ")
		} else {
			line.WriteString("\x1b[4munder\x1b[0m ")
		}
	}
	line.WriteString("\r\n")
	return benchPayloadRepeat(line.String())
}

func benchPayloadAnsiTwoStyles() []byte {
	var line strings.Builder
	for i := range 30 {
		if i%2 == 0 {
			line.WriteString("\x1b[31mword\x1b[0m ")
		} else {
			line.WriteString("\x1b[44mword\x1b[0m ")
		}
	}
	line.WriteString("\r\n")
	return benchPayloadRepeat(line.String())
}

func benchPayloadBareCSI() []byte {
	var line strings.Builder
	for range 30 {
		line.WriteString("\x1b[mword ")
	}
	line.WriteString("\r\n")
	return benchPayloadRepeat(line.String())
}

func benchPayloadTruecolor() []byte {
	const cols, rows = 120, 40
	var out strings.Builder
	for frame := 0; out.Len() < benchPayloadBytes; frame++ {
		for y := range rows {
			fmt.Fprintf(&out, "\x1b[%d;1H", y+1)
			for x := range cols {
				v := (x*7 + y*13 + frame*31) % 253
				w := (x*11 + y*3 + frame*17) % 251
				fmt.Fprintf(&out, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀", v, v, v, w, w, w)
			}
		}
	}
	return []byte(out.String())
}

func benchIngestPayload(b *testing.B, payload []byte) {
	b.ReportAllocs()
	// Fresh empty term per iteration (120x40, scrollback 2000);
	// construction excluded.
	for b.Loop() {
		b.StopTimer()
		s := newBenchSurface(120, 40, 2000, 0)
		b.StartTimer()
		s.Inject(payload)
	}
}

// head2headParserSink counts parser events;
// the gap to BenchmarkIngest* is handler + grid cost.
type head2headParserSink struct {
	parser.PerformDefaults
	printed uint64
	csis    uint64
}

func (p *head2headParserSink) PrintSlice(cps []rune)                          { p.printed += uint64(len(cps)) }
func (p *head2headParserSink) PrintStr(s string)                              { p.printed += uint64(len(s)) }
func (p *head2headParserSink) PrintSliceASCII(s string)                       { p.printed += uint64(len(s)) }
func (p *head2headParserSink) Print(c rune)                                   { p.printed++ }
func (p *head2headParserSink) CsiDispatch(*parser.Params, []byte, bool, rune) { p.csis++ }

// benchParserOnlyPayload drives parser.Advance over the same payloads;
// parser cost alone.
func benchParserOnlyPayload(b *testing.B, payload []byte) {
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		sink := &head2headParserSink{Self: nil}
		sink.Self = sink
		p := parser.New()
		b.StartTimer()
		p.Advance(sink, payload)
	}
}

func BenchmarkParserOnlyLongPlain(b *testing.B) {
	p := benchPayloadPlain()
	b.SetBytes(int64(len(p)))
	benchParserOnlyPayload(b, p)
}

func BenchmarkParserOnlyAnsiMixed(b *testing.B) {
	p := benchPayloadAnsiMixed()
	b.SetBytes(int64(len(p)))
	benchParserOnlyPayload(b, p)
}

func BenchmarkParserOnlyAnsiTwoStyles(b *testing.B) {
	p := benchPayloadAnsiTwoStyles()
	b.SetBytes(int64(len(p)))
	benchParserOnlyPayload(b, p)
}

func BenchmarkParserOnlyBareCSI(b *testing.B) {
	p := benchPayloadBareCSI()
	b.SetBytes(int64(len(p)))
	benchParserOnlyPayload(b, p)
}

func BenchmarkParserOnlyTruecolorUnique(b *testing.B) {
	p := benchPayloadTruecolor()
	b.SetBytes(int64(len(p)))
	benchParserOnlyPayload(b, p)
}

func BenchmarkIngestLongPlain(b *testing.B) {
	p := benchPayloadPlain()
	b.SetBytes(int64(len(p)))
	benchIngestPayload(b, p)
}

func BenchmarkIngestAnsiMixed(b *testing.B) {
	p := benchPayloadAnsiMixed()
	b.SetBytes(int64(len(p)))
	benchIngestPayload(b, p)
}

func BenchmarkIngestAnsiTwoStyles(b *testing.B) {
	p := benchPayloadAnsiTwoStyles()
	b.SetBytes(int64(len(p)))
	benchIngestPayload(b, p)
}

func BenchmarkIngestBareCSI(b *testing.B) {
	p := benchPayloadBareCSI()
	b.SetBytes(int64(len(p)))
	benchIngestPayload(b, p)
}

func BenchmarkIngestTruecolorUnique(b *testing.B) {
	p := benchPayloadTruecolor()
	b.SetBytes(int64(len(p)))
	benchIngestPayload(b, p)
}

// BenchmarkIngestBigPaste: one multi-MB mixed-script paste.
func BenchmarkIngestBigPaste(b *testing.B) {
	var sb strings.Builder
	for i := range 20000 {
		sb.WriteString("世界漢字テスト mixed 汉字 with ASCII tail 0123456789\r\n")
		if i%100 == 0 {
			sb.WriteString("\x1b[31mred run\x1b[0m with 汉字 and é\r\n")
		}
	}
	p := []byte(sb.String())
	b.SetBytes(int64(len(p)))
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		s := newBenchSurface(120, 40, 2000, 0)
		b.StartTimer()
		s.Inject(p)
	}
}

// BenchmarkGraphicsUploadDelete: kitty transmit/place/delete sweep.
func BenchmarkGraphicsUploadDelete(b *testing.B) {
	const w, h = 128, 128
	pix := make([]byte, w*h*4)
	for i := 3; i < len(pix); i += 4 {
		pix[i] = 0xFF
	}
	payload := base64.StdEncoding.EncodeToString(pix)
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		s := newBenchSurface(120, 40, 100, 0)
		b.StartTimer()
		for frame := range 16 {
			id := strconv.Itoa(0x10 + frame)
			s.Inject([]byte("\x1b_Ga=t,i=" + id + ",f=32,s=" + strconv.Itoa(w) + ",v=" + strconv.Itoa(h) + ";" + payload + "\x1b\\"))
			s.Inject([]byte("\x1b_Ga=p,i=" + id + ",U=1\x1b\\"))
		}
		s.Inject([]byte("\x1b_Ga=d,d=A\x1b\\"))
	}
}

// BenchmarkUpdate_200x50_ScrolledView: the pull runs parked mid-history;
// no dirty-row reuse.
func BenchmarkUpdate_200x50_ScrolledView(b *testing.B) {
	s := newBenchSurface(200, 50, 2000, 50)
	s.ScrollToOffset(1000)
	rs := s.NewRenderState()
	b.ReportAllocs()

	for b.Loop() {
		rs.Update()
	}
}
