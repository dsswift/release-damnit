package proof

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/dsswift/release-damnit/internal/git"
)

// KeptDir is where a repository's kept proofs live, under its git common
// directory, one file per tree. They are this machine's own: never pushed,
// never shared.
const KeptDir = "release-damnit/proven"

// Keep stores p for its tree, so a landing of that same tree later can use
// it instead of running the check again.
func Keep(dir string, p Proof) error {
	path, err := keptPath(dir, p.Statement.Tree)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(p.Note()), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Kept returns the proof kept for tree, and false when there is none or it
// cannot be read. The caller still checks that it holds and names the check.
func Kept(dir, tree string) (Proof, bool) {
	path, err := keptPath(dir, tree)
	if err != nil {
		return Proof{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Proof{}, false
	}
	p, err := Parse(string(data))
	if err != nil || p.Statement.Tree != tree {
		return Proof{}, false
	}
	return p, true
}

func keptPath(dir, tree string) (string, error) {
	if !validTree(tree) {
		return "", fmt.Errorf("%q is not a tree hash", tree)
	}
	common, err := git.Output(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	return filepath.Join(common, KeptDir, tree), nil
}

func validTree(tree string) bool {
	if len(tree) != 40 && len(tree) != 64 {
		return false
	}
	return strings.Trim(tree, "0123456789abcdef") == ""
}

// WorkTree is the tree the working tree in dir would commit: every tracked
// and untracked file git does not ignore, as it is on disk now. It builds
// that tree in a copy of the index, so the real index is never touched.
func WorkTree(dir, tempDir string) (string, error) {
	index, err := git.Output(dir, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(tempDir, "release-damnit-index-*")
	if err != nil {
		return "", err
	}
	scratch := f.Name()
	f.Close()
	defer os.Remove(scratch)
	if data, err := os.ReadFile(index); err == nil {
		// The real index's file stats spare git hashing every file again.
		if err := os.WriteFile(scratch, data, 0o600); err != nil {
			return "", err
		}
	} else if errors.Is(err, os.ErrNotExist) {
		os.Remove(scratch)
	} else {
		return "", err
	}
	if _, err := withIndex(dir, scratch, "add", "-A"); err != nil {
		return "", err
	}
	return withIndex(dir, scratch, "write-tree")
}

func withIndex(dir, index string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); name != "GIT_INDEX_FILE" {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out)), nil
}
