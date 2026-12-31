package graphemes

// deps_pin_test.go — modules/graphemes rides in the modules/vt copy-out set (README §Copying) and must stay a stdlib-only leaf for that to hold.

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
)

// TestGraphemesStdlibOnlyClosure — every transitively linked package must sit outside the module tree; fails loud when the go tool is absent.
func TestGraphemesStdlibOnlyClosure(t *testing.T) {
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
	self := "github.com/antgroup/hugescm/modules/graphemes"
	for _, d := range deps {
		if !strings.HasPrefix(d, "github.com/antgroup/hugescm/") {
			continue
		}
		if d == self {
			continue
		}
		t.Fatalf("graphemes leaf carries a module-internal dep: %s (via go list -deps, %d packages total)", d, len(deps))
	}
}
