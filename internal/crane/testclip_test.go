package crane

// testclip_test.go is the in-memory native clipboard for the test suite:
// mygo's clipboard hops to the main loop, which the headless tester
// cannot service from inside an input handler.

import (
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

// testClipboard stands in for the native clipboard.
type testClipboard struct {
	mu   sync.Mutex
	data transfer.Data
}

func (c *testClipboard) write(d transfer.Data, _ ...mygo.ClipboardOptions) error {
	c.mu.Lock()
	c.data = d.Snapshot()
	c.mu.Unlock()
	return nil
}

func (c *testClipboard) read(format transfer.Format) ([]byte, error) {
	c.mu.Lock()
	d := c.data
	c.mu.Unlock()
	return d.Read(format)
}

func (c *testClipboard) reset() {
	c.mu.Lock()
	c.data = transfer.Data{}
	c.mu.Unlock()
}

// testClip is the suite's one clipboard; TestMain installs its seams.
var testClip testClipboard

// installTestClipboard points the package's clipboard seams at testClip.
func installTestClipboard() {
	clipboardWrite = testClip.write
	clipboardRead = testClip.read
}
