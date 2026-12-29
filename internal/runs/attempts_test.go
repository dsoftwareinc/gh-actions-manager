package runs

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github/githubtest"
)

const firstAttemptError = "the first attempt's error"

// newAttemptsAPI is a fake whose run 1 passed at its third attempt, with jobs lint (36) and test (37). The first
// attempt's lint (6) passed and its test (7) failed; the second has no jobs.
func newAttemptsAPI() *githubtest.Fake {
	fake := newTestRunsAPI()
	run := &fake.Runs["owner/repo"][0]
	run.RunAttempt, run.Conclusion = 3, "success"
	fake.AttemptJobs[githubtest.Attempt{RunID: 1, Number: 1}] = fake.Jobs[1]
	fake.AttemptJobs[githubtest.Attempt{RunID: 1, Number: 2}] = []github.Job{}
	fake.Logs[7] = failedStepLog("##[error]" + firstAttemptError)
	lint, test := lintJob(), testJob()
	lint.ID, test.ID, test.RunID, test.Conclusion = 36, 37, 1, "success"
	test.Steps[2].Conclusion = "success"
	fake.Jobs[1] = []github.Job{lint, test}
	fake.Logs[36] = "2026-12-19T10:00:01.0000000Z the latest lint\n"
	fake.Logs[37] = "2026-12-19T10:00:01.0000000Z the latest test\n"
	return fake
}

// jobsTop is the top border of the jobs pane, with its title.
func jobsTop(tv *testView) string {
	tv.t.Helper()
	line := strings.Split(tv.screen(), "\n")[1+tv.layout().runs.h]
	title, _, _ := strings.Cut(line, "╮")
	return title
}

func TestAttemptKeys(t *testing.T) {
	for _, pane := range []string{"1", "2", "3"} {
		tv := newTestView(t, newAttemptsAPI(), 160, 30)
		tv.press(pane)
		for i, step := range []struct {
			key    string
			title  string
			footer string
		}{
			{"{", "attempt 2 of 3", ""}, {"{", "attempt 1 of 3", ""}, {"{", "attempt 1 of 3", "Attempt 1 is the first"},
			{"}", "attempt 2 of 3", ""}, {"}", "", ""}, {"}", "", "Attempt 3 is the latest"},
		} {
			tv.press(step.key)
			title := jobsTop(tv)
			if !strings.Contains(title, step.title) || step.title == "" && strings.Contains(title, "attempt") {
				t.Errorf("pane %s, key %d: title %q, want %q", pane, i+1, title, step.title)
			}
			if !strings.Contains(footer(tv), step.footer) {
				t.Errorf("pane %s, key %d: footer %q, want %q", pane, i+1, footer(tv), step.footer)
			}
		}
	}
	for _, attempts := range []int{0, 1} {
		fake := newTestRunsAPI()
		fake.Runs["owner/repo"][0].RunAttempt = attempts
		tv := newTestView(t, fake, 160, 30)
		for _, key := range []string{"{", "}"} {
			if tv.press(key); !strings.Contains(footer(tv), "CI #12 has a single attempt") {
				t.Errorf("RunAttempt %d, %s: footer %q", attempts, key, footer(tv))
			}
		}
	}
}

func TestAttemptShown(t *testing.T) {
	tv := newTestView(t, newAttemptsAPI(), 160, 30)
	tv.press("{")
	if !strings.Contains(tv.screen(), "No jobs in this attempt") {
		t.Errorf("attempt 2:\n%s", tv.screen())
	}
	tv.press("{")
	if title := jobsTop(tv); !strings.Contains(title, "[2] 2 Jobs · CI #12 · attempt 1 of 3 ") {
		t.Errorf("title %q", title)
	}
	if tv.selectedJobName() != "test" || !strings.Contains(tv.screen(), "Error: "+firstAttemptError) {
		t.Errorf("job %q:\n%s", tv.selectedJobName(), tv.screen())
	}
	tv.press("3", "z") // the log alone also says which attempt it is from
	if !strings.Contains(tv.screen(), "[3] Log · test · attempt 1 of 3") {
		t.Errorf("zoomed:\n%s", tv.screen())
	}
}

func TestAttemptKeepsTheJob(t *testing.T) {
	tv := newTestView(t, newAttemptsAPI(), 160, 30)
	tv.press("2", "right", "{", "{") // lint, the first job
	if id, step := tv.selectedJobAndStep(); id != 6 || step != 0 || !tv.expanded[6] {
		t.Errorf("job %d, step %d, expanded %v; want lint's of attempt 1, with its steps", id, step, tv.expanded)
	}
	tv.press("down") // its step
	tv.press("}", "}")
	if id, step := tv.selectedJobAndStep(); id != 36 || step != 1 || !tv.expanded[36] {
		t.Errorf("job %d, step %d, expanded %v; want lint's step of the latest", id, step, tv.expanded)
	}

	fake := newAttemptsAPI()
	fake.Jobs[1][0].Name = "new"
	tv = newTestView(t, fake, 160, 30)
	tv.press("{", "{")
	if id, _ := tv.selectedJobAndStep(); id != 7 {
		t.Errorf("job %d, want the failed one", id)
	}
}

func TestAttemptOfAnotherRun(t *testing.T) {
	fake := newAttemptsAPI()
	tv := newTestView(t, fake, 160, 30)
	tv.press("down", "up", "down", "up")
	if n := fake.CallCount("ListAttemptJobs"); n != 0 {
		t.Errorf("moving through the runs asked for %d attempts", n)
	}
	tv.press("{", "{", "down", "up")
	if title := jobsTop(tv); strings.Contains(title, "attempt") || !strings.Contains(tv.screen(), "the latest lint") {
		t.Errorf("back on the run: title %q\n%s", title, tv.screen())
	}
}

func TestAttemptRefresh(t *testing.T) {
	fake := newAttemptsAPI()
	tv := newTestView(t, fake, 160, 30)
	tv.press("{", "{")
	calls := func() int { return fake.CallCount("ListJobs") + fake.CallCount("ListAttemptJobs") }
	before := calls()
	fake.Runs["owner/repo"][0].UpdatedAt = at("10:04:00")
	tv.send(refreshTickMsg{})
	tv.press("R")
	tv.press("{", "}", "{")
	if n := calls(); n != before {
		t.Errorf("%d requests for jobs that can't have changed", n-before)
	}

	fake = newAttemptsAPI()
	fake.Errs["ListAttemptJobs"] = errors.New("boom")
	tv = newTestView(t, fake, 160, 30)
	tv.press("{", "{")
	if !strings.Contains(tv.screen(), "Can't load the jobs: boom") {
		t.Errorf("screen:\n%s", tv.screen())
	}
	delete(fake.Errs, "ListAttemptJobs")
	tv.press("R")
	if len(tv.jobs) != 2 || tv.selectedJobName() != "lint" && tv.selectedJobName() != "test" {
		t.Errorf("after R: jobs %v", tv.jobs)
	}
}

func TestAttemptWhileANewOneStarts(t *testing.T) {
	start := func(fake *githubtest.Fake) {
		runs := slices.Clone(fake.Runs["owner/repo"])
		runs[0].RunAttempt, runs[0].Status, runs[0].Conclusion, runs[0].UpdatedAt = 4, "in_progress", "", at("10:04:50")
		fake.Runs["owner/repo"] = runs
		fake.Jobs[1] = []github.Job{{ID: 46, RunID: 1, Name: "lint", Status: "in_progress"}}
	}
	fake := newAttemptsAPI()
	tv := newTestView(t, fake, 160, 30)
	tv.press("{", "{")
	start(fake)
	tv.send(refreshTickMsg{})
	if title := jobsTop(tv); !strings.Contains(title, "2 Jobs · CI #12 · attempt 1 of 4") {
		t.Errorf("title %q", title)
	}
	tv.press("}", "}", "}")
	if len(tv.jobs) != 1 || tv.jobs[0].ID != 46 || strings.Contains(jobsTop(tv), "attempt") {
		t.Errorf("the latest: %+v, title %q", tv.jobs, jobsTop(tv))
	}

	fake = newAttemptsAPI()
	tv = newTestView(t, fake, 160, 30)
	start(fake)
	tv.send(refreshTickMsg{})
	if len(tv.jobs) != 1 || tv.jobs[0].ID != 46 {
		t.Errorf("the view didn't follow the new attempt: %+v", tv.jobs)
	}
}

func TestAttemptLateAnswer(t *testing.T) {
	fake := newAttemptsAPI()
	second := testJob()
	second.ID, second.Name = 27, "second"
	fake.AttemptJobs[githubtest.Attempt{RunID: 1, Number: 2}] = []github.Job{second}
	tv := newTestView(t, fake, 160, 30)
	_, toSecond := tv.Update(keyMsg("{"))
	_, toFirst := tv.Update(keyMsg("{"))
	tv.run(toFirst)
	tv.run(toSecond)
	if len(tv.jobs) != 2 || tv.jobs[1].ID != 7 {
		t.Errorf("attempt 1 shows %+v", tv.jobs)
	}
	calls := fake.CallCount("ListAttemptJobs")
	tv.press("}")
	if len(tv.jobs) != 1 || tv.jobs[0].ID != 27 || fake.CallCount("ListAttemptJobs") != calls {
		t.Errorf("attempt 2 should be cached, shows %+v", tv.jobs)
	}

	// Passed over quickly, an attempt isn't asked for.
	tv = newTestView(t, newAttemptsAPI(), 160, 30)
	tv.debounce = time.Millisecond
	_, first := tv.Update(keyMsg("{"))
	_, then := tv.Update(keyMsg("{"))
	tv.run(tea.Batch(first, then))
	if _, ok := tv.jobsCache[jobsKey{1, 2}]; ok || len(tv.jobs) != 2 {
		t.Errorf("attempt 2 cached: %v, attempt 1's jobs %+v", ok, tv.jobs)
	}
}

func TestAttemptPages(t *testing.T) {
	fake := newAttemptsAPI()
	fake.JobsPerPage = 10
	jobs := manyJobs(1, 45)
	jobs[14].Conclusion = "failure"
	fake.AttemptJobs[githubtest.Attempt{RunID: 1, Number: 1}] = jobs
	tv := newTestView(t, fake, 160, 30)
	calls := fake.CallCount("ListJobs")
	tv.press("{", "{")
	if n := len(tv.jobs); n < 20 || n == 45 || !strings.Contains(jobsTop(tv), "/45 Jobs") {
		t.Errorf("%d jobs loaded, title %q", n, jobsTop(tv))
	}
	if tv.selectedJobName() != "job 15" {
		t.Errorf("selected %q, want the failed job", tv.selectedJobName())
	}
	tv.press("2", "G", "G", "G", "G")
	if len(tv.jobs) != 45 || fake.CallCount("ListJobs") != calls {
		t.Errorf("at the end: %d jobs, %d requests for the latest attempt", len(tv.jobs),
			fake.CallCount("ListJobs")-calls)
	}
	tv.press("}", "{")
	if len(tv.jobs) != 45 {
		t.Errorf("back on the attempt: %d jobs", len(tv.jobs))
	}
}

func TestAttemptCopiesItsURL(t *testing.T) {
	tv := newTestView(t, newAttemptsAPI(), 160, 30)
	const url = "https://github.com/owner/repo/actions/runs/1"
	for _, want := range []string{url, url + "/attempts/2", url + "/attempts/1"} {
		_, cmd := tv.Update(keyMsg("y"))
		if got := cmd(); got != tea.SetClipboard(want)() || !strings.Contains(footer(tv), "Copied "+want+" ") {
			t.Errorf("copied %v, footer %q; want %s", got, footer(tv), want)
		}
		tv.press("{")
	}
}

func TestAttemptWorkflowFile(t *testing.T) {
	fake := newAttemptsAPI()
	files := newFileAPI()
	for i := range fake.Runs["owner/repo"] {
		fake.Runs["owner/repo"][i].Path = files.Runs["owner/repo"][i].Path
		fake.Runs["owner/repo"][i].HeadSHA = fileSHA
	}
	fake.AddFileAt("owner/repo", ".github/workflows/ci.yml", fileSHA, ciFile())
	tv := newTestView(t, fake, 160, 30)
	tv.press("v", "{", "{")
	if n := fake.CallCount("GetFileAt"); n != 1 || !strings.Contains(tv.screen(), "[3] Workflow") {
		t.Errorf("%d files asked for:\n%s", n, tv.screen())
	}
}

func TestFailuresOfAnAttempt(t *testing.T) {
	tv := newTestView(t, newAttemptsAPI(), 160, 30)
	tv.press("F")
	if !strings.Contains(footer(tv), "CI #12 has no failed jobs") {
		t.Errorf("the latest: footer %q", footer(tv))
	}
	tv.press("{", "F")
	if !strings.Contains(footer(tv), "Attempt 2 of CI #12 has no failed jobs") {
		t.Errorf("attempt 2: footer %q", footer(tv))
	}
	tv.press("{", "F")
	wantInOrder(t, tv.screen(), "[3] Failures · CI #12 · 1 job · attempt 1 of 3", "✗ test", firstAttemptError)
	tv.press("}")
	wantInOrder(t, tv.screen(), "[3] Failures · CI #12 · attempt 2 of 3", "No failed jobs")
	tv.press("{")
	wantInOrder(t, tv.screen(), "[3] Failures · CI #12 · 1 job", firstAttemptError)
}
