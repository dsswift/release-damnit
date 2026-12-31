// Package watch waits until a landed commit is out, and always ends: with
// the commit on the branch a deployment follows (and in the running copy,
// when asked), with the pipeline run that went red, or out of time.
package watch

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/dsswift/release-damnit/internal/git"
)

// Prefix starts every line watch prints.
const Prefix = "release-damnit watch: "

// State is where a pipeline run stands.
type State int

const (
	Going State = iota
	Green
	Red
	// Cancelled is a run that was stopped or skipped. It released nothing
	// and names no break: a newer run usually took its place.
	Cancelled
)

// Run is one pipeline run on the provider.
type Run struct {
	ID       string
	Workflow string
	SHA      string
	URL      string
	State    State
	Created  time.Time
}

// Options configures a watch.
type Options struct {
	// Dir is any directory inside the repository.
	Dir string

	// Commit is the landed commit to wait for.
	Commit string

	Remote string
	Branch string

	// Until is the branch a deployment follows. Empty picks the remote's
	// `proven`, then `released`; with neither, green runs are the release.
	Until string

	// Live are shell commands that each print the running version.
	Live []string

	// Runs lists the newest runs of pushes, in any order.
	Runs func() ([]Run, error)

	// RunLive runs one Live command and returns what it printed.
	RunLive func(command string) (string, error)

	// Every is the pause between looks, Settle how long nothing may be
	// running before the watch says nothing is coming, and Timeout the whole
	// wait.
	Every, Settle, Timeout time.Duration

	Out io.Writer

	now   func() time.Time
	sleep func(time.Duration)
}

// ErrTimeout says the time ran out with the release still going.
var ErrTimeout = errors.New("out of time")

type watcher struct {
	Options
	root   string
	commit string
	holds  map[string]bool
}

// Wait returns nil once the commit is out.
func Wait(opts Options) error {
	if opts.now == nil {
		opts.now = time.Now
	}
	if opts.sleep == nil {
		opts.sleep = time.Sleep
	}
	root, err := git.Toplevel(opts.Dir)
	if err != nil {
		return err
	}
	w := &watcher{Options: opts, root: root, holds: map[string]bool{}}
	if err := w.fetch(); err != nil {
		// Each look asks again, and what is here already is enough to start.
		w.logf("%v", err)
	}
	if w.commit, err = w.git("rev-parse", "--verify", "--quiet", opts.Commit+"^{commit}"); err != nil {
		return fmt.Errorf("%s is no commit here", opts.Commit)
	}
	if !w.contains(w.tracking(w.Branch)) {
		return fmt.Errorf("%s is not on %s/%s; land it first", w.short(), w.Remote, w.Branch)
	}
	if w.Until == "" {
		for _, b := range []string{"proven", "released"} {
			if _, err := w.git("rev-parse", "--verify", "--quiet", w.tracking(b)); err == nil {
				w.Until = b
				break
			}
		}
	}
	return w.wait()
}

func (w *watcher) wait() error {
	if w.Until == "" {
		w.logf("waiting for the runs that hold %s to end green", w.short())
	} else {
		w.logf("waiting for %s/%s to hold %s", w.Remote, w.Until, w.short())
	}
	start := w.now()
	quiet := start // since when nothing was seen running
	out := false
	var last error // the last look that could not be made
	for {
		if out {
			waits := w.notLive()
			if waits == "" {
				w.logf("%s is live", w.short())
				return nil
			}
			last = errors.New(waits)
		} else if runs, err := w.look(); err != nil {
			// A provider or a network that fails one look is asked again.
			last, quiet = err, w.now()
		} else {
			last = nil
			done, going, err := w.judge(runs)
			switch {
			case done:
				w.logf("%s is released%s", w.short(), w.versionNote())
				if len(w.Live) == 0 {
					return nil
				}
				out = true
				continue
			case err != nil:
				return err
			case going:
				quiet = w.now()
			case w.now().Sub(quiet) >= w.Settle:
				return fmt.Errorf("no run that holds %s is left, and %s. A run that ended early, or a push that cuts no version, leaves it there", w.short(), w.missing())
			}
		}
		if w.now().Sub(start) >= w.Timeout {
			if last != nil {
				return fmt.Errorf("%w after %s: %v", ErrTimeout, w.Timeout, last)
			}
			return fmt.Errorf("%w after %s: runs that hold %s are still going", ErrTimeout, w.Timeout, w.short())
		}
		w.sleep(w.Every)
	}
}

// look reads the remote and the runs.
func (w *watcher) look() ([]Run, error) {
	if err := w.fetch(); err != nil {
		return nil, err
	}
	return w.Runs()
}

// judge reads the newest run of each workflow among the pushes that hold the
// commit: a newer push carries the change past an older run's end. The
// branch is asked first, since a commit that is on it is out whatever a run
// beside it says.
func (w *watcher) judge(runs []Run) (done, going bool, err error) {
	if w.Until != "" && w.contains(w.tracking(w.Until)) {
		return true, false, nil
	}
	newest := map[string]Run{}
	for _, r := range runs {
		if r.State == Cancelled || !w.contains(r.SHA) {
			continue
		}
		if at, ok := newest[r.Workflow]; !ok || r.Created.After(at.Created) {
			newest[r.Workflow] = r
		}
	}
	var red []string
	for _, r := range newest {
		switch r.State {
		case Going:
			going = true
		case Red:
			red = append(red, fmt.Sprintf("%s failed: %s", r.Workflow, r.URL))
		}
	}
	if len(red) > 0 {
		slices.Sort(red)
		return false, false, errors.New(strings.Join(red, "; "))
	}
	return w.Until == "" && !going && len(newest) > 0, going, nil
}

func (w *watcher) missing() string {
	if w.Until == "" {
		return "none was seen"
	}
	return fmt.Sprintf("%s/%s does not hold it", w.Remote, w.Until)
}

var semver = regexp.MustCompile(`\d+\.\d+\.\d+`)

// notLive says which running copy lacks the commit; empty when all have it.
// A version is judged by its tag, so a later release that carries the commit
// counts, whatever its number.
func (w *watcher) notLive() string {
	if err := w.fetch(); err != nil {
		return err.Error()
	}
	all, holding := w.versions("tag"), w.versions("tag", "--contains", w.commit)
	for _, command := range w.Live {
		printed, err := w.RunLive(command)
		if err != nil {
			return fmt.Sprintf("`%s` failed: %v", command, err)
		}
		var known, old []string
		for _, v := range semver.FindAllString(printed, -1) {
			if all[v] {
				known = append(known, v)
				if !holding[v] {
					old = append(old, v)
				}
			}
		}
		if len(known) == 0 {
			return fmt.Sprintf("`%s` printed no version this repository released", command)
		}
		if len(old) > 0 {
			return fmt.Sprintf("`%s` still says %s", command, strings.Join(old, " "))
		}
	}
	return ""
}

// versions is the set of versions the listed tags name, vX.Y.Z or
// component-vX.Y.Z.
func (w *watcher) versions(args ...string) map[string]bool {
	out, _ := w.git(args...)
	set := map[string]bool{}
	for _, tag := range strings.Fields(out) {
		if v := semver.FindString(tag); v != "" && strings.HasSuffix(tag, v) {
			set[v] = true
		}
	}
	return set
}

func (w *watcher) versionNote() string {
	out, _ := w.git("tag", "--contains", w.commit, "--sort=creatordate")
	if tags := strings.Fields(out); len(tags) > 0 {
		return ", first in " + tags[0]
	}
	return ""
}

// contains reports whether ref's history holds the commit. A sha's answer
// never changes, so it is kept; a branch is asked each time.
func (w *watcher) contains(ref string) bool {
	if held, ok := w.holds[ref]; ok {
		return held
	}
	_, err := w.git("merge-base", "--is-ancestor", w.commit, ref)
	if !strings.HasPrefix(ref, "refs/") {
		w.holds[ref] = err == nil
	}
	return err == nil
}

// fetch takes the branches and the new tags on them. Never --tags: git then
// fails on a tag that moves with each release, such as v2.
func (w *watcher) fetch() error {
	_, err := w.git("fetch", "--quiet", w.Remote)
	return err
}

func (w *watcher) tracking(branch string) string {
	return "refs/remotes/" + w.Remote + "/" + branch
}

func (w *watcher) short() string { return w.commit[:min(len(w.commit), 9)] }

func (w *watcher) git(args ...string) (string, error) { return git.Output(w.root, args...) }

func (w *watcher) logf(format string, args ...any) {
	fmt.Fprintf(w.Out, Prefix+format+"\n", args...)
}
