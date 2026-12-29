package runs

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

// copied presses Y and returns what it puts in the clipboard, "" if nothing.
func copied(t *testing.T, tv *testView) string {
	t.Helper()
	_, cmd := tv.Update(keyMsg("Y"))
	if cmd == nil {
		return ""
	}
	msg := cmd()
	if !isSetClipboard(msg) {
		t.Fatalf("Y led to %T", msg)
	}
	return fmt.Sprint(msg)
}

func TestCopyStep(t *testing.T) {
	tv := newTestView(t, newTestRunsAPI(), 140, 30)
	want := "test · 3. Run go test ./...\n▾ Run go test ./...\n--- FAIL: TestX\n" +
		"Error: Process completed with exit code 1."
	if got := copied(t, tv); got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
	if got := footer(tv); got != "Copied step 3, Run go test ./... (3 lines) to the clipboard" {
		t.Errorf("footer %q", got)
	}
}

func TestCopyWhichStep(t *testing.T) {
	fake := newTestRunsAPI()
	fake.Logs[7] = failedStepLog(strings.Split(strings.Repeat("line\n", 40), "\n")...) +
		"2026-12-19T10:00:09.5000000Z ##[error]Process completed with exit code 1.\n" +
		"2026-12-19T10:00:10.5000000Z Cleaning up orphan processes\n"
	tv := newTestView(t, fake, 140, 20)
	step := func(want int, keys ...string) {
		t.Helper()
		tv.press(keys...)
		if got := copied(t, tv); !strings.HasPrefix(got, fmt.Sprintf("test · %d. ", want)) {
			t.Errorf("after %v: copied %.60q, want step %d", keys, got, want)
		}
	}
	step(3)                               // the runs pane, on the first error
	step(1, "2", "right", "down")         // the step selected in the jobs pane
	step(3, "down", "down")               // another one
	step(3, "3")                          // still the one scrolled to
	step(1, "g")                          // the top of the log
	step(3, "e")                          // the error jumped to
	step(5, "]", "]", "]", "]", "]", "]") // the last title, though it is too near the end to be at the top
	step(3, "up")                         // scrolled by hand: the top of the pane

	// In a log that fits the pane, nothing scrolls, but the keys still say where the user went.
	tv = newTestView(t, newTestRunsAPI(), 140, 40)
	step(3, "3")
	step(1, "g")
	step(3, "e")
}

func TestCopyPlainText(t *testing.T) {
	tv := newTestView(t, newTestRunsAPI(), 140, 30)
	tv.press("3", "t", "/")
	tv.typeText("FAIL")
	tv.press("enter")
	got := copied(t, tv)
	lines := strings.Split(got, "\n")
	if strings.Contains(got, "\x1b") || strings.Contains(got, "endgroup") || len(lines) != 4 ||
		lines[2] != "10:00:09 --- FAIL: TestX" {
		t.Errorf("copied %q", got)
	}
}

func TestCopyLongStep(t *testing.T) {
	var lines []string
	for i := range 2000 {
		lines = append(lines, fmt.Sprintf("%04d %s", i, strings.Repeat("é", 50)))
	}
	fake := newTestRunsAPI()
	fake.Logs[7] = failedStepLog(lines...)
	tv := newTestView(t, fake, 140, 30)
	tv.press("2", "right", "down", "down", "down")
	got := copied(t, tv)
	kept := strings.Split(got, "\n")
	if len(got) > maxCopy || len(got) < maxCopy-200 || !utf8.ValidString(got) {
		t.Errorf("copied %d bytes, valid: %v", len(got), utf8.ValidString(got))
	}
	if kept[0] != "test · 3. Run go test ./..." || len(kept[1]) != len(lines[0]) || kept[len(kept)-1] != lines[1999] {
		t.Errorf("copied %q … %q … %q", kept[0], kept[1], kept[len(kept)-1])
	}
	want := fmt.Sprintf("Copied the last %d of 2001 lines of step 3, Run go test ./...: s saves the whole log",
		len(kept)-1)
	if footer(tv) != want {
		t.Errorf("footer %q, want %q", footer(tv), want)
	}

	// The view cuts a very long line: the copy says so.
	fake.Logs[7] = failedStepLog(strings.Repeat("x", maxLineBytes+10))
	tv = newTestView(t, fake, 140, 30)
	copied(t, tv)
	if want := "Copied step 1, Set up job"; strings.HasPrefix(footer(tv), want) {
		tv.press("3", "]", "]")
		copied(t, tv)
	}
	if !strings.HasSuffix(footer(tv), "long lines are cut: s saves the whole log") {
		t.Errorf("footer %q", footer(tv))
	}
}

func TestNoLogToCopy(t *testing.T) {
	check := func(tv *testView, want string) {
		t.Helper()
		if got := copied(t, tv); got != "" || !strings.Contains(footer(tv), want) {
			t.Errorf("copied %q, footer %q; want nothing, and %q", got, footer(tv), want)
		}
	}
	tv := newTestView(t, newTestRunsAPI(), 140, 30)
	tv.press("v")
	check(tv, "v shows the log again")
	tv.press("v", "F")
	check(tv, "F shows the log again")
	tv.press("F", "2", "right", "down", "down", "down", "down")
	check(tv, "Step 4, Run deploy, has no log")
	tv.press("1", "down")
	check(tv, "GitHub provides the log of a job once it has completed")

	fake := newTestRunsAPI()
	delete(fake.Logs, 7)
	check(newTestView(t, fake, 140, 30), "GitHub has no log for this job")

	fake = newTestRunsAPI()
	fake.Jobs[1] = []github.Job{}
	check(newTestView(t, fake, 140, 30), "No job is selected")

	tv = newTestView(t, newTestRunsAPI(), 140, 30)
	tv.Update(keyMsg("2"))
	tv.Update(keyMsg("up")) // lint, whose log is on its way
	check(tv, "The log is still loading")
}

func TestReposCopyStep(t *testing.T) {
	tr := newTestRepos(t, newReposAPI(), runsViewOptions{}, 160, 30, "o/a", "o/b")
	_, cmd := tr.Update(keyMsg("Y"))
	if cmd == nil {
		t.Fatal("nothing copied")
	}
	if msg := cmd(); !isSetClipboard(msg) || msg == tea.SetClipboard("")() {
		t.Errorf("the program gets %T", msg)
	}
}
