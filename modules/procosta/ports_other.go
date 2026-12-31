//go:build !linux && !darwin && !windows

package procosta

func sessionListenPorts(int) ([]ListenPort, error) {
	return nil, ErrPortsUnsupported
}
