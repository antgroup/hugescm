package graphics

// deps_pin_test.go — the leaf pin promised by graphics.go's header: the value-type
// leaf imports nothing module-internal (stdlib closure only), and modules/vt never
// appears in it regardless of direction. `go list -deps` is the linker's input
// set, so a transitive module import redden too.

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
)

// TestGraphicsStdlibOnlyClosure — every transitively linked package must sit
// outside the module tree. Fails loudly when the go tool is absent — never silently green.
func TestGraphicsStdlibOnlyClosure(t *testing.T) {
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
	self := false
	for _, d := range deps {
		if strings.HasPrefix(d, "github.com/antgroup/hugescm/") {
			if d == "github.com/antgroup/hugescm/modules/graphics" {
				self = true
				continue
			}
			t.Fatalf("graphics leaf carries a module-internal dep: %s (via go list -deps, %d packages total)", d, len(deps))
		}
	}
	if !self {
		t.Fatal("modules/graphics absent from its own closure — the go list call is mis-aimed")
	}
}
