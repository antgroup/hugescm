package editor

import (
	"testing"

	"github.com/antgroup/hugescm/internal/crane/tokens"
	"github.com/egoist/mygo/ui"
)

// runeMeasurer widens each rune by a fixed step, for width tests.
type runeMeasurer float32

func (m runeMeasurer) MeasureText(_ float32, spans ...ui.Span) (float32, float32) {
	w := float32(0)
	for _, sp := range spans {
		w += float32(len([]rune(sp.Text))) * float32(m)
	}
	return w, 0
}

// TestTabChipsMeasureTheirLabels pins the chip's natural width: the file
// strip follows the name, as the workbench's tabs do, and the ceiling
// still fits the label.
func TestTabChipsMeasureTheirLabels(t *testing.T) {
	sz := tokens.Metrics{TabMin: 100, TabMax: 200, TabText: 11, TabCloseHit: 16, Small: 4, XS: 4}
	short, shortFitted := tabWidth(runeMeasurer(7), "a.md", sz)
	long, longFitted := tabWidth(runeMeasurer(7), "a-very-long-markdown-file-name.md", sz)
	if short < sz.TabMin || short > sz.TabMax || long > sz.TabMax {
		t.Errorf("chip widths = %.1f / %.1f, want within [%.0f, %.0f]",
			short, long, sz.TabMin, sz.TabMax)
	}
	if short >= long {
		t.Errorf("chip widths did not follow the labels: %.1f vs %.1f", short, long)
	}
	if shortFitted != "a.md" || longFitted == "" {
		t.Errorf("fitted labels = %q / %q, want the short as is and the long clipped",
			shortFitted, longFitted)
	}
}
