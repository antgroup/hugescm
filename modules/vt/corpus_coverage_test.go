package vt

// corpus_coverage_test.go — the feature-family ledger: every protocol family
// names its evidence (a committed corpus vector and/or the unit test that pins
// it), so a new family cannot land without one and a fixture cannot go orphaned.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// corpusCoverageEntry is one advertised family and where its behavior is pinned.
type corpusCoverageEntry struct {
	family string
	corpus []string // paths under testdata/corpus
	tests  []string // test files under modules/vt
}

var corpusCoverage = []corpusCoverageEntry{
	{"parser.plain", []string{"parser-initial/01-plain-text"}, nil},
	{"parser.controls", []string{"parser-initial/04-c0-controls"}, nil},
	{"parser.escape-csi", []string{"parser-initial/09-csi-cursor-move"}, nil},
	{"osc.52", []string{"osc-initial/01-osc52-clip-set-bel"}, nil},
	{"osc.133", []string{"osc-initial/08-osc133-prompt-start"}, nil},
	{"osc.5522", []string{"osc-initial/16-osc5522-clip"}, nil},
	{"osc.7501", []string{"feature-initial/01-osc7501-status.vt"}, []string{"crosswords/program_status_test.go"}},
	{"osc.7577", nil, []string{"crosswords/program_resume_test.go"}},
	{"osc.9-4", []string{"feature-initial/02-osc9-4-progress.vt"}, []string{"actions_test.go"}},
	{"osc.8", []string{"feature-initial/03-osc8-hyperlink.vt"}, []string{"crosswords/osc_test.go"}},
	{"osc.1337", []string{"feature-initial/09-iterm2-image.vt"}, []string{"crosswords/iterm2_osc_test.go"}},
	{"graphics.kitty", []string{"feature-initial/07-kitty-graphics.vt"}, []string{"crosswords/kitty_placement_test.go"}},
	{"graphics.sixel", []string{"feature-initial/08-sixel.vt"}, []string{"sixel_seam_test.go"}},
	{"modes.sync-2026", []string{"feature-initial/04-sync-output-2026.vt"}, []string{"corpus_e2e_test.go"}},
	{"modes.kitty-keyboard", []string{"feature-initial/05-kitty-keyboard.vt"}, []string{"keyboard_mode_test.go"}},
	{"modes.mouse", []string{"feature-initial/06-mouse-focus-paste.vt"}, []string{"crosswords/mouse_protocol_test.go"}},
	{"modes.focus-paste", []string{"feature-initial/06-mouse-focus-paste.vt"}, []string{"crosswords/xtshiftescape_test.go"}},
	{"unicode.grapheme", []string{"feature-initial/10-unicode-grapheme.vt"}, []string{"crosswords/grapheme_parity_test.go"}},
	{"unicode.emoji-presentation", []string{"grapheme-initial/01-vs15-narrow.vt", "grapheme-initial/02-vs16-widen.vt", "grapheme-initial/03-invalid-vs15.vt", "grapheme-initial/04-emoji-presentation.vt"}, []string{"crosswords/grapheme_width_ghostty_test.go"}},
	{"unicode.indic-hangul", []string{"grapheme-initial/08-devanagari-conjunct.vt", "grapheme-initial/09-hangul-jamo.vt"}, []string{"crosswords/grapheme_width_ghostty_test.go"}},
	{"unicode.ri-zwj", []string{"grapheme-initial/10-ri-odd.vt", "grapheme-initial/11-zwj-extpict.vt"}, []string{"crosswords/grapheme_width_ghostty_test.go"}},
	{"unicode.lastcol-widen", []string{"grapheme-initial/12-lastcol-widen.vt", "grapheme-initial/13-vs16-lastcol.vt"}, []string{"crosswords/grapheme_width_ghostty_test.go"}},
	{"unicode.skin-tone", []string{"grapheme-initial/05-skin-tone.vt"}, []string{"crosswords/grapheme_width_ghostty_test.go"}},
	{"unicode.vs-pending-wrap", []string{"grapheme-initial/06-vs15-pending-wrap.vt"}, []string{"crosswords/grapheme_width_ghostty_test.go"}},
	{"osc8.altscreen", []string{"grapheme-initial/07-altscreen-link.vt"}, []string{"crosswords/altscreen_test.go"}},
	{"layout.scroll-region", []string{"feature-initial/11-scroll-region.vt"}, []string{"scroll_test.go"}},
	{"layout.alt-screen", []string{"feature-initial/12-alt-screen.vt"}, []string{"alt_exit_snapshot_test.go"}},
	{"charset.tabs", []string{"feature-initial/13-tab-charset.vt"}, nil},
	{"reflow.resize", nil, []string{"crosswords/resize_reflow_test.go", "resize_test.go"}},
	{"snapshot.binary", nil, []string{"state_snapshot_test.go", "state_snapshot_graphics_test.go"}},
	{"search.selection", nil, []string{"search_slice_test.go", "selection_test.go"}},
	{"capture.real-agent", []string{"capture-initial/agent-claude.vt"}, nil},
}

// TestCorpusFeatureCoverage pins the family ledger in both directions.
func TestCorpusFeatureCoverage(t *testing.T) {
	ledger := readCorpusLedger(t)
	families := map[string]bool{}
	covered := map[string]bool{}
	for _, e := range corpusCoverage {
		if e.family == "" {
			t.Fatal("coverage entry with an empty family")
		}
		if families[e.family] {
			t.Errorf("duplicate family %q", e.family)
		}
		families[e.family] = true
		if len(e.corpus)+len(e.tests) == 0 {
			t.Errorf("%s: no evidence (corpus vector or unit test)", e.family)
		}
		for _, rel := range e.corpus {
			path := filepath.Join(corpusDir, rel)
			info, err := os.Stat(path)
			if err != nil {
				t.Errorf("%s: corpus evidence %s: %v", e.family, rel, err)
				continue
			}
			if info.Size() == 0 {
				t.Errorf("%s: corpus evidence %s is empty", e.family, rel)
			}
			if _, ok := ledger[rel]; !ok {
				t.Errorf("%s: corpus evidence %s missing from %s (regenerate the ledger)", e.family, rel, corpusLedger)
			}
			covered[rel] = true
		}
		for _, rel := range e.tests {
			path := filepath.Join(rel)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Errorf("%s: test evidence %s: %v", e.family, rel, err)
				continue
			}
			if !strings.Contains(string(data), "func Test") {
				t.Errorf("%s: test evidence %s carries no Test function", e.family, rel)
			}
		}
	}

	root := filepath.Join(corpusDir, "feature-initial")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("read %s: %v", root, err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		rel := "feature-initial/" + e.Name()
		if !covered[rel] {
			t.Errorf("%s is an orphan fixture: name it in corpusCoverage with a family and a test", rel)
		}
	}
}
