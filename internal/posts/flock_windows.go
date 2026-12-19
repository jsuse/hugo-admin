//go:build windows

package posts

import (
	"os"

	"golang.org/x/sys/windows"
)

// lockExclusive 对 f 的首字节加阻塞式排他锁，返回解锁函数；失败时 ok=false。
// 所有实例都锁同一字节区间，语义等价于 flock 的整文件排他锁。
func lockExclusive(f *os.File) (func(), bool) {
	ol := new(windows.Overlapped)
	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, ol); err != nil {
		return nil, false
	}
	return func() { _ = windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, ol) }, true
}