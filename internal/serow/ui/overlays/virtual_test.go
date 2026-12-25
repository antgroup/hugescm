package overlays

import (
	"fmt"
	"testing"

	"github.com/antgroup/hugescm/internal/serow/tokens"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// testChrome fills the tokens the flat overlay lists touch.
func testChrome() Chrome {
	return Chrome{
		Theme: tokens.Theme{
			Surface: s.Hex("#FFFFFF"), Sunken: s.Hex("#EEF2F6"), Sunken2: s.Hex("#E5EBF1"),
			CodeBg: s.Hex("#F6F8FA"), BlockEdge: s.Hex("#D5DCE4"),
			Ink: s.Hex("#1A2028"), Muted: s.Hex("#5C6876"), Faint: s.Hex("#66717E"),
			Accent: s.Hex("#0E7F8E"), AccentText: s.Hex("#0B6B77"), AccentBorder: s.Hex("#0E7F8E"),
			OnAccent: s.Hex("#FFFFFF"), Success: s.Hex("#1F8A4C"), Deletion: s.Hex("#D33A3A"),
			DeleText: s.Hex("#C0392B"), Hairline: s.Hex("#D5DCE4"), HairlineStrong: s.Hex("#AEB9C6"),
		},
		Metrics: tokens.Metrics{
			BodySize: 13, BodyLine: 18, MonoSize: 12, MonoLine: 16, TitleSize: 16,
			CapsSize: 11, CapsLine: 14, FloatCaps: 11, FloatRowH: 32,
			Icon: 16, HeadBtn: 24, HairlineW: 1,
			RadiusS: 4, SheetRadius: 8, FloatRadius: 10, StatusRadius: 6,
			ControlRadius: 6, InputH: 32, Check: 16,
			Gap: 8, Small: 4, Mid: 8, XS: 4, Pad: 12,
		},
		Scrim: s.RGBA(0, 0, 0, 0.4),
	}
}

// TestSearchVirtualizesLongResultList pins the search results on mygo's
// virtual list: only the rows in view are made, a pick change scrolls
// its row into view, and clicks still pick the row clicked.
func TestSearchVirtualizesLongResultList(t *testing.T) {
	rows := make([]SearchRow, 200)
	for i := range rows {
		rows[i] = SearchRow{
			Path: fmt.Sprintf("dir/file%03d.go", i), Line: i, Col: 0,
			Text: fmt.Sprintf("match line %d", i), Location: fmt.Sprintf("dir/file%03d.go:%d", i, i+1),
		}
	}
	open := ui.NewSignal(true)
	query := ui.NewSignal("needle")
	sel := ui.NewSignal(0)
	revealed := ui.NewSignal(-1)
	scroll := ui.NewScrollState()
	picked := -1
	host := SearchHost{
		Open: open, Query: query, Sel: sel, Revealed: revealed, Scroll: scroll,
		ReplaceText: ui.NewSignal(""), Include: ui.NewSignal(""), Exclude: ui.NewSignal(""),
		Ver:       ui.NewSignal[uint64](0),
		MatchCase: func() bool { return false }, WholeWord: func() bool { return false }, Regex: func() bool { return false },
		Rows:     func() []SearchRow { return rows },
		Capped:   func() bool { return false },
		Overflow: func() bool { return false },
		Note:     func() string { return "" },
		Hint:     func() string { return "" },
		Summary:  func() string { return "200 matches in 200 files" },
		History:  func() []string { return nil },
		Cap:      200,
		Run:      func(string) {}, FlipCase: func() {}, FlipWord: func() {}, FlipRegex: func() {},
		Pick:       func(row SearchRow) { picked = row.Line },
		ReplaceOne: func(SearchRow) {}, PlanStart: func() {},
		OverlayKey: func(ui.Element) bool { return false },
		Close:      func() {}, AfterClose: func() {}, Invalidate: func() {},
	}
	tr := ui.NewTester(func() {
		Search(testChrome(), host, ui.Rect{X: 20, Y: 20, W: 300, H: 28})
	}, 800, 600)
	tr.Frame()
	tr.Frame()
	if !tr.HasText("match line 0") {
		t.Fatalf("the first result is not shown: %v", tr.Texts())
	}
	if tr.HasText("match line 199") {
		t.Fatalf("the last result mounted though the viewport shows only %d rows", CommandCenterRows)
	}
	tr.Key(0, ui.KeyDown)
	if sel.Peek() != 1 {
		t.Fatalf("Down moved the pick to %d, want 1", sel.Peek())
	}
	tr.Key(0, ui.KeyEnter)
	if picked != 1 {
		t.Fatalf("Enter picked line %d, want 1", picked)
	}
	picked = -1
	if err := tr.Click("Match dir/file002.go:3"); err != nil {
		t.Fatalf("click a result: %v", err)
	}
	if picked != 2 {
		t.Fatalf("picked line = %d, want 2", picked)
	}
	// A pick change reveals its row even when it is far outside the view.
	sel.Set(150)
	tr.Frame()
	tr.Frame()
	if !tr.HasText("match line 150") {
		t.Fatalf("the picked row was not revealed: %v", tr.Texts())
	}
	if tr.HasText("match line 0") {
		t.Fatalf("the first row stayed mounted after scrolling to 150")
	}
	if u := tr.Untracked(); len(u) > 0 {
		t.Errorf("the search list reads signals outside a binding: %v", u)
	}
}

// TestSymbolsVirtualizesLongList pins the Go to Symbol list on the
// virtual list: only the rows in view are made and a pick change
// reveals its row.
func TestSymbolsVirtualizesLongList(t *testing.T) {
	rows := make([]SymbolRow, 200)
	for i := range rows {
		rows[i] = SymbolRow{Name: fmt.Sprintf("Sym%03d", i), Kind: "func", Line: i, Path: "a.go"}
	}
	open := ui.NewSignal(true)
	query := ui.NewSignal("")
	sel := ui.NewSignal(0)
	revealed := ui.NewSignal(-1)
	scroll := ui.NewScrollState()
	pickedName := ""
	host := SymbolHost{
		Open: open, Query: query, Sel: sel, Revealed: revealed, Scroll: scroll,
		Ver:         ui.NewSignal[uint64](0),
		Rows:        func() []SymbolRow { return rows },
		Title:       func() string { return "Symbols" },
		Placeholder: func() string { return "Filter symbols" },
		NoMatch:     func() string { return "No symbols match" },
		ShowMeta:    func() bool { return false },
		Note:        func() string { return "" },
		Hint:        func() string { return "" },
		Capped:      func() bool { return false },
		Cap:         200,
		OverlayKey:  func(ui.Element) bool { return false },
		Close:       func() {},
		RunQuery:    func(string) {},
		Pick:        func(row SymbolRow) { pickedName = row.Name },
		AfterClose:  func() {},
		Invalidate:  func() {},
	}
	tr := ui.NewTester(func() {
		Symbols(testChrome(), host, ui.Rect{X: 20, Y: 20, W: 300, H: 28})
	}, 800, 600)
	tr.Frame()
	tr.Frame()
	if !tr.HasText("Sym000") {
		t.Fatalf("the first symbol is not shown: %v", tr.Texts())
	}
	if tr.HasText("Sym199") {
		t.Fatalf("the last symbol mounted though the viewport shows only %d rows", CommandCenterRows)
	}
	if err := tr.Click("Symbol Sym002"); err != nil {
		t.Fatalf("click a symbol: %v", err)
	}
	if pickedName != "Sym002" {
		t.Fatalf("picked symbol = %q, want Sym002", pickedName)
	}
	sel.Set(180)
	tr.Frame()
	tr.Frame()
	if !tr.HasText("Sym180") {
		t.Fatalf("the picked symbol was not revealed: %v", tr.Texts())
	}
	if tr.HasText("Sym000") {
		t.Fatalf("the first symbol stayed mounted after scrolling to 180")
	}
	if u := tr.Untracked(); len(u) > 0 {
		t.Errorf("the symbol list reads signals outside a binding: %v", u)
	}
}

// TestCodeActionsVirtualizesLongList pins the code-action list on the
// virtual list: a long menu mounts only its visible rows and pick
// changes reveal their row.
func TestCodeActionsVirtualizesLongList(t *testing.T) {
	rows := make([]string, 40)
	for i := range rows {
		rows[i] = fmt.Sprintf("Action %02d", i)
	}
	open := ui.NewSignal(true)
	query := ui.NewSignal("")
	sel := ui.NewSignal(0)
	revealed := ui.NewSignal(-1)
	scroll := ui.NewScrollState()
	picked := -1
	host := CodeActionsHost{
		Open: open, Query: query, Sel: sel, Revealed: revealed, Scroll: scroll,
		Rows:       func() []string { return rows },
		Pick:       func(index int) { picked = index },
		Invalidate: func() {},
	}
	tr := ui.NewTester(func() {
		CodeActions(testChrome(), host, ui.Rect{X: 20, Y: 20, W: 200, H: 28})
	}, 800, 600)
	tr.Frame()
	tr.Frame()
	if !tr.HasText("Action 00") {
		t.Fatalf("the first action is not shown: %v", tr.Texts())
	}
	if tr.HasText("Action 39") {
		t.Fatalf("the last action mounted though the viewport shows only %d rows", codeActionRows)
	}
	sel.Set(30)
	tr.Frame()
	tr.Frame()
	if !tr.HasText("Action 30") {
		t.Fatalf("the picked action was not revealed: %v", tr.Texts())
	}
	if tr.HasText("Action 00") {
		t.Fatalf("the first action stayed mounted after scrolling to 30")
	}
	if err := tr.Click("Action 30"); err != nil {
		t.Fatalf("click an action: %v", err)
	}
	if picked != 30 {
		t.Fatalf("picked action = %d, want 30", picked)
	}
	if open.Peek() {
		t.Fatal("clicking an action left the menu open")
	}
	if u := tr.Untracked(); len(u) > 0 {
		t.Errorf("the code-action list reads signals outside a binding: %v", u)
	}
}

// TestSearchResultsKeepManualScrollAcrossRebuildAndResetOnQuery pins the
// reveal contract: a version bump (a note or replace count landing) keeps
// the user's scroll, while a query change (Revealed reset) returns to the
// top match.
func TestSearchResultsKeepManualScrollAcrossRebuildAndResetOnQuery(t *testing.T) {
	rows := make([]SearchRow, 60)
	for i := range rows {
		rows[i] = SearchRow{
			Path: fmt.Sprintf("dir/file%03d.go", i), Line: i,
			Text: fmt.Sprintf("match line %d", i), Location: fmt.Sprintf("file%03d.go:%d", i, i+1),
		}
	}
	query := ui.NewSignal("needle")
	sel := ui.NewSignal(0)
	revealed := ui.NewSignal(-1)
	ver := ui.NewSignal[uint64](0)
	scroll := ui.NewScrollState()
	host := SearchHost{
		Open: ui.NewSignal(true), Query: query, Sel: sel, Revealed: revealed, Scroll: scroll,
		ReplaceText: ui.NewSignal(""), Include: ui.NewSignal(""), Exclude: ui.NewSignal(""),
		Ver:       ver,
		MatchCase: func() bool { return false }, WholeWord: func() bool { return false }, Regex: func() bool { return false },
		Rows: func() []SearchRow { return rows }, Capped: func() bool { return false }, Overflow: func() bool { return false },
		Note: func() string { return "" }, Hint: func() string { return "" }, Summary: func() string { return "60 matches" },
		History: func() []string { return nil }, Cap: 200,
		Run: func(string) {}, FlipCase: func() {}, FlipWord: func() {}, FlipRegex: func() {},
		Pick: func(SearchRow) {}, ReplaceOne: func(SearchRow) {}, PlanStart: func() {},
		OverlayKey: func(ui.Element) bool { return false }, Close: func() {}, AfterClose: func() {}, Invalidate: func() {},
	}
	tr := ui.NewTester(func() {
		Search(testChrome(), host, ui.Rect{X: 20, Y: 20, W: 300, H: 28})
	}, 800, 600)
	tr.Frame()
	tr.Frame()
	r, ok := tr.Find("Search results")
	if !ok {
		t.Fatal("no search results list")
	}
	tr.Scroll(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0, 200)
	tr.Frame()
	tr.Frame()
	if !tr.HasText("match line 15") {
		t.Fatalf("the wheel did not scroll the list: %v", tr.Texts())
	}
	ver.Set(1)
	tr.Frame()
	tr.Frame()
	if tr.HasText("match line 0") || !tr.HasText("match line 15") {
		t.Fatalf("a version bump hijacked the manual scroll: %v", tr.Texts())
	}
	revealed.Set(-1)
	query.Set("another")
	ver.Set(2)
	tr.Frame()
	tr.Frame()
	if !tr.HasText("match line 0") || tr.HasText("match line 15") {
		t.Fatalf("a query change kept the old scroll offset: %v", tr.Texts())
	}
	if u := tr.Untracked(); len(u) > 0 {
		t.Errorf("the search list reads signals outside a binding: %v", u)
	}
}
