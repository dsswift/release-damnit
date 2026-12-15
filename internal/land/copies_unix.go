//go:build !windows

package land

import (
	"os"
	"syscall"
)

// holdLock takes the file's lock, waiting for it when wait is true, and
// fails at once when another process holds it and wait is false.
func holdLock(f *os.File, wait bool) error {
	how := syscall.LOCK_EX
	if !wait {
		how |= syscall.LOCK_NB
	}
	return syscall.Flock(int(f.Fd()), how)
}
