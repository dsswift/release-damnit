package land

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/dsswift/release-damnit/internal/config"
	"github.com/dsswift/release-damnit/internal/git"
	"github.com/dsswift/release-damnit/internal/proof"
)

// ErrTreeChanged is returned when the working tree changed while the check
// ran, so its result belongs to no one tree. The check passed; nothing was
// kept.
var ErrTreeChanged = errors.New("the working tree changed while the check ran, so its proof was not kept")

// CheckOptions configures Check.
type CheckOptions struct {
	// Dir is any directory inside the repository.
	Dir string
	// TempDir holds scratch files. Empty means os.TempDir().
	TempDir string
	// Out receives the check's output.
	Out io.Writer
}

// Check runs the repository's check in its working tree, as it is now, and
// on a pass keeps a signed proof for the tree that working tree would
// commit. A landing of exactly that tree then uses the proof and does not
// run the check again (proof.go). It pushes nothing and writes no note.
func Check(opts CheckOptions) (proof.Proof, error) {
	if opts.TempDir == "" {
		opts.TempDir = os.TempDir()
	}
	if opts.Out == nil {
		opts.Out = io.Discard
	}
	root, err := git.Toplevel(opts.Dir)
	if err != nil {
		return proof.Proof{}, err
	}
	data, err := os.ReadFile(filepath.Join(root, config.ConfigFile))
	if err != nil {
		return proof.Proof{}, fmt.Errorf("could not read %s: %w", config.ConfigFile, err)
	}
	check, err := config.ParseCheck(data)
	if err != nil {
		return proof.Proof{}, err
	}
	if check == "" {
		return proof.Proof{}, proof.ErrNoCheck
	}
	signer, err := proof.GitSigner(root, opts.TempDir)
	if err != nil {
		return proof.Proof{}, err
	}
	before, err := proof.WorkTree(root, opts.TempDir)
	if err != nil {
		return proof.Proof{}, err
	}
	if err := runCheck(root, check, opts.Out); err != nil {
		return proof.Proof{}, fmt.Errorf("%w: %s: %v", ErrCheckFailed, check, err)
	}
	after, err := proof.WorkTree(root, opts.TempDir)
	if err != nil {
		return proof.Proof{}, err
	}
	if after != before {
		return proof.Proof{}, ErrTreeChanged
	}
	p, err := signer.Sign(proof.Statement{Tree: before, Check: check, Result: proof.ResultPass, Time: time.Now()})
	if err != nil {
		return proof.Proof{}, err
	}
	if err := proof.Keep(root, p); err != nil {
		return proof.Proof{}, err
	}
	return p, nil
}
