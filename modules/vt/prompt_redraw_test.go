package vt

import "testing"

func TestSurfacePromptRedrawResize(t *testing.T) {
	t.Run("same size keeps prompt", func(t *testing.T) {
		surface, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 80, Rows: 24})
		if err != nil {
			t.Fatal(err)
		}
		surface.Inject([]byte("\x1b]133;A\x07prompt$ \x1b]133;B\x07"))
		surface.Resize(80, 24, 0, 0)
		if got := surfacePromptRow(surface); got != "prompt$" {
			t.Fatalf("row=%q want %q", got, "prompt$")
		}
	})
	t.Run("replica change keeps prompt", func(t *testing.T) {
		surface, err := NewEngine(nil).CreateSurface(&SurfaceDesc{Cols: 80, Rows: 24})
		if err != nil {
			t.Fatal(err)
		}
		surface.SetReplica(true)
		surface.Inject([]byte("\x1b]133;A\x07prompt$ \x1b]133;B\x07"))
		surface.Resize(70, 20, 0, 0)
		if got := surfacePromptRow(surface); got != "prompt$" {
			t.Fatalf("row=%q want %q", got, "prompt$")
		}
	})
}

func surfacePromptRow(surface *Surface) string {
	view := surface.NewRenderState()
	view.Update()
	return view.TextRow(0)
}
