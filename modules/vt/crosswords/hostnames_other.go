//go:build !windows && !unix

package crosswords

// localHostnames is empty on targets with no hostname lookup (OSC 7 falls back to trusting the shell).
func localHostnames() []string { return nil }
