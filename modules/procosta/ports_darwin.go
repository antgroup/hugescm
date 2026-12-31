//go:build darwin

package procosta

import (
	"context"
	"errors"
	"os/exec"
	"time"
)

func sessionListenPorts(shellPID int) ([]ListenPort, error) {
	ppid, err := procPPIDs()
	if err != nil {
		return nil, err
	}
	pids := descendantsFromPPID(shellPID, ppid)
	path := ""
	for _, candidate := range []string{"lsof", "/usr/sbin/lsof", "/usr/bin/lsof"} {
		if resolved, err := exec.LookPath(candidate); err == nil {
			path = resolved
			break
		}
	}
	if path == "" {
		return nil, ErrPortsUnsupported
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "-nP", "-iTCP", "-sTCP:LISTEN", "-F", "pcn").Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 && len(out) == 0 {
			return nil, nil
		}
		return nil, err
	}
	return parseLsofListeners(out, pids), nil
}
