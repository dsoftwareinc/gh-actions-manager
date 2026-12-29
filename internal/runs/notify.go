package runs

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

// A run marked with m is followed until it completes, also when the runs shown don't have it, and the user is told
// then, and when it waits for an approval.

// mark is a marked run, as it was when last seen.
type mark struct{ run github.WorkflowRun }

// alerter reaches the user when they look at something else. Its zero value asks the terminal to.
type alerter struct {
	send       func(tea.Notification) tea.Cmd
	ring       func() tea.Cmd
	alwaysRing bool // the view runs in Neovim, which drops notifications though the terminal around it shows them
}

// alert notifies the user, or rings if the terminal is known not to show notifications.
func (v *runsView) alert(n tea.Notification) tea.Cmd {
	send, ring := v.alerter.send, v.alerter.ring
	if send == nil {
		send = tea.SendNotification
	}
	if ring == nil {
		ring = func() tea.Cmd { return tea.Raw("\a") }
	}
	var cmds []tea.Cmd
	canNotify := v.canNotify == nil || *v.canNotify
	if canNotify {
		cmds = append(cmds, send(n))
	}
	if !canNotify || v.alerter.alwaysRing {
		cmds = append(cmds, ring())
	}
	return tea.Batch(cmds...)
}

// toggleMark marks a run, or removes its mark.
func (v *runsView) toggleMark(run github.WorkflowRun) tea.Cmd {
	switch name := runName(run); {
	case v.marks[run.ID] != nil:
		delete(v.marks, run.ID)
		v.status = name + " is no longer marked"
	case run.Status == "completed":
		v.status = name + " has already completed"
	case v.interval <= 0:
		v.status = "Marking needs automatic refreshes: start without --interval 0"
	default:
		v.marks[run.ID] = &mark{run: run}
		v.status = "You'll be told when " + name + " finishes"
		v.markStatus = v.status
		v.addBellNote()
		if v.canNotify == nil {
			return tea.RequestNotificationSupport
		}
	}
	return nil
}

// notificationSupport keeps what the terminal answered, and adds it to the message that m left, if it still shows.
func (v *runsView) notificationSupport(msg tea.NotificationSupportMsg) {
	v.canNotify = &msg.Supported
	v.addBellNote()
}

// addBellNote says so after the message of m, if it shows, when the bell is all there is.
func (v *runsView) addBellNote() {
	switch {
	case v.status == "" || v.status != v.markStatus:
	case v.alerter.alwaysRing:
		v.status += " (Neovim can only ring its bell, if belloff lets it)"
	case v.canNotify != nil && !*v.canNotify:
		v.status += " (this terminal can only ring its bell)"
	}
}

type markedRunMsg struct {
	id  int64
	run github.WorkflowRun
	err error
}

// checkMarks tells the user what happened to the marked runs among runs, which have just loaded, and asks for the
// others.
func (v *runsView) checkMarks(runs []github.WorkflowRun) tea.Cmd {
	if len(v.marks) == 0 {
		return nil
	}
	seen := map[int64]bool{}
	var cmds []tea.Cmd
	for _, r := range runs {
		seen[r.ID] = true
		cmds = append(cmds, v.checkMark(r))
	}
	return tea.Batch(append(cmds, v.askMarked(seen))...)
}

// askMarked asks for each marked run, but those seen.
func (v *runsView) askMarked(seen map[int64]bool) tea.Cmd {
	var cmds []tea.Cmd
	api, repo := v.api, v.repo
	for _, id := range slices.Sorted(maps.Keys(v.marks)) {
		if !seen[id] {
			cmds = append(cmds, func() tea.Msg {
				run, err := api.GetRun(repo, id)
				return markedRunMsg{id: id, run: printableRuns([]github.WorkflowRun{run})[0], err: err}
			})
		}
	}
	return tea.Batch(cmds...)
}

func (v *runsView) markedRunLoaded(msg markedRunMsg) tea.Cmd {
	m := v.marks[msg.id]
	switch {
	case m == nil:
		return nil
	case errors.Is(msg.err, github.ErrNotFound):
		delete(v.marks, msg.id)
		v.tell(runName(m.run) + " no longer exists")
		return nil
	case msg.err != nil:
		return nil // the next refresh asks again
	}
	if olderThan(msg.run, m.run) {
		return nil
	}
	i := slices.IndexFunc(v.runs, func(r github.WorkflowRun) bool { return r.ID == msg.id })
	if i >= 0 && !olderThan(msg.run, v.runs[i]) {
		v.runs = slices.Clone(v.runs) // a request may be reading them
		v.runs[i] = msg.run
	}
	return v.checkMark(msg.run)
}

// olderThan reports whether a run is as it was before other, the same run: answers can cross.
func olderThan(run, other github.WorkflowRun) bool {
	return cmp.Or(cmp.Compare(run.RunAttempt, other.RunAttempt), run.UpdatedAt.Compare(other.UpdatedAt)) < 0
}

// checkMark compares a run with its mark, if it has one, and tells the user if it has completed or now waits.
func (v *runsView) checkMark(run github.WorkflowRun) tea.Cmd {
	m := v.marks[run.ID]
	if m == nil || olderThan(run, m.run) {
		return nil
	}
	waited := m.run.Status == "waiting"
	m.run = run
	title := runName(run)
	switch {
	case run.Status == "completed":
		delete(v.marks, run.ID)
		title += " " + resultWords(run.Conclusion)
	case run.Status == "waiting" && !waited:
		title += " waits for approval"
	default:
		return nil
	}
	v.tell(title)
	body := strings.Join(nonEmpty([]string{run.DisplayTitle, run.HeadBranch, v.repo}), " · ")
	return v.alert(tea.Notification{Title: title, Body: body, OnlyWhenUnfocused: true})
}

// tell says what happened to a marked run. The footer of a hidden view isn't seen: the reposView says it in the one
// that is.
func (v *runsView) tell(text string) {
	if v.hidden {
		v.untold = append(v.untold, text)
		return
	}
	v.say(text)
}

// say shows what happened to a marked run in the footer, before what it still says of others.
func (v *runsView) say(text string) {
	if v.told != "" && v.status == v.told {
		text += ", " + v.told
	}
	v.status, v.told = text, text
}

// resultWords says how a run ended, after its name.
func resultWords(conclusion string) string {
	switch conclusion {
	case "success":
		return "passed"
	case "failure":
		return "failed"
	case "cancelled":
		return "was cancelled"
	case "timed_out":
		return "timed out"
	case "startup_failure":
		return "failed to start"
	case "skipped":
		return "was skipped"
	case "action_required":
		return "needs an action"
	}
	return "finished: " + conclusion
}
