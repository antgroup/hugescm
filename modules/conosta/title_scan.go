package conosta

// titleScanner extracts OSC 0/2 titles from the raw shell stream. Partial sequences carry
// across writes; it is a targeted scanner, not a terminal parser.

type titleScanner struct {
	state   uint8 // 0 ground, 1 saw ESC, 2 in OSC, 3 saw ESC inside OSC
	payload []byte
}

const titlePayloadCap = 4096

// scan returns the last complete OSC 0/2 title in b.
func (s *titleScanner) scan(b []byte) (string, bool) {
	var title string
	var found bool
	for _, c := range b {
		switch s.state {
		case 0:
			if c == 0x1b {
				s.state = 1
			}
		case 1:
			if c == ']' {
				s.state = 2
				s.payload = s.payload[:0]
				continue
			}
			s.state = 0
			if c == 0x1b {
				s.state = 1
			}
		case 2:
			switch c {
			case 0x07:
				if t, ok := s.title(); ok {
					title, found = t, true
				}
				s.state = 0
			case 0x1b:
				s.state = 3
			default:
				if len(s.payload) < titlePayloadCap {
					s.payload = append(s.payload, c)
				}
			}
		case 3:
			if c == '\\' {
				if t, ok := s.title(); ok {
					title, found = t, true
				}
				s.state = 0
				continue
			}
			if c != 0x1b && len(s.payload) < titlePayloadCap {
				s.payload = append(s.payload, 0x1b, c)
			}
			s.state = 2
		}
	}
	return title, found
}

// title decodes the buffered payload when it is OSC 0 or OSC 2.
func (s *titleScanner) title() (string, bool) {
	if len(s.payload) < 2 || (s.payload[0] != '0' && s.payload[0] != '2') || s.payload[1] != ';' {
		return "", false
	}
	return stripTitleControls(string(s.payload[2:])), true
}

// stripTitleControls removes C0 controls and DEL, matching the console title sanitizer.
func stripTitleControls(s string) string {
	clean := true
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x20 && s[i] != 0x7f {
			out = append(out, s[i])
		}
	}
	return string(out)
}
