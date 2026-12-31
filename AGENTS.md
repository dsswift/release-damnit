# release-damnit

## Project Overview

A drop-in replacement for Release Please that correctly traverses merge commits.

Release Please has a fundamental bug (#1533): GitHub's API returns commits in chronological order, not topological order. When you merge a feature branch to main with `--no-ff`, RP only sees the merge commit tip, missing all the commits that came in through the merge.

release-damnit uses your existing Release Please configuration but reads git history directly using `git log` instead of relying on GitHub's broken API.

## Key Behaviors

- Reads `release-please-config.json` and `release-please-manifest.json` unchanged
- Updates VERSION files and CHANGELOG.md in the same format
- Creates GitHub releases with Release Please's tag naming (`{component}-v{version}`, or `v{version}` with `include-component-in-tag: false`)
- Commands beside the default release run: `check-commit`, `check-commits`, `commit`, `land`, `check`, `attest`, `verify`, `sync`, `hooks`, `publish`, `watch`, `init` (see README.md)
- `land` runs the config's `check` on exactly the tree that lands and signs a landing proof (a git note under `refs/notes/release-damnit`, SSH signature namespace `release-damnit-landing`), pushed atomically with main; `verify` checks it in the pipeline against the estate's allowed signers (README, "The landing proof", "Verifying"). `attest` and `land --proven` are the same proof for a lander whose check runs away from its keys: attest signs a check that passed elsewhere, and land --proven pushes only a proven HEAD, runs no check, and exits 3 when main moved (README, "A check that runs away from the keys"). `check` runs the config's check in the working tree and keeps a signed proof for that tree under the git directory; land uses a kept proof of exactly its landing tree, signed by its own key, instead of running the check again (README, "Check while you work, land in seconds")
- `land` also writes the config's `landing-notes`: what each command prints in a checkout of the landing commit, signed in the namespace of its notes ref and pushed in the same atomic push. `land --proven` runs none of them (`internal/land/notes.go`; README, "Landing notes")
- Correctly traverses merge commits to find all conventional commits
- Checks every commit, in the hook and on `land`, against the commit rules: a conventional header, a scope that names the one package it touches, and, where a commit names an item or its lines, that a `Work:` trailer names only item keys, of any program, and a `Meets:` trailer only lines of the items the commit names. The repo's `vantage.yaml` kinds turn the check on and never limit which items a commit names. A commit never has to name an item or say `Meets:` (README, "Work Items")

## Testing

`make land` runs `release-damnit land`, which runs the config's `check` (`make check`: vet, gofmt, every test) and signs its proof.

```bash
# Unit tests (fast, no git needed)
go test ./internal/... -short

# Integration tests (creates temp git repos)
go test ./internal/... -run Integration

# All tests with coverage
go test ./... -coverprofile=coverage.out
```

## Architecture

Decisions live in the Vantage registry `vantage.yaml` names (`RD`). Read them before changing what they govern; `RD-5004` is the landing proof.

## Install

After a release lands, install it on this machine where the path finds it first: `GOBIN="$(dirname "$(command -v release-damnit)")" go install github.com/dsswift/release-damnit/cmd/release-damnit@latest`.