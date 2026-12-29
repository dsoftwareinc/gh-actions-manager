package runs

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

// runsFilter is the filter as the user gave it: Commit may be short, and pr is the number of a pull request whose
// latest commit the runs are for, 0 for none. GitHub only takes a full SHA: see resolveFilter.
type runsFilter struct {
	github.RunFilter
	pr int
}

func (f runsFilter) active() bool { return f != runsFilter{} }

// request is the filter GitHub is asked for the runs with, once the commit is known.
func (f runsFilter) request(commit string) github.RunFilter {
	f.Commit = commit
	return f.RunFilter
}

const fullSHA = 40 // digits

type noCommitError struct{ commit string }

func (e *noCommitError) Error() string { return "no commit " + e.commit }

type noPullRequestError struct{ number int }

func (e *noPullRequestError) Error() string { return fmt.Sprintf("no pull request #%d", e.number) }

// validCommit reports whether s may be the start of a commit's SHA, long enough for GitHub to look for it.
func validCommit(s string) bool {
	return len(s) >= 4 && len(s) <= fullSHA && strings.Trim(s, "0123456789abcdefABCDEF") == ""
}

// parsePullRequest returns the number in s, with or without a #, or 0 if s is empty.
func parsePullRequest(s string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(strings.TrimPrefix(s, "#"), 10, 31)
	if err != nil || n == 0 {
		return 0, fmt.Errorf("%q isn't a pull request's number", s)
	}
	return int(n), nil
}

// resolveFilter returns the filter to ask GitHub for the runs with, which has the full SHA of f's commit, or of the
// latest one of its pull request. That one changes with each push, so it is asked for every time; known, the SHA found
// for f before, saves asking for a commit again.
func resolveFilter(api github.API, repo string, f runsFilter, known string) (github.RunFilter, error) {
	filter := f.RunFilter
	switch {
	case f.pr > 0:
		sha, err := api.PullRequestHead(repo, f.pr)
		if errors.Is(err, github.ErrNotFound) {
			err = &noPullRequestError{f.pr}
		}
		filter.Commit = sha
		return filter, err
	case f.Commit == "":
		return filter, nil
	}
	typed := strings.ToLower(f.Commit)
	switch {
	case len(typed) == fullSHA:
		filter.Commit = typed
		return filter, nil
	case strings.HasPrefix(known, typed):
		filter.Commit = known
		return filter, nil
	}
	commit, err := api.Commit(repo, typed)
	// GitHub also takes the name of a branch or a tag, which may look like a SHA.
	if errors.Is(err, github.ErrNotFound) || err == nil && !strings.HasPrefix(commit.SHA, typed) {
		err = &noCommitError{typed}
	}
	filter.Commit = commit.SHA
	return filter, err
}

// commitErrorText explains why the filter's commit or pull request couldn't be found, "" if err says something else.
func (v *runsView) commitErrorText(err error) string {
	var noCommit *noCommitError
	var noPullRequest *noPullRequestError
	switch {
	case errors.As(err, &noCommit):
		return fmt.Sprintf("No commit %s in %s, or more than one: type more of it", noCommit.commit, v.repo)
	case errors.As(err, &noPullRequest):
		return fmt.Sprintf("No pull request #%d in %s", noPullRequest.number, v.repo)
	}
	return ""
}

// pullRequestLabel is how the header shows the filter's pull request, with its latest commit once that is known.
func (v *runsView) pullRequestLabel() string {
	switch {
	case v.filter.pr == 0:
		return ""
	case v.commit == "":
		return fmt.Sprintf("#%d", v.filter.pr)
	}
	return fmt.Sprintf("#%d (%s)", v.filter.pr, shortSHA(v.commit))
}
