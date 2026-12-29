package runs

import (
	"strings"
	"testing"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github/githubtest"
)

// startAttempt gives run 1 its second attempt, in progress, with these jobs, as GitHub lists it once re-run.
func startAttempt(fake *githubtest.Fake, jobs ...github.Job) {
	runs := testRuns()
	runs[0].RunAttempt, runs[0].Status, runs[0].Conclusion, runs[0].UpdatedAt = 2, "in_progress", "", at("10:04:50")
	fake.Runs["owner/repo"] = runs
	fake.Jobs[1] = jobs
}

// secondAttempt returns the jobs of run 1's second attempt: lint (16), in progress, and test (17), queued.
func secondAttempt() (lint, test github.Job) {
	lint, test = lintJob(), testJob()
	lint.ID, lint.RunAttempt, lint.Status, lint.Conclusion = 16, 2, "in_progress", ""
	test.ID, test.RunID, test.RunAttempt, test.Status, test.Conclusion, test.Steps = 17, 1, 2, "queued", "", nil
	return lint, test
}

func TestJobsFollowedByName(t *testing.T) {
	lint, test := secondAttempt()
	// lint is selected and its steps are listed, though test is the job selected by default.
	open := func(t *testing.T) (*testView, *githubtest.Fake) {
		fake := newTestRunsAPI()
		tv := newTestView(t, fake, 140, 30)
		tv.press("2", "up", "right")
		if id, _ := tv.selectedJobAndStep(); id != 6 || !tv.expanded[6] {
			t.Fatalf("job %d selected, expanded: %v", id, tv.expanded)
		}
		return tv, fake
	}
	checkSelected := func(t *testing.T, tv *testView, job int64, step int) {
		t.Helper()
		if id, n := tv.selectedJobAndStep(); id != job || n != step {
			t.Errorf("selected job %d, step %d; want %d, %d", id, n, job, step)
		}
	}

	t.Run("both listed", func(t *testing.T) {
		tv, fake := open(t)
		startAttempt(fake, lint, test)
		tv.send(refreshTickMsg{})
		checkSelected(t, tv, 16, 0)
		if !tv.expanded[16] || tv.expanded[6] {
			t.Errorf("expanded: %v, want lint's new ID only", tv.expanded)
		}
		if tv.log != nil || strings.Contains(tv.screen(), "lint ok") {
			t.Errorf("the earlier attempt's log still shows:\n%s", tv.screen())
		}
	})
	t.Run("step", func(t *testing.T) {
		tv, fake := open(t)
		tv.press("down")
		checkSelected(t, tv, 6, 1)
		startAttempt(fake, lint, test)
		tv.send(refreshTickMsg{})
		checkSelected(t, tv, 16, 1)
	})
	t.Run("listed later", func(t *testing.T) {
		tv, fake := open(t)
		startAttempt(fake, test)
		tv.send(refreshTickMsg{})
		checkSelected(t, tv, 17, 0)
		startAttempt(fake, lint, test)
		tv.send(refreshTickMsg{})
		checkSelected(t, tv, 16, 0)
		if !tv.expanded[16] {
			t.Error("lint's steps should be listed again")
		}
	})
	for name, move := range map[string]func(tv *testView){
		"key":   func(tv *testView) { tv.press("up") },
		"click": func(tv *testView) { tv.click(10, 1+tv.layout().runs.h+1) },
	} {
		t.Run("listed after a "+name, func(t *testing.T) {
			tv, fake := open(t)
			startAttempt(fake, test)
			tv.send(refreshTickMsg{})
			move(tv)
			startAttempt(fake, lint, test)
			tv.send(refreshTickMsg{})
			checkSelected(t, tv, 17, 0)
			if !tv.expanded[16] {
				t.Error("lint's steps should be listed again")
			}
		})
	}
	t.Run("listed after another run", func(t *testing.T) {
		tv, fake := open(t)
		startAttempt(fake, test)
		tv.send(refreshTickMsg{})
		tv.press("1", "down", "up")
		if tv.awaited.selected != "" || len(tv.awaited.expanded) != 0 {
			t.Errorf("still awaited: %+v", tv.awaited)
		}
		startAttempt(fake, lint, test)
		tv.send(refreshTickMsg{})
		checkSelected(t, tv, 17, 0)
	})
	t.Run("same attempt", func(t *testing.T) {
		tv, fake := open(t)
		runs := testRuns()
		runs[0].UpdatedAt = at("10:04:50")
		fake.Runs["owner/repo"] = runs
		calls := fake.CallCount("ListJobs")
		tv.send(refreshTickMsg{})
		checkSelected(t, tv, 6, 0)
		if fake.CallCount("ListJobs") == calls || tv.awaited.selected != "" || len(tv.awaited.expanded) != 0 {
			t.Errorf("awaited: %+v", tv.awaited)
		}
	})
	t.Run("on a later page", func(t *testing.T) {
		tv, fake := open(t)
		fake.JobsPerPage = 1
		startAttempt(fake, test, lint)
		tv.send(refreshTickMsg{})
		checkSelected(t, tv, 16, 0)
		if !tv.expanded[16] {
			t.Error("lint's steps should be listed again")
		}
	})
}
