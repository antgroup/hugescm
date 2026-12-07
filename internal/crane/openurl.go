package crane

// openurl.go is the one seam for user-clicked external links: terminal
// OSC 8 targets and markdown links both pass through it. Only web and
// mail schemes leave the process; file:// and custom schemes could launch
// local handlers (especially on Windows) and are dropped.

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// allowExternalURL reports whether a clicked link may be handed to the
// platform. The toolkit's policy allows only http/https/mailto and
// refuses control characters and backslashes; trimming keeps a link
// copied with surrounding whitespace usable.
func allowExternalURL(raw string) bool {
	return ui.SafeToOpen(strings.TrimSpace(raw))
}

// openExternalURL forwards an allowed link to the frame's captured
// platform open. The terminal view and the markdown reader share it, so
// the policy cannot drift between them.
func (a *App) openExternalURL(raw string) {
	if !allowExternalURL(raw) {
		return
	}
	a.svcMu.Lock()
	f := a.svc.openURL
	a.svcMu.Unlock()
	if f != nil {
		f(raw)
	}
}
