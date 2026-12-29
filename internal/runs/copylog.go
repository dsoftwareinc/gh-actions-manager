package runs

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// maxCopy bounds what is copied to the clipboard, as terminals limit what a program may copy.
const maxCopy = 64 << 10

// noLogReason says why the log pane has no log to copy or save, "" if it has one.
func (v *runsView) noLogReason() string {
	switch {
	case v.failuresShown:
		return "F shows the log again"
	case v.fileShown:
		return "v shows the log again"
	case v.logJob.ID == 0:
		return "No job is selected"
	case v.logErr != nil:
		return firstLine(logErrorText(v.logErr))
	case v.log != nil:
		return ""
	case v.logJob.Status != "completed":
		return "GitHub provides the log of a job once it has completed"
	}
	return "The log is still loading"
}

// currentStep is the step the user is at: the one selected in the jobs pane when it has the focus, else the one of the
// line last jumped to, or of the line at the top of the log once it has been scrolled.
func (v *runsView) currentStep() (stepLog, bool) {
	if v.log == nil || len(v.log.steps) == 0 {
		return stepLog{}, false
	}
	if _, n := v.selectedJobAndStep(); v.focus == paneJobs && n > 0 {
		i := slices.IndexFunc(v.log.steps, func(s stepLog) bool { return s.step.Number == n })
		if i >= 0 {
			return v.log.steps[i], true
		}
	}
	line, current := v.currentLine(), v.log.steps[0]
	for _, s := range v.log.steps {
		if v.stepLines[s.step.Number] <= line {
			current = s
		}
	}
	return current, true
}

// copyStep copies the log of the current step to the clipboard, as the log pane shows it.
func (v *runsView) copyStep() tea.Cmd {
	if v.status = v.noLogReason(); v.status != "" {
		return nil
	}
	s, ok := v.currentStep()
	if !ok {
		return nil
	}
	name := fmt.Sprintf("step %d, %s", s.step.Number, s.step.Name)
	var lines []string
	if s.step.Conclusion != "skipped" {
		lines = stepText(s, v.timestamps, v.loc)
	}
	if len(lines) == 0 {
		v.status = "S" + name[1:] + ", has no log"
		return nil
	}
	title := fmt.Sprintf("%s · %d. %s", v.logJob.Name, s.step.Number, s.step.Name)
	last := lastLines(lines, maxCopy-len(title))
	switch {
	case len(last) < len(lines):
		of := fmt.Sprint(len(lines))
		if len(s.lines) >= maxStepLines {
			of = "the first " + of
		}
		v.status = fmt.Sprintf("Copied the last %d of %s lines of %s: s saves the whole log", len(last), of, name)
	case s.truncated:
		v.status = fmt.Sprintf("Copied %s (%d lines), but long lines are cut: s saves the whole log", name, len(lines))
	default:
		v.status = fmt.Sprintf("Copied %s (%d lines) to the clipboard", name, len(lines))
	}
	return tea.SetClipboard(title + "\n" + strings.Join(last, "\n"))
}

// stepText returns the lines of a step's log as the log pane shows them, without colors.
func stepText(s stepLog, timestamps bool, loc *time.Location) []string {
	var lines []string
	for _, l := range s.lines {
		if line, _, ok := renderLogLine(l, timestamps, loc); ok {
			lines = append(lines, ansi.Strip(line))
		}
	}
	return lines
}

// lastLines returns the last of lines that fit in limit bytes, counting the end of the line before each.
func lastLines(lines []string, limit int) []string {
	i := len(lines)
	for i > 0 && len(lines[i-1])+1 <= limit {
		i--
		limit -= len(lines[i]) + 1
	}
	return lines[i:]
}
