package runs

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// failedStepLog is the log of testJob whose failed step has these lines.
func failedStepLog(lines ...string) string {
	log := "2026-12-19T10:00:00.1000000Z Set up\n2026-12-19T10:00:05.5000000Z ##[group]Run go test ./...\n" +
		"2026-12-19T10:00:05.6000000Z ##[endgroup]\n"
	for _, line := range lines {
		log += "2026-12-19T10:00:09.0000000Z " + line + "\n"
	}
	return log
}

func TestExtractFailure(t *testing.T) {
	const generic = "##[error]Process completed with exit code 1."
	var thirteen, listed []string
	for i := range 13 {
		thirteen = append(thirteen, fmt.Sprintf("##[error]boom %d", i))
		if i < 10 {
			listed = append(listed, fmt.Sprintf("boom %d", i))
		}
	}
	tests := []struct {
		name            string
		log             string
		context, errors []string
		more            int
	}{
		{name: "generic error", log: testLog, context: []string{"Run go test ./...", "--- FAIL: TestX"},
			errors: []string{"Process completed with exit code 1."}},
		{name: "the last lines that aren't empty", log: failedStepLog("1", "2", "3", "", "4", "  ", "5", "6", generic),
			context: []string{"2", "3", "4", "5", "6"}, errors: []string{"Process completed with exit code 1."}},
		{name: "colors", log: failedStepLog("\x1b[31mred\x1b[0m",
			"##[error]\x1b[31mProcess completed with exit code 2.\x1b[0m"),
			context: []string{"Run go test ./...", "red"}, errors: []string{"Process completed with exit code 2."}},
		{name: "a specific error first", log: failedStepLog("before", "##[error]boom", generic),
			errors: []string{"boom", "Process completed with exit code 1."}},
		{name: "13 errors", log: failedStepLog(thirteen...), errors: listed, more: 3},
		{name: "no error line", log: failedStepLog("before")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log, err := parseJobLog(strings.NewReader(tt.log), testJob())
			if err != nil {
				t.Fatal(err)
			}
			got := extractFailure(log)
			if got.step.Number != 3 || got.more != tt.more {
				t.Errorf("step %d, %d more; want 3, %d", got.step.Number, got.more, tt.more)
			}
			if !slices.Equal(got.context, tt.context) {
				t.Errorf("context = %q, want %q", got.context, tt.context)
			}
			var errors []string
			for i, e := range got.errors {
				errors = append(errors, e.text)
				if e.index != i {
					t.Errorf("error %d has index %d", i, e.index)
				}
			}
			if !slices.Equal(errors, tt.errors) {
				t.Errorf("errors = %q, want %q", errors, tt.errors)
			}
		})
	}
}
