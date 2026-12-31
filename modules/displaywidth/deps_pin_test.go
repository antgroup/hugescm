package displaywidth

// deps_pin_test.go — displaywidth rides in the modules/vt copy-out set (README §Copying); its one sanctioned internal dep is modules/graphemes, everything else stdlib.

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
)

// TestDisplaywidthClosureInCopyOutSet — the closure must be stdlib + modules/graphemes plus the package itself; fails loud when the go tool is absent.
func TestDisplaywidthClosureInCopyOutSet(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		ee := &exec.ExitError{}
		if errors.As(err, &ee) {
			t.Fatalf("go list -deps .: %v\n%s", err, ee.Stderr)
		}
		t.Skipf("go tool unavailable (%v) — the closure pin needs it (repo gate ships it)", err)
	}
	deps := strings.Fields(string(out))
	if len(deps) == 0 {
		t.Fatal("go list -deps . answered no packages — cannot vouch for the closure")
	}
	const (
		self  = "github.com/antgroup/hugescm/modules/displaywidth"
		uax29 = "github.com/antgroup/hugescm/modules/graphemes"
	)
	seenSelf := false
	for _, d := range deps {
		if !strings.HasPrefix(d, "github.com/antgroup/hugescm/") {
			continue
		}
		if d == self || d == uax29 {
			seenSelf = seenSelf || d == self
			continue
		}
		t.Fatalf("displaywidth carries an unlisted module dep: %s (via go list -deps, %d packages total)", d, len(deps))
	}
	if !seenSelf {
		t.Fatal("modules/displaywidth absent from its own closure — the go list call is mis-aimed")
	}
}
