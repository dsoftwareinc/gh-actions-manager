package runs

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

const (
	// maxFailureErrors is how many errors of a job are listed.
	maxFailureErrors = 10
	// failureContext is how many lines are listed before an error that says nothing by itself.
	failureContext = 5
	// failuresAtOnce is how many failed jobs' logs are read at first, and how many more each time the user asks.
	failuresAtOnce = 20
	// maxFailureLoads bounds the logs loading at the same time.
	maxFailureLoads = 4
)

// jobFailure is what a failed job's log says about why it failed.
type jobFailure struct {
	step    github.Step // the first that failed, zero if none did
	context []string    // the lines before the first error, when no error says more than an exit code
	errors  []failureLine
	more    int // the errors left out
}

// failureLine is an error of a job's log.
type failureLine struct {
	text  string
	index int // among the log's errors, as in runsView.errorLines
}

// exitCodeError is the error GitHub adds for a command that failed, whatever the reason.
var exitCodeError = regexp.MustCompile(`^Process completed with exit code \d+\.$`)

// isErrorLine reports whether a line of a log is an error.
func isErrorLine(text string) bool { return strings.HasPrefix(text, "##[error]") }

// plainLogText is a line of a log without colors and without the marker of its command, false if it isn't shown.
func plainLogText(text string) (string, bool) {
	text = ansi.Strip(text)
	marker, rest, _ := strings.Cut(text, "]")
	switch marker {
	case "##[error", "##[warning", "##[notice", "##[command", "[command", "##[debug", "##[group":
		return rest, true
	case "##[endgroup":
		return "", false
	}
	return text, true
}

func extractFailure(log *jobLog) jobFailure {
	var f jobFailure
	count, allExitCodes := 0, true
	for _, s := range log.steps {
		if f.step.Number == 0 && failed(s.step.Conclusion) {
			f.step = s.step
		}
		if s.step.Conclusion == "skipped" {
			continue // the log pane doesn't show its lines
		}
		for i, l := range s.lines {
			if !isErrorLine(l.text) {
				continue
			}
			text, _ := plainLogText(l.text)
			if count == 0 {
				f.context = linesBefore(s.lines[:i])
			}
			allExitCodes = allExitCodes && exitCodeError.MatchString(text)
			if len(f.errors) < maxFailureErrors {
				f.errors = append(f.errors, failureLine{text: text, index: count})
			} else {
				f.more++
			}
			count++
		}
	}
	if !allExitCodes {
		f.context = nil
	}
	return f
}

// linesBefore returns the last of lines that aren't empty, in their order.
func linesBefore(lines []logLine) []string {
	var last []string
	for i := len(lines) - 1; i >= 0 && len(last) < failureContext; i-- {
		if text, ok := plainLogText(lines[i].text); ok && strings.TrimSpace(text) != "" {
			last = append([]string{text}, last...)
		}
	}
	return last
}

// failureResult is what is known of a failed job's log: why the job failed, or why its log couldn't be loaded.
type failureResult struct {
	failure jobFailure
	err     error
}

// failuresList lists the errors of a run's failed jobs in the log pane, a row per line. It is kept while its run stays
// selected.
type failuresList struct {
	pane        textPane
	rows        []failureRow
	selected    int            // index of the selected row
	limit       int            // how many failed jobs are listed
	loading     map[int64]bool // IDs of the jobs whose log is on its way
	pagesFailed bool           // a page of the run's jobs couldn't be loaded, so some may be missing
}

type failureRowKind int

const (
	rowJob failureRowKind = iota
	rowError
	rowMoreErrors // of the job, past those listed
	rowMoreJobs   // that failed, past those listed
	rowContext
	rowNote
)

type failureRow struct {
	kind failureRowKind
	job  github.Job // zero for the rows about the whole run
	err  int        // index of the error in the job's jobFailure
	text string     // as drawn
}

func (r failureRow) selectable() bool { return r.kind < rowContext }

func (r failureRow) same(other failureRow) bool {
	return r.kind == other.kind && r.job.ID == other.job.ID && r.err == other.err
}

type failureMsg struct {
	list   *failuresList // the one that asked
	job    github.Job
	result failureResult
}

func (v *runsView) newFailuresList() *failuresList {
	l := &failuresList{pane: newTextPane(), limit: failuresAtOnce, loading: map[int64]bool{}}
	// The gutter marks the selected row, so that moving to another leaves the text alone.
	l.pane.gutter = 1
	l.pane.viewport.LeftGutterFunc = func(c viewport.GutterContext) string {
		if c.Index == l.selected && c.Index < len(l.rows) && l.rows[c.Index].selectable() {
			return v.marker(paneLog)
		}
		return " "
	}
	return l
}

func (l *failuresList) selectedRow() (failureRow, bool) {
	if l.selected >= len(l.rows) || !l.rows[l.selected].selectable() {
		return failureRow{}, false
	}
	return l.rows[l.selected], true
}

// toggleFailures shows the errors of the selected run's failed jobs in the log pane, or what was there before.
func (v *runsView) toggleFailures() tea.Cmd {
	run, ok := v.selectedRun()
	switch {
	case v.failuresShown:
		v.failuresShown = false
		v.setFocus(paneLog)
		return nil
	case !ok:
		return nil
	case v.jobsLoaded && len(v.jobs) >= v.jobsTotal && !slices.ContainsFunc(v.jobs, jobFailed):
		v.status = runName(run) + " has no failed jobs"
		if v.attempt > 0 {
			v.status = fmt.Sprintf("Attempt %d of %s", v.attempt, v.status)
		}
		return nil
	}
	if v.failures == nil {
		v.failures = v.newFailuresList()
	}
	v.failuresShown = true
	v.setFocus(paneLog)
	return v.followFailures()
}

// failuresOfNewRun starts the list over for the run, or the attempt, now shown.
func (v *runsView) failuresOfNewRun() tea.Cmd {
	v.failures = nil
	if !v.failuresShown {
		return nil
	}
	v.failures = v.newFailuresList()
	v.resize()
	v.buildFailures()
	return v.later(paneRuns, v.followFailures)
}

// followFailures brings the list up to date with the jobs known, and asks for what it lacks: the run's other pages of
// jobs, as any can have a failed one, and the logs of the failed jobs.
func (v *runsView) followFailures() tea.Cmd {
	if !v.failuresShown {
		return nil
	}
	var pages tea.Cmd
	if !v.failures.pagesFailed {
		pages = v.nextJobsPage()
	}
	logs := v.loadFailures()
	v.buildFailures()
	return tea.Batch(pages, logs)
}

func (v *runsView) failedJobs() []github.Job {
	var jobs []github.Job
	for _, j := range v.jobs {
		if jobFailed(j) {
			jobs = append(jobs, j)
		}
	}
	return jobs
}

// loadFailures asks for the logs the list lacks, a few at a time.
func (v *runsView) loadFailures() tea.Cmd {
	l := v.failures
	var cmds []tea.Cmd
	jobs := v.failedJobs()
	for _, j := range jobs[:min(len(jobs), l.limit)] {
		if _, known := v.failureCache[j.ID]; known || l.loading[j.ID] {
			continue
		}
		if log, ok := v.logCache.get(j.ID); ok {
			v.failureCache[j.ID] = failureResult{failure: extractFailure(log)}
			continue
		}
		if len(l.loading) >= maxFailureLoads {
			continue
		}
		l.loading[j.ID] = true
		api, repo := v.api, v.repo
		cmds = append(cmds, func() tea.Msg {
			log, err := fetchLog(api, repo, j)
			if err != nil {
				return failureMsg{list: l, job: j, result: failureResult{err: err}}
			}
			return failureMsg{list: l, job: j, result: failureResult{failure: extractFailure(log)}}
		})
	}
	return tea.Batch(cmds...)
}

func (v *runsView) failureLoaded(msg failureMsg) tea.Cmd {
	v.failureCache[msg.job.ID] = msg.result
	delete(msg.list.loading, msg.job.ID)
	if msg.list != v.failures {
		return nil
	}
	return v.followFailures()
}

// retryFailures forgets the logs that couldn't be loaded, and the pages of jobs, to ask for them again.
func (v *runsView) retryFailures() tea.Cmd {
	if !v.failuresShown {
		return nil
	}
	v.failures.pagesFailed = false
	for _, j := range v.jobs {
		if v.failureCache[j.ID].err != nil {
			delete(v.failureCache, j.ID)
		}
	}
	return v.followFailures()
}

// buildFailures lays the list out again, and keeps the row selected.
func (v *runsView) buildFailures() {
	l := v.failures
	selected, hadSelection := l.selectedRow()
	l.rows, l.pane.lines, l.pane.matches = nil, nil, nil
	add := func(r failureRow) {
		l.rows = append(l.rows, r)
		l.pane.lines = append(l.pane.lines, l.pane.highlight(r.text))
	}
	note := func(j github.Job, text string) { add(failureRow{kind: rowNote, job: j, text: text}) }
	jobs := v.failedJobs()
	shown := min(len(jobs), l.limit)
	for _, j := range jobs[:shown] {
		result, known := v.failureCache[j.ID]
		title := styleRed.Render("✗") + " " + styleBold.Render(j.Name)
		if i := slices.IndexFunc(j.Steps, func(s github.Step) bool { return failed(s.Conclusion) }); i >= 0 {
			title += styleFaint.Render(" · " + j.Steps[i].Name)
		}
		add(failureRow{kind: rowJob, job: j, text: title})
		switch {
		case !known:
			note(j, styleFaint.Render("    Loading the log…"))
		case result.err != nil:
			note(j, styleRed.Render("    "+firstLine(logErrorText(result.err))))
		}
		for _, line := range result.failure.context {
			add(failureRow{kind: rowContext, job: j, text: styleFaint.Render("    " + line)})
		}
		for i, e := range result.failure.errors {
			add(failureRow{kind: rowError, job: j, err: i, text: styleRed.Render("    " + e.text)})
		}
		if n := result.failure.more; n > 0 {
			add(failureRow{kind: rowMoreErrors, job: j,
				text: styleFaint.Render(fmt.Sprintf("    … %d more, enter opens the log", n))})
		}
	}
	if n := len(jobs) - shown; n > 0 {
		s := "s"
		if n == 1 {
			s = ""
		}
		add(failureRow{kind: rowMoreJobs, text: fmt.Sprintf("%d more failed job%s · enter loads them", n, s)})
	}
	var none github.Job
	switch {
	case v.jobsRunID == 0:
	case !v.jobsLoaded && v.jobsErr != nil:
		note(none, styleRed.Render("Can't load the jobs: "+firstLine(v.jobsErr.Error())))
	case !v.jobsLoaded:
		note(none, styleFaint.Render("Loading the jobs…"))
	case l.pagesFailed:
		note(none, styleRed.Render("Some jobs couldn't be loaded: R tries again"))
	case len(v.jobs) < v.jobsTotal:
		note(none, styleFaint.Render("Loading more jobs…"))
	case len(jobs) == 0:
		note(none, styleFaint.Render("No failed jobs"))
	}
	l.pane.padForGutter()
	l.pane.setLines(true)
	if hadSelection {
		l.selected = max(0, slices.IndexFunc(l.rows, selected.same))
	} else {
		l.selected = 0
	}
	l.showSelected()
}

// showSelected scrolls to the selected row, and to the rows after it that can't be selected, as far as they fit.
func (l *failuresList) showSelected() {
	last := l.selected
	for last+1 < len(l.rows) && !l.rows[last+1].selectable() {
		last++
	}
	height := max(1, l.pane.viewport.Height())
	offset := clampOffset(l.pane.viewport.YOffset(), last, height, len(l.rows))
	l.pane.viewport.SetYOffset(clampOffset(offset, l.selected, height, len(l.rows)))
}

// selectNear selects row i, or the nearest that can be selected in direction delta (1 or -1), else in the other.
func (l *failuresList) selectNear(i, delta int) {
	i = min(max(i, 0), len(l.rows)-1)
	for _, d := range []int{delta, -delta} {
		for k := i; k >= 0 && k < len(l.rows); k += d {
			if l.rows[k].selectable() {
				l.selected = k
				l.showSelected()
				return
			}
		}
	}
}

func (v *runsView) handleFailuresKey(key string) tea.Cmd {
	l := v.failures
	page := max(1, l.pane.viewport.Height())
	switch key {
	case "up", "k":
		l.selectNear(l.selected-1, -1)
	case "down", "j":
		l.selectNear(l.selected+1, 1)
	case "pgup", "ctrl+b", "b":
		l.selectNear(l.selected-page, -1)
	case "pgdown", "ctrl+f", "f", "space":
		l.selectNear(l.selected+page, 1)
	case "home", "g":
		l.selectNear(0, 1)
	case "end", "G":
		l.selectNear(len(l.rows)-1, -1)
	case "left", "h":
		l.pane.viewport.ScrollLeft(8)
	case "right", "l":
		l.pane.viewport.ScrollRight(8)
	case "]":
		l.selectJob(1)
	case "[":
		l.selectJob(-1)
	case "n":
		v.nextFailureMatch(1)
	case "N":
		v.nextFailureMatch(-1)
	case "s":
		return v.saveLog() // it says how to show the log
	case "/":
		return v.startSearch()
	case "enter":
		return v.openFailure()
	}
	return nil
}

// selectJob selects the next (delta 1) or previous (-1) job's row, and stops at the last and the first.
func (l *failuresList) selectJob(delta int) {
	for i := l.selected + delta; i >= 0 && i < len(l.rows); i += delta {
		if l.rows[i].kind == rowJob {
			l.selected = i
			l.showSelected()
			return
		}
	}
}

// nextFailureMatch selects the next or previous match of the search. A line that can't be selected is found through
// the row above it.
func (v *runsView) nextFailureMatch(delta int) {
	l := v.failures
	p := &l.pane
	n := len(p.matches)
	if n == 0 {
		v.status = "No match in this list"
		return
	}
	row := func(line int) int {
		for line > 0 && !l.rows[line].selectable() {
			line--
		}
		return line
	}
	var next int
	if last := p.lastJump; last.what == "match" && last.index < n && row(p.matches[last.index]) == l.selected {
		next = last.index + delta
	} else {
		next = sort.SearchInts(p.matches, l.selected)
		if delta < 0 {
			next--
		}
	}
	next = (next%n + n) % n
	l.selected = row(p.matches[next])
	l.showSelected()
	p.lastJump = jump{what: "match", index: next}
	v.status = fmt.Sprintf("Match %d of %d", next+1, n)
}

func (v *runsView) clickFailure(row int) {
	l := v.failures
	if i := l.pane.viewport.YOffset() + row; i < len(l.rows) && l.rows[i].selectable() {
		l.selected = i
		l.showSelected()
	}
}

// logTarget is a place in a job's log to scroll to once it shows.
type logTarget struct {
	job  int64
	err  int // index of the error, -1 for the step
	step int
}

// openFailure shows the selected error in its job's log, or the step that failed for a job's row.
func (v *runsView) openFailure() tea.Cmd {
	r, ok := v.failures.selectedRow()
	switch {
	case !ok:
		return nil
	case r.kind == rowMoreJobs:
		return v.moreFailures()
	}
	failure := v.failureCache[r.job.ID].failure
	target := &logTarget{job: r.job.ID, err: -1, step: failure.step.Number}
	switch r.kind {
	case rowError:
		target.err = failure.errors[r.err].index
	case rowMoreErrors:
		target.err = failure.errors[len(failure.errors)-1].index + 1
	}
	v.failuresShown, v.fileShown = false, false
	v.choseJob()
	v.selectJob(r.job.ID, 0)
	v.jumpAfterLoad = target
	cmd := v.jobSelectionChanged()
	if v.jumpAfterLoad != nil && v.log != nil { // the log was shown already
		v.reveal()
	}
	return cmd
}

// reveal scrolls the log that now shows to the failure opened from the list, else to its first error.
func (v *runsView) reveal() {
	target := v.jumpAfterLoad
	v.jumpAfterLoad = nil
	if target == nil || target.job != v.logJob.ID {
		v.revealFailure()
		return
	}
	line, isStep := v.stepLines[target.step]
	switch {
	case target.err >= 0 && target.err < len(v.errorLines):
		v.revealLine(v.errorLines[target.err])
		v.lastJump.what, v.lastJump.index = "error", target.err // e goes on from it
	case isStep:
		v.scrollToLine(line, 0)
	default:
		v.revealFailure()
	}
}

// moreFailures lists the next failed jobs, and selects the first of them.
func (v *runsView) moreFailures() tea.Cmd {
	l := v.failures
	first := v.failedJobs()[l.limit]
	l.limit += failuresAtOnce
	cmd := v.followFailures()
	l.selectNear(slices.IndexFunc(l.rows, func(r failureRow) bool { return r.job.ID == first.ID }), 1)
	return cmd
}

func (v *runsView) failuresTitle() string {
	run, ok := v.selectedRun()
	if !ok {
		return "[3] Failures"
	}
	title := "[3] Failures · " + runName(run)
	switch n := len(v.failedJobs()); n {
	case 0:
	case 1:
		title += " · 1 job"
	default:
		title += fmt.Sprintf(" · %d jobs", n)
	}
	return title
}
