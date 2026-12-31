package crosswords

import (
	"fmt"
	"testing"

	"github.com/antgroup/hugescm/modules/vt/grid"
)

// TestILDLInMarginsKeepSemanticPrompt mirrors ghostty's page-move cases: a partial slice move
// combines the destination and source row marks, so a prompt start survives the shift.
func TestILDLInMarginsKeepSemanticPrompt(t *testing.T) {
	cases := []struct {
		name            string
		seq, margins    string
		promptY, checkY int
	}{
		{"IL right margin", "\x1b[L", "\x1b[3;10s", 3, 3},
		{"IL left margin", "\x1b[L", "\x1b[1;8s", 2, 3},
		{"DL right margin", "\x1b[M", "\x1b[3;10s", 2, 2},
		{"DL left margin", "\x1b[M", "\x1b[1;8s", 3, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			term := newTerm(5, 10, 0)
			feed(term, fmt.Sprintf("\x1b[%d;1H\x1b]133;A\x07$ \x1b]133;C\x07", c.promptY+1))
			feed(term, "\x1b[?69h"+c.margins+"\x1b[3;3H"+c.seq)
			if got := term.grid.Row(grid.Line(c.checkY)).SemanticPrompt(); got != grid.SemanticPromptPrompt {
				t.Fatalf("row %d prompt=%v want prompt", c.checkY, got)
			}
		})
	}
}
