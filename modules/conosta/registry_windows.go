//go:build windows

package conosta

import "golang.org/x/sys/windows/registry"

// hostVirtualTerminalDefault reports HKCU\Console\VirtualTerminalLevel, conhost's per-user global
// VT opt-in; a nonzero value makes every new session start with ENABLE_VIRTUAL_TERMINAL_PROCESSING.
func hostVirtualTerminalDefault() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Console`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("VirtualTerminalLevel")
	return err == nil && v != 0
}
