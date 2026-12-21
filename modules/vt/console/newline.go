package console

import "bytes"

// TranslateNewlines prepends CR to every LF not already preceded by CR or LF; prev is the preceding byte in the same console write.
func TranslateNewlines(b []byte, prev byte) []byte {
	if bytes.IndexByte(b, '\n') < 0 {
		return b
	}
	out := make([]byte, 0, len(b)+bytes.Count(b, []byte{'\n'}))
	for _, c := range b {
		if c == '\n' && prev != '\r' && prev != '\n' {
			out = append(out, '\r')
		}
		out = append(out, c)
		prev = c
	}
	return out
}
