package crosswords

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestSetUserVar(t *testing.T) {
	term, spy, _ := newSpyTerm(2, 20, 0)
	feed(term, "\x1b]1337;SetUserVar=foo=YmFy\x07")
	vars := term.UserVars()
	if len(vars) != 1 || vars[0].Name != "foo" || vars[0].Value != "bar" {
		t.Fatalf("vars = %+v", vars)
	}
	if len(spy.userVars) != 1 || !spy.userVars[0].set || spy.userVars[0].name != "foo" {
		t.Fatalf("events = %+v", spy.userVars)
	}
	feed(term, "\x1b]1337;SetUserVar=foo=YmF6\x07")
	if vars = term.UserVars(); len(vars) != 1 || vars[0].Value != "baz" {
		t.Fatalf("overwrite = %+v", vars)
	}
	feed(term, "\x1b]1337;SetUserVar=foo\x07")
	if vars = term.UserVars(); len(vars) != 0 {
		t.Fatalf("delete left %+v", vars)
	}
	if len(spy.userVars) != 3 || spy.userVars[2].set {
		t.Fatalf("delete event = %+v", spy.userVars)
	}
	// Control characters are dropped, newlines become spaces.
	val := base64.StdEncoding.EncodeToString([]byte("a\x01b\nc"))
	feed(term, "\x1b]1337;SetUserVar=x="+val+"\x07")
	if vars = term.UserVars(); len(vars) != 1 || vars[0].Value != "ab c" {
		t.Fatalf("sanitized = %+v", vars)
	}
}

func TestSetUserVarBoundsAndAbort(t *testing.T) {
	term := newTerm(2, 20, 0)
	for i := range 70 {
		name := "k" + strings.Repeat("x", i%5) + string(rune('a'+i%26)) + string(rune('A'+i/26))
		val := base64.StdEncoding.EncodeToString([]byte(name))
		feed(term, "\x1b]1337;SetUserVar="+name+"="+val+"\x07")
	}
	if len(term.UserVars()) > maxUserVars {
		t.Fatalf("user vars = %d, want <= %d", len(term.UserVars()), maxUserVars)
	}
	term = newTerm(2, 20, 0)
	good := base64.StdEncoding.EncodeToString([]byte("ok"))
	feed(term, "\x1b]1337;SetUserVar=a="+good+";SetUserVar=b=!!!\x07")
	vars := term.UserVars()
	if len(vars) != 1 || vars[0].Name != "a" {
		t.Fatalf("abort kept %+v", vars)
	}
}
