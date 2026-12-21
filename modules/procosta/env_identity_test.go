package procosta

// env_identity_test.go — the mergeEnv identity layer: TERM_PROGRAM is the
// RUNNING front end's fingerprint (SetTerminalProgram), a profile cannot
// masquerade it, and the TERM/COLORTERM capability defaults keep their
// profile-override contract.

import (
	"strings"
	"testing"
)

func mergeEnvMap(t *testing.T, profileEnv []string) map[string]string {
	t.Helper()
	m := make(map[string]string, 8)
	for _, e := range mergeEnv(profileEnv) {
		k, v, ok := strings.Cut(e, "=")
		if !ok {
			t.Fatalf("malformed env entry survived mergeEnv: %q", e)
		}
		m[k] = v
	}
	return m
}

func TestMergeEnvTerminalIdentity(t *testing.T) {
	SetTerminalProgram("serow")

	// default layer: the capability defaults carry the binary's identity.
	d := mergeEnvMap(t, nil)
	if d["TERM"] != TermDefault {
		t.Fatalf("default TERM = %q, want %q", d["TERM"], TermDefault)
	}
	if d["COLORTERM"] != "truecolor" {
		t.Fatalf("default COLORTERM = %q, want truecolor", d["COLORTERM"])
	}
	if d["TERM_PROGRAM"] != "serow" {
		t.Fatalf("TERM_PROGRAM = %q, want serow (SetTerminalProgram)", d["TERM_PROGRAM"])
	}
	if d["TERM_PROGRAM_VERSION"] == "" {
		t.Fatal("TERM_PROGRAM_VERSION empty — the identity layer must carry the build version")
	}

	// the profile layer wins TERM (documented override) but never the identity.
	p := mergeEnvMap(t, []string{
		"TERM=xterm-ghostty",
		"TERM_PROGRAM=a-masquerade",
		"TERM_PROGRAM_VERSION=0-fake",
		"FOO=bar",
	})
	if p["TERM"] != "xterm-ghostty" {
		t.Fatalf("profile TERM = %q, want xterm-ghostty (the profile override contract)", p["TERM"])
	}
	if p["TERM_PROGRAM"] != "serow" {
		t.Fatalf("profile TERM_PROGRAM = %q, want serow (forced last — no masquerade)", p["TERM_PROGRAM"])
	}
	if p["TERM_PROGRAM_VERSION"] == "0-fake" {
		t.Fatalf("profile TERM_PROGRAM_VERSION survived: %q — the identity layer must force last", p["TERM_PROGRAM_VERSION"])
	}
	if p["FOO"] != "bar" {
		t.Fatalf("profile FOO lost: %q", p["FOO"])
	}
}

// TestMergeEnvStripsInheritedResumeToken pins the OSC 7577 clause: the
// terminal MUST NOT pass on a token from its own environment (spec, Token
// environment variable). An inherited OSC7577_TOKEN drops even when this
// terminal mints nothing (the feature is off); the fresh mint re-adds last.
func TestMergeEnvStripsInheritedResumeToken(t *testing.T) {
	t.Setenv("OSC7577_TOKEN", "outer-terminal-token")
	if _, ok := mergeEnvMap(t, nil)["OSC7577_TOKEN"]; ok {
		t.Fatal("inherited OSC7577_TOKEN leaked into the child env")
	}
	if v := mergeEnvMap(t, []string{"OSC7577_TOKEN=fresh-mint"})["OSC7577_TOKEN"]; v != "fresh-mint" {
		t.Fatalf("mint layer lost: %q", v)
	}
}

// TestMergeEnvDropsWindowsTerminalIdentity pins the WT identity strip: this host is not Windows
// Terminal, and a shell that believes it is emits WT-only OSC (cmd's OSC 9001) into a legacy host.
func TestMergeEnvDropsWindowsTerminalIdentity(t *testing.T) {
	t.Setenv("WT_SESSION", "outer-terminal-guid")
	t.Setenv("WT_PROFILE_ID", "{outer-profile}")
	m := mergeEnvMap(t, nil)
	if _, ok := m["WT_SESSION"]; ok {
		t.Fatal("inherited WT_SESSION leaked into the child env")
	}
	if _, ok := m["WT_PROFILE_ID"]; ok {
		t.Fatal("inherited WT_PROFILE_ID leaked into the child env")
	}
}
