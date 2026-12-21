package vt_test

// example_test.go — the external-consumer entry: the smallest pull-model
// loop (create → inject → snapshot) and the key encoder, exercised from
// outside the package exactly as a copied-out embedder would use it.

import (
	"fmt"
	"strings"

	"github.com/antgroup/hugescm/modules/vt"
)

func ExampleEngine_CreateSurface() {
	engine := vt.NewEngine(nil) // DefaultSurfaceDelegate: a poller ignores wakeups/actions
	surface, err := engine.CreateSurface(&vt.SurfaceDesc{Cols: 12, Rows: 2})
	if err != nil {
		panic(err)
	}
	surface.Inject([]byte("hello\r\nworld"))

	rs := surface.NewRenderState()
	rs.Update()
	for line := 0; line < rs.Lines(); line++ {
		var b strings.Builder
		for _, cell := range rs.Row(line) {
			r := cell.C
			if r == 0 {
				r = ' '
			}
			b.WriteRune(r)
		}
		fmt.Println(strings.TrimRight(b.String(), " "))
	}
	// Output:
	// hello
	// world
}

func ExampleEncode() {
	// Enter in the default (legacy) encoding: one carriage return.
	fmt.Printf("%q\n", vt.Encode(&vt.KeyEvent{Action: vt.KeyPress, Key: vt.Enter}, &vt.EncodeContext{}))
	// Output:
	// "\r"
}
