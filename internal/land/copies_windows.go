//go:build windows

package land

import (
	"errors"
	"os"
)

// holdLock has no lock on Windows: a copy is never taken for one a dead
// landing left, so the sweep removes nothing there.
func holdLock(_ *os.File, wait bool) error {
	if wait {
		return nil
	}
	return errors.New("no lock on windows")
}
