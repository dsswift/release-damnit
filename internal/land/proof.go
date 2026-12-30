package land

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/dsswift/release-damnit/internal/git"
	"github.com/dsswift/release-damnit/internal/proof"
)

// ErrCheckFailed is returned when the repository's check fails. Nothing was
// pushed.
var ErrCheckFailed = errors.New("the check failed, so nothing was pushed")

// prove attaches a landing proof to commit: it runs the repository's check
// in the first of dirs whose checkout is exactly commit's tree, signs the
// result, and writes the note. A tree an earlier attempt already checked
// keeps its proof, which then moves to the new commit. It reports false, and
// attaches nothing, when the repository names no check.
func (l *lander) prove(commit string, dirs ...string) (bool, error) {
	check, err := proof.CheckAt(l.root, commit)
	if err != nil {
		return false, err
	}
	if check == "" {
		l.logf("warning: release-please-config.json names no \"check\", so this landing carries no proof; a pipeline that runs release-damnit verify will refuse it")
		return false, nil
	}
	tree, err := l.git("rev-parse", commit+"^{tree}")
	if err != nil {
		return false, err
	}

	p, ok := l.proofs[tree]
	if ok && p.Statement.Check == check {
		l.logf("the check already passed on tree %s; its proof moves to %s", short(tree), short(commit))
	} else if kept, found, err := l.kept(tree, check); err != nil {
		return false, err
	} else if found {
		p = kept
		l.proofs[tree] = p
		if err := l.remember(check); err != nil {
			return false, err
		}
		l.logf("release-damnit check already passed on tree %s at %s; landing with its kept proof, the check does not run again", short(tree), p.Statement.Time.Local().Format("15:04:05"))
	} else if l.Proven {
		return false, fmt.Errorf("no proof for tree %s, and a proven landing never runs the check", short(tree))
	} else if carried, found, err := l.carried(tree, check); err != nil {
		return false, err
	} else if found {
		p = carried
		l.proofs[tree] = p
	} else {
		if err := l.resolveSigner(); err != nil {
			return false, err
		}
		dir, err := checkoutOf(tree, dirs)
		if err != nil {
			return false, err
		}
		l.logf("running the check in %s: %s", dir, check)
		if err := runCheck(dir, check, l.Out); err != nil {
			return false, fmt.Errorf("%w: %s: %v", ErrCheckFailed, check, err)
		}
		p, err = l.signer.Sign(proof.Statement{Tree: tree, Check: check, Result: proof.ResultPass, Time: time.Now()})
		if err != nil {
			return false, err
		}
		l.proofs[tree] = p
		if err := l.remember(check); err != nil {
			return false, err
		}
		if err := proof.Keep(l.root, p); err != nil {
			l.logf("warning: the proof for tree %s was not kept: %v", short(tree), err)
		}
		l.logf("the check passed on tree %s; signed its proof as %s", short(tree), p.Statement.Signer)
	}
	if err := proof.Attach(l.root, commit, p, l.TempDir); err != nil {
		return false, err
	}
	return true, nil
}

// checkoutOf returns the first dir whose HEAD has tree and whose tracked
// files are unchanged, so the check sees exactly what lands.
func checkoutOf(tree string, dirs []string) (string, error) {
	for _, dir := range dirs {
		head, err := git.Output(dir, "rev-parse", "HEAD^{tree}")
		if err != nil || head != tree {
			continue
		}
		if dirty, err := isDirty(dir); err == nil && !dirty {
			return dir, nil
		}
	}
	return "", fmt.Errorf("no checkout holds exactly tree %s to run the check in", short(tree))
}

// kept returns the proof release-damnit check kept for tree, when it names
// check and this lander's key signed it. One that does not hold is ignored:
// the check then runs as it always did.
func (l *lander) kept(tree, check string) (proof.Proof, bool, error) {
	p, ok := proof.Kept(l.root, tree)
	if !ok || p.Statement.Check != check || p.Statement.Result != proof.ResultPass {
		return proof.Proof{}, false, nil
	}
	if err := l.resolveSigner(); err != nil {
		return proof.Proof{}, false, err
	}
	if err := l.signer.Holds(p, l.TempDir); err != nil {
		l.logf("a kept proof for tree %s does not hold (%v); running the check", short(tree), err)
		return proof.Proof{}, false, nil
	}
	return p, true, nil
}

func (l *lander) resolveSigner() error {
	if l.signer != nil {
		return nil
	}
	signer, err := proof.GitSigner(l.root, l.TempDir)
	if err != nil {
		return err
	}
	l.signer = &signer
	return nil
}

// checkPriority is the command a check runs under, so that it yields to the
// person at the machine. A check is batch work: it takes every idle core and
// all the disk it can get, and gives both up to whatever the person is doing.
// On macOS, nice lowers neither the scheduling priority nor the disk, so the
// check runs at the utility service class with throttled disk reads and
// writes, which every process it starts inherits. Elsewhere it runs under
// nice. Where neither exists it runs as is.
func checkPriority() []string {
	if runtime.GOOS == "darwin" {
		if tp, err := exec.LookPath("taskpolicy"); err == nil {
			return []string{tp, "-c", "utility", "-d", "throttle"}
		}
	}
	if nice, err := exec.LookPath("nice"); err == nil {
		return []string{nice, "-n", "10"}
	}
	return nil
}

// runCheck runs check with sh in dir, below the person at the machine, its
// output going to out. Git's own variables are dropped, so a check that runs
// git acts on dir.
func runCheck(dir, check string, out io.Writer) error {
	return runShell(dir, check, out, out)
}

// runShell runs one of the repository's own command lines the way runCheck
// says.
func runShell(dir, command string, stdout, stderr io.Writer) error {
	argv := append(checkPriority(), "sh", "-c", command)
	name, args := argv[0], argv[1:]
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); name != "GIT_DIR" && name != "GIT_WORK_TREE" && name != "GIT_INDEX_FILE" {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	return cmd.Run()
}
