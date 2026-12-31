//go:build unix

package crosswords

import "os"

// localHostnames returns this machine's hostname (OSC 7 host check).
func localHostnames() []string {
	name, err := os.Hostname()
	if err != nil || name == "" {
		return nil
	}
	return []string{name}
}
