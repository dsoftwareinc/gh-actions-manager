// Package runs holds the runs command: a full-screen view of a repository's workflow runs, the jobs of a run and
// the log of a job, with the log's parsing and the repository's name from its git remotes.
package runs

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/cmdutil"
	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

// NewCmd returns the runs command.
func NewCmd(a *cmdutil.App) *cobra.Command {
	var runsOpts Options
	runsCmd := &cobra.Command{
		Use:   "runs",
		Short: "Browse workflow runs, their jobs and logs",
		Long: `Browse a repository's latest workflow runs, the jobs of a run and the log of a job, in a full-screen view
that refreshes by itself. Press ? in the view for its keys.

The repository is --repo: OWNER/REPO, or a local clone, whose remotes say which GitHub repository it is. In a folder
that isn't in a git repository, the view shows one of the clones in its sub-folders, and r lists the others.`,
		Example: `  gh actions-manager runs
  gh actions-manager runs --branch main --workflow ci.yml
  gh actions-manager runs --pr 123
  gh actions-manager --repo cli/cli runs --status failure`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error { return Run(a, runsOpts) },
	}
	AddFlags(runsCmd, &runsOpts)
	return runsCmd
}

// Options are the runs command's flags, which the root command takes too.
type Options struct {
	filter   github.RunFilter
	commit   string
	pr       string // a number, with or without #
	limit    int
	interval time.Duration
}

// AddFlags adds the runs command's flags to cmd, setting opts.
func AddFlags(cmd *cobra.Command, opts *Options) {
	flags := cmd.Flags()
	flags.StringVarP(&opts.filter.Branch, "branch", "b", "", "Show the runs of a branch")
	flags.StringVarP(&opts.filter.Workflow, "workflow", "w", "",
		"Show the runs of a workflow, by file name (ci.yml) or ID")
	flags.StringVarP(&opts.filter.Event, "event", "e", "", "Show the runs triggered by an event, e.g. push")
	flags.StringVarP(&opts.filter.Status, "status", "s", "",
		"Show the runs with a status or conclusion, e.g. in_progress or failure")
	flags.StringVar(&opts.filter.Actor, "actor", "", "Show the runs started by a user")
	flags.StringVar(&opts.commit, "commit", "", "Show the runs of a commit, by its full or short SHA")
	flags.StringVar(&opts.pr, "pr", "",
		"Show the runs of a pull request's latest commit, by its number, e.g. 123")
	flags.IntVarP(&opts.limit, "limit", "L", 50, "Number of runs to load at first; more load as you move down")
	flags.DurationVar(&opts.interval, "interval", 30*time.Second, "Time between refreshes, 0 to turn them off")
}

// runsFilter returns the filter the flags make.
func (o Options) runsFilter() (runsFilter, error) {
	filter := runsFilter{RunFilter: o.filter}
	// The API takes a workflow's file name, not its path.
	filter.Workflow = path.Base(strings.ReplaceAll(filter.Workflow, "\\", "/"))
	if filter.Workflow == "." {
		filter.Workflow = ""
	}
	commit := strings.TrimSpace(o.commit)
	pr, err := parsePullRequest(o.pr)
	switch {
	case commit != "" && strings.TrimSpace(o.pr) != "":
		return filter, errors.New("use --commit or --pr, not both")
	case commit != "" && !validCommit(commit):
		return filter, fmt.Errorf("--commit must be 4 to 40 hexadecimal digits, got %q", o.commit)
	case err != nil:
		return filter, fmt.Errorf("--pr must be a pull request's number, got %q", o.pr)
	}
	filter.Commit, filter.pr = strings.ToLower(commit), pr
	return filter, nil
}

// ErrNoTerminal is the error of the runs view without a terminal.
var ErrNoTerminal = errors.New("the runs view needs a terminal; in scripts, use gh run list and gh run view")

// Run opens the runs view of the repository --repo names, until the user quits.
func Run(a *cmdutil.App, opts Options) error {
	if opts.limit < 1 {
		return fmt.Errorf("--limit must be at least 1, got %d", opts.limit)
	}
	if opts.interval < 0 {
		return fmt.Errorf("--interval can't be negative, got %s", opts.interval)
	}
	filter, err := opts.runsFilter()
	if err != nil {
		return err
	}
	if !a.Interactive {
		return ErrNoTerminal
	}
	gh, err := a.GitHub()
	if err != nil {
		return err
	}
	clones, stopped, err := repositories(a.RepoArg, a.APIHost())
	if err != nil {
		return err
	}
	if len(clones) == 1 { // several say it in their own views, so that opening many doesn't wait
		if err := gh.CheckRepo(clones[0].repo); errors.Is(err, github.ErrNotFound) {
			return fmt.Errorf("repository %s not found, or the token can't access it", clones[0].repo)
		} else if err != nil {
			return err
		}
	}
	view, first := newView(gh, clones, runsViewOptions{
		filter:   filter,
		limit:    opts.limit,
		interval: opts.interval,
		debounce: 150 * time.Millisecond,

		downloadDir: ".",
		hasToken:    a.HasToken(),
		recheck:     3 * time.Second,
		alerter:     alerter{alwaysRing: os.Getenv("NVIM") != ""},
	})
	if stopped {
		first.status = "Stopped looking after 5,000 folders: some repositories may be missing"
	}
	defer first.downloads.stop()
	program := tea.NewProgram(view)
	defer quitOnHangup(program)()
	_, err = program.Run()
	return err
}

// quitOnHangup makes the program quit when its terminal closes, so that Run cleans up: Bubble Tea handles SIGINT and
// SIGTERM, but SIGHUP would end the process at once. The function it returns undoes it.
func quitOnHangup(p *tea.Program) (stop func()) {
	hangup := make(chan os.Signal, 1)
	signal.Notify(hangup, syscall.SIGHUP)
	done := make(chan struct{})
	go func() {
		select {
		case <-hangup:
			p.Quit()
		case <-done:
		}
	}()
	return func() {
		signal.Stop(hangup)
		close(done)
	}
}

// newView returns the runs view of a repository, or one that switches between several, and the first one's own view.
func newView(gh github.API, clones []clone, opts runsViewOptions) (tea.Model, *runsView) {
	if len(clones) == 1 {
		view := newRunsView(gh, clones[0].repo, opts)
		return view, view
	}
	several := newReposView(gh, clones, opts)
	return several, several.repos[0].view
}

// repositories returns the repository arg names, as githubRepoName does, or when arg is a folder outside any git
// repository, those cloned in its sub-folders. stopped is set if there may be more.
func repositories(arg, host string) (clones []clone, stopped bool, err error) {
	repo, err := githubRepoName(arg, host)
	var outside *notInCloneError
	if !errors.As(err, &outside) {
		return []clone{{repo: repo}}, false, err
	}
	clones, stopped, err = findClones(outside.dir, host, maxFolders)
	if err != nil {
		return nil, false, err
	}
	if len(clones) == 0 {
		err = fmt.Errorf("no GitHub repository in %s or in its sub-folders, %d levels down: use --repo OWNER/REPO",
			outside.dir, cloneDepth)
		if stopped {
			err = fmt.Errorf("%w (stopped looking after 5,000 folders)", err)
		}
	}
	return clones, stopped, err
}
