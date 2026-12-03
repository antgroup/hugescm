// conpty_tail_render_test.go — the Windows ConPTY tail-render regression: a real-session capture (Windows 11 ARM64 guest, boxed conhost.exe sidecar, powershell -NoLogo, `ls Env:`) cut into the pre/post halves of the startup window resize (spawn 120x30 → SetSize 120x31).  The poison shape is invisible per-chunk: conhost renders the tail of a scrolled burst from the BOTTOM row — an absolute `CSI 31;1H` mid-stream and then one `LF text CR` per row, each LF relying on the scroll happening at the region end. With the pre-fix SetSize (scroll region reset only when it no longer FITS) the new bottom row lands outside the default region sized for the old height, every LF degrades to a clamp-write on the same row, and the screen ends top-anchored with the last row's value tail glued mid-row on the prompt line (the user-visible "table frozen at the top + GUID residue"). Ghostty resets the scrolling region unconditionally on resize — see the SetSize comment for the source anchor.  The stream is normalized on one point: the straight-text capture and paste chain ahead of this file mangled the row's real `CSI 70 X` (ECH) into the literal 8-byte text "\x1b[70X"; that byte is restored to a real ESC here (its CUF twin `CSI 70 C` survived as a real ESC and pins the intent).
package crosswords

import (
	"os"
	"strings"
	"testing"
)

func TestConPTYTailRenderResizeScrollRegion(t *testing.T) {
	pre, err := os.ReadFile("testdata/conpty_tail_render_pre.bin")
	if err != nil {
		t.Fatal(err)
	}
	post, err := os.ReadFile("testdata/conpty_tail_render_post.bin")
	if err != nil {
		t.Fatal(err)
	}

	term := newTerm(30, 120, 5000)
	feedBytes(t, term, pre)
	term.SetSize(31, 120) // rows-first: the app's window resize between halves
	feedBytes(t, term, post)

	got := term.Format(FormatOptionsPlain())
	lines := strings.Split(got, "\n")

	// The burst scrolled: the visible table starts at the tail of the alphabet (the first rows went to history), not at its head.
	if !strings.Contains(got, "POWERSHELL_DISTRIBUTION_CHA... MSI:Windows 10 Pro") {
		t.Fatal("tail-rendered rows must scroll in; got a top-anchored screen:\n" + got)
	}
	if i := findLine(lines, "ALLUSERSPROFILE"); i >= 0 {
		t.Fatalf("early rows must have scrolled into history (ALLUSERSPROFILE still visible at line %d)", i)
	}
	// The last env row survived whole.
	if i := findLinePrefix(lines, "WT_SESSION "); i < 0 || !strings.Contains(lines[i], "e67e9823-1fe9-4696-a6a3-7625a0da5655") {
		t.Fatal("WT_SESSION row missing or torn:\n" + got)
	}
	// The prompt row is clean — the pre-fix bug glued the WT_SESSION value tail onto it mid-row (clamp-writes on the stranded bottom row).
	if i := findLine(lines, "PS C:\\Users\\charlieio\\Desktop>"); i < 0 || lines[i] != "PS C:\\Users\\charlieio\\Desktop>" {
		t.Fatalf("prompt row must be clean, got line %d=%q", i+1, safeLine(lines, i))
	}
}

func feedBytes(t *testing.T, term *Crosswords, b []byte) {
	t.Helper()
	feed(term, string(b))
}

func findLine(lines []string, needle string) int {
	for i, l := range lines {
		if strings.Contains(l, needle) {
			return i
		}
	}
	return -1
}

func safeLine(lines []string, i int) string {
	if i >= 0 && i < len(lines) {
		return lines[i]
	}
	return ""
}

func findLinePrefix(lines []string, prefix string) int {
	for i, l := range lines {
		if strings.HasPrefix(l, prefix) {
			return i
		}
	}
	return -1
}
