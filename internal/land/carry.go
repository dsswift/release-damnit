package land

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/dsswift/release-damnit/internal/git"
	"github.com/dsswift/release-damnit/internal/proof"
)

// A check that passed on a landing carries to the next attempt when the
// remote main moved under it, as long as main's new commits touch none of
// the files the change touches (RD-5004, point 4). Each of those commits
// landed with a proof of its own, so the tree that lands now differs from
// the tree the check passed on only by work that was checked where it
// landed. A change whose files main also changed is checked again.

// passed is one tree the check passed on during this landing: the remote
// main it was built on, and the change it carried.
type passed struct {
	base   string // the remote main the checked tree stood on
	change string // the hash of the change's own diff
	check  string // the command that passed
}

// change is what this landing adds on top of the remote main: its diff
// from `from` (the merge base, or the remote main after a rebase) to head.
type change struct {
	base, from, head string
}

// changeOf reads the change's files and the hash of its diff. Main's new
// commits that touch none of those files leave the diff byte for byte the same.
func (l *lander) changeOf(c change) (files []string, id string, err error) {
	names, err := git.OutputNUL(l.root, "diff", "--name-only", "-z", c.from, c.head)
	if err != nil {
		return nil, "", err
	}
	diff, err := git.Raw(l.root, "diff", "--binary", c.from, c.head)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(diff)
	return names, hex.EncodeToString(sum[:]), nil
}

// carried returns a proof for tree when a check this landing already ran
// still holds: the same change, on a remote main that only moved forward,
// by commits that touch none of the change's files.
func (l *lander) carried(tree, check string) (proof.Proof, bool, error) {
	if l.at.head == "" {
		return proof.Proof{}, false, nil
	}
	files, id, err := l.changeOf(l.at)
	if err != nil {
		return proof.Proof{}, false, err
	}
	for _, p := range l.passed {
		if p.check != check || p.change != id || !l.isAncestor(p.base, l.at.base) {
			continue
		}
		moved, err := git.OutputNUL(l.root, "diff", "--name-only", "-z", p.base, l.at.base)
		if err != nil {
			return proof.Proof{}, false, err
		}
		if shared := overlap(files, moved); len(shared) > 0 {
			l.logf("%s/%s changed %s, which this change also touches; running the check again", l.Remote, l.Main, strings.Join(shared, ", "))
			continue
		}
		n, _ := l.count(p.base + ".." + l.at.base)
		if err := l.resolveSigner(); err != nil {
			return proof.Proof{}, false, err
		}
		signed, err := l.signer.Sign(proof.Statement{Tree: tree, Check: check, Result: proof.ResultPass, Time: time.Now()})
		if err != nil {
			return proof.Proof{}, false, err
		}
		l.logf("%s/%s moved by %d commit(s) that touch none of this change's files; the check that passed carries to tree %s", l.Remote, l.Main, n, short(tree))
		return signed, true, nil
	}
	return proof.Proof{}, false, nil
}

// remember notes that the check passed on the change as it stands now.
func (l *lander) remember(check string) error {
	if l.at.head == "" {
		return nil
	}
	_, id, err := l.changeOf(l.at)
	if err != nil {
		return err
	}
	l.passed = append(l.passed, passed{base: l.at.base, change: id, check: check})
	return nil
}

func overlap(a, b []string) []string {
	in := make(map[string]bool, len(a))
	for _, f := range a {
		in[f] = true
	}
	var shared []string
	for _, f := range b {
		if in[f] {
			shared = append(shared, f)
		}
	}
	return shared
}
