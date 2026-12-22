// Package git provides functions for analyzing git history.
// It shells out to git commands rather than using a library for simplicity
// and to match the exact behavior of git itself.
package git

import (
	"bytes"
	"fmt"
	"os/exec"
	"regexp"
	"strings"

	"github.com/dsswift/release-damnit/pkg/contracts"
)

// Commit represents a parsed git commit.
type Commit struct {
	// SHA is the full commit hash.
	SHA string

	// ShortSHA is the first 7 characters of the hash.
	ShortSHA string

	// Type is the conventional commit type (feat, fix, chore, etc.).
	Type string

	// Scope is the conventional commit scope (optional).
	Scope string

	// Description is the commit message subject (without type/scope prefix).
	Description string

	// IsBreaking indicates a breaking change: a ! after the type or scope in the subject.
	IsBreaking bool

	// BreakingNote is what a breaking commit's BREAKING CHANGE: footer
	// says: how a user moves to it. Read only for a breaking commit.
	BreakingNote string

	// Files is the list of files changed by this commit.
	Files []string
}

// MergeInfo contains information about a merge commit.
type MergeInfo struct {
	// IsMerge is true if HEAD is a merge commit.
	IsMerge bool

	// MergeBase is the common ancestor of the merge (parent of first parent).
	MergeBase string

	// MergeHead is the tip of the merged branch (second parent).
	MergeHead string

	// HeadSHA is the SHA of HEAD.
	HeadSHA string
}

// conventionalCommitRegex parses conventional commit messages.
// Format: type(scope)!: description  OR  type!: description  OR  type: description
var conventionalCommitRegex = regexp.MustCompile(`^(\w+)(?:\(([^)]+)\))?(!)?\s*:\s*(.+)$`)

// AnalyzeHead determines if HEAD is a merge commit and returns merge information.
func AnalyzeHead(repoPath string) (*MergeInfo, error) {
	contracts.RequireNotEmpty(repoPath, "repoPath")

	info := &MergeInfo{}

	// Get HEAD SHA
	headSHA, err := runGit(repoPath, "rev-parse", "HEAD")
	if err != nil {
		return nil, fmt.Errorf("failed to get HEAD: %w", err)
	}
	info.HeadSHA = headSHA

	// Try to get second parent (HEAD^2) - if this fails, it's not a merge commit
	mergeHead, err := runGit(repoPath, "rev-parse", "HEAD^2")
	if err != nil {
		// Not a merge commit - fall back to HEAD~1..HEAD
		info.IsMerge = false
		return info, nil
	}

	info.IsMerge = true
	info.MergeHead = mergeHead

	// Get merge base (common ancestor)
	firstParent, err := runGit(repoPath, "rev-parse", "HEAD^1")
	if err != nil {
		return nil, fmt.Errorf("failed to get first parent: %w", err)
	}

	mergeBase, err := runGit(repoPath, "merge-base", firstParent, mergeHead)
	if err != nil {
		return nil, fmt.Errorf("failed to get merge base: %w", err)
	}
	info.MergeBase = mergeBase

	return info, nil
}

// ResolvePushBase resolves ref to a full SHA when it names a commit that HEAD
// descends from. It reports false for an empty ref, the all-zero SHA a push
// that creates a branch carries, a commit the clone does not have, and a
// commit HEAD does not descend from (a force push).
func ResolvePushBase(repoPath, ref string) (string, bool) {
	contracts.RequireNotEmpty(repoPath, "repoPath")

	if strings.Trim(ref, "0") == "" {
		return "", false
	}
	sha, err := runGit(repoPath, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return "", false
	}
	if _, err := runGit(repoPath, "merge-base", "--is-ancestor", sha, "HEAD"); err != nil {
		return "", false
	}
	return sha, true
}

// GetCommitsInRange returns all commits in the range base..head (exclusive of base).
// If head is empty, it defaults to HEAD.
func GetCommitsInRange(repoPath, base, head string) ([]*Commit, error) {
	contracts.RequireNotEmpty(repoPath, "repoPath")
	contracts.RequireNotEmpty(base, "base")

	if head == "" {
		head = "HEAD"
	}

	// Get commit list with format: SHA|subject
	rangeSpec := fmt.Sprintf("%s..%s", base, head)
	output, err := runGit(repoPath, "log", "--format=%H|%s", "--reverse", rangeSpec)
	if err != nil {
		return nil, fmt.Errorf("failed to get commits in range %s: %w", rangeSpec, err)
	}

	if output == "" {
		return nil, nil
	}

	lines := strings.Split(output, "\n")
	var commits []*Commit

	for _, line := range lines {
		if line == "" {
			continue
		}

		parts := strings.SplitN(line, "|", 2)
		if len(parts) != 2 {
			continue
		}

		sha := parts[0]
		subject := parts[1]

		commit := parseCommit(sha, subject)
		if err := readBreakingNote(repoPath, commit); err != nil {
			return nil, err
		}

		// Get changed files for this commit
		files, err := getChangedFiles(repoPath, sha)
		if err != nil {
			return nil, fmt.Errorf("failed to get changed files for %s: %w", sha[:7], err)
		}
		commit.Files = files

		commits = append(commits, commit)
	}

	return commits, nil
}

// GetHeadAlone returns HEAD as the one commit to analyze when it is the repository's first commit,
// so a repository's first push is released like any other. It returns nothing when HEAD has a parent.
func GetHeadAlone(repoPath string) ([]*Commit, error) {
	contracts.RequireNotEmpty(repoPath, "repoPath")

	if _, err := runGit(repoPath, "rev-parse", "--verify", "--quiet", "HEAD^"); err == nil {
		return nil, nil
	}
	output, err := runGit(repoPath, "log", "-1", "--format=%H|%s", "HEAD")
	if err != nil {
		return nil, fmt.Errorf("failed to read HEAD: %w", err)
	}
	parts := strings.SplitN(output, "|", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("unexpected log line for HEAD: %q", output)
	}
	commit := parseCommit(parts[0], parts[1])
	if err := readBreakingNote(repoPath, commit); err != nil {
		return nil, err
	}
	files, err := getChangedFiles(repoPath, parts[0])
	if err != nil {
		return nil, fmt.Errorf("failed to get changed files for %s: %w", commit.ShortSHA, err)
	}
	commit.Files = files
	return []*Commit{commit}, nil
}

// parseCommit parses a commit SHA and subject into a Commit struct.
func parseCommit(sha, subject string) *Commit {
	commit := &Commit{
		SHA:      sha,
		ShortSHA: sha[:7],
	}

	// Try to parse as conventional commit
	matches := conventionalCommitRegex.FindStringSubmatch(subject)
	if matches != nil {
		commit.Type = strings.ToLower(matches[1])
		commit.Scope = matches[2]
		commit.IsBreaking = matches[3] == "!"
		commit.Description = matches[4]
	} else {
		// Not a conventional commit - treat as unknown type
		commit.Type = ""
		commit.Description = subject
	}

	return commit
}

// readBreakingNote reads a breaking commit's BREAKING CHANGE: footer
// into its note; any other commit is left alone.
func readBreakingNote(repoPath string, commit *Commit) error {
	if !commit.IsBreaking {
		return nil
	}
	body, err := runGit(repoPath, "log", "-1", "--format=%B", commit.SHA)
	if err != nil {
		return fmt.Errorf("failed to read the message of %s: %w", commit.ShortSHA, err)
	}
	commit.BreakingNote = BreakingNote(body)
	return nil
}

// breakingFooter starts a BREAKING CHANGE footer, in either spelling the
// conventional commits spec allows.
var breakingFooter = regexp.MustCompile(`^BREAKING[ -]CHANGE: ?(.*)$`)

// trailerLine starts another footer, such as Work: or Signed-off-by:.
var trailerLine = regexp.MustCompile(`^[A-Za-z][A-Za-z-]*: `)

// BreakingNote is what a commit message's BREAKING CHANGE: footer says,
// its wrapped lines joined into one, or empty when it has none. The footer
// runs to a blank line or the next footer.
func BreakingNote(message string) string {
	var note []string
	in := false
	for _, line := range strings.Split(message, "\n") {
		line = strings.TrimRight(line, "\r ")
		if !in {
			if m := breakingFooter.FindStringSubmatch(line); m != nil {
				in = true
				if s := strings.TrimSpace(m[1]); s != "" {
					note = append(note, s)
				}
			}
			continue
		}
		if strings.TrimSpace(line) == "" || trailerLine.MatchString(line) {
			break
		}
		note = append(note, strings.TrimSpace(line))
	}
	return strings.Join(note, " ")
}

// getChangedFiles returns the list of files changed by a commit.
func getChangedFiles(repoPath, sha string) ([]string, error) {
	// --root lists a first commit's files against the empty tree; without it a commit with no parent lists none.
	output, err := runGit(repoPath, "diff-tree", "--root", "--no-commit-id", "--name-only", "-r", sha)
	if err != nil {
		return nil, err
	}

	if output == "" {
		return nil, nil
	}

	files := strings.Split(output, "\n")
	var result []string
	for _, f := range files {
		if f != "" {
			result = append(result, f)
		}
	}
	return result, nil
}

// runGit executes a git command and returns stdout as a string.
func runGit(repoPath string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = repoPath

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		return "", fmt.Errorf("git %s failed: %v\nstderr: %s", strings.Join(args, " "), err, stderr.String())
	}

	return strings.TrimSpace(stdout.String()), nil
}

// IsValidSHA checks if a string looks like a valid git SHA.
func IsValidSHA(sha string) bool {
	if len(sha) < 7 || len(sha) > 40 {
		return false
	}
	for _, c := range sha {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}
