package runs

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

// deploymentsSnapshot is what a waiting run waited for when last asked, or why GitHub didn't say.
type deploymentsSnapshot struct {
	pending []github.PendingDeployment
	err     error
}

// approvalWindow approves or rejects the deployments a run waits for, with a comment.
type approvalWindow struct {
	v       *runsView
	run     github.WorkflowRun
	mine    []github.PendingDeployment // those the user may review
	others  []github.PendingDeployment
	fields  form
	comment *formField

	sending string // the state sent to GitHub, "" while none is
	problem string // GitHub's answer when it refused
}

type (
	deploymentsMsg struct {
		runID int64
		deploymentsSnapshot
	}
	reviewedMsg struct {
		window *approvalWindow
		state  string
		err    error
	}
)

func (v *runsView) loadDeployments(run github.WorkflowRun) tea.Cmd {
	if run.Status != "waiting" {
		return nil
	}
	api, repo := v.api, v.repo
	return func() tea.Msg {
		pending, err := api.PendingDeployments(repo, run.ID)
		return deploymentsMsg{run.ID, deploymentsSnapshot{pending, err}}
	}
}

func (v *runsView) deploymentsLoaded(msg deploymentsMsg) {
	if old, ok := v.deployments[msg.runID]; ok && msg.err != nil && old.err == nil {
		return // keep what is known
	}
	v.deployments[msg.runID] = msg.deploymentsSnapshot
}

// waitingFor returns the names of the environments a waiting run waits for, "" if it isn't waiting or they aren't
// known.
func (v *runsView) waitingFor(run github.WorkflowRun) string {
	if run.Status != "waiting" {
		return ""
	}
	return environmentNames(v.deployments[run.ID].pending)
}

func environmentNames(deployments []github.PendingDeployment) string {
	names := make([]string, len(deployments))
	for i, d := range deployments {
		names[i] = d.Environment.Name
	}
	return strings.Join(names, ", ")
}

// runName is how messages name a run: CI #123.
func runName(run github.WorkflowRun) string { return fmt.Sprintf("%s #%d", run.Name, run.RunNumber) }

// openApproval opens the window for the selected run, or says why there is nothing to approve.
func (v *runsView) openApproval() tea.Cmd {
	run, ok := v.selectedRun()
	if !ok {
		return nil
	}
	known, loaded := v.deployments[run.ID]
	switch {
	case run.Status != "waiting":
		v.status = runName(run) + " isn't waiting for approval"
		return nil
	case !loaded:
		v.status = "Loading the deployments of " + runName(run) + "…"
		return nil
	case known.err != nil:
		v.status = "Can't load the deployments of " + runName(run) + ": " + github.ErrorMessage(known.err)
		return nil
	case len(known.pending) == 0:
		v.status = runName(run) + " isn't waiting for approval"
		return nil
	}
	w := &approvalWindow{v: v, run: run, comment: newTextField("comment", "", nil)}
	for _, d := range known.pending {
		if d.CurrentUserCanApprove {
			w.mine = append(w.mine, d)
		} else {
			w.others = append(w.others, d)
		}
	}
	if len(w.mine) == 0 {
		v.status = whoCanApprove(w.others)
		return nil
	}
	w.comment.input.Placeholder = "optional"
	w.fields.fields = []*formField{w.comment}
	v.window = w
	return w.fields.focus(0)
}

func whoCanApprove(deployments []github.PendingDeployment) string {
	var names []string
	for _, d := range deployments {
		for _, r := range d.Reviewers {
			name := r.Reviewer.Login
			if r.Type == "Team" {
				name = r.Reviewer.Slug
			}
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	if len(names) == 0 {
		return environmentNames(deployments) + " has no reviewers: nothing to approve"
	}
	return "Only " + strings.Join(names, ", ") + " can approve " + environmentNames(deployments)
}

func (w *approvalWindow) title() string { return "Approve " + runName(w.run) }

func (w *approvalWindow) form() *form { return &w.fields }

func (w *approvalWindow) keys() []string {
	return []string{"enter approve", "ctrl+r reject", "esc cancel"}
}

func (w *approvalWindow) notice() string {
	switch {
	case w.sending != "":
		verb := map[string]string{github.StateApproved: "Approving ", github.StateRejected: "Rejecting "}[w.sending]
		return styleFaint.Render(verb + environmentNames(w.mine) + "…")
	case w.problem != "":
		return styleRed.Render(w.problem)
	}
	mine := make([]string, len(w.mine))
	for i, d := range w.mine {
		mine[i] = d.Environment.Name
		if left := waitTimerLeft(d, w.v.now()); left != "" {
			mine[i] += " (" + left + " wait timer left)"
		}
	}
	deployments := "deployment"
	if len(mine) > 1 {
		deployments = "deployments"
	}
	text := "Approves or rejects the " + deployments + " to " + strings.Join(mine, ", ") + "."
	if len(w.others) > 0 {
		text += " Others review " + environmentNames(w.others) + "."
	}
	return text
}

func (w *approvalWindow) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	switch {
	case w.sending != "":
		if key == "ctrl+c" {
			return tea.Quit
		}
		return nil
	case key == "esc" || key == "ctrl+c":
		w.v.window = nil
		return nil
	case key == "enter":
		return w.review(github.StateApproved)
	case key == "ctrl+r":
		return w.review(github.StateRejected)
	}
	return w.fields.handleKey(msg)
}

func (w *approvalWindow) update(msg tea.Msg) tea.Cmd {
	if w.sending != "" {
		return nil
	}
	return w.fields.update(msg)
}

// review sends GitHub the answer to the user's deployments.
func (w *approvalWindow) review(state string) tea.Cmd {
	w.sending, w.problem = state, ""
	review := github.DeploymentReview{State: state, Comment: w.comment.value()}
	for _, d := range w.mine {
		review.EnvironmentIDs = append(review.EnvironmentIDs, d.Environment.ID)
	}
	api, repo, run := w.v.api, w.v.repo, w.run
	return func() tea.Msg {
		return reviewedMsg{window: w, state: state, err: api.ReviewDeployments(repo, run.ID, review)}
	}
}

func (v *runsView) reviewed(msg reviewedMsg) tea.Cmd {
	w := msg.window
	w.sending = ""
	environments := environmentNames(w.mine)
	if msg.err != nil {
		verb := map[string]string{github.StateApproved: "approve", github.StateRejected: "reject"}[msg.state]
		w.problem = fmt.Sprintf("Can't %s %s: %s", verb, environments, github.ErrorMessage(msg.err))
		if s := github.ErrorStatus(msg.err); s == http.StatusForbidden || s == http.StatusNotFound {
			w.problem += " (you must be a required reviewer, and the token needs access: the repo scope for a " +
				"classic token)"
		}
		return nil
	}
	if v.window == window(w) {
		v.window = nil
	}
	v.status = map[string]string{github.StateApproved: "Approved ", github.StateRejected: "Rejected "}[msg.state] +
		environments + " for " + runName(w.run)
	delete(v.deployments, w.run.ID)
	return v.reloadRun(w.run)
}

// waitTimerLeft returns how long an environment's wait timer still runs, in minutes, "" if it doesn't.
func waitTimerLeft(d github.PendingDeployment, now time.Time) string {
	if d.WaitTimer == 0 || d.WaitTimerStartedAt.IsZero() {
		return ""
	}
	left := d.WaitTimerStartedAt.Add(time.Duration(d.WaitTimer) * time.Minute).Sub(now)
	if left <= 0 {
		return ""
	}
	return fmt.Sprintf("%dm", int((left+time.Minute-1)/time.Minute))
}
