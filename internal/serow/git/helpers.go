package git

// helpers.go carries the small adapters the backends need.

import (
	"bytes"

	"github.com/antgroup/hugescm/modules/zeta/reflog"
)

type nopCloser struct{ w *bytes.Buffer }

func (nopCloser) Close() error                  { return nil }
func (n nopCloser) Write(p []byte) (int, error) { return n.w.Write(p) }

func stashRowsFromReflog(rl *reflog.Reflog) []StashRow {
	if rl == nil {
		return nil
	}
	rows := make([]StashRow, 0, len(rl.Entries))
	for i, e := range rl.Entries {
		rows = append(rows, StashRow{
			Index:   i,
			HashHex: e.N.String(),
			Message: e.Message,
			Author:  e.Committer.Name,
			When:    e.Committer.When,
		})
	}
	return rows
}
