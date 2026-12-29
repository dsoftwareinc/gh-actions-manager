package runs

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

// A run that was re-run has several attempts, each with its own jobs. The view shows those of the latest, attempt 0,
// until the user goes to another.

// jobsKey is an attempt of a run, 0 for the latest.
type jobsKey struct {
	run     int64
	attempt int
}

func (v *runsView) shownKey() jobsKey { return jobsKey{v.jobsRunID, v.attempt} }

// listJobs returns what gets the pages of the jobs of an attempt.
func (v *runsView) listJobs(key jobsKey) jobsPage {
	api, repo := v.api, v.repo
	if key.attempt == 0 {
		return func(page int) ([]github.Job, int, error) { return api.ListJobs(repo, key.run, page) }
	}
	return func(page int) ([]github.Job, int, error) {
		return api.ListAttemptJobs(repo, key.run, key.attempt, page)
	}
}

// followEarlierAttempt loads what a refresh still loads while an earlier attempt shows: what its run waits for, and the
// artifacts if they are missing.
func (v *runsView) followEarlierAttempt(run github.WorkflowRun) tea.Cmd {
	return tea.Batch(v.loadMissingArtifacts(run), v.loadDeployments(run))
}

// moveAttempt shows the next (delta 1) or previous (-1) attempt of the selected run.
func (v *runsView) moveAttempt(delta int) tea.Cmd {
	run, ok := v.selectedRun()
	if !ok {
		return nil
	}
	latest := run.RunAttempt
	next := v.attempt + delta
	if v.attempt == 0 {
		next = latest + delta
	}
	switch {
	case latest <= 1:
		v.status = runName(run) + " has a single attempt"
		return nil
	case next < 1:
		v.status = "Attempt 1 is the first"
		return nil
	case next > latest:
		v.status = fmt.Sprintf("Attempt %d is the latest", latest)
		return nil
	case next == latest:
		next = 0
	}
	return v.showAttempt(next)
}

// showAttempt shows the jobs of an attempt of the selected run. The job the user chose, if any, stays selected, and
// those expanded stay so, by name.
func (v *runsView) showAttempt(attempt int) tea.Cmd {
	run, ok := v.selectedRun()
	if !ok || run.ID != v.jobsRunID || attempt == v.attempt {
		return nil
	}
	v.awaitGone(v.jobsCache[jobsKey{run.ID, attempt}].jobs)
	if !v.jobChosen {
		v.awaited.selected = "" // the one worth looking at first may be another
	}
	v.attempt = attempt
	return v.showJobs(run)
}

// attemptNote says which attempt shows, "" for the latest.
func (v *runsView) attemptNote() string {
	run, ok := v.selectedRun()
	if !ok || v.attempt == 0 {
		return ""
	}
	return styleYellow.Render(fmt.Sprintf(" · attempt %d of %d", v.attempt, run.RunAttempt))
}
