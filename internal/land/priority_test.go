package land

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// standing is the ps column that says how far a process yields, and where a
// process the person starts stands: on macOS the scheduling priority, 31,
// where lower yields, and elsewhere the niceness, 0, where higher yields.
// yields reports whether check stands below that. The lander is no measure:
// an agent that lands may itself already run low.
func standing() (column string, person int, yields func(check int) bool) {
	if runtime.GOOS == "darwin" {
		return "pri", 31, func(check int) bool { return check < 31 }
	}
	return "nice", 0, func(check int) bool { return check > 0 }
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
	column, person, yields := standing()
	dir := t.TempDir()
	// The check reads its grandchild's standing too: what the check starts
	// must yield as well.
	if err := runCheck(dir, `ps -o `+column+`= -p $$ > check; sh -c 'ps -o `+column+`= -p $$' > child`, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"check", "child"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := readInt(t, raw); !yields(got) {
			t.Fatalf("the %s ran at %s %d, not below the person's %d", name, column, got, person)
		}
	}
}
