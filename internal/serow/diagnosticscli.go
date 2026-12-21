package serow

// diagnosticscli.go is the diagnostics form's text face: --diagnostics --json prints the
// same report the window shows, so a CLI caller without a display still
// gets the evidence.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/antgroup/hugescm/internal/serow/git"
)

// writeDiagnosticsJSON opens dir's repository and encodes the read-only report.
// The JSON form never writes the session or the worktree.
func writeDiagnosticsJSON(dir string, w io.Writer) error {
	b, err := git.OpenBackend(dir)
	if err != nil {
		return err
	}
	defer closeBackend(b)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	rep, err := b.Diagnostics(ctx)
	if err != nil {
		return fmt.Errorf("diagnostics: %w", err)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}
