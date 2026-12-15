package land

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/dsswift/release-damnit/internal/git"
)

// A branch landing builds its merge in a copy of the repository under the
// temporary directory. The copy is removed however the landing returns, but
// a landing that is killed (a signal, a timeout around it) never returns.
// So each copy has a lock file beside it, held for as long as its landing
// lives: the system lets go of it when the process dies, however it dies.
// Every landing starts by removing the copies whose lock nobody holds.

const copyPrefix = "release-damnit-land-"

// landingCopy is one copy and the lock its landing holds.
type landingCopy struct {
	dir  string
	lock *os.File
}

// newCopy makes an empty directory for a copy and takes its lock.
func newCopy(tempDir string) (landingCopy, error) {
	dir, err := os.MkdirTemp(tempDir, copyPrefix)
	if err != nil {
		return landingCopy{}, err
	}
	lock, err := os.OpenFile(dir+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err == nil {
		err = holdLock(lock, true)
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		return landingCopy{}, err
	}
	return landingCopy{dir: dir, lock: lock}, nil
}

// remove takes the copy out of its repository's worktrees and off the disk,
// then lets go of its lock.
func (c landingCopy) remove(logf func(string, ...any)) {
	removeCopy(c.dir, logf)
	_ = os.Remove(c.lock.Name())
	_ = c.lock.Close()
}

// sweepCopies removes every copy in tempDir whose landing is gone.
func sweepCopies(tempDir string, logf func(string, ...any)) {
	locks, _ := filepath.Glob(filepath.Join(tempDir, copyPrefix+"*.lock"))
	for _, name := range locks {
		lock, err := os.OpenFile(name, os.O_RDWR, 0)
		if err != nil {
			continue
		}
		if holdLock(lock, false) != nil {
			_ = lock.Close() // its landing still runs
			continue
		}
		dir := strings.TrimSuffix(name, ".lock")
		logf("removing %s, left by a landing that ended without cleaning up", dir)
		removeCopy(dir, logf)
		_ = os.Remove(name)
		_ = lock.Close()
	}
}

// removeCopy removes a copy through the repository it belongs to, so the
// repository forgets it too.
func removeCopy(dir string, logf func(string, ...any)) {
	common, err := git.Output(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err == nil {
		if _, err := git.Output(common, "worktree", "remove", "--force", dir); err != nil {
			logf("could not remove the temporary worktree %s: %v", dir, err)
		}
	}
	_ = os.RemoveAll(dir)
	if err == nil {
		_, _ = git.Output(common, "worktree", "prune")
	}
}
