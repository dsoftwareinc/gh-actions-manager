package runs

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

// cancelQuestion asks in the footer whether to cancel a run, or to force it to stop when it didn't once asked. It has
// the keyboard until it is answered.
type cancelQuestion struct {
	run   github.WorkflowRun
	force bool
}

type cancelledMsg struct {
	run github.WorkflowRun
	err error
}

func (v *runsView) askToCancel() tea.Cmd {
	run, ok := v.selectedRun()
	switch {
	case !ok:
	case !v.hasToken:
		v.status = "Cancelling a run needs a token: run gh auth login, or pass --github-token"
	case run.Status == "completed":
		v.status = runName(run) + " has already completed"
	default:
		attempt, asked := v.cancelAsked[run.ID]
		v.cancelling = &cancelQuestion{run: run, force: asked && attempt == run.RunAttempt}
	}
	return nil
}

// handleCancelKey answers the question: enter cancels the run, and any other key keeps it.
func (v *runsView) handleCancelKey(key string) tea.Cmd {
	q := v.cancelling
	v.cancelling = nil
	if key != "enter" {
		return nil
	}
	v.status = "Asking GitHub to cancel " + runName(q.run) + "…"
	send := v.api.CancelRun
	if q.force {
		send = v.api.ForceCancelRun
	}
	repo := v.repo
	return func() tea.Msg { return cancelledMsg{run: q.run, err: send(repo, q.run.ID)} }
}

// cancelDone says what GitHub answered. The run may go on for a while, or not stop at all: a refresh tells.
func (v *runsView) cancelDone(msg cancelledMsg) tea.Cmd {
	if msg.err != nil {
		v.status = "Can't cancel " + runName(msg.run) + ": " + github.ErrorMessage(msg.err) +
			accessNote(msg.err, "Cancelling a run")
		return nil
	}
	v.cancelAsked[msg.run.ID] = msg.run.RunAttempt
	v.status = "Asked GitHub to cancel " + runName(msg.run)
	return v.reloadRun(msg.run)
}

// renderCancelQuestion renders the question in the footer, shortened in a narrow window.
func (v *runsView) renderCancelQuestion() string {
	name := runName(v.cancelling.run)
	texts := []string{"Cancel " + name + "? enter cancel it · esc keep it", "Cancel " + name + "? enter · esc",
		"Cancel? enter · esc"}
	if v.cancelling.force {
		texts = []string{name + " hasn't stopped yet. Force it? enter force it · esc keep it",
			"Force " + name + "? enter · esc", "Force? enter · esc"}
	}
	for len(texts) > 1 && 1+ansi.StringWidth(texts[0]) > v.width {
		texts = texts[1:]
	}
	return fit(" "+styleAccent.Render(texts[0]), v.width)
}
