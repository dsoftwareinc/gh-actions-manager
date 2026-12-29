package runs

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github/githubtest"
)

// failedStepLog is the log of testJob whose failed step has these lines.
func failedStepLog(lines ...string) string {
	log := "2026-12-19T10:00:00.1000000Z Set up\n2026-12-19T10:00:02.5000000Z ##[group]Run actions/checkout@v5\n" +
		"2026-12-19T10:00:05.5000000Z ##[group]Run go test ./...\n" +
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
			var texts []string
			for i, e := range got.errors {
				texts = append(texts, e.text)
				if e.index != i {
					t.Errorf("error %d has index %d", i, e.index)
				}
			}
			if !slices.Equal(texts, tt.errors) {
				t.Errorf("errors = %q, want %q", texts, tt.errors)
			}
		})
	}
}

// failedMatrix returns n failed jobs of a run, "test (1)" to "test (n)", with IDs runID*100+i.
func failedMatrix(runID int64, n int) []github.Job {
	jobs := make([]github.Job, n)
	for i := range jobs {
		jobs[i] = testJob()
		jobs[i].ID, jobs[i].RunID, jobs[i].Name = runID*100+int64(i+1), runID, fmt.Sprintf("test (%d)", i+1)
	}
	return jobs
}

// failedMatrixAPI is a fake whose run 1 has n failed jobs, each with a log whose error names it.
func failedMatrixAPI(n int) *githubtest.Fake {
	fake := newTestRunsAPI()
	fake.Jobs[1] = failedMatrix(1, n)
	for i, j := range fake.Jobs[1] {
		fake.Logs[j.ID] = failedStepLog(fmt.Sprintf("before %d", i+1), fmt.Sprintf("##[error]boom %d", i+1),
			"##[error]Process completed with exit code 1.")
	}
	return fake
}

// messages runs cmd, and the commands of its batches, and returns the messages without handling them.
func messages(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	switch msg := cmd().(type) {
	case nil:
		return nil
	case tea.BatchMsg:
		var msgs []tea.Msg
		for _, c := range msg {
			msgs = append(msgs, messages(c)...)
		}
		return msgs
	default:
		return []tea.Msg{msg}
	}
}

// wantInOrder checks that the texts are on the screen, one after the other.
func wantInOrder(t *testing.T, screen string, texts ...string) {
	t.Helper()
	rest := screen
	for _, want := range texts {
		_, after, found := strings.Cut(rest, want)
		if !found {
			t.Fatalf("%q is missing, or not in its place:\n%s", want, screen)
		}
		rest = after
	}
}

// listed is the text of the list of failures.
func listed(tv *testView) string { return ansi.Strip(strings.Join(tv.failures.pane.lines, "\n")) }

func TestFailuresList(t *testing.T) {
	fake := failedMatrixAPI(4)
	fake.Jobs[1] = append([]github.Job{lintJob()}, fake.Jobs[1]...)
	var many []string
	for i := range 13 {
		many = append(many, fmt.Sprintf("##[error]many %d", i+1))
	}
	fake.Logs[102] = failedStepLog("context of 2", "##[error]Process completed with exit code 1.")
	fake.Logs[103] = failedStepLog("##[error]\x1b[31mred\x1b[2J\x1b[0m " + strings.Repeat("wide ", 60))
	fake.Logs[104] = failedStepLog(many...)
	tv := newTestView(t, fake, 160, 50)
	tv.press("F")
	screen := tv.screen()
	wantInOrder(t, screen, "[3] Failures · CI #12 · 4 jobs", "✗ test (1) · Run go test ./...", "boom 1",
		"Process completed with exit code 1.", "✗ test (2)", "context of 2", "Process completed with exit code 1.",
		"✗ test (3)", "red wide wide", "✗ test (4)", "many 1 ", "many 10 ", "… 3 more, enter opens the log")
	if strings.Contains(listed(tv), "before 1") || strings.Contains(listed(tv), "many 11") {
		t.Errorf("a context that isn't needed, or an 11th error:\n%s", screen)
	}

	delete(fake.Logs, 102)
	fake.Jobs[1] = fake.Jobs[1][:4]
	tv = newTestView(t, fake, 160, 50)
	tv.press("F")
	wantInOrder(t, tv.screen(), "3 jobs", "✗ test (2)", "GitHub has no log for this job", "✗ test (3)")
	fake.Logs[102] = failedStepLog("##[error]it came back")
	tv.press("R")
	wantInOrder(t, tv.screen(), "✗ test (2)", "it came back")

	for _, size := range [][2]int{{80, 24}, {40, 12}, {20, 8}} {
		tv.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		tv.screen() // checks that it fits
	}
}

func TestFailuresToggle(t *testing.T) {
	fake := newFileAPI()
	for _, focus := range []string{"1", "2", "3"} {
		tv := newTestView(t, fake, 160, 40)
		for _, back := range []string{"F", "esc"} {
			tv.press(focus, "F")
			if tv.focus != paneLog || !strings.Contains(tv.screen(), "[3] Failures") {
				t.Fatalf("F in pane %s: focus %d\n%s", focus, tv.focus, tv.screen())
			}
			tv.press(back)
			if !strings.Contains(tv.screen(), "[3] Log") {
				t.Errorf("%s in the list doesn't show the log:\n%s", back, tv.screen())
			}
		}
		tv.press("v", "F", "F")
		if !strings.Contains(tv.screen(), "[3] Workflow") {
			t.Errorf("F F from the workflow file:\n%s", tv.screen())
		}
		tv.press("F", "v")
		if !strings.Contains(tv.screen(), "[3] Workflow") {
			t.Errorf("v in the list over the workflow file:\n%s", tv.screen())
		}
		tv.press("v", "F", "v")
		if !strings.Contains(tv.screen(), "[3] Workflow") {
			t.Errorf("v in the list over the log:\n%s", tv.screen())
		}
	}
}

func TestFailuresNone(t *testing.T) {
	for _, conclusion := range []string{"success", "startup_failure"} {
		fake := newTestRunsAPI()
		fake.Runs["owner/repo"][0].Conclusion = conclusion
		fake.Jobs[1] = []github.Job{lintJob()}
		if conclusion == "startup_failure" {
			fake.Jobs[1] = nil
		}
		tv := newTestView(t, fake, 160, 40)
		tv.press("F")
		if tv.focus != paneRuns || !strings.Contains(footer(tv), "CI #12 has no failed jobs") ||
			strings.Contains(tv.screen(), "Failures") {
			t.Errorf("%s: focus %d, footer %q", conclusion, tv.focus, footer(tv))
		}
	}
	tv := newTestView(t, newTestRunsAPI(), 160, 40)
	tv.press("F", "1", "down")
	wantInOrder(t, tv.screen(), "[3] Failures · CI #11", "No failed jobs")

	fake := newTestRunsAPI()
	fake.Runs["owner/repo"] = nil
	tv = newTestView(t, fake, 160, 40)
	tv.press("F")
	if strings.Contains(tv.screen(), "Failures") {
		t.Errorf("a list without a run:\n%s", tv.screen())
	}
}

func TestFailuresLoadFourAtATime(t *testing.T) {
	fake := failedMatrixAPI(25)
	tv := newTestView(t, fake, 160, 100)
	if n := fake.CallCount("JobLog"); n != 1 {
		t.Fatalf("%d logs loaded before F, want the selected job's", n)
	}
	answer := func(msgs []tea.Msg) (next []tea.Msg) {
		for _, msg := range msgs {
			_, cmd := tv.Update(msg)
			more := messages(cmd)
			if len(more) > 1 {
				t.Errorf("an answer led to %d requests, want at most one", len(more))
			}
			next = append(next, more...)
		}
		return next
	}
	_, cmd := tv.Update(keyMsg("F"))
	msgs := messages(cmd)
	if n := fake.CallCount("JobLog"); n != 5 || len(msgs) != 4 {
		t.Fatalf("F: %d logs asked for, %d messages; want 4 more, as one is cached", n-1, len(msgs))
	}
	if !strings.Contains(tv.screen(), "Loading the log…") {
		t.Error("the jobs whose log is loading should say so")
	}

	// Closed, the list asks for nothing, but keeps what arrives.
	tv.press("F")
	if more := answer(msgs); len(more) != 0 {
		t.Errorf("closed, the list asked for %d logs", len(more))
	}
	tv.press("F")
	if n := fake.CallCount("JobLog"); n != 20 {
		t.Errorf("%d logs loaded, want 20", n)
	}
	screen := tv.screen()
	wantInOrder(t, screen, "25 jobs", "✗ test (1) ", "boom 1 ", "boom 5 ", "✗ test (20)", "boom 20",
		"5 more failed jobs · enter loads them")
	if strings.Contains(listed(tv), "test (21)") {
		t.Errorf("a job past the limit is listed:\n%s", screen)
	}
	tv.press("G", "enter")
	if n := fake.CallCount("JobLog"); n != 25 {
		t.Errorf("%d logs loaded after enter, want 25", n)
	}
	wantInOrder(t, tv.screen(), "[3] Failures", "boom 25")
	if r, ok := tv.failures.selectedRow(); !ok || r.kind != rowJob || r.job.Name != "test (21)" {
		t.Errorf("selected %+v, want the first job added", r)
	}
}

func TestFailuresOnLaterPages(t *testing.T) {
	fake := failedMatrixAPI(5)
	fake.JobsPerPage = 2
	for i := 1; i < 4; i++ {
		fake.Jobs[1][i].Conclusion = "success"
	}
	tv := newTestView(t, fake, 160, 16) // too short a jobs pane to need the next page
	tv.press("F")
	wantInOrder(t, tv.screen(), "2 jobs", "✗ test (1)", "✗ test (5)")

	fake.Jobs[1] = append(failedMatrix(1, 2), manyJobs(1, 20)...)
	tv = newTestView(t, fake, 160, 16)
	if len(tv.jobs) == len(fake.Jobs[1]) {
		t.Fatal("all the jobs are loaded already")
	}
	fake.Errs["ListJobs"] = errors.New("boom")
	tv.press("F")
	wantInOrder(t, tv.screen(), "[3] Failures", "Some jobs couldn't be loaded: R tries again")
	calls := fake.CallCount("ListJobs")
	delete(fake.Errs, "ListJobs")
	tv.press("R")
	if len(tv.jobs) != len(fake.Jobs[1]) || fake.CallCount("ListJobs") == calls {
		t.Errorf("after R: %d jobs loaded", len(tv.jobs))
	}
	if strings.Contains(tv.screen(), "couldn't be loaded") {
		t.Errorf("the pages have loaded:\n%s", tv.screen())
	}
}

func TestFailuresFollowTheRun(t *testing.T) {
	fake := failedMatrixAPI(2)
	run := func(id int64) github.WorkflowRun {
		r := testRuns()[0]
		r.ID, r.RunNumber = id, 12-int(id)
		return r
	}
	fake.Runs["owner/repo"] = []github.WorkflowRun{run(1), run(2), run(3)}
	fake.Jobs[2], fake.Jobs[3] = failedMatrix(2, 2), failedMatrix(3, 2)
	for _, id := range []int64{201, 202, 301, 302} {
		fake.Logs[id] = failedStepLog(fmt.Sprintf("##[error]boom %d", id))
	}
	tv := newTestView(t, fake, 160, 40)
	tv.press("F", "1")
	tv.debounce = time.Millisecond
	calls := fake.CallCount("JobLog")
	_, first := tv.Update(keyMsg("down"))
	_, second := tv.Update(keyMsg("down"))
	if fake.CallCount("JobLog") != calls {
		t.Error("a log was asked for before the delay")
	}
	tv.run(tea.Batch(first, second))
	if n := fake.CallCount("JobLog") - calls; n < 2 || n > 3 || len(tv.failureCache) != 4 {
		t.Errorf("%d logs asked for, %d failures known; want the last run's only", n, len(tv.failureCache))
	}
	wantInOrder(t, tv.screen(), "Failures · CI #9 · 2 jobs", "boom 301", "boom 302")

	calls = fake.CallCount("JobLog")
	_, first = tv.Update(keyMsg("up"))
	_, second = tv.Update(keyMsg("up"))
	tv.run(tea.Batch(first, second))
	wantInOrder(t, tv.screen(), "Failures · CI #11 · 2 jobs", "boom 1", "boom 2")
	if _, ok := tv.failureCache[201]; ok || fake.CallCount("JobLog") != calls {
		t.Error("a run passed over, or one seen before, asked for logs")
	}
}

func TestFailuresOfARunningRun(t *testing.T) {
	fake := failedMatrixAPI(3)
	run := &fake.Runs["owner/repo"][0]
	run.Status, run.Conclusion = "in_progress", ""
	all := slices.Clone(fake.Jobs[1])
	fake.Jobs[1][0].Status, fake.Jobs[1][0].Conclusion = "in_progress", ""
	tv := newTestView(t, fake, 160, 40)
	tv.press("F", "G")
	before, _ := tv.failures.selectedRow()
	if before.kind != rowError || before.job.ID != 103 {
		t.Fatalf("G selected %+v", before)
	}
	fake.Jobs[1] = all
	tv.send(refreshTickMsg{})
	wantInOrder(t, tv.screen(), "3 jobs", "✗ test (1)", "boom 1", "✗ test (2)")
	after, _ := tv.failures.selectedRow()
	if after.kind != before.kind || after.job.ID != before.job.ID || after.err != before.err {
		t.Errorf("selected %+v after the refresh, want %+v", after, before)
	}
}

func TestFailuresLeaveTheLogCache(t *testing.T) {
	tv := newTestView(t, failedMatrixAPI(25), 160, 40)
	before := slices.Clone(tv.logCache.order)
	tv.press("F", "G", "enter")
	if len(tv.failureCache) != 25 || !slices.Equal(tv.logCache.order, before) {
		t.Errorf("%d failures known, logs cached %v, want %v", len(tv.failureCache), tv.logCache.order, before)
	}
}

func TestFailuresOfAHiddenRepository(t *testing.T) {
	fake := newReposAPI()
	matrix := failedMatrixAPI(9)
	fake.Jobs[1] = matrix.Jobs[1]
	for id, log := range matrix.Logs {
		fake.Logs[id] = log
	}
	tr := newTestRepos(t, fake, runsViewOptions{}, 160, 40, "o/a", "o/c")
	_, cmd := tr.Update(keyMsg("F"))
	msgs := messages(cmd)
	tr.press(">")
	calls := fake.CallCount("JobLog")
	for _, msg := range msgs {
		tr.send(msg)
	}
	tr.send(repoMsg{repo: 0, msg: refreshTickMsg{}})
	if n := fake.CallCount("JobLog"); n != calls {
		t.Errorf("the hidden repository asked for %d logs", n-calls)
	}
	tr.press("<")
	wantInOrder(t, tr.screen(), "9 jobs", "boom 9")
}

// selectedText is the kind-independent text of the selected row of the list.
func selectedText(tv *testView) string {
	r, _ := tv.failures.selectedRow()
	return strings.TrimSpace(ansi.Strip(r.text))
}

// newFailuresView shows the list of 3 failed jobs, the second with a context line, on a window whose list scrolls.
func newFailuresView(t *testing.T, height int) (*githubtest.Fake, *testView) {
	t.Helper()
	fake := failedMatrixAPI(3)
	fake.Logs[102] = failedStepLog("context of 2", "##[error]Process completed with exit code 1.")
	tv := newTestView(t, fake, 160, height)
	tv.press("F")
	return fake, tv
}

func TestFailuresKeys(t *testing.T) {
	_, tv := newFailuresView(t, 10)
	step := func(want string, keys ...string) {
		t.Helper()
		tv.press(keys...)
		if got := selectedText(tv); !strings.HasPrefix(got, want) {
			t.Errorf("after %v: selected %q, want %q", keys, got, want)
		}
		i := tv.failures.selected - tv.failures.pane.viewport.YOffset()
		if i < 0 || i >= tv.innerHeight(paneLog) {
			t.Errorf("after %v: the selected row is on line %d of the pane", keys, i)
		}
	}
	step("✗ test (1)")
	step("boom 1", "down")
	step("✗ test (2)", "down", "down")
	step("Process completed", "down") // past the context
	step("✗ test (2)", "up")
	step("✗ test (3)", "]")
	step("✗ test (3)", "]")
	step("boom 3", "down")
	step("✗ test (3)", "[")
	step("✗ test (1)", "[", "[", "[")
	step("Process completed", "G")
	step("✗ test (1)", "g")
	step("✗ test (1)", "e", "E", "t", "w")
	if tv.timestamps || tv.failures.pane.viewport.SoftWrap || tv.viewport.SoftWrap || tv.status != "" {
		t.Error("e, E, t and w should change nothing")
	}
	step("Process completed", "pgdown", "pgdown", "pgdown")
	step("✗ test (1)", "pgup", "pgup", "pgup")

	x, y := tv.layout().runs.w+5, 2 // the first line of the list
	tv.wheel(x, y, tea.MouseWheelDown)
	step("boom 1")
	tv.wheel(x, y, tea.MouseWheelUp)
	step("✗ test (1)")
	tv.click(x, y+3)
	step("✗ test (2)")
	tv.click(x, y+4) // its context
	step("✗ test (2)")
}

func TestFailuresSearch(t *testing.T) {
	_, tv := newFailuresView(t, 30)
	search := func(text string) {
		tv.press("esc", "/") // without the last search
		tv.typeText(text)
		tv.press("enter")
	}
	tv.press("/")
	tv.typeText("boom")
	tv.press("enter")
	if got := selectedText(tv); got != "boom 1" || tv.status != "Match 1 of 2" {
		t.Errorf("selected %q, status %q", got, tv.status)
	}
	tv.press("n")
	if got := selectedText(tv); got != "boom 3" || tv.status != "Match 2 of 2" {
		t.Errorf("n: selected %q, status %q", got, tv.status)
	}
	tv.press("n")
	if got := selectedText(tv); got != "boom 1" {
		t.Errorf("n around the end: selected %q", got)
	}
	tv.press("N")
	if got := selectedText(tv); got != "boom 3" {
		t.Errorf("N: selected %q", got)
	}
	search("CONTEXT OF")
	if got := selectedText(tv); !strings.HasPrefix(got, "✗ test (2)") || tv.status != "Match 1 of 1" {
		t.Errorf("a context line: selected %q, status %q", got, tv.status)
	}
	search("nothing")
	if tv.status != `No match for "nothing"` {
		t.Errorf("status %q", tv.status)
	}
	tv.press("esc")
	if tv.text().query != "" || !tv.failuresShown {
		t.Error("esc should first clear the search")
	}
}

// logLineOnScreen checks that the log pane shows a line of the log.
func logLineOnScreen(t *testing.T, tv *testView, line int) {
	t.Helper()
	top := tv.viewport.YOffset()
	if row := tv.visualLine(line); tv.failuresShown || tv.fileShown || row < top || row >= top+tv.viewport.Height() {
		t.Errorf("line %d isn't on the screen: the log is at %d", line, top)
	}
}

func TestFailuresOpenTheLog(t *testing.T) {
	for _, timestamps := range []bool{false, true} {
		fake := failedMatrixAPI(3)
		var lines []string
		for i := range 60 {
			lines = append(lines, fmt.Sprintf("line %d", i))
		}
		lines[5], lines[50] = "##[error]early", "##[error]late"
		fake.Logs[102] = failedStepLog(lines...)
		tv := newTestView(t, fake, 160, 20)
		if timestamps {
			tv.press("3", "t")
		}
		for _, cached := range []bool{false, true} {
			if _, ok := tv.logCache.get(102); ok != cached {
				t.Fatalf("log cached: %v", ok)
			}
			tv.press("F", "g", "]", "down", "down")
			if got := selectedText(tv); got != "late" {
				t.Fatalf("selected %q", got)
			}
			tv.press("enter")
			if tv.selectedJobName() != "test (2)" || tv.focus != paneLog || len(tv.errorLines) != 2 {
				t.Fatalf("job %q, focus %d, errors %v", tv.selectedJobName(), tv.focus, tv.errorLines)
			}
			logLineOnScreen(t, tv, tv.errorLines[1])
			tv.press("F")
			if got := selectedText(tv); got != "late" {
				t.Errorf("F came back to %q", got)
			}
			tv.press("up", "up", "enter")
			logLineOnScreen(t, tv, tv.stepLines[3])
			tv.press("2", "g") // another job, for the next round
		}
	}
	// Over the workflow file, enter opens the log too.
	_, tv := newFailuresView(t, 30)
	tv.press("F", "v", "F", "down", "enter")
	if tv.fileShown || tv.failuresShown {
		t.Error("enter should show the log")
	}
}

func TestFailuresOpenTheLogLate(t *testing.T) {
	_, tv := newFailuresView(t, 30)
	tv.press("]", "]", "down", "down") // the third job's exit code
	_, cmd := tv.Update(keyMsg("enter"))
	tv.press("2", "g")
	tv.run(cmd)
	if tv.selectedJobName() != "test (1)" || tv.jumpAfterLoad != nil {
		t.Errorf("job %q, target %+v", tv.selectedJobName(), tv.jumpAfterLoad)
	}
	offset := tv.viewport.YOffset()
	tv.press("G", "g")
	if got := tv.viewport.YOffset(); got != offset {
		t.Errorf("the first job's log moved from %d to %d", offset, got)
	}
}
