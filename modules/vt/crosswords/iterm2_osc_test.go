package crosswords

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/antgroup/hugescm/modules/graphics"
)

// iTerm2 OSC 1337 parameter parsing (multi-param / single-param / no-file-prefix / resize params) + an end-to-end inline-PNG round trip through parseITerm2File (decode + cursor movement).

// TestITerm2ParamValues_MultiParam: the ';' split puts the iTerm2 header across params[1..], the LAST one carries the `:base64` contents.
func TestITerm2ParamValues_MultiParam(t *testing.T) {
	params := [][]byte{
		[]byte("1337"),
		[]byte("File=name=ABCD"),
		[]byte("size=3"),
		[]byte("inline=1:AAAA"),
	}
	kv, contents, ok := iterm2ParamValues(params)
	if !ok {
		t.Fatal("iterm2ParamValues ok=false, want true")
	}
	want := map[string]string{"name": "ABCD", "size": "3", "inline": "1"}
	if len(kv) != len(want) {
		t.Fatalf("kv=%v, want %v", kv, want)
	}
	for k, v := range want {
		if kv[k] != v {
			t.Errorf("kv[%q]=%q, want %q", k, kv[k], v)
		}
	}
	if string(contents) != "AAAA" {
		t.Errorf("contents=%q, want \"AAAA\"", string(contents))
	}
}

// TestITerm2ParamValues_SingleParam: a single param after the selector carries both the header + the contents.
func TestITerm2ParamValues_SingleParam(t *testing.T) {
	params := [][]byte{[]byte("1337"), []byte("File=inline=1:AAAA")}
	kv, contents, ok := iterm2ParamValues(params)
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if kv["inline"] != "1" {
		t.Errorf("kv[inline]=%q, want \"1\"", kv["inline"])
	}
	if string(contents) != "AAAA" {
		t.Errorf("contents=%q, want \"AAAA\"", string(contents))
	}
}

// TestITerm2ParamValues_NoFilePrefix: no "File=" on the first param ⇒ no parse.
func TestITerm2ParamValues_NoFilePrefix(t *testing.T) {
	params := [][]byte{[]byte("1337"), []byte("SetUserVar=foo=YmFy")}
	if _, _, ok := iterm2ParamValues(params); ok {
		t.Error("ok=true for a SetUserVar param, want false (only File=)")
	}
}

// TestITerm2ResizeParam covers the resize parameter table.
func TestITerm2ResizeParam(t *testing.T) {
	cases := []struct {
		name           string
		width, height  string
		wantW, wantH   graphics.ResizeKind
		wantWN, wantHN uint32
		preserve       bool
	}{
		{"auto/50%", "auto", "50%", graphics.ResizeAuto, graphics.ResizeWindowPercent, 0, 50, true},
		{"cells 10/20", "10", "20", graphics.ResizeCells, graphics.ResizeCells, 10, 20, true},
		{"10%/50px", "10%", "50px", graphics.ResizeWindowPercent, graphics.ResizePixels, 10, 50, true},
		{"preserveAspectRatio=0 disables", "10", "20", graphics.ResizeCells, graphics.ResizeCells, 10, 20, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			kv := map[string]string{"width": c.width, "height": c.height}
			if !c.preserve {
				kv["preserveAspectRatio"] = "0"
			}
			r := iterm2ResizeParam(kv)
			if r == nil {
				t.Fatal("resize nil, want non-nil")
			}
			if r.Width.Kind != c.wantW || r.Width.N != c.wantWN {
				t.Errorf("Width=%+v, want {Kind=%v N=%d}", r.Width, c.wantW, c.wantWN)
			}
			if r.Height.Kind != c.wantH || r.Height.N != c.wantHN {
				t.Errorf("Height=%+v, want {Kind=%v N=%d}", r.Height, c.wantH, c.wantHN)
			}
			if r.PreserveAspectRatio != c.preserve {
				t.Errorf("PreserveAspectRatio=%v, want %v", r.PreserveAspectRatio, c.preserve)
			}
		})
	}
}

// TestITerm2Parse_FullInlinePNG drives the whole parseITerm2File: a real tiny inlined PNG (base64) → a GraphicData with the right dims + the default cursorRightOfImage movement.
func TestITerm2Parse_FullInlinePNG(t *testing.T) {
	// 1×1 solid red NRGBA → PNG → base64.
	src := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	src.SetNRGBA(0, 0, color.NRGBA{R: 0xFF, A: 0xFF})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, src); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	b64 := base64.StdEncoding.EncodeToString(pngBuf.Bytes())

	params := [][]byte{[]byte("1337"), []byte("File=inline=1:" + b64)}
	gd, move, ok := parseITerm2File(params)
	if !ok {
		t.Fatal("parseITerm2File ok=false, want true (inline=1 with a real PNG)")
	}
	if gd.Width != 1 || gd.Height != 1 {
		t.Errorf("dims=%dx%d, want 1×1", gd.Width, gd.Height)
	}
	if gd.ColorType != graphics.ColorTypeRGBA {
		t.Errorf("ColorType=%v, want RGBA", gd.ColorType)
	}
	if move != cursorRightOfImage {
		t.Errorf("move=%d, want cursorRightOfImage=%d (no doNotMoveCursor)", move, cursorRightOfImage)
	}
	// resize defaults to Auto×Auto when no width/height is sent.
	if gd.Resize == nil {
		t.Fatal("Resize nil, want a non-nil Auto×Auto default")
	}
	if gd.Resize.Width.Kind != graphics.ResizeAuto || gd.Resize.Height.Kind != graphics.ResizeAuto {
		t.Errorf("Resize=%+v, want Auto×Auto", gd.Resize)
	}
	if gd.Resize.PreserveAspectRatio != true {
		t.Error("PreserveAspectRatio=false, want true (default on)")
	}
}

// TestITerm2Parse_DoNotMoveCursor flips the cursor-movement bit.
func TestITerm2Parse_DoNotMoveCursor(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	src.SetNRGBA(0, 0, color.NRGBA{R: 0x10, A: 0xFF})
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, src)
	b64 := base64.StdEncoding.EncodeToString(pngBuf.Bytes())
	// The Williams parser pre-splits the OSC payload on ';', so the two header params (inline=1 + doNotMoveCursor=1) arrive as separate params[1..], the second carrying the `:base64` contents.
	params := [][]byte{[]byte("1337"), []byte("File=inline=1"), []byte("doNotMoveCursor=1:" + b64)}
	_, move, ok := parseITerm2File(params)
	if !ok {
		t.Fatal("ok=false, want true")
	}
	if move != cursorDoNotMove {
		t.Errorf("move=%d, want cursorDoNotMove=%d", move, cursorDoNotMove)
	}
}

// TestITerm2Parse_NoInlineDrops asserts that a File= WITHOUT inline=1 drops.
func TestITerm2Parse_NoInlineDrops(t *testing.T) {
	// A real PNG so the only failure mode here is the inline= check.
	src := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	src.SetNRGBA(0, 0, color.NRGBA{A: 0xFF})
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, src)
	b64 := base64.StdEncoding.EncodeToString(pngBuf.Bytes())
	params := [][]byte{[]byte("1337"), []byte("File=name=x:" + b64)}
	if _, _, ok := parseITerm2File(params); ok {
		t.Error("ok=true for a non-inline File=, want false (only inline=1 displays)")
	}
}
