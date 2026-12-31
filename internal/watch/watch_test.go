package watch

import (
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sh(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=user@example.com"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// Every way a wait must end: each case is a release as it moves, look by
// look, over a real remote.
func TestWait_AlwaysEnds(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	type world struct{ dir, landed, newer string }
	run := func(workflow, sha string, state State, minute int) Run {
		return Run{Workflow: workflow, SHA: sha, State: state, URL: workflow + "-url", Created: at.Add(time.Duration(minute) * time.Minute)}
	}
	release := func(w world, sha string) { sh(t, w.dir, "push", "-q", "origin", sha+":refs/heads/released") }

	cases := []struct {
		name  string
		look  func(w world, n int) ([]Run, error)
		live  func(w world, n int) string
		want  string // in the error; empty is success
		isOut bool   // the error is ErrTimeout
	}{
		{name: "the branch takes the commit", look: func(w world, n int) ([]Run, error) {
			if n == 3 {
				release(w, w.landed)
			}
			return []Run{run("Release", w.landed, Going, 0)}, nil
		}},
		{name: "its release fails", want: "Release failed: Release-url", look: func(w world, n int) ([]Run, error) {
			return []Run{run("Release", w.landed, Red, 0)}, nil
		}},
		{name: "a newer push carries it past a red run", look: func(w world, n int) ([]Run, error) {
			if n == 2 {
				release(w, w.newer)
			}
			return []Run{run("Release", w.landed, Red, 0), run("Release", w.newer, Going, 5)}, nil
		}},
		{name: "a cancelled run leaves nothing coming", want: "no run that holds", look: func(w world, n int) ([]Run, error) {
			return []Run{run("Release", w.landed, Cancelled, 0)}, nil
		}},
		{name: "a green run that released nothing", want: "released does not hold it", look: func(w world, n int) ([]Run, error) {
			return []Run{run("Release", w.landed, Green, 0)}, nil
		}},
		{name: "a run of an older push says nothing about it", want: "no run that holds", look: func(w world, n int) ([]Run, error) {
			return []Run{run("Release", sh(t, w.dir, "rev-parse", w.landed+"^"), Red, 9)}, nil
		}},
		{name: "one failed look is asked again", look: func(w world, n int) ([]Run, error) {
			if n == 1 {
				return nil, errors.New("HTTP 500")
			}
			release(w, w.landed)
			return nil, nil
		}},
		{name: "a run that never ends", want: "still going", isOut: true, look: func(w world, n int) ([]Run, error) {
			return []Run{run("Release", w.landed, Going, 0)}, nil
		}},
		{name: "the running copy catches up, at a later version than the first", look: func(w world, n int) ([]Run, error) {
			release(w, w.newer)
			return nil, nil
		}, live: func(w world, n int) string {
			return []string{"app:1.0.0@sha256:9a", "app:1.0.0 app:1.2.0", "app:1.2.0"}[min(n, 3)-1]
		}},
		{name: "the running copy never does", want: "still says 1.0.0", isOut: true, look: func(w world, n int) ([]Run, error) {
			release(w, w.landed)
			return nil, nil
		}, live: func(w world, n int) string { return "1.0.0" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			w := world{dir: filepath.Join(root, "work")}
			sh(t, root, "init", "-q", "--bare", "--initial-branch=main", "remote.git")
			sh(t, root, "clone", "-q", "remote.git", w.dir)
			step := func(tag string) string {
				sh(t, w.dir, "commit", "-q", "--allow-empty", "-m", "chore: release "+tag)
				sh(t, w.dir, "tag", tag)
				return sh(t, w.dir, "rev-parse", "HEAD")
			}
			first := step("v1.0.0")
			w.landed, w.newer = step("v1.1.0"), step("v1.2.0")
			sh(t, w.dir, "tag", "v1", w.landed)
			sh(t, w.dir, "push", "-q", "origin", "HEAD:main", first+":refs/heads/released", "--tags")
			sh(t, w.dir, "tag", "-f", "v1", first) // a major tag that has moved on the remote since

			clock, looks, lives := at, 0, 0
			o := Options{Dir: w.dir, Commit: w.landed, Remote: "origin", Branch: "main", Out: io.Discard,
				Every: time.Minute, Settle: 3 * time.Minute, Timeout: 6 * time.Minute,
				Runs:    func() ([]Run, error) { looks++; return c.look(w, looks) },
				RunLive: func(string) (string, error) { lives++; return c.live(w, lives), nil },
				now:     func() time.Time { return clock }, sleep: func(d time.Duration) { clock = clock.Add(d) }}
			if c.live != nil {
				o.Live = []string{"version"}
			}
			err := Wait(o)
			if c.want == "" && err != nil {
				t.Fatalf("got %v, want the commit out", err)
			}
			if c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
			if errors.Is(err, ErrTimeout) != c.isOut {
				t.Fatalf("got %v, out of time should be %v", err, c.isOut)
			}
		})
	}
}

func TestProviders_ReadARunsState(t *testing.T) {
	hub, err := parseGitHub([]byte(`[{"databaseId":1,"status":"queued","conclusion":""},{"databaseId":2,"status":"completed","conclusion":"success"},{"databaseId":3,"status":"completed","conclusion":"timed_out"},{"databaseId":4,"status":"completed","conclusion":"cancelled"}]`))
	if err != nil {
		t.Fatal(err)
	}
	lab, err := parseGitLab([]byte(`[{"id":1,"status":"waiting_for_resource","ref":"main"},{"id":2,"status":"success","ref":"v1.2.3"},{"id":3,"status":"failed","ref":"main"},{"id":4,"status":"manual","ref":"main"}]`))
	if err != nil {
		t.Fatal(err)
	}
	for _, runs := range [][]Run{hub, lab} {
		for i, want := range []State{Going, Green, Red, Cancelled} {
			if runs[i].State != want {
				t.Errorf("run %s is %v, want %v", runs[i].ID, runs[i].State, want)
			}
		}
	}
}
