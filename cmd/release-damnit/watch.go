package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/dsswift/release-damnit/internal/git"
	"github.com/dsswift/release-damnit/internal/release"
	"github.com/dsswift/release-damnit/internal/watch"
)

func runWatch(args []string) int {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	remote := fs.String("remote", "origin", "Remote the commit landed on")
	branch := fs.String("branch", "main", "Branch the commit landed on")
	until := fs.String("until", "", "Branch a deployment follows (default: the remote's proven, then released; with neither, green runs are the release)")
	provider := fs.String("provider", "auto", "Where the pipelines run: auto, github (through gh), or gitlab (through glab)")
	timeout := fs.Duration("timeout", time.Hour, "The longest to wait")
	every := fs.Duration("interval", 30*time.Second, "The pause between looks")
	var live pathList
	fs.Var(&live, "live", "Shell command that prints a running copy's version; wait until it is one that holds the commit (repeatable)")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), `Usage: release-damnit watch [commit] [options]

Wait until a landed commit (default: HEAD) is out, and always end:

  exit 0  the branch a deployment follows holds the commit, and every --live
          command prints a version that holds it
  exit 1  the newest run of a workflow that holds the commit failed, or no
          such run is left and the commit is not out
  exit 3  the time ran out

A newer push that holds the commit carries it, so its runs are the ones read.

Options:`)
		fs.PrintDefaults()
	}
	// The commit may come before the options as well as after them.
	commit := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		commit, args = args[0], args[1:]
	}
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	if fs.NArg() > 1 || (fs.NArg() == 1 && commit != "") {
		fs.Usage()
		return 2
	}
	if fs.NArg() == 1 {
		commit = fs.Arg(0)
	}
	if commit == "" {
		commit = "HEAD"
	}
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, watch.Prefix+err.Error())
		return 1
	}
	runs := watch.GitHubRuns
	if release.DetectProvider(*provider, git.WebURL(wd, *remote)) == "gitlab" {
		runs = watch.GitLabRuns
	}
	err = watch.Wait(watch.Options{
		Dir: wd, Commit: commit, Remote: *remote, Branch: *branch, Until: *until, Live: live,
		Runs: func() ([]watch.Run, error) { return runs(wd) },
		RunLive: func(command string) (string, error) {
			out, err := exec.Command("sh", "-c", command).Output()
			return string(out), err
		},
		Every: *every, Settle: 3 * time.Minute, Timeout: *timeout, Out: os.Stderr,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, watch.Prefix+err.Error())
		if errors.Is(err, watch.ErrTimeout) {
			return 3
		}
		return 1
	}
	return 0
}
