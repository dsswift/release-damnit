package land

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// standing is the ps column that says how far a process yields: on macOS the
// scheduling priority, where lower yields, and elsewhere the niceness, where
// higher yields. yields reports whether check stands below own.
func standing() (column string, yields func(check, own int) bool) {
	if runtime.GOOS == "darwin" {
		return "pri", func(check, own int) bool { return check < own }
	}
	return "nice", func(check, own int) bool { return check > own }
}

func readInt(t *testing.T, raw []byte) int {
	t.Helper()
	n, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("ps gave %q: %v", raw, err)
	}
	return n
}

func TestACheckRunsBelowThePersonAtTheMachine(t *testing.T) {
	if checkPriority() == nil {
		t.Skip("nothing here can lower a process")
	}
	column, yields := standing()
	dir := t.TempDir()
	// The check reads its grandchild's standing too: what the check starts
	// must yield as well.
	if err := runCheck(dir, `ps -o `+column+`= -p $$ > check; sh -c 'ps -o `+column+`= -p $$' > child`, io.Discard); err != nil {
		t.Fatal(err)
	}
	own, err := exec.Command("ps", "-o", column+"=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		t.Skipf("ps cannot read %s here: %v", column, err)
	}
	for _, name := range []string{"check", "child"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if got, mine := readInt(t, raw), readInt(t, own); !yields(got, mine) {
			t.Fatalf("the %s ran at %s %d, not below the lander's %d", name, column, got, mine)
		}
	}
}
