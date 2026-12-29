package runs

import (
	"slices"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

// A new attempt of a run gives its jobs new IDs, so what the user selected and expanded is found again by name.

// awaitedJobs is what to select and expand, by job name, once jobs with these names load: a new attempt may list a job
// only when those it depends on are done.
type awaitedJobs struct {
	selected string // "" for none
	step     int    // of the selected job, 0 for the job itself
	expanded map[string]bool
}

// awaitGone awaits the jobs shown that next, about to replace them, no longer has.
func (v *runsView) awaitGone(next []github.Job) {
	selected, step := v.selectedJobAndStep()
	for _, j := range v.jobs {
		if slices.ContainsFunc(next, func(n github.Job) bool { return n.ID == j.ID }) {
			continue
		}
		if v.expanded[j.ID] {
			if v.awaited.expanded == nil {
				v.awaited.expanded = map[string]bool{}
			}
			v.awaited.expanded[j.Name] = true
		}
		delete(v.expanded, j.ID)
		// A job awaited already is the user's choice, and the one selected only the default until it shows.
		if j.ID == selected && v.awaited.selected == "" {
			v.awaited.selected, v.awaited.step = j.Name, step
		}
	}
}

// choseJob notes that the user, not the view, chose the job selected.
func (v *runsView) choseJob() { v.awaited.selected, v.jobChosen = "", true }

// expandAwaited expands the awaited jobs among those that have loaded, before their rows are built.
func (v *runsView) expandAwaited() {
	for _, j := range v.jobs {
		if v.awaited.expanded[j.Name] {
			v.expanded[j.ID] = true
			delete(v.awaited.expanded, j.Name)
		}
	}
}

// selectAwaited selects the awaited job, and its step if it is listed, and reports whether it has loaded.
func (v *runsView) selectAwaited() bool {
	if v.awaited.selected == "" {
		return false
	}
	i := slices.IndexFunc(v.jobs, func(j github.Job) bool { return j.Name == v.awaited.selected })
	if i < 0 {
		return false
	}
	step := v.awaited.step
	v.awaited.selected, v.awaited.step = "", 0
	return v.selectJob(v.jobs[i].ID, step)
}
