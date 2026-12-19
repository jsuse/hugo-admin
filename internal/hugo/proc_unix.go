//go:build !windows

package hugo

import (
	"os"
	"syscall"
)

func processAlivePID(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

func terminateProcess(p *os.Process) error {
	return p.Signal(syscall.SIGTERM)
}