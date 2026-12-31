package release

import (
	"fmt"
	"os"
	"time"
)

// createPause is the wait before each further try, times the tries so far.
var createPause = 5 * time.Second

// createAttempts is how often a provider release is tried.
const createAttempts = 6

// createAgain makes one provider release, trying again when the provider
// fails. By then its tag is pushed, so a run that stops here leaves a version
// nothing builds. A release that is there, from a try whose answer was lost
// or from an earlier run, is done.
func createAgain(tag string, create func() error, exists func() bool) error {
	for attempt := 1; ; attempt++ {
		err := create()
		if err == nil || exists() {
			return nil
		}
		if attempt == createAttempts {
			return fmt.Errorf("after %d attempts: %w", attempt, err)
		}
		fmt.Fprintf(os.Stderr, "creating the release %s failed (%v); trying again (attempt %d/%d)\n", tag, err, attempt+1, createAttempts)
		time.Sleep(createPause * time.Duration(attempt))
	}
}
