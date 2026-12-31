# release-damnit

A drop-in replacement for Release Please that correctly traverses merge commits, plus the commit tooling around it: a commit-msg check, a landing command, and a publish step that tags the commit that carries the new version.

## Why?

Release Please has a [known bug](https://github.com/googleapis/release-please/issues/1533): GitHub's API returns commits in chronological order, not topological order. When you merge a feature branch to main with `--no-ff`, Release Please only sees the merge commit tip, missing all the commits that came through the merge.

release-damnit uses your existing Release Please configuration but reads git history directly using `git log` instead of relying on GitHub's API.

## The Flow

Every repo, monorepo or single, works the same way:

1. Work on `main`. Each commit touches one package, and its scope is that package. The commit-msg hook (`release-damnit hooks`) checks this on every commit. `release-damnit commit` can split and word the commits for you.
2. `release-damnit land` puts the commits on the remote main. It rebases onto whatever landed meanwhile, checks the commits again, runs the repository's full check on exactly what lands, signs a proof that it passed, and pushes the commits and the proof together.
3. On the push, CI runs the action with `verify: 'true'` and `publish: 'true'`. It first checks the landing proof, so a change nobody checked never releases. Then it bumps the versions, commits them, tags that commit, pushes, and creates the releases.

New single repos get all of this from `release-damnit init`.

## Installation

### As a GitHub Action

```yaml
- uses: dsswift/release-damnit@v1.9.2
  with:
    token: ${{ secrets.GITHUB_TOKEN }}
    # Release every commit since each package's last release.
    since-last-release: 'true'
```

Both `since-last-release` and `since` read history, so check out with
`fetch-depth: 0`. `since: ${{ github.event.before }}` releases only the
commits in the push instead; a commit a failed or skipped run missed is then
never released. `since-last-release` reads from each package's last release
tag, so nothing after a release is ever missed.

### As a CLI

```bash
# Download binary (linux-amd64, linux-arm64, darwin-amd64, darwin-arm64, windows-amd64.exe)
curl -sSL https://github.com/dsswift/release-damnit/releases/latest/download/release-damnit-linux-amd64 -o release-damnit
chmod +x release-damnit

# Or build from source
go install github.com/dsswift/release-damnit/cmd/release-damnit@latest
```

## Usage

```bash
# Dry run - see what would be bumped
release-damnit --dry-run

# Run versioning (updates VERSION files, extra-files, manifests, changelogs)
release-damnit

# Also create GitHub releases
release-damnit --create-releases

# Analyze every commit after a given one, e.g. the branch tip before a push
release-damnit --since 1a2b3c4 --dry-run

# Analyze each package from its last release tag
release-damnit --since-last-release --dry-run

# Write the release report for a later step (publish reads it)
release-damnit --since 1a2b3c4 --report-file report.json
```

With no command, release-damnit runs the release analysis above. Its flags and output are unchanged. The first argument can instead name a command:

| Command | What it does |
|---------|--------------|
| `check-commit <msgfile>` | Checks a commit message against the staged files. This is the commit-msg hook. |
| `check-commits <range>` | Checks every non-merge commit in a revision range, e.g. `origin/main..HEAD`. |
| `commit` | Commits the pending changes. Claude groups the files and writes messages that pass the commit rules. |
| `land [branch]` | Runs the check, signs its proof, and lands main's local commits, or a branch as one `--no-ff` merge. |
| `check` | Runs the check in the working tree and keeps a signed proof for that tree, so land of the same tree does not run it again. |
| `attest` | Signs a landing proof for HEAD's tree whose check passed elsewhere, for `land --proven`. |
| `verify` | Checks that the commit being released carries a landing proof from an allowed signer. A pipeline's first step. |
| `sync [dir...]` | Fast-forwards local main to the remote main, carrying uncommitted changes forward. |
| `hooks` | Installs the commit-msg hook. |
| `publish` | Commits the version files, tags that commit, pushes, and creates the releases. |
| `init` | Scaffolds a single GitHub repo: config, manifest, workflow, hook. |

`release-damnit <command> -h` prints a command's options.

### Output Example

```
Analyzing merge commit abc1234...
Merge range: def5678..ghi9012 (5 commits)

Package analysis:
  beacon         → minor (feat) [2 commits]
  beacon-web     → patch (fix)  [1 commit]
  sandbox-portal → patch (fix)  [1 commit]

Updating:
  workloads/beacon/VERSION: 0.1.119 → 0.2.0
  workloads/beacon/clients/web/VERSION: 0.1.10 → 0.1.11
  platforms/sandbox/portal/VERSION: 0.1.46 → 0.1.47
```

## Commit Rules

`check-commit` and `check-commits` share one set of rules. Each problem prints as one line starting with `release-damnit check-commit:`, and the exit code is 1.

The header is `type(scope)!: description`. Scope and `!` are optional.

- The type must be in `types` (default `feat`, `fix`, `chore`, `docs`).
- `!` marks a breaking change and is allowed only on feat: `feat!: drop v1` or `feat(api)!: drop v1`. A breaking change says how a user moves to it, in a footer after a blank line: `BREAKING CHANGE: call /v2 in place of /v1` (or `BREAKING-CHANGE:`). The footer runs to a blank line or the next footer, such as `Work:`.
- The description is not empty, starts with a lowercase letter, has no trailing period, and is at most `subject-max-length` characters (default 50).

The scope must match the files:

| The commit's files touch | Scope |
|--------------------------|-------|
| One package | That package's `commit-scope`, else its `component`. Empty is fine when the config has only one package. |
| More than one package | Fails. Split it into one commit per package. |
| No package | One of `scopes`. Required when the config has more than one package. |

Files outside every package can ride along with one package's files. Deletions and both sides of a rename count. Merge, `Revert "`, `fixup!`, `squash!` and release commits (`chore: release ...`, `chore(release): ...`) pass without a check. A repo with no `release-please-config.json` gets only the header rules, and any scope.

### Work Items

A commit may name the work it is part of, and never has to: Vantage keeps the books from the commits that do. A repo turns the check on by naming its own kinds in the `vantage.yaml` at its root:

```yaml
roadmap: APP   # the kind its roadmap items are
work: APPW     # the kind its work items are
```

A commit names an item in any form Vantage reads, in the header or the body. The item may be of any program, not only the repo's own: a repo's code often serves another program's work, and the hub, which knows every key code its organization has, says which keys are items:

```text
feat(web): add the login page for #APPW-15
feat(web): add the login page

Fixes APPW-15

feat(web): add the login page

Work: APPW-15
```

- A `Work:` trailer, `#APPW-15`, a bare `APPW-15`, a forge's closing words (`Fixes`, `Closes`, `Resolves`, `Implements`, and their other forms), Jira's `APPW-15 #done`, and Linear's `Part of APP-4` all count.
- A key counts only as a whole word with an upper-case code. `XAPPW-15`, `APPW-15-2`, and `utf-8` name nothing.
- A `Work:` line must name only item keys, of any program (`Work: APPW-15, WEB-3`). Name several comma separated or on several lines. A key with a lower-case code (`appw-15`) is refused.
- Each value is a kind's key code (`APPW`), or a kind's address in a Vantage hub (`shop/work`, or its list `shop/work/work`). The repo's kinds never limit which items a commit names.
- Only the top-level `work:` and `roadmap:` keys are read. A `# comment` after a value is dropped.
- A commit that names no item passes. Work with no item files none, and a commit for it names none.
- A closing word (`Fixes APPW-15`) says the item is done, and Vantage then meets every code line of its Done when still open. A `Meets:` trailer is optional, for a part finished early: each line as the key, `#`, and its place in the list, from 1 (`Meets: APPW-15#2, APPW-15#3`), or `Meets: none`. A `Meets:` line may name only items the commit names.
- Commits that skip the check (merges, reverts, fixups, release commits) skip this rule too.

```text
$ git commit -m "feat(web): add the login page"
release-damnit check-commit: this commit changes 2 packages; split into one commit per package:
                               api: apps/api/session.go
                               web: apps/web/login.tsx
```

### The Hook

```bash
release-damnit hooks
```

In a repo with a `.husky/` directory, this makes `.husky/commit-msg` run `release-damnit check-commit "$1"` and removes any commitlint line. Other lines stay. Anywhere else, it writes a `commit-msg` git hook (linked worktrees included). That hook tells you how to install release-damnit when the binary is missing. Running it again changes nothing. It refuses to replace a commit-msg hook it did not write; `--force` replaces it.

## Committing

```bash
release-damnit commit             # plan, confirm, commit
release-damnit commit --dry-run   # show the plan only
release-damnit commit --staged    # plan only what is staged
release-damnit commit --yes       # commit without asking
release-damnit commit --work APPW-15 --meets APPW-15#2   # end every commit with these trailers
```

`commit` takes every modified, deleted, renamed and untracked (not ignored) file, or only the staged ones with `--staged`. It splits them by package with the same config the commit check reads, then asks Claude to group each package's files into commits and write the messages. The reply is checked before anything is committed: every file is in exactly one commit, each commit touches one package, and each message passes the [commit rules](#commit-rules). A plan that fails is sent back once with the problems; a second failure stops with nothing committed.

It shows the plan and asks before committing. Each commit is a plain `git commit`, so the hooks run. Only the plan's files go in each commit; anything else you have staged stays staged. If a commit fails, it stops and lists the commits it made. It never pushes; `land` does that.

Files that may hold secrets are skipped and listed, and never read or sent: `appsettings.json`, `local.settings.json`, `docker-compose.yml`, `.env`, `.env.*`, `credentials.json`. Commit their non-secret parts by hand.

`--work` names the items the commits are part of, when they are part of one, of any program (repeat it, or comma separate), and each commit ends with that `Work:` trailer. `--meets` goes with it where `vantage.yaml` names a kind: the Done when lines the commits meet (`APPW-15#2`), or `none`, written as a `Meets:` trailer.

It runs the `claude` CLI (Claude Code) in print mode with structured output. `--model` picks the model (default `haiku`). There is no other configuration.

## Landing

```bash
release-damnit land            # on main: land main's local commits
release-damnit land feature-x  # land a branch as one --no-ff merge
```

Options: `--remote` (default `origin`), `--main` (default `main`), `--attempts` (default 5).

On main, land fetches, rebases the local commits onto the remote main, runs the commit rules on them, and pushes. On a branch, it builds the `--no-ff` merge in a temporary worktree, so none of your working trees is checked out or reset. Then it pushes and moves local main to the merge, the way `sync` does. The temporary worktree is removed however land ends. A landing that is killed cannot remove its own, so it holds a lock beside it while it lives, and the next landing on the machine removes every one whose lock nobody holds.

When the push is rejected because main moved on the remote (a CI version commit, someone else's landing), land starts over on the new main. When the push is refused and main did not move, land stops and points you at the hook or server output. Land never force pushes and never skips hooks. When main is checked out with uncommitted changes to tracked files, often someone else's work in progress in a shared checkout, land does not rebase main in place. It lands main's commits as one `--no-ff` merge built in a temporary worktree, then fast-forwards main to it, carrying those changes forward. Land refuses uncommitted changes only on the branch it is landing, and on a branch it refuses a local main that is not checked out and holds commits that are neither on the remote nor copies of the branch's commits. A checked-out main with such commits is left for its own landing, with a note.

The check, in `land` and in `check`, runs below the person at the machine. On macOS it runs at the utility service class with throttled disk use (`taskpolicy -c utility -d throttle`), because `nice` there lowers neither the scheduling priority nor the disk. Elsewhere it runs under `nice -n 10`. Everything the check starts inherits this. A check is batch work: it uses every idle core and all the disk it can, and gives both up to whatever the person is doing. Several agents landing at once never crowd out the person's own apps.

### The landing proof

Testing happens where the change lands, before it lands. CI runs no tests, yet nobody can skip them: every landing leaves a signed proof that the check passed, and the release pipeline refuses a commit without one.

Name the repository's full check in `release-please-config.json`:

```json
{
  "check": "make check"
}
```

Before every push, land runs that command with `sh -c` in a checkout of exactly the tree that lands: your own checkout when it holds that tree with no changes to tracked files, otherwise the temporary merge worktree. The check must therefore work from a fresh checkout. Its output streams as it runs. When it fails, land stops and pushes nothing.

When it passes, land signs a statement with your SSH signing key, the one git signs with (`gpg.format ssh` and `user.signingkey`, a key file or `key::` literal, with its private half in the agent or on disk), under the SSH signature namespace `release-damnit-landing`. The signer is the key's SHA256 fingerprint, so a proof names a key and no person, and is safe in a public repository. Set the key once:

```bash
git config --global gpg.format ssh
git config --global user.signingkey ~/.ssh/id_ed25519.pub
```

The statement is a git note on the landed commit, under `refs/notes/release-damnit`:

```text
release-damnit landing proof v1
tree 9c1e0f6b1f0f3e6c7a0d6c3b0e8a2f1d4c5b6a79
check make check
result pass
time 2026-01-02T03:04:05Z
signer SHA256:x3A0c8Yk3lGm6s5W9JvQ2bT1rN7pE4uZ0dF8hK2yL6o
-----BEGIN SSH SIGNATURE-----
...
-----END SSH SIGNATURE-----
```

The signature covers every line above it. The proof binds the tree, not the commit, because the tree is what gets built. Land pushes main and the notes ref in one `git push --atomic`, so main never moves without its proof.

When the push is rejected and land retries:

- **Main moved** (a CI version commit, another landing): land rebases or merges again. The new tree is not the one checked, so the check runs again and a new proof is signed.
- **Only the proofs moved** (another landing pushed its note first): the tree is the same, so the proof is kept, written on top of the remote's notes, and pushed again. The check does not rerun.

A release that lands meanwhile rewrites the version in each extra file. When the change edits a line beside that version (a plugin manifest's description beside its `version`), the merge or rebase stops there. Land settles it when every conflicted file is an extra file in which main changed only the version: it keeps the change's file and writes main's version into it with the release's own writer, then goes on. Any other conflict stops land as before.

A repository whose config names no `check` lands as before, with a warning that the landing carries no proof. A pipeline that verifies refuses it.

### Landing notes

Some tools learn things about a commit that git cannot give again, such as what a plan or a test run saw that day. A repository can have land keep them with the commit. Name a notes ref and the command that prints the note:

```json
{
  "check": "make check",
  "landing-notes": {
    "refs/notes/coverage": "make -s coverage-summary"
  }
}
```

After the check passes, land fetches that notes ref, runs the command with `sh -c` in a checkout of exactly the commit that lands, and signs what it printed with the same key as the proof. The text and its signature become the note on the landed commit, pushed in the same atomic push. The command can read the notes of earlier landings, since land has just fetched them. It must print text that names what it is of, such as the commit's tree, if a reader is to trust the note later: the signature covers the text exactly, in the SSH signature namespace of the ref's full name.

A command that prints nothing leaves no note. One that fails stops the landing, and nothing is pushed. When another landing pushed its notes first, land fetches them, runs the command again, and retries. `land --proven` runs no command, so it writes no landing note.

### Check while you work, land in seconds

An agent runs the full check while it works, on the files it is about to commit. Land would run it again on the same tree. Run it through release-damnit instead, and land does not:

```bash
release-damnit check   # run the check in the working tree; keep its proof
git commit ...         # commit exactly the files the check saw
release-damnit land    # the landing tree has a kept proof: the check does not run
```

`check` works out the tree the working tree would commit (every tracked and untracked file git does not ignore), runs the repository's `check` there, and works the tree out again. When the check passed and the tree did not change while it ran, it signs the same statement land would, with the same key, and keeps it under the git directory, in `release-damnit/proven/<tree>`. It pushes nothing and writes no note.

Before land runs the check on a landing tree, it looks for a kept proof of exactly that tree that names the repository's `check` and that this lander's key signed. If there is one, it is the landing's proof. If not (the files changed, main moved and the rebase made a new tree, the check command changed), land runs the check as always. Land keeps each proof it signs the same way, so landing the same tree again does not rerun it either. Kept proofs never leave the machine.

### A check that runs away from the keys

Some landers must not run the check where their keys are. A service that lands changes an agent wrote holds a forge credential and a signing key; running the change's own `make check` beside them would hand both to the code being checked. Such a lander runs the check somewhere that holds no key, on exactly the tree that will land, and then signs and lands in two steps:

```bash
release-damnit attest          # sign "the check passed on HEAD's tree"; runs nothing
release-damnit land --proven   # push main's commits with that proof; runs no check
```

`attest` signs the same statement land does, with git's signing key, for HEAD's tree (`--commit` picks another) and the repository's `check` at that commit, and writes it as the commit's note. It runs nothing: the key vouches that the check passed where the lander ran it.

`land --proven` lands main's own commits only (main checked out, no uncommitted changes, no branch named) and runs no check. Before it pushes, HEAD must carry a proof for its own tree that names the repository's check and that this lander's key signed. When the remote main has commits HEAD lacks, before the push or during it, it pushes nothing and exits 3: rebase, run the check on the new tree, attest, and land again. A race on the proofs alone keeps the proof and retries, as land does. Without `--proven`, land is unchanged.

## Verifying

```bash
release-damnit verify --allowed-signers ./allowed_signers
RELEASE_DAMNIT_ALLOWED_SIGNERS="$(cat allowed_signers)" release-damnit verify
```

Options: `--commit` (default `HEAD`), `--remote` (default `origin`, fetched for its proofs first; empty fetches nothing), `--allowed-signers <file>` (default: the contents of the variable `RELEASE_DAMNIT_ALLOWED_SIGNERS`), `--allow <path>` (repeatable; see below).

Run it as a release pipeline's first step. It fails, with a plain message saying what to do, when:

- the commit has no proof: it was pushed without `release-damnit land`;
- the proof is for another tree: what landed is not what was checked;
- the proof names another command than the repository's `check` at that commit;
- the allowed signers do not list the key that signed it, list it for another principal, or the signature does not verify for the namespace `release-damnit-landing`;
- the proof is not in the form above.

A pipeline releases from the branch tip, which may be a commit a machine made on top of a landing: CI's own version commit, an image tag updater, a results recorder. Verify accepts a commit with no proof when it has one parent and changes only machine-owned files, and then checks the commit under it:

- the release files: each package's `VERSION`, changelog, and `extra-files`, and the manifest;
- the config's `machine-paths`: files, folders ending in `/`, or patterns (`*` stays inside one folder), that only machines write;
- every `--allow` path (what a `before-publish` step adds to the version commit).

```json
{
  "check": "make check",
  "machine-paths": ["perf/results/", "deploy/apps/*/kustomization.yaml"]
}
```

Anything else with no proof fails. The list is read from the checkout, and the config itself can never be a machine path, so a commit with no proof cannot widen it.

### Allowed signers

Each estate trusts its own landers, so the list is never in the tool. It is a file in ssh-keygen's ALLOWED SIGNERS format, one line per lander's key:

```text
SHA256:x3A0c8Yk3lGm6s5W9JvQ2bT1rN7pE4uZ0dF8hK2yL6o namespaces="release-damnit-landing" ssh-ed25519 AAAAC3Nza... laptop-1
```

The principal is the key's fingerprint, as `ssh-keygen -l -E sha256 -f <key>` prints it. `namespaces=` keeps the key from vouching for anything else. The comment after the key says whose machine it is. To add a lander, add their line; to retire one, remove it.

Give it to the pipeline as the variable `RELEASE_DAMNIT_ALLOWED_SIGNERS`, holding the file's contents:

- **GitHub**: an Actions variable on the organization (visible to its repositories) or on each repository: `gh variable set RELEASE_DAMNIT_ALLOWED_SIGNERS --org acme --visibility all < allowed_signers`, or `--repo acme/app`. The action reads it through `allowed-signers: ${{ vars.RELEASE_DAMNIT_ALLOWED_SIGNERS }}`.
- **GitLab**: a CI/CD variable on the group or project. `release-damnit verify` reads it from the environment. The image needs `ssh-keygen` (`apk add openssh-keygen` on Alpine).

Keep the list where a change to the repository cannot change it: a variable, not a file in the repository being verified.

## Syncing

```bash
release-damnit sync                      # this repository
release-damnit sync ~/src/a ~/src/b      # several
```

Options: `--remote` (default `origin`), `--main` (default: the remote's `HEAD`, or `main`).

Sync fetches the remote main and moves local main up to it: a ref update when main is not checked out, and a fast-forward where it is. Uncommitted changes in that checkout come along:

- A change to a file the incoming commits leave alone stays as it is, staged or not.
- A file both sides changed is merged three ways. Its base is the version the copy started from: the newest incoming version whose change the copy already holds, or the old main's. So a copy of a file that has since landed is no change at all afterwards, and an edit on top of it stays an edit.
- When any such file would conflict or is staged, or a git operation is under way, nothing moves, and sync names the files.

Local main with commits the remote lacks is left for `land`. Sync never commits, stashes, or resets.

## Publishing

`--create-releases` creates the tags at the analyzed commit, before the version commit exists, so the tag points at code that still has the old version. `publish` fixes the order:

```bash
release-damnit --since "$BEFORE" --report-file report.json   # bump and write files
release-damnit publish --report-file report.json --add package-lock.json
```

1. It commits exactly the files the release wrote (VERSION, changelog, extra-files, manifest) plus each `--add` path, as `chore: release web v1.1.0, api v0.3.1 [skip ci]`. A single package with bare tags gets `chore: release v1.4.0 [skip ci]`.
2. It makes an annotated tag per release on that commit.
3. It pushes the commit, then the tags. When the branch moved, it rebases the version commit onto the new tip, moves the tags, and retries. When what landed would itself release one of the packages (a `feat`, `fix`, `perf`, or breaking commit that touches it), it pushes nothing instead: the version commit would sit on top of that change without counting it, and the next run, starting from the new tag, would never see it. The run of that commit releases everything since the last tag, at the bump it calls for. A refused tag push is retried too, up to `--attempts` times: once the version commit is on the branch, no later run could tag it.
4. It creates the GitHub or GitLab releases on the pushed tags, trying again for over a minute when the provider fails.

A report with no releases does nothing, except in a run that was started again (`--rerun`, true when `GITHUB_RUN_ATTEMPT` is over 1): the run before it may have stopped after it pushed its tags, so publish hands on the tags at HEAD, and the jobs that build them go on. Options: `--report-file` (required), `--remote` (`origin`), `--branch` (`main`), `--provider` (`auto`, `github`, `gitlab`), `--gitlab-token` (or `GITLAB_RELEASE_TOKEN`), `--attempts` (5), `--add <path>` (repeatable), `--skip-ci` (`message` or `push-option`).

`--skip-ci push-option` leaves `[skip ci]` out of the message and pushes the version commit with `git push -o ci.skip` instead. Use it on GitLab: there the marker skips every pipeline for that commit, so the tag pipeline that builds the release would never run.

When `GITHUB_OUTPUT` is set, publish writes `released`, `tag` and `version` (of the first release), `tags` (space-separated), and `<component>--tag_name` and `<component>--version` per release.

## Watching a Release

```bash
release-damnit watch 1a2b3c4 --live 'curl -s https://app.example.com/healthz'
```

`watch` waits until a landed commit (default: HEAD) is out, and it always ends. Run it in the background after a landing, in place of a loop of your own: a hand-written loop tends to wait for the good end alone, and a release that failed then waits forever.

| Exit | What happened |
|---|---|
| 0 | The branch a deployment follows holds the commit, and every `--live` command prints a version that holds it |
| 1 | The newest run of a workflow that holds the commit failed (its name and link are printed), or no such run is left and the commit is not out |
| 3 | The time ran out (`--timeout`, one hour) |

- **The branch** is `--until`, or else the remote's `proven`, then `released`. With neither, the release is out when the newest run of each workflow is green.
- **A newer push that holds the commit carries it**, so its runs are the ones read. A cancelled run is neither green nor red.
- **`--live`** (repeatable) is a shell command that prints a running copy's version anywhere in its output, such as an image name. The version is judged by its tag, so a later release that holds the commit counts.
- Runs come from `gh` or `glab`, each with its own sign-in. A look that fails is made again.

## Scaffolding a Repo

```bash
release-damnit init
release-damnit init --component web-app --extra-file 'json:package.json:$.version'
```

For a single repo, init writes:

- `release-please-config.json`: one root package with bare `v1.2.3` tags, and `"check": "make check"`, which land runs before every landing.
- `release-please-manifest.json`: the current version.
- `VERSION`, unless an extra file carries the version.
- `CHANGELOG.md`, when missing.
- On GitHub (`--forge github`, the default): `.github/workflows/release.yml`, which verifies the landing proof, versions, and publishes on push to main, then calls `.github/workflows/build.yml` with the new tag. `build.yml` is the repo's own build: a `workflow_call` workflow that takes a string input `tag` and checks out that tag.
- On GitLab (`--forge gitlab`): `.gitlab-ci.yml`, whose `release` job downloads the release-damnit binary, verifies the landing proof, versions every package since its last release, and publishes with `--provider gitlab --skip-ci push-option`. The new tag starts a tag pipeline that runs `.gitlab/build.yml`, the repo's own build (`$CI_COMMIT_TAG` is the release tag). init writes a starting `.gitlab/build.yml` only when the repo has none.

Then it installs the hook.

A GitLab repo needs one masked CI/CD variable, `GITLAB_RELEASE_TOKEN`: a project access token with the `api` and `write_repository` scopes and a role allowed to push to the default branch. The job pushes the version commit and tags with it and creates the release through the API.

Either forge needs the variable `RELEASE_DAMNIT_ALLOWED_SIGNERS` ("Allowed signers" above), and the repo needs a `make check` target.

Options: `--component` (default: the repo directory name), `--version` (default: the highest `v*` tag that is not a prerelease, else `package.json`'s version, else 0.0.0), `--extra-file` (repeatable; `json:<path>:<jsonpath>` or `generic:<path>`), `--force` (overwrite existing files; without it init lists them and stops), `--forge` (`github` or `gitlab`).

## Configuration

release-damnit uses your existing Release Please configuration files unchanged:

### release-please-config.json

```json
{
  "$schema": "https://raw.githubusercontent.com/googleapis/release-please/main/schemas/config.json",
  "scopes": ["repo", "docs", "ci", "deps"],
  "packages": {
    "workloads/beacon": {
      "component": "beacon",
      "changelog-path": "CHANGELOG.md"
    },
    "workloads/beacon/clients/web": {
      "component": "beacon-web",
      "changelog-path": "CHANGELOG.md",
      "extra-files": [
        {"type": "json", "path": "package.json", "jsonpath": "$.version"}
      ]
    }
  },
  "plugins": [
    {
      "type": "linked-versions",
      "groupName": "comet",
      "components": ["comet-client", "comet-server"]
    }
  ]
}
```

| Key | Where | Meaning |
|-----|-------|---------|
| `packages` | top | Map of path to package. A file belongs to the deepest package whose path contains it. |
| `component` | package | The package name in tags, releases, and commit scopes. |
| `commit-scope` | package | The commit scope when it should differ from `component`, e.g. component `sdk/go` committed as `sdk`. |
| `changelog-path` | package | Changelog path relative to the package (default `CHANGELOG.md`). |
| `tag-separator` | top or package | Between component and version in the tag (default `-`, so `beacon-v1.2.3`). |
| `include-component-in-tag` | top or package | `false` makes tags bare: `v1.2.3`. Default `true`. The package value wins. |
| `extra-files` | package | More files that carry the version. See below. |
| `plugins` | top | `linked-versions` bumps a group of components together. |
| `scopes` | top | Repo-level commit scopes, for commits that touch no package. |
| `types` | top | Allowed commit types (default `["feat","fix","chore","docs"]`). `"feat!"` means the same as `"feat"`. |
| `subject-max-length` | top | Longest commit description (default 50). |
| `check` | top | The repository's full check, one command line. `land` runs it before every landing and signs its proof; `verify` checks the proof names it. See "The landing proof". |
| `landing-notes` | top | Map of notes ref to command. `land` keeps what each command prints as a signed note on the landed commit. See "Landing notes". |
| `machine-paths` | top | Files, folders ending in `/`, or patterns, that only machines write. A commit that changes only these and the release files needs no landing proof. See "Verifying". |

Unknown keys are ignored. Every tag, compare link and release name comes from the same tag rule, so they always match.

#### Single repo: the root package

A package keyed `"."` owns every file that no deeper package owns. Its `VERSION` and changelog live at the repo root, and the manifest keeps the `"."` key:

```json
{
  "include-component-in-tag": false,
  "packages": {
    ".": {"component": "release-damnit", "changelog-path": "CHANGELOG.md"}
  }
}
```

#### Extra files

Paths are relative to the package. Three forms, as in Release Please:

```json
"extra-files": [
  "src/version.go",
  {"type": "generic", "path": "chart/Chart.yaml"},
  {"type": "json", "path": "package-lock.json", "jsonpath": "$.packages[\"\"].version"}
]
```

- **generic** (a plain string or `"type": "generic"`): replaces the first version on every line that contains `x-release-please-version`, and on every line between `x-release-please-start-version` and `x-release-please-end`.
- **json**: replaces the string at `jsonpath`. Paths look like `$.a.b`, `$["a"].b`, `$.list[0]`, or `$.packages[""].version`.

Only the version text changes. The rest of the file keeps its exact formatting. A missing file, marker, or path fails the release and names the file and path.

#### VERSION files

A package's `VERSION` is written when it already exists or when the package has no extra-files. So a Node package whose `package.json` is the version of record does not grow a second version file.

```
0.1.119 # x-release-please-version
```

### release-please-manifest.json

```json
{
  "workloads/beacon": "0.1.119",
  "workloads/beacon/clients/web": "0.1.10"
}
```

This file is read to get current versions and updated with new versions.

## GitHub Action

### Inputs

| Input | Description | Default |
|-------|-------------|---------|
| `token` | GitHub token for creating releases | `${{ github.token }}` |
| `dry-run` | Only show what would change | `false` |
| `create-releases` | Create GitHub releases (ignored when `publish` is on) | `true` |
| `repo-url` | Repository URL | auto-detected |
| `since` | Analyze every commit after this SHA, normally `github.event.before`. With `since-last-release`, only packages with no tag use it. | `''` |
| `since-last-release` | Analyze each package from its last release tag | `false` |
| `verbose` | Detailed analysis output | `false` |
| `publish` | Commit the version files, tag that commit, push, then create releases | `false` |
| `before-publish` | Shell command run after the versions are written and before the version commit, only when something is released. `RELEASE_REPORT` points at the report JSON. | `''` |
| `publish-add` | Space-separated paths `before-publish` changed that belong in the version commit | `''` |
| `verify` | First run `release-damnit verify` on the commit being released, and fail the run when its landing proof is missing or wrong. The `publish-add` paths are passed as `--allow`. | `false` |
| `allowed-signers` | With `verify`: the allowed signers, usually `${{ vars.RELEASE_DAMNIT_ALLOWED_SIGNERS }}`. Empty with `verify` on fails the run. | `''` |

With `publish` on, the action runs the analysis with `--report-file`, sets the git identity to `github-actions[bot]`, runs `before-publish`, then runs `release-damnit publish` with one `--add` per `publish-add` path. The job needs `permissions: contents: write`.

### Outputs

| Output | Description |
|--------|-------------|
| `releases_created` | Whether any releases were computed |
| `release_report` | JSON release report (components, versions, tags, files) |
| `analysis_input` | JSON of the data the release decision used |
| `released` | `publish` only: whether a version commit and tags were pushed |
| `tag` | `publish` only: tag of the first release |
| `version` | `publish` only: version of the first release |
| `tags` | `publish` only: every pushed tag, space-separated |
| `{component}--release_created` | Whether this component was released |
| `{component}--version` | New version for this component |
| `{component}--tag_name` | Git tag name for this component |

`release-damnit --version` in the action reports the action's ref.

### Example: publish

A trimmed copy of the workflow `release-damnit init` writes:

```yaml
name: Release

on:
  push:
    branches: [main]

permissions:
  contents: write

concurrency:
  group: release
  cancel-in-progress: false

jobs:
  version:
    if: ${{ !contains(github.event.head_commit.message, '[skip ci]') }}
    runs-on: ubuntu-latest
    outputs:
      released: ${{ steps.release.outputs.released }}
      tag: ${{ steps.release.outputs.tag }}
    steps:
      # The branch tip, not the pushed commit: a run queued behind another
      # release must see that release's version commit and tags.
      - uses: actions/checkout@v4
        with:
          ref: ${{ github.ref_name }}
          fetch-depth: 0
      - id: release
        uses: dsswift/release-damnit@v1.9.2
        with:
          # Refuse a commit that carries no landing proof.
          verify: 'true'
          allowed-signers: ${{ vars.RELEASE_DAMNIT_ALLOWED_SIGNERS }}
          since-last-release: 'true'
          publish: 'true'
          # A Node repo refreshes its lock file in the same commit:
          # before-publish: npm install --package-lock-only
          # publish-add: package-lock.json

  build:
    needs: version
    if: needs.version.outputs.released == 'true'
    uses: ./.github/workflows/build.yml
    with:
      tag: ${{ needs.version.outputs.tag }}
    secrets: inherit
```

### Example: per-component jobs

```yaml
jobs:
  release:
    runs-on: ubuntu-latest
    outputs:
      beacon--release_created: ${{ steps.release.outputs.beacon--release_created }}
      beacon--version: ${{ steps.release.outputs.beacon--version }}
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0  # Required for git history analysis

      - uses: dsswift/release-damnit@v1
        id: release
        with:
          token: ${{ secrets.GITHUB_TOKEN }}

  build-beacon:
    needs: release
    if: needs.release.outputs.beacon--release_created == 'true'
    runs-on: ubuntu-latest
    steps:
      - run: echo "Building beacon ${{ needs.release.outputs.beacon--version }}"
```

## How It Works

When a feature branch merges to main:

```
main:    M1 ─────────────────── M2 (merge commit = HEAD)
          │                      ↑
          │ branch               │ merge (--no-ff)
          ↓                      │
feature:  ●───●───●───●─────────●┘
          A   B   C   D   (HEAD^2)
```

1. **Detect merge commit**: `git rev-parse HEAD^2` succeeds
2. **Find merge base**: `git merge-base HEAD^1 HEAD^2` = M1
3. **Get all merged commits**: `git log M1..D` = A, B, C, D
4. **For each commit**:
   - Parse conventional commit type (feat, fix, chore, etc.)
   - Get changed files: `git diff-tree --name-only -r <sha>`
   - Map files to packages (path-based, deepest match wins)
5. **Per package**: highest-priority commit type determines bump
6. **Update files**: VERSION, extra-files, CHANGELOG, manifest
7. **Create releases**: (optional) `--create-releases`, or `publish` to tag the version commit

## Bump Priority

| Commit Type | Bump | Priority |
|-------------|------|----------|
| feat | minor | 2 |
| fix | patch | 1 |
| perf | patch | 1 |
| chore | none | 0 |
| docs | none | 0 |
| style | none | 0 |
| refactor | none | 0 |
| test | none | 0 |

Breaking changes (a `!` after the type, as in `feat!:`) always trigger a major bump. Its `BREAKING CHANGE:` footer is printed under it, in the changelog and the release notes, as how to move to it. A footer on a commit with no `!` does not make it breaking.

For pre-1.0 packages, `feat` triggers patch instead of minor.

## Edge Cases

| Case | Behavior |
|------|----------|
| `--since` names an ancestor of HEAD | Analyzes `since..HEAD`: every commit in the push, merges included |
| `--since` missing, all zeros, or not an ancestor (new branch, force push) | Falls back to the rules below |
| Squash merge (non-merge commit) | Falls back to `HEAD~1..HEAD` |
| No conventional commits | No bumps, "No releasable changes" |
| Linked versions | All linked packages bump together |
| Pre-1.0 packages | `feat` treated as patch |
| Multiple scopes in one merge | Each package bumped independently |

## Comparison to Release Please

| Feature | Release Please | release-damnit |
|---------|----------------|----------------|
| Config format | ✓ | ✓ (same files) |
| Merge commit support | ✗ | ✓ |
| GitHub API dependency | Required | Optional |
| Monorepo support | ✓ | ✓ |
| Linked versions | ✓ | ✓ |
| Single binary | ✗ (Node.js) | ✓ |

## License

MIT
