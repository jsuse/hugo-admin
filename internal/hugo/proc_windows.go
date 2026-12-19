//go:build windows

package hugo

import (
	"os"

	"golang.org/x/sys/windows"
)

const stillActive = 259 // STATUS_PENDING / STILL_ACTIVE

func processAlivePID(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == stillActive
}

// Windows 上 os.Process.Signal 不支持 SIGTERM，直接终止进程。
func terminateProcess(p *os.Process) error {
	return p.Kill()
}