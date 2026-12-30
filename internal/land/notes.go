package land

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/dsswift/release-damnit/internal/proof"
)

// ErrNoteFailed is returned when a command the repository names for a landing
// note fails. Nothing was pushed.
var ErrNoteFailed = errors.New("a landing note could not be written, so nothing was pushed")

// writeNotes writes each landing note the repository names at commit: what
// its command prints in dir, a checkout of commit, signed with the lander's
// key. A command that prints nothing leaves no note. The notes ref is first
// made a copy of the remote's, so a command can read the notes of the
// landings before this one, and the new note goes on top of them.
//
// A proven landing runs nothing the repository names, so it writes none.
func (l *lander) writeNotes(commit, dir string) error {
	l.noted = map[string]string{}
	notes, err := proof.LandingNotesAt(l.root, commit)
	if err != nil || len(notes) == 0 {
		return err
	}
	if l.Proven {
		l.logf("a proven landing runs no command, so it writes none of the %d landing note(s) the repository names", len(notes))
		return nil
	}
	if err := l.resolveSigner(); err != nil {
		return err
	}
	for _, n := range notes {
		base, err := proof.FetchNotes(l.root, l.Remote, n.Ref)
		if err != nil {
			return err
		}
		l.logf("writing the landing note %s: %s", n.Ref, n.Command)
		var text bytes.Buffer
		if err := runShell(dir, n.Command, &text, l.Out); err != nil {
			return fmt.Errorf("%w: %s: %v", ErrNoteFailed, n.Command, err)
		}
		if strings.TrimSpace(text.String()) == "" {
			l.logf("%s has nothing to keep with this landing", n.Ref)
			continue
		}
		if err := l.signer.AttachText(l.root, n.Ref, commit, text.String()); err != nil {
			return fmt.Errorf("%w: %s: %v", ErrNoteFailed, n.Ref, err)
		}
		l.noted[n.Ref] = base
	}
	return nil
}
