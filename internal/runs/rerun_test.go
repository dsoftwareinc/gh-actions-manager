package runs

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github/githubtest"
)

func newRerunView(t *testing.T, fake *githubtest.Fake) *testView {
	t.Helper()
	return newTestViewWith(t, fake, runsViewOptions{limit: 50, hasToken: true}, 140, 30)
}

func rerunWin(t *testing.T, tv *testView) *rerunWindow {
	t.Helper()
	w, ok := tv.window.(*rerunWindow)
	if !ok {
		t.Fatalf("window %v, footer %q", tv.window, footer(tv))
	}
	return w
}

// words is a screen without its borders and line breaks, to look for a text that wraps.
func words(screen string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(screen, "│", " ")), " ")
}

func TestRerunChoices(t *testing.T) {
	conclusions := func(run, lint, test string) func(*githubtest.Fake) {
		return func(fake *githubtest.Fake) {
			fake.Runs["owner/repo"][0].Conclusion = run
			fake.Jobs[1][0].Conclusion, fake.Jobs[1][1].Conclusion = lint, test
		}
	}
	for _, tc := range []struct {
		name, pane string
		change     func(*githubtest.Fake)
		choices    string
		chosen     string
	}{
		{"failed run", "1", nil, "failed jobs, all jobs, only test", "failed jobs"},
		{"failed run, jobs pane", "2", nil, "failed jobs, all jobs, only test", "only test"},
		{"failed run, log pane", "3", nil, "failed jobs, all jobs, only test", "only test"},
		{"successful run", "1", conclusions("success", "success", "success"), "all jobs, only lint", "all jobs"},
		{"cancelled run, its cancelled jobs not loaded", "1", conclusions("cancelled", "success", "success"),
			"failed jobs, all jobs, only lint", "failed jobs"},
		{"timed out run", "1", conclusions("timed_out", "success", "timed_out"),
			"failed jobs, all jobs, only test", "failed jobs"},
		{"successful run with a failed job", "1", conclusions("success", "success", "failure"),
			"failed jobs, all jobs, only test", "failed jobs"},
		{"jobs not loaded", "2", func(fake *githubtest.Fake) { delete(fake.Jobs, 1) },
			"failed jobs, all jobs", "failed jobs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newTestRunsAPI()
			if tc.change != nil {
				tc.change(fake)
			}
			tv := newRerunView(t, fake)
			tv.press(tc.pane, "ctrl+r")
			w := rerunWin(t, tv)
			var labels []string
			for _, c := range w.jobs.choices {
				labels = append(labels, c.label)
			}
			if got := strings.Join(labels, ", "); got != tc.choices {
				t.Errorf("choices %q, want %q", got, tc.choices)
			}
			if got := labels[w.jobs.index]; got != tc.chosen {
				t.Errorf("%q chosen, want %q", got, tc.chosen)
			}
		})
	}
}

func TestRerunSends(t *testing.T) {
	for _, tc := range []struct {
		moves  int // to the choice, from the failed jobs
		want   githubtest.Rerun
		status string
	}{
		{0, githubtest.Rerun{RunID: 1, FailedOnly: true}, "Re-running the failed jobs of CI #12"},
		{1, githubtest.Rerun{RunID: 1}, "Re-running all jobs of CI #12"},
		{2, githubtest.Rerun{JobID: 7}, "Re-running test of CI #12"},
	} {
		for _, debug := range []bool{false, true} {
			fake := newTestRunsAPI()
			tv := newRerunView(t, fake)
			tv.press("ctrl+r")
			for range tc.moves {
				tv.press("right")
			}
			want := tc.want
			if want.Debug = debug; debug {
				tv.press("down", "space")
			}
			if len(fake.Reruns) != 0 {
				t.Fatalf("sent before enter: %+v", fake.Reruns)
			}
			runs, jobs := fake.CallCount("ListRuns"), fake.CallCount("ListJobs")
			tv.press("enter")
			if !slices.Equal(fake.Reruns, []githubtest.Rerun{want}) {
				t.Errorf("sent %+v, want %+v", fake.Reruns, want)
			}
			if tv.window != nil || footer(tv) != tc.status {
				t.Errorf("window %v, footer %q, want %q", tv.window, footer(tv), tc.status)
			}
			if fake.CallCount("ListRuns") == runs || fake.CallCount("ListJobs") == jobs {
				t.Error("the runs and the jobs should reload")
			}
		}
	}
}

func TestRerunWindow(t *testing.T) {
	fake := newTestRunsAPI()
	tv := newRerunView(t, fake)
	tv.press("ctrl+r")
	const commit, dependents = "Runs the same commit again.", "Jobs that depend on a re-run job run too."
	screen := words(tv.screen())
	for _, want := range []string{"Re-run CI #12", "jobs", "debug logging", "[ ]", commit} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen lacks %q:\n%s", want, tv.screen())
		}
	}
	if got := ansi.Strip(tv.window.notice()); got != commit+" "+dependents {
		t.Errorf("failed jobs: %q", got)
	}
	tv.press("right")
	if got := ansi.Strip(tv.window.notice()); got != commit {
		t.Errorf("all jobs: %q", got)
	}
	for _, key := range []string{"esc", "ctrl+c"} {
		tv.press("ctrl+r", key)
		if tv.window != nil || tv.quit || len(fake.Reruns) != 0 {
			t.Errorf("%s: window %v, quit %v, sent %+v", key, tv.window, tv.quit, fake.Reruns)
		}
	}

	// The run leaves the list, and the selection moves to another, while the window is open.
	tv.press("ctrl+r")
	fake.Runs["owner/repo"] = testRuns()[1:]
	tv.send(refreshTickMsg{})
	if run, _ := tv.selectedRun(); run.ID != 2 {
		t.Fatalf("run %d selected", run.ID)
	}
	tv.press("enter")
	if want := (githubtest.Rerun{RunID: 1, FailedOnly: true}); !slices.Equal(fake.Reruns, []githubtest.Rerun{want}) {
		t.Errorf("sent %+v, want %+v", fake.Reruns, want)
	}
}

func TestRerunRefused(t *testing.T) {
	fake := newTestRunsAPI()
	fake.Errs["RerunFailedJobs"] = &api.HTTPError{StatusCode: http.StatusForbidden,
		Message: "This workflow run cannot be retried"}
	tv := newRerunView(t, fake)
	tv.press("ctrl+r")
	_, send := tv.Update(keyMsg("enter"))
	if !strings.Contains(tv.screen(), "Asking GitHub to re-run CI #12…") {
		t.Errorf("screen:\n%s", tv.screen())
	}
	tv.press("esc", "enter")
	if tv.window == nil || fake.CallCount("RerunFailedJobs") != 0 {
		t.Error("keys should do nothing while GitHub answers")
	}
	tv.run(send)
	screen := words(tv.screen())
	for _, want := range []string{"Can't re-run CI #12: This workflow run cannot be retried", "write access"} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen lacks %q:\n%s", want, tv.screen())
		}
	}
	fake.Errs["RerunFailedJobs"] = &api.HTTPError{StatusCode: http.StatusUnprocessableEntity, Message: "Too many attempts"}
	tv.press("enter")
	if screen := words(tv.screen()); !strings.Contains(screen, "Can't re-run CI #12: Too many attempts") ||
		strings.Contains(screen, "write access") {
		t.Errorf("screen:\n%s", tv.screen())
	}
	delete(fake.Errs, "RerunFailedJobs")
	tv.press("enter")
	if tv.window != nil || len(fake.Reruns) != 1 {
		t.Errorf("window %v, sent %+v", tv.window, fake.Reruns)
	}
	tv.press("ctrl+r")
	_, _ = tv.Update(keyMsg("enter"))
	tv.press("ctrl+c")
	if !tv.quit {
		t.Error("ctrl+c should quit while GitHub answers")
	}
}

func TestRerunNotPossible(t *testing.T) {
	fake := newTestRunsAPI()
	check := func(tv *testView, want string) {
		t.Helper()
		tv.press("ctrl+r")
		if tv.window != nil || tv.status != want {
			t.Errorf("window %v, status %q, want %q", tv.window, tv.status, want)
		}
	}
	tv := newRerunView(t, fake)
	tv.press("down")
	check(tv, "CI #11 is still running: x cancels it")
	check(newTestView(t, fake, 140, 30),
		"Re-running a workflow needs a token: run gh auth login, or pass --github-token")
	fake.Runs["owner/repo"] = []github.WorkflowRun{}
	check(newRerunView(t, fake), "")
}

func TestRerunRechecks(t *testing.T) {
	fake := newTestRunsAPI() // it keeps the first attempt, completed
	tv := newRerunView(t, fake)
	calls := fake.CallCount("ListRuns")
	tv.press("ctrl+r", "enter")
	if got := fake.CallCount("ListRuns") - calls; got != 2 {
		t.Errorf("%d requests for the runs, want 2", got)
	}

	fake = newTestRunsAPI()
	tv = newRerunView(t, fake)
	calls = fake.CallCount("ListRuns")
	tv.press("ctrl+r")
	lint, test := secondAttempt()
	startAttempt(fake, lint, test)
	tv.press("enter")
	if got := fake.CallCount("ListRuns") - calls; got != 1 {
		t.Errorf("%d requests for the runs, want 1: the first has the new attempt", got)
	}
	if id, _ := tv.selectedJobAndStep(); id != 17 {
		t.Errorf("job %d selected, want the new attempt's test", id)
	}
}

func TestRerunOfAHiddenRepository(t *testing.T) {
	fake := newReposAPI()
	tr := newTestRepos(t, fake, runsViewOptions{hasToken: true}, 140, 30, "o/a", "o/b")
	tr.press("ctrl+r")
	_, send := tr.Update(keyMsg("enter"))
	// The window keeps the keyboard while GitHub answers, so the repository can only be hidden by a click or the like.
	tr.run(tr.show(1))
	b := tr.screen()
	tr.run(send)
	if got := tr.screen(); got != b {
		t.Errorf("a's response changed b:\n%s\n%s", b, got)
	}
	tr.press("<")
	if got := tr.footer(); got != " Re-running the failed jobs of CI #12" || tr.view().window != nil {
		t.Errorf("footer %q, window %v", got, tr.view().window)
	}
}

func TestRerunKeepsRejecting(t *testing.T) {
	fake := newWaitingAPI()
	tv := newRerunView(t, fake)
	tv.press("a", "ctrl+r")
	if tv.window != nil || len(fake.Reviews) != 1 || fake.Reviews[0].State != github.StateRejected {
		t.Errorf("window %v, reviews %+v", tv.window, fake.Reviews)
	}
}

func TestWindowNoticeKeepsItsStyleWhenItWraps(t *testing.T) {
	tv := newRerunView(t, newTestRunsAPI())
	tv.press("ctrl+r")
	found := false
	for _, line := range strings.Split(drawWindow(tv.window, "", windowWidth, 20), "\n") {
		if strings.Contains(ansi.Strip(line), "run too.") {
			found = true
			if !strings.Contains(line, "\x1b[2mrun too.") {
				t.Errorf("the second line isn't faint: %q", line)
			}
		}
	}
	if !found {
		t.Error("the notice doesn't wrap where expected")
	}
}

func TestRerunRechecksTheJobs(t *testing.T) {
	fake := newTestRunsAPI()
	tv := newRerunView(t, fake)
	tv.press("ctrl+r")
	lint, test := secondAttempt()
	old := fake.Jobs[1]
	startAttempt(fake, old...) // the new attempt is listed before its jobs
	_, send := tv.Update(keyMsg("enter"))
	runs, jobs := fake.CallCount("ListRuns"), fake.CallCount("ListJobs")
	_, reload := tv.Update(send())
	var next []tea.Cmd
	for _, cmd := range reload().(tea.BatchMsg) {
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok { // the jobs, with their artifacts and deployments
			for _, c := range batch {
				if c != nil {
					_, more := tv.Update(c())
					next = append(next, more)
				}
			}
			continue
		}
		_, more := tv.Update(msg)
		next = append(next, more)
	}
	fake.Jobs[1] = []github.Job{lint, test}
	for _, cmd := range next {
		tv.run(cmd)
	}
	if id, _ := tv.selectedJobAndStep(); id != 17 {
		t.Errorf("job %d selected, want the new attempt's test", id)
	}
	if fake.CallCount("ListRuns")-runs > 2 || fake.CallCount("ListJobs")-jobs > 3 {
		t.Errorf("%d requests for the runs, %d for the jobs", fake.CallCount("ListRuns")-runs,
			fake.CallCount("ListJobs")-jobs)
	}
}

func TestRerunRechecksAfterAFailedJobsRequest(t *testing.T) {
	tv := newRerunView(t, newTestRunsAPI())
	run, _ := tv.selectedRun()
	tv.press("ctrl+r")
	tv.Update(rerunMsg{window: tv.window.(*rerunWindow), what: "all jobs"})
	if _, cmd := tv.Update(jobsMsg{runID: run.ID, err: errors.New("bad gateway")}); cmd != nil {
		t.Errorf("a recheck before the runs have loaded: %v", cmd())
	}
	if cmd := tv.rerunReloaded(true, false); cmd == nil {
		t.Error("no recheck after the jobs failed to load")
	}
}

func TestRerunHiddenByTheFilter(t *testing.T) {
	fake := newTestRunsAPI()
	filter := runsFilter{RunFilter: github.RunFilter{Status: "failure"}}
	opts := runsViewOptions{limit: 50, hasToken: true, filter: filter}
	tv := newTestViewWith(t, fake, opts, 140, 30)
	tv.press("ctrl+r")
	fake.Runs["owner/repo"] = testRuns()[1:]
	tv.press("enter")
	if got := footer(tv); got != "Re-running the failed jobs of CI #12: the filter may hide its run" {
		t.Errorf("footer %q", got)
	}
}

func TestRerunFromAnEarlierAttempt(t *testing.T) {
	fake := newAttemptsAPI()
	tv := newRerunView(t, fake)
	tv.press("2", "{", "{", "down", "ctrl+r")
	if w := rerunWin(t, tv); w.jobs.value() != rerunOne || !strings.Contains(words(tv.screen()), "only test") {
		t.Errorf("chosen %q:\n%s", w.jobs.value(), tv.screen())
	}
	if strings.Contains(words(tv.screen()), "failed jobs") {
		t.Errorf("the latest attempt has no failed job:\n%s", tv.screen())
	}
	tv.press("enter")
	if want := []githubtest.Rerun{{JobID: 37}}; !slices.Equal(fake.Reruns, want) {
		t.Errorf("re-ran %+v, want %+v", fake.Reruns, want)
	}

	fake = newAttemptsAPI()
	fake.Jobs[1] = fake.Jobs[1][:1] // lint
	tv = newRerunView(t, fake)
	tv.press("2", "{", "{", "ctrl+r")
	if tv.selectedJobName() == "lint" {
		tv.press("esc", "down", "ctrl+r")
	}
	for _, c := range rerunWin(t, tv).jobs.choices {
		if c.value == rerunOne {
			t.Errorf("a job the latest attempt lacks is offered: %q", c.label)
		}
	}
}

func TestRerunWhenTheLatestJobsAreOutOfDate(t *testing.T) {
	fake := newAttemptsAPI()
	tv := newRerunView(t, fake)
	tv.press("2", "{", "{")
	runs := slices.Clone(fake.Runs["owner/repo"]) // attempt 4 came and went meanwhile
	runs[0].RunAttempt, runs[0].UpdatedAt = 4, at("10:04:50")
	fake.Runs["owner/repo"] = runs
	tv.send(refreshTickMsg{})
	tv.press("ctrl+r")
	for _, c := range rerunWin(t, tv).jobs.choices {
		if c.value == rerunOne {
			t.Errorf("the job of an attempt that isn't the latest is offered: %q", c.label)
		}
	}
}

func TestRerunShowsTheLatestAttempt(t *testing.T) {
	fake := newAttemptsAPI()
	tv := newRerunView(t, fake)
	fake.Errs["RerunRun"] = errors.New("boom")
	tv.press("{", "{", "ctrl+r", "enter")
	if tv.attempt != 1 || !strings.Contains(words(tv.screen()), "boom") {
		t.Errorf("refused: attempt %d\n%s", tv.attempt, tv.screen())
	}
	delete(fake.Errs, "RerunRun")
	runs := slices.Clone(fake.Runs["owner/repo"])
	runs[0].RunAttempt, runs[0].Status, runs[0].Conclusion, runs[0].UpdatedAt = 4, "in_progress", "", at("10:04:50")
	fake.Runs["owner/repo"] = runs
	fake.Jobs[1] = []github.Job{{ID: 46, RunID: 1, Name: "lint", Status: "in_progress"}}
	tv.press("enter")
	if tv.attempt != 0 || len(tv.jobs) != 1 || tv.jobs[0].ID != 46 || tv.rerun != nil {
		t.Errorf("attempt %d, jobs %+v, still following %v", tv.attempt, tv.jobs, tv.rerun)
	}
}
