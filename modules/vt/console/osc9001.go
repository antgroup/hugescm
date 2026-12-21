package console

import "bytes"

// StripOSC9001 removes Windows Terminal's command-not-found notification (OSC 9001 ... BEL/ST)
// from legacy output: a shell that misdetects the host as Windows Terminal emits it, and legacy
// glyph translation would otherwise print the escape as visible text.
func StripOSC9001(b []byte) []byte {
	intro := []byte("\x1b]9001;")
	if !bytes.Contains(b, intro) {
		return b
	}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); {
		if !bytes.HasPrefix(b[i:], intro) {
			out = append(out, b[i])
			i++
			continue
		}
		j := i + len(intro)
		for j < len(b) {
			if b[j] == 0x07 {
				j++
				break
			}
			if b[j] == 0x1b && j+1 < len(b) && b[j+1] == '\\' {
				j += 2
				break
			}
			j++
		}
		i = j
	}
	return out
}
