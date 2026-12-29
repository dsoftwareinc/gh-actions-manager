package runs

import (
	"net/http"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

// rerunWindow runs a completed run again: it asks which of its jobs, and whether they log more.
type rerunWindow struct {
	v           *runsView
	run         github.WorkflowRun
	job         github.Job // the job selected when it opened, zero if none
	fields      form
	jobs, debug *formField

	sending bool
	problem string // GitHub's answer when it refused
}

// The values of the window's list of jobs.
const (
	rerunFailed = "failed"
	rerunAll    = "all"
	rerunOne    = "job"
)

// rerunAttempt is an attempt of a run that GitHub agreed to run again.
type rerunAttempt struct {
	run            github.WorkflowRun // as it was
	jobs           map[int64]bool     // the IDs of its jobs
	status         string             // what the footer said about it
	runsIn, jobsIn bool               // the runs, and the jobs, have loaded since
}

type (
	rerunMsg struct {
		window *rerunWindow
		what   string // the jobs that run again
		err    error
	}
	// recheckMsg asks for the runs and the jobs of run once more, as the last answers still had the attempt before its
	// re-run.
	recheckMsg struct{ run github.WorkflowRun }
)

func (v *runsView) openRerun() tea.Cmd {
	run, ok := v.selectedRun()
	switch {
	case !ok:
		return nil
	case !v.hasToken:
		v.status = "Re-running a workflow needs a token: run gh auth login, or pass --github-token"
		return nil
	case run.Status != "completed":
		v.status = runName(run) + " is still running: x cancels it"
		return nil
	}
	w := &rerunWindow{v: v, run: run}
	var choices []choice
	// What runs again are the jobs of the latest attempt, whichever shows. They aren't refreshed while another does.
	known := v.jobsCache[jobsKey{run: run.ID}]
	latest := known.jobs
	if v.attempt > 0 && !known.updated.Equal(run.UpdatedAt) {
		latest = nil
	}
	if hasFailedJobs(run, latest) {
		choices = append(choices, choice{rerunFailed, "failed jobs"})
	}
	choices = append(choices, choice{rerunAll, "all jobs"})
	chosen := choices[0].value
	selected, _ := v.selectedJob()
	i := slices.IndexFunc(latest, func(j github.Job) bool {
		return j.ID == selected.ID || v.attempt > 0 && j.Name == selected.Name
	})
	if i >= 0 && v.jobsRunID == run.ID {
		w.job = latest[i]
		choices = append(choices, choice{rerunOne, "only " + w.job.Name})
		if v.focus == paneJobs || v.focus == paneLog {
			chosen = rerunOne
		}
	}
	w.jobs = newListField("jobs", chosen, choices)
	w.debug = &formField{name: "debug logging", kind: fieldCheck}
	w.fields.fields = []*formField{w.jobs, w.debug}
	v.window = w
	return nil
}

// hasFailedJobs reports whether a run has jobs that GitHub counts as failed: those cancelled are. They may not be among
// the jobs loaded, but the run's conclusion then tells.
func hasFailedJobs(run github.WorkflowRun, loaded []github.Job) bool {
	again := func(conclusion string) bool {
		return conclusion == "failure" || conclusion == "timed_out" || conclusion == "cancelled"
	}
	return again(run.Conclusion) || slices.ContainsFunc(loaded, func(j github.Job) bool { return again(j.Conclusion) })
}

func (w *rerunWindow) title() string { return "Re-run " + runName(w.run) }

func (w *rerunWindow) form() *form { return &w.fields }

func (w *rerunWindow) keys() []string {
	return []string{"↑↓ field", "←→ choose", "space toggle", "enter re-run", "esc cancel"}
}

func (w *rerunWindow) notice() string {
	switch {
	case w.sending:
		return styleFaint.Render("Asking GitHub to re-run " + runName(w.run) + "…")
	case w.problem != "":
		return styleRed.Render(w.problem)
	case w.jobs.value() == rerunAll:
		return styleFaint.Render("Runs the same commit again.")
	}
	return styleFaint.Render("Runs the same commit again. Jobs that depend on a re-run job run too.")
}

func (w *rerunWindow) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	switch {
	case w.sending:
		if key == "ctrl+c" {
			return tea.Quit
		}
		return nil
	case key == "esc" || key == "ctrl+c":
		w.v.window = nil
		return nil
	case key == "enter":
		return w.start()
	}
	return w.fields.handleKey(msg)
}

func (w *rerunWindow) update(tea.Msg) tea.Cmd { return nil } // it has no text field

// start asks GitHub to run the jobs chosen again.
func (w *rerunWindow) start() tea.Cmd {
	w.sending, w.problem = true, ""
	api, repo, run, job, debug := w.v.api, w.v.repo, w.run, w.job, w.debug.checked
	what, send := "the failed jobs", func() error { return api.RerunFailedJobs(repo, run.ID, debug) }
	switch w.jobs.value() {
	case rerunAll:
		what, send = "all jobs", func() error { return api.RerunRun(repo, run.ID, debug) }
	case rerunOne:
		what, send = job.Name, func() error { return api.RerunJob(repo, job.ID, debug) }
	}
	return func() tea.Msg { return rerunMsg{window: w, what: what, err: send()} }
}

func (v *runsView) rerunDone(msg rerunMsg) tea.Cmd {
	w := msg.window
	w.sending = false
	if msg.err != nil {
		w.problem = "Can't re-run " + runName(w.run) + ": " + github.ErrorMessage(msg.err) +
			accessNote(msg.err, "Re-running a workflow")
		return nil
	}
	if v.window == window(w) {
		v.window = nil
	}
	v.status = "Re-running " + msg.what + " of " + runName(w.run)
	v.rerun = &rerunAttempt{run: w.run, jobs: map[int64]bool{}, status: v.status}
	for _, j := range v.jobsCache[jobsKey{run: w.run.ID}].jobs {
		v.rerun.jobs[j.ID] = true
	}
	var latest tea.Cmd
	if v.jobsRunID == w.run.ID {
		latest = v.showAttempt(0)
	}
	return tea.Batch(latest, v.reloadRun(w.run))
}

// rerunReloaded follows a re-run until the runs, and the jobs if its run is still selected, have loaded once. If either
// is still as before it, it asks for them once more, a little later.
func (v *runsView) rerunReloaded(runs, jobs bool) tea.Cmd {
	r := v.rerun
	if r == nil {
		return nil
	}
	r.runsIn, r.jobsIn = r.runsIn || runs, r.jobsIn || jobs
	i := slices.IndexFunc(v.runs, func(run github.WorkflowRun) bool { return run.ID == r.run.ID })
	if runs && i < 0 && v.filter != (github.RunFilter{}) && v.status == r.status {
		v.status += ": the filter may hide its run"
	}
	latestShown := v.shownKey() == jobsKey{run: r.run.ID}
	if !r.runsIn || !r.jobsIn && latestShown {
		return nil
	}
	v.rerun = nil
	oldRun := i >= 0 && v.runs[i].RunAttempt == r.run.RunAttempt && v.runs[i].Status == "completed"
	oldJobs := latestShown && len(v.jobs) > 0 &&
		!slices.ContainsFunc(v.jobs, func(j github.Job) bool { return !r.jobs[j.ID] })
	if !oldRun && !oldJobs {
		return nil
	}
	msg := recheckMsg{run: r.run}
	if v.recheck <= 0 {
		return func() tea.Msg { return msg }
	}
	return tea.Tick(v.recheck, func(time.Time) tea.Msg { return msg })
}

// reloadRun reloads the runs, and the jobs of run if it is still the selected one.
func (v *runsView) reloadRun(run github.WorkflowRun) tea.Cmd {
	cmds := []tea.Cmd{v.loadRuns()}
	if selected, ok := v.selectedRun(); ok && selected.ID == run.ID {
		cmds = append(cmds, v.loadJobs(selected))
	}
	return tea.Batch(cmds...)
}

// accessNote says what action needs when GitHub's refusal may be about access, "" for any other error.
func accessNote(err error, action string) string {
	if s := github.ErrorStatus(err); s != http.StatusForbidden && s != http.StatusNotFound {
		return ""
	}
	return ". " + action + " needs write access to the repository's Actions (the repo scope for a classic token)"
}
