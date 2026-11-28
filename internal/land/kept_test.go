package land

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dsswift/release-damnit/internal/proof"
)

func check(t *testing.T, dir string) (proof.Proof, error) {
	t.Helper()
	return Check(CheckOptions{Dir: dir, TempDir: t.TempDir()})
}

func TestKept_ATreeCheckProvedLandsWithNoCheckRun(t *testing.T) {
	w := newProvedWorld(t, "")
	write(t, w.a, "a.txt", "a\n")
	p, err := check(t, w.a)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if runs := w.checkRuns(t); len(runs) != 1 {
		t.Fatalf("check ran the check %d times, want once", len(runs))
	}
	commit(t, w.a, "a.txt", "a\n", "feat: from a")
	if tree := run(t, w.a, "rev-parse", "HEAD^{tree}"); tree != p.Statement.Tree {
		t.Fatalf("check kept tree %s, but the commit's tree is %s", p.Statement.Tree, tree)
	}

	out, err := land(t, w.a, Options{})
	if err != nil {
		t.Fatalf("land: %v\n%s", err, out)
	}
	if runs := w.checkRuns(t); len(runs) != 1 {
		t.Errorf("land ran the check again on a kept tree: %d runs\n%s", len(runs), out)
	}
	if !strings.Contains(out, "kept proof") {
		t.Errorf("land did not say it used the kept proof:\n%s", out)
	}
	if v := w.verifyRemote(t); v.Commit != w.remoteMain(t) {
		t.Errorf("the proof is on %s, want the landed main %s", v.Commit, w.remoteMain(t))
	}
}

func TestKept_ATreeEditedAfterCheckRunsTheCheckAgain(t *testing.T) {
	w := newProvedWorld(t, "")
	write(t, w.a, "a.txt", "a\n")
	if _, err := check(t, w.a); err != nil {
		t.Fatalf("check: %v", err)
	}
	commit(t, w.a, "a.txt", "a, edited\n", "feat: from a")

	out, err := land(t, w.a, Options{})
	if err != nil {
		t.Fatalf("land: %v\n%s", err, out)
	}
	if runs := w.checkRuns(t); len(runs) != 2 {
		t.Errorf("check runs = %d, want 2: the edited tree was never checked\n%s", len(runs), out)
	}
	w.verifyRemote(t)
}

func TestKept_ATreeThatChangesDuringTheRunKeepsNothing(t *testing.T) {
	w := newProvedWorld(t, "echo changed > during.txt")
	if _, err := check(t, w.a); !errors.Is(err, ErrTreeChanged) {
		t.Fatalf("err = %v, want ErrTreeChanged", err)
	}
	tree, err := proof.WorkTree(w.a, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := proof.Kept(w.a, tree); ok {
		t.Error("a proof was kept for a tree that changed while the check ran")
	}
}

func TestKept_AFailedCheckKeepsNothing(t *testing.T) {
	w := newProvedWorld(t, "exit 1")
	if _, err := check(t, w.a); !errors.Is(err, ErrCheckFailed) {
		t.Fatalf("err = %v, want ErrCheckFailed", err)
	}
	tree, err := proof.WorkTree(w.a, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := proof.Kept(w.a, tree); ok {
		t.Error("a proof was kept for a check that failed")
	}
}

func TestKept_AProofAnotherKeySignedIsIgnored(t *testing.T) {
	w := newProvedWorld(t, "")
	head := commit(t, w.a, "a.txt", "a\n", "feat: from a")
	tree := run(t, w.a, "rev-parse", head+"^{tree}")
	check, err := proof.CheckAt(w.a, head)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", other).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	principal, err := proof.Fingerprint(other)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := proof.Signer{Key: other, Principal: principal}.Sign(proof.Statement{Tree: tree, Check: check, Result: proof.ResultPass, Time: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if err := proof.Keep(w.a, signed); err != nil {
		t.Fatal(err)
	}

	out, err := land(t, w.a, Options{})
	if err != nil {
		t.Fatalf("land: %v\n%s", err, out)
	}
	if runs := w.checkRuns(t); len(runs) != 1 {
		t.Errorf("check runs = %d, want 1: another key's kept proof was trusted\n%s", len(runs), out)
	}
	w.verifyRemote(t)
}

func TestKept_AProofThatNamesAnotherCommandIsIgnored(t *testing.T) {
	w := newProvedWorld(t, "")
	write(t, w.a, "a.txt", "a\n")
	if _, err := check(t, w.a); err != nil {
		t.Fatalf("check: %v", err)
	}
	// The same tree, but the commit names a new check in its config.
	runs := filepath.Join(t.TempDir(), "runs-new")
	write(t, w.a, "release-please-config.json", `{"check": "pwd >> `+runs+`", "packages": {".": {"component": "app"}}}`)
	commit(t, w.a, "a.txt", "a\n", "feat: from a")

	out, err := land(t, w.a, Options{})
	if err != nil {
		t.Fatalf("land: %v\n%s", err, out)
	}
	if !strings.Contains(out, "running the check") {
		t.Errorf("land did not run the new check:\n%s", out)
	}
}

func TestKept_ARebaseOntoAMovedMainChecksTheNewTree(t *testing.T) {
	w := newProvedWorld(t, "")
	commit(t, w.b, "b.txt", "b\n", "feat: from b")
	run(t, w.b, "push", "-q", "origin", "main")
	write(t, w.a, "a.txt", "a\n")
	if _, err := check(t, w.a); err != nil {
		t.Fatalf("check: %v", err)
	}
	commit(t, w.a, "a.txt", "a\n", "feat: from a")

	out, err := land(t, w.a, Options{})
	if err != nil {
		t.Fatalf("land: %v\n%s", err, out)
	}
	if runs := w.checkRuns(t); len(runs) != 2 {
		t.Errorf("check runs = %d, want 2: the rebased tree holds b.txt and was never checked\n%s", len(runs), out)
	}
	w.verifyRemote(t)
}
