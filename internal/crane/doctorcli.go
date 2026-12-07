package crane

// doctorcli.go is the doctor form's text face: --doctor --json prints the
// same report the window shows, so a CLI caller without a display still
// gets the evidence.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/antgroup/hugescm/internal/crane/git"
)

// writeDoctorJSON opens dir's repository and encodes the read-only report.
// The JSON form never writes the session or the worktree.
func writeDoctorJSON(dir string, w io.Writer) error {
	b, err := git.OpenBackend(dir)
	if err != nil {
		return err
	}
	defer closeBackend(b)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	rep, err := b.Doctor(ctx)
	if err != nil {
		return fmt.Errorf("doctor: %w", err)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}
