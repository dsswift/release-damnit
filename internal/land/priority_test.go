package land

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func niceOf(t *testing.T, pid string) int {
	t.Helper()
	out, err := exec.Command("ps", "-o", "nice=", "-p", pid).Output()
	if err != nil {
		t.Skipf("ps cannot read a niceness here: %v", err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatalf("niceness %q: %v", out, err)
	}
	return n
}

func TestACheckRunsBelowThePersonAtTheMachine(t *testing.T) {
	if _, err := exec.LookPath("nice"); err != nil {
		t.Skip("no nice on this machine")
	}
	dir := t.TempDir()
	if err := runCheck(dir, `ps -o nice= -p $$ > niceness`, io.Discard); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "niceness"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("niceness %q: %v", raw, err)
	}
	if own := niceOf(t, strconv.Itoa(os.Getpid())); got <= own {
		t.Fatalf("the check ran at niceness %d, not below the lander's %d", got, own)
	}
}
