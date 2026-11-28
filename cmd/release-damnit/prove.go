package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/dsswift/release-damnit/internal/land"
)

const provePrefix = "release-damnit check: "

func runProve(args []string) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), `Usage: release-damnit check

Run the repository's check (release-please-config.json "check") in the
working tree, as it is now. When it passes and the tree did not change while
it ran, sign a landing proof for the tree the working tree would commit, with
your SSH signing key, and keep it on this machine. Commit exactly those files
and release-damnit land uses that proof instead of running the check again.
It pushes nothing.`)
		fs.PrintDefaults()
	}
	if code, ok := parseFlags(fs, args); !ok {
		return code
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return 2
	}
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, provePrefix+err.Error())
		return 1
	}
	p, err := land.Check(land.CheckOptions{Dir: wd, Out: os.Stdout})
	switch {
	case errors.Is(err, land.ErrTreeChanged):
		fmt.Fprintln(os.Stderr, provePrefix+err.Error()+"; land will run the check")
		return 0
	case err != nil:
		fmt.Fprintln(os.Stderr, provePrefix+err.Error())
		return 1
	}
	st := p.Statement
	fmt.Printf("%s%q passed on tree %s; kept its proof, so land will not run it again for this tree\n", provePrefix, st.Check, short(st.Tree))
	return 0
}
