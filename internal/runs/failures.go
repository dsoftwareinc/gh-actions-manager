package runs

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

const (
	// maxFailureErrors is how many errors of a job are listed.
	maxFailureErrors = 10
	// failureContext is how many lines are listed before an error that says nothing by itself.
	failureContext = 5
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
