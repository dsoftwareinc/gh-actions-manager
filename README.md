# gh actions-manager

Review your GitHub Actions from the terminal: browse the runs, read their logs, and find out why one failed.

![A failed run opens on its error; then a search of its log](docs/runs.gif)

- **From a red run to its error in one key.** A failed run opens on its first error, its log is split by step, and
  `e`, `[` `]` and `/` move through it.
- **Nothing to set up.** A [GitHub CLI](https://cli.github.com/) extension that uses your `gh` login, in any clone,
  or on any repository with `--repo OWNER/REPO` or its URL.
- **Act on a run where you read it.** Approve its deployments, download its artifacts, read its workflow file, or start
  a workflow by hand.

It can also [update outdated actions](#update-actions) in your workflows.

Free and open source (BSD 3-Clause). Actions Manager, in your terminal and in your IDE: for JetBrains IDEs, see the
[GitHub Actions Manager plugin](https://plugins.jetbrains.com/plugin/19347-github-actions-manager).

## Features

- [Browse runs, jobs and logs](#runs-default): logs split into steps, errors first, with search. It refreshes by itself.
- [See every failure of a run](#see-every-failure-of-a-run) in one list, and go from an error to its place in the log.
- Read the [earlier attempts](#runs-default) of a run that was re-run: what failed before it passed.
- [Switch between repositories](#switch-between-repositories), from a folder of clones.
- [See what needs attention](#see-what-needs-attention-in-all-repositories) in all of them: what failed, runs or
  waits.
- [Filter the runs](#filter-the-runs) by workflow, branch, commit, pull request, user, event or status.
- [Read the workflow file](#read-the-workflow-file-of-a-run) as it was for the run.
- [Download artifacts](#download-artifacts), unzipped.
- [Run a workflow by hand](#run-a-workflow-by-hand), with a form for its inputs.
- [Approve deployments](#approve-deployments) that wait for a review.
- [Be told when a run finishes](#be-told-when-a-run-finishes), with a desktop notification.
- [Open it in Neovim](#in-neovim), in a float over your code.

And on the side, for the workflow files themselves: [update outdated actions](#update-actions), and
[list workflows](#list-workflows) and [the actions they use](#list-actions), as JSON too.

## Installation

Requires the [GitHub CLI](https://cli.github.com/) (`gh`).

```shell
gh extension install dsoftwareinc/gh-actions-manager
```

This installs a precompiled binary for your platform (Linux, macOS, Windows or FreeBSD) and adds the
`gh actions-manager` command.

```shell
# Upgrade to the latest release
gh extension upgrade actions-manager

# Uninstall
gh extension remove actions-manager
```

It also runs without the GitHub CLI, as the standalone `gh-actions-manager` command: download the binary for your
platform from the [releases page](https://github.com/dsoftwareinc/gh-actions-manager/releases), or install it with Go:

```shell
go install github.com/dsoftwareinc/gh-actions-manager/v2@latest
```

### In Neovim

[gh-actions-manager.nvim](https://github.com/dsoftwareinc/gh-actions-manager.nvim) opens the runs in a float, as LazyVim
does lazygit, with `<leader>ga`, or `<leader>gA` for those of the current branch. It installs the extension if it is
missing. With lazy.nvim, in LazyVim as `lua/plugins/gh-actions.lua`:

```lua
return { "dsoftwareinc/gh-actions-manager.nvim", opts = {} }
```

![The runs in a float over the code in Neovim](docs/neovim.gif)

## Quick start

Run inside a local repository clone (or any directory in it) to browse its latest workflow runs, the jobs of a run and
their logs:

```shell
gh actions-manager
```

A failed run opens on its first error. `enter` goes from the runs to the jobs, then to the log, `/` filters the runs or
searches the log, and `?` lists all the keys. See [`runs`](#runs-default) for more.

To start with the runs you are after, filter them:

```shell
# The failed runs
gh actions-manager --status failure

# The runs of a workflow on a branch
gh actions-manager --workflow ci.yml --branch main

# The runs of a pull request's latest commit
gh actions-manager --pr 123
```

To use a repository without cloning it, pass its name or its GitHub URL with `--repo`, before any command:

```shell
# Using OWNER/REPO
gh actions-manager --repo OWNER/REPO

# Using a GitHub URL
gh actions-manager --repo https://github.com/OWNER/REPO
```

## Authentication

If you are logged in with `gh auth login`, there is nothing else to set up: the extension uses your GitHub CLI token.

The token is used to read the runs, jobs, logs and artifacts of a repository. It is taken from, in order:

1. the `--github-token` option
2. the `GH_TOKEN` or `GITHUB_TOKEN` environment variable
3. the GitHub CLI's logged-in account (`gh auth token`)

Without a token, the extension still works with public repositories, but GitHub allows only 60 unauthenticated API
requests per hour.

Some features need more access:

- Running a workflow by hand, and re-running or cancelling a run, need write access to the repository's Actions (the
  `repo` scope for a classic token).
- Approving deployments needs you to be a required reviewer of the environment.
- Updating the actions of a **remote** repository commits to it, so the token needs push access to that repository.

## Reviewing runs

### `runs` (default)

Browse a repository's latest workflow runs, the jobs of a run and the log of a job, in a full-screen view.

This is the command that runs when you invoke `gh actions-manager` with no subcommand, and it takes the same options
either way.

```shell
gh actions-manager runs
gh actions-manager runs --branch main --workflow ci.yml
gh actions-manager --repo OWNER/REPO runs --status failure
```

- The runs are listed newest first, with the jobs of the selected run under them and the log of the selected job
  beside them (under them in a narrow terminal). Jobs named `group / job`, as reusable workflows name theirs, are
  grouped. Jobs load 100 at a time, the next as you move down to the last ones, and the pane's title counts them
  (`[2] 100/500 Jobs`).
- Older runs load as you move down, 100 at a time, and the pane's title counts them (`[1] 50/31355 Runs`). GitHub lists
  only the first 1,000 runs of a filter, except when it only names a workflow.
- Started in a folder that isn't in a git repository, the view looks for clones in its sub-folders, 3 levels down, and
  shows the first one. `r`, or a click on the repository's name at the top (`OWNER/REPO ▾`), lists them all with the
  status of their newest runs, to choose another; `/` there narrows the list to those that match what you type. Those
  not shown only refresh their status, every 4 intervals.
- The log is split into the job's steps, with GitHub's errors, warnings and commands in color.
- A failed run opens on its first failed job, scrolled to its first error.
- The view refreshes every 30 seconds (`--interval`). GitHub only provides the log of a job once it has completed:
  until then, its steps and their status are shown.
- A run that waits for approval shows the environments it waits for. `a` opens a window with room for a comment:
  `enter` approves the deployments, `ctrl+r` rejects them. You must be a required reviewer of the environment.
- `d` in the runs pane starts a workflow that has a `workflow_dispatch` trigger, on a branch or tag, with a form for its
  inputs. The new run is selected when it appears.
- A run that was re-run shows its latest attempt. `{` and `}` go through the earlier ones, with their jobs and logs:
  the titles then say which one it is (`attempt 1 of 2`). The artifacts are those of the run, whichever attempt shows.
- `Y` copies the log of a step, without colors, ready to paste in an issue: the step selected in the jobs, else the one
  the log is at. Of a step longer than 64 KB, it copies the end.
- `s` saves the whole log of a job in the current directory, as GitHub has it, with its timestamps. The file is named
  after the workflow, the run's number, the job and its ID, such as `ci-123-build-linux-51854431.log`, and never
  replaces another. Saving needs a token, even from a public repository.
- When the selected run has artifacts, a pane lists them with their size and when they expire. `enter` there downloads
  one and unzips it into a new folder named after it, in the current directory. It never overwrites: if the folder
  exists, it says so and downloads nothing. Downloading needs a token, even from a public repository.
- In a local clone, the repository is the one its git remotes point to: the one `gh repo set-default` chose, else
  `upstream`, `github` or `origin`.

| Keys                        | Action                                                                 |
|-----------------------------|------------------------------------------------------------------------|
| `tab`, `shift+tab`          | Next, previous pane                                                    |
| `1` `2` `3` `4`             | Go to the runs, the jobs, the log, the artifacts                       |
| `↑` `↓` (`k` `j`)           | Select a run or a job, scroll the log                                  |
| `enter`                     | Go to the jobs, then to the log; download the selected artifact        |
| `→` `←`                     | Show, hide a job's steps: selecting a step scrolls the log to it       |
| `v`                         | View the run's workflow file at the run's commit, or the log again     |
| `F`                         | List the errors of all the failed jobs, or the log again               |
| `y`                         | Copy the selected run's URL to the clipboard                           |
| `Y`                         | Copy the log of the step to the clipboard                              |
| `s`                         | In the jobs and the log: save the job's log to a file                  |
| `{` `}`                     | Previous, next attempt of a run that was re-run                        |
| `[` `]`                     | Previous, next step of the log, or job of the workflow file            |
| `e` `E`                     | Next, previous error of the log                                        |
| `/`                         | In the runs: filter them by workflow, branch, commit, pull request…    |
| `d`                         | In the runs: run a workflow by hand                                    |
| `/`, `n` `N`, `esc`         | In the log: search it, next, previous match, clear the search          |
| `t`, `w`                    | Show the time of each log line, wrap long lines                        |
| `a`                         | Approve or reject the deployments the run waits for                    |
| `ctrl+r`                    | Re-run the run, its failed jobs or the selected job                    |
| `x`                         | Cancel the run, or force it to stop                                    |
| `r`                         | Choose the repository, when there are several; `/` there searches them |
| `<` `>`                     | Previous, next repository, when there are several                      |
| `m`                         | Tell me when the run finishes: a notification, or the bell             |
| `z`                         | Zoom the pane in and out                                               |
| `R`                         | Refresh now                                                            |
| `?`                         | Show the keys                                                          |
| `q`                         | Quit                                                                   |

The mouse works too: click a pane to focus it, or a run, job or step to select it (a job's ▸ shows its steps), and
scroll with the wheel. To select text, hold Shift while dragging (Option in iTerm2 and Terminal.app).

```text
Usage:
  gh actions-manager runs [flags]

Flags:
      --actor string        Show the runs started by a user
  -b, --branch string       Show the runs of a branch
      --commit string       Show the runs of a commit, by its full or short SHA
  -e, --event string        Show the runs triggered by an event, e.g. push
      --interval duration   Time between refreshes, 0 to turn them off (default 30s)
  -L, --limit int           Number of runs to load at first; more load as you move down (default 50)
      --pr string           Show the runs of a pull request's latest commit, by its number, e.g. 123
  -s, --status string       Show the runs with a status or conclusion, e.g. in_progress or failure
  -w, --workflow string     Show the runs of a workflow, by file name (ci.yml) or ID
```

#### Switch between repositories

In a folder of clones, `r` or a click on the repository's name lists the repositories, with the status of their newest
runs. `/` narrows the list as you type: to the repositories whose name or folder contains each of the words, in any
order. `enter` shows the one selected, `esc` goes back to the whole list.

![Choosing another repository from the list under the title, then searching for one](docs/repos.gif)

#### See what needs attention in all repositories

`All repositories`, first in that list, shows the runs of every repository that wait for someone, failed or go on. A
failure is left out once a later run of the same workflow, branch and event has completed, unless that one was cancelled
or skipped. `enter` opens a run in its repository, and `r`, `enter` on `All repositories` goes back. It is made from the
latest runs of each repository, 50 unless `--limit` says otherwise and 100 at most, and refreshes every 4 intervals, or
at once with `R`.

![Going from the list of the runs of all repositories to a failed one](docs/all-repos.gif)

#### Filter the runs

`/` in the runs pane opens the filter. `tab` completes branches, users, events and commits from the runs loaded so
far. A commit can be short, 4 digits or more. A pull request shows the runs of its latest commit, and follows it when
someone pushes another; forks work too. `--commit` and `--pr` do the same from the command line.

![Filtering the runs by workflow, branch and status](docs/filter.gif)

#### See every failure of a run

`F` lists the errors of all the failed jobs of a run, to see at a glance whether they failed for the same reason. When
all a job says is `Process completed with exit code 1.`, the lines before it show too. `enter` opens the log at the
error selected, and `F` goes back to the list. The logs of the first 20 failed jobs are read, and `enter` on the last
row reads those of 20 more.

![The errors of three failed jobs in a list, then one of them in its log](docs/failures.gif)

#### Read the workflow file of a run

`v` shows the file as it was at the run's commit, at the definition of the selected job.

![The workflow file following the selected job](docs/workflow-file.gif)

#### Download artifacts

`4` goes to the artifacts of the run, and `enter` downloads and unzips one.

![Downloading an artifact](docs/artifacts.gif)

#### Run a workflow by hand

`d` in the runs pane asks for the workflow, the branch and the workflow's inputs, then selects the new run.

![Filling in the inputs of a workflow and starting it](docs/dispatch.gif)

#### Approve deployments

`a` opens a window to approve or reject the deployments a run waits for, with an optional comment.

![Approving a deployment to production](docs/approve.gif)

#### Be told when a run finishes

`m` marks the selected run with a `◆`. When it completes or waits for an approval, a desktop notification says so,
unless you are looking at the terminal: then the footer does. The view has to stay open, but it can show another
repository or filter. `m` again removes the mark.

The notification comes from the terminal, also over SSH: kitty, Ghostty, WezTerm, foot, iTerm2, Windows Terminal, and
GNOME Terminal and others based on VTE have them, though some need them turned on. Any other terminal rings its bell.
tmux needs `set -g allow-passthrough on`. In Neovim only the bell rings, once `:set belloff=` allows it.

#### Re-run or cancel a run

`ctrl+r` runs a completed run again, on the same commit: its failed jobs, all its jobs, or only the selected one, with
debug logging if you want it. The selection stays on the job as the new attempt starts.

`x` cancels a run that hasn't completed, once you confirm with `enter`. A run can go on after that, for example in a
step with `if: always()`: a second `x` forces it to stop.

Both need write access to the repository's Actions.

![Re-running the failed jobs of a run](docs/rerun.gif)

## Workflow files

Next to the `runs` view, a few commands work on the workflow files of a repository, in a local clone or a remote one.

### `update-actions`

Lists actions that have updates available. Pass `--update` (`-u`) to apply the changes: local files are rewritten in
place, and remote repositories get one commit per updated file.

It reads the repository's workflows, the composite actions of its own that they use (`uses: ./.github/actions/setup`),
also through each other, and the action at its root if it has one. With `--all-actions`, it reads every composite action
in the repository, for one that publishes actions its own workflows don't use. That isn't the default, as test data and
copies of others' code may hold actions too, which `--update` would change. A local clone says how many it left out.

Use `--check` in CI to exit with status 1 when an update is available. This mode only reports changes. It also fails when
a workflow or an action can't be parsed, or when there is nothing to check. A `./` action that isn't in the repository
only gives a warning, as an earlier step may check it out.

```shell
# Check for updates in the current repository
gh actions-manager update-actions

# Fail a CI job if updates are available
gh actions-manager update-actions --check

# Apply updates to local workflows and actions
gh actions-manager update-actions --update

# Check and update a remote repository
gh actions-manager --repo OWNER/REPO update-actions --update

# Update every action of a repository that publishes several
gh actions-manager update-actions --all-actions --update

# Use a custom commit message when updating a remote repository
gh actions-manager --repo OWNER/REPO update-actions --update --commit-msg "chore: update actions"
```

The output lists the actions that each workflow uses, then those of the repository's own actions:

```text
GitHub Actions CLI, scanning repo in /path/to/repo
.github/workflows/publish.yml (Upload Python Package):
	actions/checkout                           v5 ==> v7.0.1
	actions/setup-python                       v6 ==> v7.1.0
	pypa/gh-action-pypi-publish        release/v1
.github/actions/setup/action.yml (Set up the project):
	actions/setup-node                         v6 ==> v7.1.0
```

Actions with an `==>` have a newer version available.

If your workflows pin major tags (`actions/checkout@v5`), add `-m` to keep them that way. Without it, the latest
full version is suggested (`v7.0.1`), and even an up-to-date `@v7` is flagged because `v7.0.1` is newer:

```shell
gh actions-manager update-actions -m --update
```

```text
.github/workflows/publish.yml (Upload Python Package):
	actions/checkout                           v5 ==> v7
	actions/setup-python                       v6 ==> v7
	pypa/gh-action-pypi-publish        release/v1
```

Actions pinned to a commit SHA are flagged when the commit of the latest release is newer than the pinned one. They stay
pinned when updated: `actions/checkout@<old SHA> # v5.0.0` becomes `actions/checkout@<new SHA> # v7.0.1`.

Reusable workflows that a job calls (`uses: OWNER/REPO/.github/workflows/build.yml@v1`) are checked like actions.

![Updating actions: a pinned one gets the new commit, and its version in the comment](docs/update-actions.gif)

```text
Usage:
  gh actions-manager update-actions [flags]

Flags:
      --all-actions[=true|false]   Check every composite action in the repository, not only those its workflows use
      --check[=true|false]         Exit with status 1 if any updates are available, without writing changes
      --commit-msg string          Commit message, only used for remote repos (default "chore(ci):update actions")
  -h, --help[=true|false]          help for update-actions
  -u, --update[=true|false]        Update actions in workflows and in the repository's own actions (remote repos: commit the changes, local repos: rewrite the files)
```

### `list-workflows`

Lists all workflow files found in a repository.

```shell
gh actions-manager list-workflows
gh actions-manager --repo OWNER/REPO list-workflows
```

```text
.github/workflows/publish.yml - Publish
.github/workflows/test.yml - Test
```

With `--json`, prints the workflows as a JSON array of objects with `path` and `name`:

```shell
gh actions-manager list-workflows --json
```

```json
[{"path":".github/workflows/publish.yml","name":"Publish"},{"path":".github/workflows/test.yml","name":"Test"}]
```

```text
Usage:
  gh actions-manager list-workflows [flags]

Flags:
  -h, --help[=true|false]   help for list-workflows
      --json[=true|false]   Print workflows as JSON
```

### `list-actions`

Lists every action and reusable workflow referenced in a workflow file, given by its path or its file name in
`.github/workflows`, or in one of the repository's own composite actions, given by the path of its file or folder.

```shell
gh actions-manager list-actions test.yml
gh actions-manager list-actions .github/actions/setup
gh actions-manager --repo OWNER/REPO list-actions .github/workflows/test.yml
```

```text
actions/checkout@v3
actions/setup-python@v4
release-drafter/release-drafter@v5
```

With `--json`, prints the actions as a JSON array of objects with `name`, `version`, and `workflow` (the path of the
workflow or action).
An action with no `@version`, such as a local action or a Docker image, has an empty `version`:

```shell
gh actions-manager list-actions test.yml --json
```

```json
[{"name":"actions/checkout","version":"v3","workflow":".github/workflows/test.yml"},{"name":"actions/setup-python","version":"v4","workflow":".github/workflows/test.yml"}]
```

```text
Usage:
  gh actions-manager list-actions WORKFLOW [flags]

Flags:
  -h, --help[=true|false]   help for list-actions
      --json[=true|false]   Print actions as JSON
```

## Global options

Global options can go before or after the command name, for example
`gh actions-manager runs --repo OWNER/REPO`.

```text
Usage:
  gh actions-manager [flags]
  gh actions-manager [command]

Available Commands:
  help           Help about any command
  list-actions   List actions in a workflow
  list-workflows List workflows in repository
  runs           Browse workflow runs, their jobs and logs
  update-actions Show actions that have updates in repository workflows, and optionally update them

Flags:
      --actor string          Show the runs started by a user
  -b, --branch string         Show the runs of a branch
      --commit string         Show the runs of a commit, by its full or short SHA
  -e, --event string          Show the runs triggered by an event, e.g. push
      --github-token string   GitHub token to use. Defaults to GH_TOKEN or GITHUB_TOKEN, then to "gh auth token"
  -h, --help                  help for gh actions-manager
      --interval duration     Time between refreshes, 0 to turn them off (default 30s)
  -L, --limit int             Number of runs to load at first; more load as you move down (default 50)
  -m, --major-only            Update major versions only, e.g., v1.2.3 will not be upgraded to v1.2.4 but to v2
      --pr string             Show the runs of a pull request's latest commit, by its number, e.g. 123
      --repo string           Repository to analyze, a local directory, OWNER/REPO or a GitHub URL (default ".")
  -s, --status string         Show the runs with a status or conclusion, e.g. in_progress or failure
  -v, --verbose count         Increase verbosity: -v shows progress, -vv debug details
      --version               version for gh actions-manager
  -w, --workflow string       Show the runs of a workflow, by file name (ci.yml) or ID
```

## Coming from `gh actions-update` or `github-actions-cli`

> [!NOTE]
> From v2.0.0 on, this extension is written in Go. Up to v1.2.5 it was the `github-actions-cli` Python package, which
> is no longer maintained. The `analyze-orgs` command was dropped in the rewrite; see the [changelog](CHANGELOG.md)
> for the other changes.
>
> The extension used to be called `gh actions-update` (repository `dsoftwareinc/gh-actions-update`). To switch an
> existing install to the new name:
>
> ```shell
> gh extension remove actions-update
> gh extension install dsoftwareinc/gh-actions-manager
> ```

## Development

Requires Go (see `go.mod` for the version).

```shell
# Run the tests
go test ./...

# Build, then run your build as `gh actions-manager`
go build -o gh-actions-manager .
gh extension install .
```

Publishing a GitHub release builds the binaries for all platforms and attaches them to it
(`.github/workflows/gh-extension.yml`).
