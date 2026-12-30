package proof

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/dsswift/release-damnit/internal/config"
	"github.com/dsswift/release-damnit/internal/git"
)

// AttachText signs text and writes it, followed by its armored signature, as
// the note on commit under a notes ref, replacing any note there. The
// signature covers the text exactly, in a namespace named for the ref, so a
// note signed for one ref never passes as another's.
func (sg Signer) AttachText(dir, ref, commit, text string) error {
	if strings.Contains(text, sigBegin) {
		return errors.New("the text of a signed note cannot itself hold a signature")
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	sig, err := sg.signText(text, ref)
	if err != nil {
		return err
	}
	// git notes tidies the spaces of a message it is given, which would break
	// the signature, and copies a blob as it is.
	cmd := exec.Command("git", "hash-object", "-w", "--stdin")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(text + sig)
	blob, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("could not store the note for %s: %w", ref, err)
	}
	_, err = git.Output(dir, "notes", "--ref", ref, "add", "--force", "-C", strings.TrimSpace(string(blob)), commit)
	return err
}

// LandingNotesAt are the landing notes the repository names at rev.
func LandingNotesAt(dir, rev string) ([]config.LandingNote, error) {
	data, held, err := configAt(dir, rev)
	if err != nil || !held {
		return nil, err
	}
	return config.ParseLandingNotes(data)
}
