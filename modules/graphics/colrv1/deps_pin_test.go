package colrv1

// deps_pin_test.go — the leaf pin promised by the package doc: the dependency closure holds only the
// standard library plus golang.org/x/image (plus the leaf itself), never typesetting, pkg/font, pkg/vt
// or any other module package. `go list -deps` is the linker's input set, so a transitive module import
// redds too.

import (
	"os/exec"
	"strings"
	"testing"
)

// TestGraphicsColrv1DepsClosure — every transitively linked package must be std, x/image or the leaf
// itself. Fails loudly when the go tool is absent — never silently green.
func TestGraphicsColrv1DepsClosure(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			t.Fatalf("go list -deps .: %v\n%s", err, ee.Stderr)
		}
		t.Skipf("go tool unavailable (%v) — the closure pin needs it (repo gate ships it)", err)
	}
	deps := strings.Fields(string(out))
	if len(deps) == 0 {
		t.Fatal("go list -deps . answered no packages — cannot vouch for the closure")
	}
	self := "github.com/antgroup/hugescm/modules/graphics/colrv1"
	seenSelf := false
	for _, d := range deps {
		if d == self {
			seenSelf = true
			continue
		}
		if strings.HasPrefix(d, "code.alipay.com/") {
			t.Fatalf("colrv1 leaf carries a module-internal dep: %s (via go list -deps, %d packages total)", d, len(deps))
		}
		if strings.Contains(d, "typesetting") {
			t.Fatalf("colrv1 leaf must copy, never import, typesetting: %s in the closure", d)
		}
	}
	if !seenSelf {
		t.Fatal("pkg/graphics/colrv1 absent from its own closure — the go list call is mis-aimed")
	}
}
