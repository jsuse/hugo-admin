//go:build !windows

package posts

import (
	"os"
	"syscall"
)

// lockExclusive 对 f 加阻塞式排他锁，返回解锁函数；失败时 ok=false。
func lockExclusive(f *os.File) (func(), bool) {
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return nil, false
	}
	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }, true
}