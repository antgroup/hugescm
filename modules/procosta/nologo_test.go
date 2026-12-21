package procosta

import (
	"slices"
	"testing"
)

// nologo_test.go — NoVendorBannerArgs: the -NoLogo injection rides only the
// powershell family (any casing/slash/".exe" shape), never duplicates a
// logo-shaped switch, and prepends so a -File lane's followers stay script
// arguments.

func TestNoVendorBannerArgsPowershellFamily(t *testing.T) {
	for _, shell := range []string{
		"pwsh", "pwsh.exe", "PWSH.EXE",
		`C:\Program Files\PowerShell\7\pwsh.exe`,
		`C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`,
		"/usr/bin/pwsh",
	} {
		got := NoVendorBannerArgs(shell, nil)
		if !slices.Equal(got, []string{"-NoLogo"}) {
			t.Fatalf("%q: args = %v, want [-NoLogo]", shell, got)
		}
	}
}

func TestNoVendorBannerArgsExistingSwitchWins(t *testing.T) {
	for _, have := range [][]string{
		{"-NoLogo"}, {"-nologo"}, {"/NoLogo"}, {"-LOGO"}, {"-nl"},
		{"-nologo:xyz"}, {"-NoProfile", "-NoLogo"},
	} {
		got := NoVendorBannerArgs("pwsh.exe", have)
		if !slices.Equal(got, have) {
			t.Fatalf("args %v: got %v (must not duplicate the logo switch)", have, got)
		}
	}
}

func TestNoVendorBannerArgsPrependsBeforeFileLane(t *testing.T) {
	got := NoVendorBannerArgs("pwsh", []string{"-File", "run.ps1", "-Verbose"})
	want := []string{"-NoLogo", "-File", "run.ps1", "-Verbose"}
	if !slices.Equal(got, want) {
		t.Fatalf("args = %v, want %v", got, want)
	}
}

func TestNoVendorBannerArgsOtherShellsUntouched(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish", "cmd.exe", "cmd", "nu", "pwsh-preview.sh"} {
		got := NoVendorBannerArgs(shell, []string{"-l"})
		if !slices.Equal(got, []string{"-l"}) {
			t.Fatalf("%q: args mutated to %v", shell, got)
		}
	}
	if got := NoVendorBannerArgs("bash", nil); got != nil {
		t.Fatalf("bash nil args mutated to %v", got)
	}
}
