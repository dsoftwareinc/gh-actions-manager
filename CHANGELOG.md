## Unreleased

### 🚀 Features

- A Neovim plugin, [gh-actions-manager.nvim](https://github.com/dsoftwareinc/gh-actions-manager.nvim), opens the `runs`
  view in a float
- `ctrl+r` in the `runs` view re-runs the selected run, its failed jobs or one job, and `x` cancels a run, or forces it
  when it doesn't stop
- `F` in the `runs` view lists the errors of all the failed jobs of a run, and `enter` goes to one in its log
- `{` and `}` in the `runs` view show the jobs and logs of a run's earlier attempts
- `Y` in the `runs` view copies the log of a step, and `s` saves a job's whole log to a file
- The `runs` view filters by commit (`--commit`) and by pull request (`--pr`), also from `/`
- The `runs` view loads older runs as you move down, and counts them in the pane's title (`50/31355 Runs`)
- `m` in the `runs` view marks a run, and a desktop notification says when it finishes or waits for approval
- `All repositories`, in the list that `r` opens in the `runs` view, shows the runs that failed, go on or wait in every
  repository of the folder
- `a` in the `runs` view opens a window to approve or reject deployments, in place of a prompt in the footer. It stays
  open, with the comment typed, when GitHub refuses the review
- `update-actions` also checks the repository's own composite actions: those its workflows use, and the one at its root.
  `--update` may now change files outside `.github/workflows`
- `update-actions --all-actions` checks every composite action in the repository, also those its workflows don't use
- `list-actions` takes the path of an action's file or folder

### 🐛 Bug Fixes

- Closing the terminal while an artifact downloads no longer leaves its unfinished hidden folder behind
- `runs --help` names the key that lists the other repositories: `r`, not `p`

### 🧰 Maintenance

- Updated dependencies, among them the YAML parser, `go.yaml.in/yaml`, from v3 to v4

## v2.4.0

### 🚀 Features

- `y` in the `runs` view copies the selected run's URL, over SSH too (OSC 52)
- `update-actions --check` lists updates without applying them, and exits with status 1 if it finds any, can't check
  every workflow, or finds no workflows
- `list-workflows --json` and `list-actions --json` print JSON for scripts
- The `runs` view loads a run's jobs 100 at a time as you move down, so that large runs open quickly, and counts them in
  the pane's title (`100/500 Jobs`)
- `--repo` takes a repository's URL too, such as `https://github.com/OWNER/REPO`, also on a GitHub Enterprise server

## v2.3.0

### ⚠️ Breaking Changes

- `R` (`shift+r`) refreshes the `runs` view, instead of `r`, which now lists the repositories

### 🚀 Features

- Started in a folder of clones, the `runs` view no longer has a line of tabs: `r`, or a click on the repository's name
  at the top, lists the repositories with the status of their newest runs, to choose one. `<` and `>` still switch
- `/` in the list of repositories of the `runs` view narrows it, as you type, to those whose name or folder contains
  each of the words

### 🐛 Bug Fixes

- Text that others write, such as the title of a pull request or the names in a remote repository's workflows, can no
  longer send escape sequences to the terminal
- Without a token, requests go to the host `GH_HOST` names instead of always to github.com
- `update-actions --update` keeps an action pinned to a commit SHA pinned: it writes the SHA of the latest release and
  updates the version in the comment after it, instead of replacing the SHA with a tag
- `update-actions` and `list-actions` include the reusable workflows that jobs call

## v2.2.0

### ⚠️ Breaking Changes

- Without a command, `gh actions-manager` now opens the `runs` view, and takes its options, instead of running
  `update-actions`. To check actions for updates, run `gh actions-manager update-actions`, with `--update` to apply
  them. Without a terminal, as in CI, `gh actions-manager` alone fails and says so

### 🚀 Features

- `runs` command: browse a repository's workflow runs, their jobs and logs in a full-screen view that refreshes by
  itself. Logs are split into steps and can be searched, and a failed run opens on its first error. Click to select,
  scroll with the wheel
- The panes of the `runs` view are numbered: `1` to `4` go to the runs, the jobs, the log and the artifacts. The `?`
  screen scrolls on a small window, and takes two columns on a wide one
- `v` in the `runs` view shows the run's workflow file as it was at the run's commit, at the selected job's definition
- `a` in the `runs` view approves or rejects the deployments a waiting run waits for, with an optional comment
- `/` in the runs pane of the `runs` view opens a window to change the filter the flags set: pick a workflow and a
  status from lists, and complete branches, users and events
- The `runs` view lists the artifacts of the selected run, and `enter` downloads and unzips one into `./NAME`
- `d` in the runs pane of the `runs` view runs a workflow by hand (`workflow_dispatch`), with a form for its inputs, and
  selects the new run
- Started in a folder of clones, the `runs` view shows a tab per repository, with the status of its newest run: `<` and
  `>` switch between them

## v2.1.0

### ⚠️ Breaking Changes

- Renamed the project to `gh-actions-manager`: the repository is now `dsoftwareinc/gh-actions-manager`, the command is
  `gh actions-manager`, the standalone binary is `gh-actions-manager`, and the Go module is
  `github.com/dsoftwareinc/gh-actions-manager/v2`. Switch an existing install with
  `gh extension remove actions-update && gh extension install dsoftwareinc/gh-actions-manager`

## v2.0.0

Rewritten in Go.

### ⚠️ Breaking Changes

- The `github-actions-cli` Python package is no longer maintained; v1.2.5 is its last release. Use the
  `gh actions-update` GitHub CLI extension, or the standalone `gh-actions-update` binary from the releases page
- Removed the `analyze-orgs` command
- Log messages are hidden by default: `-v` shows progress messages, `-vv` debug details
- `GH_TOKEN` takes precedence over `GITHUB_TOKEN`, as in the GitHub CLI
- Local workflow paths are shown relative to the repository root (`.github/workflows/ci.yml`)
- The commit message option is `--commit-msg` (the old `-commit-msg` spelling still works)

### 🚀 Features

- `--update` and `--commit-msg` work without spelling out `update-actions`: `gh actions-update --update`
- Latest releases are looked up in parallel, and each action repository is queried only once
- Works from any directory inside a local clone, not only its root
- `list-actions` accepts a workflow file name: `gh actions-update list-actions ci.yml`
- Actions are listed in the order they appear in the workflow
- `--version` option
- Prebuilt binaries for FreeBSD, 32-bit Linux (x86 and ARM), 32-bit Windows and Windows on ARM

### 🐛 Bug Fixes

- fix: An action pinned to the commit SHA of its latest release was reported as outdated
- fix: Updating `actions/checkout@v4` could also rewrite `actions/checkout@v4.1.0` in the same workflow (to
  `@v5.0.0.1.0`)
- fix: `--update` rewrote or committed every workflow, including those without updates
- fix: A workflow that isn't valid YAML no longer aborts the scan; it is skipped with a warning

## v1.2.5

### 🚀 Features

- Distribute as a precompiled GitHub CLI extension: `gh extension install dsoftwareinc/gh-actions-update`
- Fall back to `GH_TOKEN` and then `gh auth token` when `GITHUB_TOKEN` is not set
- Add `python -m gha_cli` entry point

### 🐛 Bug Fixes

- fix: `--major-only` wrote the full version (e.g. `v7.0.1`) into the first workflow using an action instead of the
  major tag (`v7`)
- fix: An action pinned to a commit SHA was only flagged as outdated the first time it appeared; later workflows using
  it showed no update
- fix: A SHA pin that doesn't exist in the action's repository no longer crashes the scan

## v1.2.4

### 🐛 Bug Fixes

- fix: Support action names with sub-paths (e.g. `actions/upload-artifact/merge`) #8
- fix: UnicodeDecodeError reading workflow files on Windows — always open with UTF-8 encoding #5
- fix: UnboundLocalError when a repository has no releases
- fix: PyGitHub deprecation warning — use `Auth.Token` instead of `login_or_token`

### 🧪 Tests

- Add test suite with pytest and pytest-mock

## v1.2.3

- Migrate to uv

### 🐛 Bug Fixes

- fix: Comparison can be timezone aware

## v1.2.2

### 🐛 Bug Fixes

- fix: Update versions
- fix: error when repository is not found

## v1.2.1

### 🚀 Features

- Support for updating major action versions only with `--major-only` flag.

## v1.1.6

### 🐛 Bug Fixes

- fix: Workflow path is enumerated, but does not exist any longer #4 @amotl

## v1.1.1

### 🚀 Features

- Format output string to be more readable.
- Scan and analyze GitHub organizations and repositories.

## v1.1.0

### 🚀 Features

- Compare only major versions of the actions by default.

## v1.0.1

### 🚀 Features

- Support default action to list actions requiring update without updating.

## v1.0.0

### 🚀 Features

- Update GitHub actions to their latest release tag on local repo or remote repo.

<!--
### 🐛 Bug Fixes
### 🚀 Features
-->