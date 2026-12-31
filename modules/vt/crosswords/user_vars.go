package crosswords

import "strings"

// UserVar is one OSC 1337 SetUserVar entry.
type UserVar struct {
	Name  string
	Value string
}

const maxUserVars = 64

func sanitizeControlCodes(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 0 && r <= 9, r >= 0x0b && r <= 0x1f, r >= 0x7f && r <= 0x9f:
			return -1
		}
		return r
	}, s)
}

func (t *Crosswords) setUserVars(payload []byte) {
	text := lossyString(payload)
	for record := range strings.SplitSeq(text, ";") {
		key, val, _ := strings.Cut(record, "=")
		if key != "SetUserVar" {
			continue
		}
		name, value, hasEq := strings.Cut(val, "=")
		name = strings.ReplaceAll(sanitizeControlCodes(name), "\n", " ")
		if value == "" && !hasEq {
			t.setUserVar(name, "", false)
			continue
		}
		decoded := []byte(nil)
		if value != "" {
			var ok bool
			decoded, ok = decodeBase64([]byte(value))
			if !ok {
				return
			}
		}
		sanitized := strings.ReplaceAll(sanitizeControlCodes(lossyString(decoded)), "\n", " ")
		t.setUserVar(name, sanitized, true)
	}
}

func (t *Crosswords) setUserVar(name, value string, set bool) {
	kept := t.userVars[:0]
	for _, v := range t.userVars {
		if v.Name != name {
			kept = append(kept, v)
		}
	}
	t.userVars = kept
	if set {
		if len(t.userVars) >= maxUserVars {
			copy(t.userVars, t.userVars[1:])
			t.userVars = t.userVars[:len(t.userVars)-1]
		}
		t.userVars = append(t.userVars, UserVar{Name: name, Value: value})
	}
	t.delegate.OnUserVar(name, value, set)
}

// UserVars returns the terminal's user variables, oldest first.
func (t *Crosswords) UserVars() []UserVar {
	return append([]UserVar(nil), t.userVars...)
}
