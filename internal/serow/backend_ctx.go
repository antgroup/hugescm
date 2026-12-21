package serow

// backend_ctx.go keeps the tab's call deadlines and error banner in
// the app package; the backend package owns the verbs themselves.

import (
	"context"
	"errors"
	"time"
)

// Backend call deadlines: one read, one write verb, one network verb
// (fetch, gc, diagnostics). Each call derives its own from the tab's
// lifetime context, so a hung repository cannot pin a loader forever.
const (
	repoReadTimeout   = 15 * time.Second
	repoWriteTimeout  = 60 * time.Second
	repoCommitTimeout = 5 * time.Minute // hooks or signing can outlast a plain write
	repoNetTimeout    = 2 * time.Minute
)

// baseCtx is the tab's lifetime context; a bare tab (tests build them
// without one) falls back to Background.
func (t *workspaceTab) baseCtx() context.Context {
	if t.ctx != nil {
		return t.ctx
	}
	return context.Background()
}

func (t *workspaceTab) readCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(t.baseCtx(), repoReadTimeout)
}

func (t *workspaceTab) writeCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(t.baseCtx(), repoWriteTimeout)
}

func (t *workspaceTab) commitCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(t.baseCtx(), repoCommitTimeout)
}

func (t *workspaceTab) netCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(t.baseCtx(), repoNetTimeout)
}

// repoErr reports a backend failure as the tab's banner, except a
// canceled call: a tab that left the set (or a request superseded by
// its own context) is not an error to show.
func (t *workspaceTab) repoErr(op string, err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	t.setErr("%s: %v", op, err)
}
