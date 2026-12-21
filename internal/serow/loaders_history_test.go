package serow

// loaders_history_test.go pins the History pager: one page at a time,
// Skip counts search matches, and a short page ends the walk.

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/antgroup/hugescm/internal/serow/git"
)

// pagedHistoryBackend serves Commits from a fixed row set, honoring the
// query the way both real backends do.
type pagedHistoryBackend struct {
	git.RepoBackend
	rows []git.CommitRow
}

func (b *pagedHistoryBackend) Commits(ctx context.Context, q git.CommitQuery) ([]git.CommitRow, error) {
	needle := strings.ToLower(strings.TrimSpace(q.Text))
	skip := max(q.Skip, 0)
	var out []git.CommitRow
	for _, row := range b.rows {
		if !strings.Contains(strings.ToLower(row.Message), needle) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		out = append(out, row)
		if len(out) >= q.Limit {
			break
		}
	}
	return out, nil
}

func (b *pagedHistoryBackend) Branch(ctx context.Context) (string, error) { return "main", nil }

func (b *pagedHistoryBackend) RefDecorations(ctx context.Context) (map[string][]git.Ref, error) {
	return nil, nil
}

func TestHistoryPagesAndSearches(t *testing.T) {
	rows := make([]git.CommitRow, 450)
	for i := range rows {
		n := len(rows) - 1 - i // newest first, as the backends answer
		rows[i] = git.CommitRow{
			Hash:    fmt.Sprintf("%040d", n),
			Message: fmt.Sprintf("commit %03d", n),
			When:    time.Unix(int64(n), 0),
		}
	}
	tab := &workspaceTab{app: &App{Host: newHost()}, backend: &pagedHistoryBackend{rows: rows}}
	tab.ctx, tab.cancel = context.WithCancel(context.Background())
	t.Cleanup(tab.cancel)

	tab.reloadHistory("")
	if got := len(tab.graphData.c); got != historyPageSize {
		t.Fatalf("first page = %d rows, want %d", got, historyPageSize)
	}
	if busy, end := tab.historyPageNow(); busy || end {
		t.Fatalf("first page ledger = busy %v, end %v", busy, end)
	}

	tab.loadHistoryPage()
	if got := len(tab.graphData.c); got != 2*historyPageSize {
		t.Fatalf("second page = %d rows, want %d", got, 2*historyPageSize)
	}
	tab.loadHistoryPage()
	if got := len(tab.graphData.c); got != len(rows) {
		t.Fatalf("last page = %d rows, want %d", got, len(rows))
	}
	if _, end := tab.historyPageNow(); !end {
		t.Error("a short page did not end the walk")
	}
	// A page past the end is a no-op.
	tab.loadHistoryPage()
	if got := len(tab.graphData.c); got != len(rows) {
		t.Errorf("paging past the end changed the rows to %d", got)
	}

	// A search replaces the rows and pages through its matches.
	tab.reloadHistory("commit 04")
	if got := len(tab.graphData.c); got != 10 {
		t.Fatalf("search rows = %d, want 10", got)
	}
	if tab.historyQuery != "commit 04" {
		t.Errorf("query = %q", tab.historyQuery)
	}
	if _, end := tab.historyPageNow(); !end {
		t.Error("a search ended with rows but no end mark")
	}
	if got := tab.graphData.c[0].Message; got != "commit 049" {
		t.Errorf("first match = %q", got)
	}
	// The tip stays HEAD's commit, not the search's first match.
	if tip, ok := tab.tipRow(); !ok || tip.Message != "commit 449" {
		t.Errorf("tip under search = %+v, ok %v", tip.Message, ok)
	}
	// The empty pick is the auto-repose, so the detail card keeps the
	// tip rather than showing the first match.
	if cm, ok := tab.commitByHash(""); !ok || cm.Message != "commit 449" {
		t.Errorf("auto-reposed commit = %+v, ok %v", cm.Message, ok)
	}

	// No match lands an empty, finished walk.
	tab.reloadHistory("no such message")
	if got := len(tab.graphData.c); got != 0 {
		t.Errorf("no-match rows = %d", got)
	}
	if !tab.historyLoaded {
		// loaded stays true so the face shows "No commits match", not
		// "Loading history…".
		t.Error("an empty search did not land loaded")
	}
	if tab.historyFailed {
		t.Error("an empty search was marked failed")
	}
}
