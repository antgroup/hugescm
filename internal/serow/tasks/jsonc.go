package tasks

// jsonc.go strips comments and trailing commas from tasks.json, keeping
// strings intact.

func stripJSONC(in []byte) []byte {
	out := make([]byte, 0, len(in))
	last := 0
	inString := false
	escaped := false
	for i := 0; i < len(in); {
		c := in[i]
		if inString {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			i++
			continue
		}
		if c == '"' {
			inString = true
			i++
			continue
		}
		if c == '/' && i+1 < len(in) {
			switch in[i+1] {
			case '/':
				out = append(out, in[last:i]...)
				i += 2
				for i < len(in) && in[i] != '\n' {
					i++
				}
				last = i
				continue
			case '*':
				out = append(out, in[last:i]...)
				i += 2
				for i+1 < len(in) && !(in[i] == '*' && in[i+1] == '/') {
					if in[i] == '\n' {
						out = append(out, '\n')
					}
					i++
				}
				if i+1 < len(in) {
					i += 2
				} else {
					i = len(in)
				}
				last = i
				continue
			}
		}
		i++
	}
	out = append(out, in[last:]...)
	return stripTrailingCommas(out)
}

func stripTrailingCommas(in []byte) []byte {
	out := make([]byte, 0, len(in))
	inString := false
	escaped := false
	for i := range in {
		c := in[i]
		if inString {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			out = append(out, c)
			continue
		}
		if c == '"' {
			inString = true
			out = append(out, c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(in) && (in[j] == ' ' || in[j] == '\t' || in[j] == '\r' || in[j] == '\n') {
				j++
			}
			if j < len(in) && (in[j] == '}' || in[j] == ']') {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}
