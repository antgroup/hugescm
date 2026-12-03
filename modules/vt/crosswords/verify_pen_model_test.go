package crosswords

// Bounded model check of lazy-pen lifecycle and screen-swap link carry.

import (
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/antgroup/hugescm/modules/vt/crosswords/grid"
)

const (
	penBaseRows       = 6
	penBaseCols       = 20
	penBaseScrollback = 40
	penGrownRows      = 60 // SetSizeGrow target (exhausts 40-line scrollback)
	penProbeRow       = 5  // inside every geometry this alphabet reaches
	penProbeCol       = 5
	penProbeHome      = "\x1b[6;6H" // cursorTo clears a parked wrap
	penProbeChar      = "P"
	penLinkA          = "http://A"
	penLinkB          = "http://B"
)

var (
	penRedStyle    = grid.Style{FG: grid.Color{Kind: grid.ColorNamed, Named: grid.NamedRed}}
	penBoldBGStyle = grid.Style{
		Flags: grid.FlagBold,
		BG:    grid.Color{Kind: grid.ColorSpec, R: 3, G: 4, B: 5},
	}
)

// penOp: one alphabet element, terminal byte string + its model effect.
type penOp struct {
	name  string
	str   string
	host  func(term *Crosswords)
	model func(m *penModel)
}

// penOps is the alphabet. ?1049h/?1049l count as two entries per the plan.
var penOps = []penOp{
	{name: "print", str: "X"},
	{name: "sgr-red", str: "\x1b[31m", model: func(m *penModel) {
		// SGR mutates in place: 31 sets the FG, every other pen field rides.
		b := m.bank()
		b.pen.FG = penRedStyle.FG
	}},
	{name: "sgr-bold-bg", str: "\x1b[1;48;2;3;4;5m", model: func(m *penModel) {
		b := m.bank()
		b.pen.Flags |= penBoldBGStyle.Flags
		b.pen.BG = penBoldBGStyle.BG
	}},
	{name: "sgr-reset", str: "\x1b[m", model: func(m *penModel) { m.bank().pen = grid.Style{} }},
	{name: "ed", str: "\x1b[2J"},
	{name: "el", str: "\x1b[2K"},
	{name: "decstbm", str: "\x1b[2r"},
	{name: "ind", str: "\x1bD"},
	{name: "decsc", str: "\x1b7", model: func(m *penModel) {
		b := m.bank()
		b.savedPen, b.savedLink = b.pen, b.link
	}},
	{name: "decrc", str: "\x1b8", model: func(m *penModel) {
		b := m.bank()
		b.pen, b.link = b.savedPen, b.savedLink
	}},
	{name: "47h", str: "\x1b[?47h", model: func(m *penModel) {
		if !m.onAlt {
			m.alt.pen, m.alt.link = m.pri.pen, m.pri.link // carry (the F4 copy)
			m.onAlt = true
		}
	}},
	{name: "47l", str: "\x1b[?47l", model: func(m *penModel) {
		if m.onAlt {
			m.pri.pen, m.pri.link = m.alt.pen, m.alt.link // carry back
			m.onAlt = false
		}
	}},
	{name: "1049h", str: "\x1b[?1049h", model: func(m *penModel) {
		if !m.onAlt {
			m.alt = penBank{}                                       // alt zeroed
			m.pri.savedPen, m.pri.savedLink = m.pri.pen, m.pri.link // implied DECSC
			m.onAlt = true
		}
	}},
	{name: "1049l", str: "\x1b[?1049l", model: func(m *penModel) {
		if m.onAlt {
			m.onAlt = false // leaving: the primary bank rode untouched
		}
	}},
	{name: "link-a", str: "\x1b]8;;" + penLinkA + "\x07", model: func(m *penModel) { m.bank().link = penLinkA }},
	{name: "link-b", str: "\x1b]8;;" + penLinkB + "\x07", model: func(m *penModel) { m.bank().link = penLinkB }},
	{name: "setsize-grow", host: func(term *Crosswords) { term.SetSize(penGrownRows, penBaseCols) }},
	{name: "setsize-back", host: func(term *Crosswords) { term.SetSize(penBaseRows, penBaseCols) }},
}

// penBank is one grid's state: live pen/link plus the save slot.
type penBank struct {
	pen       grid.Style
	link      string
	savedPen  grid.Style
	savedLink string
}

// penModel is the spec mirror: two banks, the active one asserted per op.
type penModel struct {
	pri   penBank
	alt   penBank
	onAlt bool
}

func (m *penModel) bank() *penBank {
	if m.onAlt {
		return &m.alt
	}
	return &m.pri
}

// penTemplateLink reads a grid's cursor-template link content; "" = none.
func penTemplateLink(g *grid.Grid) string {
	if id := g.CursorTemplate().ExtrasID(); id != 0 {
		if ext := g.ExtrasContent(id); ext != nil && ext.Hyperlink != nil {
			return ext.Hyperlink.URI()
		}
	}
	return ""
}

// penExtrasTableLen counts extras slots; walk relies on table density.
func penExtrasTableLen(g *grid.Grid) int {
	n := 0
	for n < 64 && g.ExtrasContent(uint32(n+1)) != nil {
		n++
	}
	return n
}

// bankKey canonicalizes a bank for the digest.
func bankKey(b penBank) string {
	return fmt.Sprintf("%+v|%s|%+v|%s", b.pen, b.link, b.savedPen, b.savedLink)
}

// penGridDigest hashes grid pen/template/saved state, cells, tables.
func penGridDigest(g *grid.Grid) string {
	out := fmt.Sprintf("pen=%+v tmpl=%v/%s saved=%v pos=%v wrap=%v|",
		g.PenStyle(), uint64(*g.CursorTemplate()), penTemplateLink(g),
		uint64(*g.SavedCursorTemplate()), g.CursorPos(), g.CursorShouldWrap())
	for l := 0; l < g.ScreenLines(); l++ {
		row := g.Raw().Row(grid.Line(l))
		for col := 0; col < g.Columns() && col < len(row.Inner); col++ {
			const nib = "0123456789abcdef"
			c := uint64(row.Inner[col])
			out += string([]byte{nib[c>>60&0xf], nib[c>>56&0xf], nib[c>>4&0xf], nib[c&0xf]})
		}
		out += ";"
	}
	out += "|s="
	for i := 1; i < g.StyleTableLen()+1; i++ {
		out += fmt.Sprintf("%+v;", g.StyleContent(uint32(i)))
	}
	out += "|e="
	for i := 1; i < penExtrasTableLen(g)+1; i++ {
		if ext := g.ExtrasContent(uint32(i)); ext != nil {
			if ext.Hyperlink != nil {
				out += ext.Hyperlink.URI()
			}
			for _, z := range ext.Zerowidth {
				out += fmt.Sprintf("z%U", z)
			}
		}
		out += ";"
	}
	return out
}

// penDigest folds real state AND model banks; real alone could over-prune.
func penDigest(term *Crosswords, m *penModel) string {
	return fmt.Sprintf("m=%x off=%d A=%s B=%s pri=%s alt=%s onAlt=%v",
		uint32(term.mode), term.grid.DisplayOffset(),
		penGridDigest(term.grid), penGridDigest(term.inactiveGrid),
		bankKey(m.pri), bankKey(m.alt), m.onAlt)
}

// penAssertNode: P_pen at probe cell; violations return error not FailNow.
func penAssertNode(term *Crosswords, m *penModel, path string) error {
	b := m.bank()
	if got := term.grid.PenStyle(); got != b.pen {
		return fmt.Errorf("pen value diverged after %s: got %+v want %+v", path, got, b.pen)
	}
	cell := term.grid.Cell(grid.NewPos(grid.Line(penProbeRow), grid.Column(penProbeCol)))
	if got := term.grid.StyleContent(cell.StyleID()); got != b.pen {
		return fmt.Errorf("P_pen: probe print after %s carried %+v, want %+v", path, got, b.pen)
	}
	var uri string
	if ext := term.grid.ExtrasContent(cell.ExtrasID()); ext != nil && ext.Hyperlink != nil {
		uri = ext.Hyperlink.URI()
	}
	if uri != b.link {
		return fmt.Errorf("P_pen link: probe print after %s resolved %q, want %q", path, uri, b.link)
	}
	return nil
}

// penAuxFillCheck replays pen/link on a resized aux terminal (F3's seam).
func penAuxFillCheck(b penBank, path string) error {
	aux := newTerm(penBaseRows, penBaseCols, penBaseScrollback)
	// Synthesize the pen part-wise from these SGRs.
	feed(aux, "\x1b[m")
	if b.pen.FG == penRedStyle.FG {
		feed(aux, "\x1b[31m")
	}
	if b.pen.BG == penBoldBGStyle.BG && !b.pen.BG.IsDefault() {
		feed(aux, "\x1b[48;2;3;4;5m")
	}
	if b.pen.Flags&grid.FlagBold != 0 {
		feed(aux, "\x1b[1m")
	}
	switch b.link {
	case penLinkA:
		feed(aux, "\x1b]8;;"+penLinkA+"\x07")
	case penLinkB:
		feed(aux, "\x1b]8;;"+penLinkB+"\x07")
	case "":
		feed(aux, "\x1b]8;;\x07") // close: leave the template linkless
	}
	aux.SetSize(penGrownRows, penBaseCols)
	feed(aux, penProbeHome)
	feed(aux, penProbeChar)
	cell := aux.grid.Cell(grid.NewPos(grid.Line(penProbeRow), grid.Column(penProbeCol)))
	if got := aux.grid.StyleContent(cell.StyleID()); got != b.pen {
		return fmt.Errorf("P_fill: pending pen %+v materialized %+v after the resize at %s", b.pen, got, path)
	}
	var uri string
	if ext := aux.grid.ExtrasContent(cell.ExtrasID()); ext != nil && ext.Hyperlink != nil {
		uri = ext.Hyperlink.URI()
	}
	if uri != b.link {
		return fmt.Errorf("P_fill link: probe print after resize resolved %q, want %q at %s", uri, b.link, path)
	}
	for l := range penGrownRows {
		for col := range penBaseCols {
			if l == penProbeRow && col == penProbeCol {
				continue
			}
			c := aux.grid.Cell(grid.NewPos(grid.Line(l), grid.Column(col)))
			if !c.IsEmpty() {
				return fmt.Errorf("P_fill: resize fill carried content at row %d col %d: %q (F3 pollution) at %s", l, col, c.Char(), path)
			}
		}
	}
	return nil
}

// penStats accumulates one worker's counters and its first violation.
type penStats struct {
	states, pruned, asserted, auxFills int
	failure                            string
	elapsed                            time.Duration
}

// penApplyProbe performs the deterministic probe print (home + one char).
func penApplyProbe(term *Crosswords) {
	feed(term, penProbeHome)
	feed(term, penProbeChar)
}

// penReplay rebuilds terminal+model; ops, probes in timeline order.
func penReplay(path []penOp) (*Crosswords, penModel) {
	term := newTerm(penBaseRows, penBaseCols, penBaseScrollback)
	m := penModel{}
	for _, op := range path {
		if op.host != nil {
			op.host(term)
		} else {
			feed(term, op.str)
		}
		if op.model != nil {
			op.model(&m)
		}
		penApplyProbe(term)
	}
	return term, m
}

func pathKey(path []penOp) string {
	out := ""
	for _, op := range path {
		out += op.name + " "
	}
	return out
}

// penWalk: op sequences with digest pruning; seen-set key (state, depth).
func penWalk(t *testing.T, depth int) penStats {
	t.Helper()
	start := time.Now()
	workers := max(min(runtime.GOMAXPROCS(0), len(penOps)), 1)
	stats := make([]penStats, workers)
	seen := make(map[string]bool)
	var mu sync.Mutex

	var visit func(path []penOp, depthLeft int, out *penStats)
	visit = func(path []penOp, depthLeft int, out *penStats) {
		if depthLeft == 0 {
			return
		}
		for _, op := range penOps {
			if out.failure != "" {
				return // this worker stops recursing after its first violation
			}
			child := append(append(make([]penOp, 0, len(path)+1), path...), op)
			term, m := penReplay(child)
			key := pathKey(child)
			if err := penAssertNode(term, &m, key); err != nil {
				out.failure = err.Error()
				return
			}
			out.asserted++
			if op.name == "setsize-grow" {
				if err := penAuxFillCheck(*m.bank(), key); err != nil {
					out.failure = err.Error()
					return
				}
				out.auxFills++
			}
			d := penDigest(term, &m) + fmt.Sprintf("|d%d", depthLeft)
			if penClaim(d, seen, &mu) {
				out.states++
				visit(child, depthLeft-1, out)
			} else {
				out.pruned++
			}
		}
	}

	if workers == 1 {
		visit(nil, depth, &stats[0])
	} else {
		// Balanced first-op chunks: slot takes contiguous top-level branch run.
		var wg sync.WaitGroup
		for slot := range workers {
			branch := penOps[slot*len(penOps)/workers : (slot+1)*len(penOps)/workers]
			wg.Add(1)
			go func(branch []penOp, slot int) {
				defer wg.Done()
				for _, op := range branch {
					visit([]penOp{op}, depth-1, &stats[slot])
				}
			}(branch, slot)
		}
		wg.Wait()
	}

	var joined penStats
	for _, st := range stats {
		joined.states += st.states
		joined.pruned += st.pruned
		joined.asserted += st.asserted
		joined.auxFills += st.auxFills
		if joined.failure == "" {
			joined.failure = st.failure
		}
	}
	if joined.failure != "" {
		t.Fatal(joined.failure)
	}
	joined.elapsed = time.Since(start)
	return joined
}

// penClaim claims one (digest, depth) state in the shared pruning set.
func penClaim(d string, seen map[string]bool, mu *sync.Mutex) bool {
	mu.Lock()
	defer mu.Unlock()
	if seen[d] {
		return false
	}
	seen[d] = true
	return true
}

// TestVerifyPenModel is the full model; depth 4 = bound, not cutoff.
func TestVerifyPenModel(t *testing.T) {
	if testing.Short() {
		t.Skip("full depth-4 pen model is the vt-verify tier; -short runs TestVerifyPenModelShort")
	}
	stats := penWalk(t, 4)
	t.Logf("pen model: depth=4 states=%d pruned=%d asserted=%d auxFills=%d in %s",
		stats.states, stats.pruned, stats.asserted, stats.auxFills, stats.elapsed.Round(time.Millisecond))
}

// TestVerifyPenModelShort: -short tier, depth 2 (324 seqs), same asserts.
func TestVerifyPenModelShort(t *testing.T) {
	if !testing.Short() {
		t.Skip("short tier is a -short-only tier")
	}
	stats := penWalk(t, 2)
	t.Logf("pen model (short): depth=2 states=%d pruned=%d asserted=%d auxFills=%d in %s",
		stats.states, stats.pruned, stats.asserted, stats.auxFills, stats.elapsed.Round(time.Millisecond))
}
