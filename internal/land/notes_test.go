package land

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const mapRef = "refs/notes/map"

// newNotedWorld is a proved world whose config names one landing note.
func newNotedWorld(t *testing.T, command string) provedWorld {
	t.Helper()
	w := newProvedWorld(t, "true")
	write(t, w.a, "note.sh", command)
	commit(t, w.a, "release-please-config.json",
		`{"check": "true", "landing-notes": {"`+mapRef+`": "sh note.sh"}, "packages": {".": {"component": "app"}}}`, "chore: name a landing note")
	run(t, w.a, "push", "-q", "origin", "main")
	run(t, w.b, "pull", "-q", "--rebase", "origin", "main")
	return w
}

// remoteNote is the landing note on a commit of the remote, byte for byte.
func (w provedWorld) remoteNote(t *testing.T, rev string) string {
	t.Helper()
	blob, err := exec.Command("git", "-C", w.remote, "notes", "--ref", mapRef, "list", rev).Output()
	if err != nil {
		return ""
	}
	out, err := exec.Command("git", "-C", w.remote, "cat-file", "blob", strings.TrimSpace(string(blob))).Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestNotes_ALandingCarriesWhatTheCommandPrintsSigned(t *testing.T) {
	// Spaces and blank lines git notes would tidy, on the commit that lands.
	w := newNotedWorld(t, "echo of $(git rev-parse HEAD); printf 'a  \\n\\n\\nb\\n'; echo working >&2")
	for _, branch := range []string{"", "topic"} {
		if branch != "" {
			run(t, w.a, "checkout", "-q", "-b", branch)
		}
		commit(t, w.a, "a"+branch+".txt", "a\n", "feat: from a")
		out, err := land(t, w.a, Options{Branch: branch})
		if err != nil {
			t.Fatalf("land: %v\n%s", err, out)
		}
		w.verifyRemote(t)
		text, sig, signed := strings.Cut(w.remoteNote(t, "main"), "-----BEGIN SSH SIGNATURE-----")
		if want := "of " + w.remoteMain(t) + "\na  \n\n\nb\n"; !signed || text != want {
			t.Errorf("the note says %q, want %q signed", text, want)
		}
		sigFile := filepath.Join(t.TempDir(), "sig")
		if err := os.WriteFile(sigFile, []byte("-----BEGIN SSH SIGNATURE-----"+sig), 0o600); err != nil {
			t.Fatal(err)
		}
		for namespace, holds := range map[string]bool{mapRef: true, "refs/notes/other": false} {
			cmd := exec.Command("ssh-keygen", "-Y", "check-novalidate", "-n", namespace, "-s", sigFile)
			cmd.Stdin = strings.NewReader(text)
			if out, err := cmd.CombinedOutput(); (err == nil) != holds {
				t.Errorf("the signature in %s: %v\n%s", namespace, err, out)
			}
		}
	}
}

func TestNotes_ACommandReadsTheNoteBeforeAndMayLeaveNone(t *testing.T) {
	w := newNotedWorld(t, `git notes --ref `+mapRef+` list | grep -q . || echo first`)
	commit(t, w.a, "a.txt", "a\n", "feat: from a")
	if out, err := land(t, w.a, Options{}); err != nil {
		t.Fatalf("land: %v\n%s", err, out)
	}
	// b has never seen the note: land brings it before the command runs.
	run(t, w.b, "pull", "-q", "--rebase", "origin", "main")
	commit(t, w.b, "b.txt", "b\n", "feat: from b")
	if out, err := land(t, w.b, Options{}); err != nil {
		t.Fatalf("land: %v\n%s", err, out)
	}
	if first, second := w.remoteNote(t, "main^"), w.remoteNote(t, "main"); !strings.HasPrefix(first, "first\n") || second != "" {
		t.Errorf("the notes are %q, then %q", first, second)
	}
}

func TestNotes_AFailedCommandPushesNothing(t *testing.T) {
	w := newNotedWorld(t, "echo half; exit 3")
	before := w.remoteMain(t)
	commit(t, w.a, "a.txt", "a\n", "feat: from a")
	if out, err := land(t, w.a, Options{}); !errors.Is(err, ErrNoteFailed) {
		t.Fatalf("err = %v, want ErrNoteFailed\n%s", err, out)
	}
	if w.remoteMain(t) != before || w.remoteNote(t, "main") != "" {
		t.Error("a failed command pushed")
	}
}

func TestNotes_ARaceOnTheNotesAloneKeepsBoth(t *testing.T) {
	w := newNotedWorld(t, "echo mine")
	marker := filepath.Join(t.TempDir(), "raced")
	hooks := run(t, w.a, "rev-parse", "--path-format=absolute", "--git-path", "hooks")
	write(t, hooks, "pre-push", `#!/bin/sh
if [ ! -f "`+marker+`" ]; then
  touch "`+marker+`"
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
  git -C "`+w.b+`" notes --ref `+mapRef+` add -f -m other HEAD >&2
  git -C "`+w.b+`" push -q origin `+mapRef+`:`+mapRef+` >&2
fi
exit 0
`)
	commit(t, w.a, "a.txt", "a\n", "feat: from a")
	if out, err := land(t, w.a, Options{}); err != nil {
		t.Fatalf("land: %v\n%s", err, out)
	}
	if mine, other := w.remoteNote(t, "main"), w.remoteNote(t, "main^"); !strings.HasPrefix(mine, "mine\n") || other != "other\n" {
		t.Errorf("the notes are %q and %q", mine, other)
	}
}

func TestNotes_AProvenLandingRunsNoCommand(t *testing.T) {
	w := newNotedWorld(t, "echo ran")
	commit(t, w.a, "a.txt", "a\n", "feat: from a")
	attest(t, w.a)
	out, err := land(t, w.a, Options{Proven: true})
	if err != nil {
		t.Fatalf("land: %v\n%s", err, out)
	}
	if note := w.remoteNote(t, "main"); note != "" || !strings.Contains(out, "writes none") {
		t.Errorf("the note is %q\n%s", note, out)
	}
}
