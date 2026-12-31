//go:build windows && !(amd64 || arm64)

package procosta

func sessionListenPorts(int) ([]ListenPort, error) {
	return nil, ErrPortsUnsupported
}
