package vt

import (
	"sort"
	"strings"
	"testing"
	utf8enc "unicode/utf8"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// search_reference_test.go pins [SearchGrid] against the pre-pooling algorithm it replaced (per-row string(runes) + strings.ToLower + strings.Index/regexp over strings): the rewrite folds per rune into a reused buffer and scans with bytes.Index/regexp over bytes, so the cheapest proof of behavior-identical output is to run both here over the same grid — ASCII, CJK, mixed-script rows, spacer neighborhoods, case folded and not, literal and regex.

// referenceSearchGrid scans joined logical lines; a match reports its start row and the row holding its last cell.
func referenceSearchGrid(s *Surface, query string, opts SearchOptions) []GridMatch {
	if query == "" {
		return nil
	}
	re := s.searchReFor(query, opts)
	caseFold := !opts.CaseSensitive && re == nil
	hay := query
	if caseFold {
		hay = strings.ToLower(hay)
	}
	n := len(hay)

	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.term.Grid()
	top := int32(g.TopmostLine())
	bot := int32(g.BottommostLine())
	var hits []GridMatch
	var runes []rune
	var lineOf []int32
	var colOf []int
	var byteOffs []int
	for line := top; line <= bot; {
		endLine := line
		for endLine < bot {
			row := g.Row(grid.Line(endLine))
			if !row.Valid() || row.Len() == 0 || !row.At(grid.Column(row.Len()-1)).WrapLine() {
				break
			}
			endLine++
		}
		runes = runes[:0]
		lineOf = lineOf[:0]
		colOf = colOf[:0]
		for l := line; l <= endLine; l++ {
			row := g.Row(grid.Line(l))
			if !row.Valid() {
				continue
			}
			hi := row.Len() - 1
			if l < endLine {
				for hi >= 0 && row.At(grid.Column(hi)).Char() == 0 {
					hi--
				}
			}
			for c := 0; c <= hi; c++ {
				cell := row.At(grid.Column(c))
				if cell.IsSpacer() || cell.IsLeadingSpacer() {
					continue
				}
				runes = append(runes, cell.Char())
				lineOf = append(lineOf, l)
				colOf = append(colOf, c)
			}
		}
		text := string(runes)
		if caseFold {
			text = strings.ToLower(text)
		}
		byteOffs = byteOffs[:0]
		for i := 0; i < len(text); {
			byteOffs = append(byteOffs, i)
			_, sz := utf8enc.DecodeRuneInString(text[i:])
			i += sz
		}
		var spans [][2]int
		switch {
		case re != nil:
			for _, m := range re.FindAllStringIndex(text, -1) {
				spans = append(spans, [2]int{m[0], m[1]})
			}
		case n > 0:
			off := 0
			for off <= len(text)-n {
				idx := strings.Index(text[off:], hay)
				if idx < 0 {
					break
				}
				idx += off
				spans = append(spans, [2]int{idx, idx + n})
				off = idx + n
			}
		}
		for _, sp := range spans {
			startR := runeIndexAtByte(byteOffs, sp[0])
			lastR := runeIndexAtByte(byteOffs, sp[1]-1)
			if startR < 0 || lastR < 0 || startR >= len(colOf) || lastR >= len(colOf) {
				continue
			}
			end := colOf[lastR]
			// The wide-lead tail reports through the spacer (the glyph-atom END), so the reference carries the same lift.
			if row := g.Row(grid.Line(lineOf[lastR])); row.Valid() && end+1 < row.Len() && row.At(grid.Column(end)).IsWide() {
				end++
			}
			hits = append(hits, GridMatch{
				Line:     lineOf[startR],
				StartCol: uint16(colOf[startR]),
				EndLine:  lineOf[lastR],
				EndCol:   uint16(end),
				endSet:   true,
			})
		}
		line = endLine + 1
	}
	return hits
}

func searchSurface(t *testing.T, cols, rows, scrollback int, body string) *Surface {
	t.Helper()
	s := newTestSurfaceWith(t, nil, cols, rows, scrollback)
	s.Inject([]byte(body))
	return s
}

func TestSearchGridMatchesReferenceScan(t *testing.T) {
	bodies := []struct {
		name string
		body string
	}{
		{"ascii", strings.Repeat("serow: line numbers 0012 and more serow text\r\n", 80)},
		{"mixed", strings.Repeat("ascii 世 prefix serow A テスト middle serow B suffix\r\n", 80)},
		{"cjk-dense", strings.Repeat("世テスト世serow世テスト\tyamada\r\n", 80)},
		{"wide-tails", strings.Repeat("世serow\r\nx\r\n", 60)},
		{"exact-tail", strings.Repeat("exactly  ' 十 six bytes here\r\n", 40)},
		{"wrap-span", strings.Repeat("012345678901234567890123456789\r\n", 40)},
	}
	queries := []struct {
		q    string
		opts SearchOptions
	}{
		{"serow", SearchOptions{}},
		{"SEROW", SearchOptions{}},
		{"serow", SearchOptions{CaseSensitive: true}},
		{"世", SearchOptions{}},
		{"テスト", SearchOptions{}},
		{"a世b", SearchOptions{}},
		{"世世世", SearchOptions{}},
		{"text  ", SearchOptions{}},
		{"23456789", SearchOptions{}},
		{"89012345", SearchOptions{}},
		{`\d+`, SearchOptions{Regex: true}},
		{`(serow|テ)\d*`, SearchOptions{Regex: true}},
	}

	for _, b := range bodies {
		for _, qq := range queries {
			s := searchSurface(t, 24, 8, 600, b.body)
			got := s.SearchGrid(qq.q, qq.opts)
			want := referenceSearchGrid(s, qq.q, qq.opts)
			if !sameMatches(got, want) {
				t.Fatalf("%s q=%q opts=%+v:\n got %+v\nwant %+v", b.name, qq.q, qq.opts, got[:min(len(got), 8)], want[:min(len(want), 8)])
			}
		}
	}
}

// TestSearchGridFindsAcrossSoftWrap pins one hit across the wrap with StartCol on Line and EndCol on EndLine.
func TestSearchGridFindsAcrossSoftWrap(t *testing.T) {
	s := searchSurface(t, 24, 4, 20, "012345678901234567890123456789\r\n")
	hits := s.SearchGrid("23456789", SearchOptions{})
	var span *GridMatch
	for i := range hits {
		if hits[i].EndLine > hits[i].Line {
			span = &hits[i]
			break
		}
	}
	if span == nil {
		t.Fatalf("no wrapped hit in %+v", hits)
	}
	if span.StartCol != 22 || span.EndLine != span.Line+1 || span.EndCol != 5 {
		t.Fatalf("wrapped hit=%+v, want start 22 on line n and end col 5 on line n+1", *span)
	}
	for _, m := range hits {
		if m.EndLine < m.Line {
			t.Fatalf("hit ends before it starts: %+v", m)
		}
	}
}

// TestSearchGridMatchesReferenceScanSpacers asserts the spacer-skip landmarks: a wide pair's spacer never owns a hit START, and a match ending on the lead reports through the lead's spacer (a cell-counting tint would otherwise fall one cell short of the glyph).
func TestSearchGridMatchesReferenceScanSpacers(t *testing.T) {
	s := searchSurface(t, 20, 4, 50, "世界漢字 serow テスト善\r\nsecond serow line\r\n")
	for _, q := range []string{"serow", "世", "テ", "second"} {
		got := s.SearchGrid(q, SearchOptions{})
		want := referenceSearchGrid(s, q, SearchOptions{})
		if !sameMatches(got, want) {
			t.Fatalf("q=%q: got %+v want %+v", q, got, want)
		}
		for _, m := range got {
			if int(m.StartCol) > 0 {
				s.mu.Lock()
				sp := s.term.Grid().Row(grid.Line(m.Line)).At(grid.Column(m.StartCol))
				spacer := sp.IsSpacer()
				s.mu.Unlock()
				if spacer {
					t.Fatalf("q=%q: hit starts on a spacer cell: %+v", q, m)
				}
			}
		}
	}
}

func sameMatches(a, b []GridMatch) bool {
	if len(a) != len(b) {
		return false
	}
	sort.Slice(a, func(i, j int) bool {
		return a[i].Line < a[j].Line || (a[i].Line == a[j].Line && a[i].StartCol < a[j].StartCol)
	})
	sort.Slice(b, func(i, j int) bool {
		return b[i].Line < b[j].Line || (b[i].Line == b[j].Line && b[i].StartCol < b[j].StartCol)
	})
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSearchGridWholeWord(t *testing.T) {
	s := searchSurface(t, 24, 4, 20, "foo foobar barfoo foo\r\n")
	hits := s.SearchGrid("foo", SearchOptions{WholeWord: true})
	if len(hits) != 2 {
		t.Fatalf("whole-word hits = %+v want 2", hits)
	}
	if hits[0].StartCol != 0 || hits[1].StartCol != 18 {
		t.Fatalf("whole-word cols = %d,%d want 0,18", hits[0].StartCol, hits[1].StartCol)
	}
	if got := s.SearchGrid("foo", SearchOptions{}); len(got) != 4 {
		t.Fatalf("plain hits = %d want 4", len(got))
	}
}
