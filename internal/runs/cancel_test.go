package runs

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github/githubtest"
)

// newCancelView selects run 2, CI #11, which is in progress.
func newCancelView(t *testing.T, fake *githubtest.Fake) *testView {
	t.Helper()
	tv := newRerunView(t, fake)
	tv.press("down")
	return tv
}

const (
	cancelQuestionText = "Cancel CI #11? enter cancel it · esc keep it"
	forceQuestionText  = "CI #11 hasn't stopped yet. Force it? enter force it · esc keep it"
)

func TestCancel(t *testing.T) {
	for _, pane := range []string{"1", "2", "3"} {
		for _, status := range []string{"in_progress", "queued", "waiting"} {
			fake := newTestRunsAPI()
			fake.Runs["owner/repo"][1].Status = status
			tv := newCancelView(t, fake)
			tv.press(pane, "x")
			if footer(tv) != cancelQuestionText || len(fake.Cancels) != 0 {
				t.Errorf("%s: footer %q, sent %+v", status, footer(tv), fake.Cancels)
			}
			runs, jobs := fake.CallCount("ListRuns"), fake.CallCount("ListJobs")
			_, send := tv.Update(keyMsg("enter"))
			if footer(tv) != "Asking GitHub to cancel CI #11…" {
				t.Errorf("footer %q while GitHub answers", footer(tv))
			}
			tv.run(send)
			if !slices.Equal(fake.Cancels, []githubtest.Cancel{{RunID: 2}}) {
				t.Errorf("%s: sent %+v", status, fake.Cancels)
			}
			if footer(tv) != "Asked GitHub to cancel CI #11" {
				t.Errorf("footer %q", footer(tv))
			}
			if fake.CallCount("ListRuns") == runs || fake.CallCount("ListJobs") == jobs {
				t.Error("the runs and the jobs should reload")
			}
		}
	}
}

func TestCancelKeeps(t *testing.T) {
	for _, key := range []string{"esc", "x", "q", "ctrl+c", "up", "click"} {
		fake := newTestRunsAPI()
		tv := newCancelView(t, fake)
		tv.press("x")
		if key == "click" {
			tv.click(5, 2) // on the first run
		} else {
			tv.press(key)
		}
		if tv.cancelling != nil || strings.Contains(footer(tv), "Cancel CI") {
			t.Errorf("%s: the question still shows: %q", key, footer(tv))
		}
		if run, _ := tv.selectedRun(); run.ID != 2 || tv.quit || len(fake.Cancels) != 0 {
			t.Errorf("%s: run %d selected, quit %v, sent %+v", key, run.ID, tv.quit, fake.Cancels)
		}
	}
}

func TestForceCancel(t *testing.T) {
	fake := newTestRunsAPI()
	tv := newCancelView(t, fake)
	tv.press("x", "enter", "x")
	if footer(tv) != forceQuestionText {
		t.Errorf("footer %q", footer(tv))
	}
	tv.press("enter")
	if want := []githubtest.Cancel{{RunID: 2}, {RunID: 2, Force: true}}; !slices.Equal(fake.Cancels, want) {
		t.Errorf("sent %+v, want %+v", fake.Cancels, want)
	}

	// Another attempt hasn't been asked to stop.
	runs := testRuns()
	runs[1].RunAttempt++
	fake.Runs["owner/repo"] = runs
	tv.send(refreshTickMsg{})
	tv.press("x")
	if footer(tv) != cancelQuestionText {
		t.Errorf("new attempt: footer %q", footer(tv))
	}

	// Nor has a run that GitHub refused to cancel.
	fake = newTestRunsAPI()
	fake.Errs["CancelRun"] = &api.HTTPError{StatusCode: http.StatusInternalServerError, Message: "Oops"}
	tv = newCancelView(t, fake)
	tv.press("x", "enter", "x")
	if footer(tv) != cancelQuestionText {
		t.Errorf("after a refusal: footer %q", footer(tv))
	}
}

func TestCancelRefused(t *testing.T) {
	for status, access := range map[int]bool{http.StatusConflict: false, http.StatusForbidden: true} {
		fake := newTestRunsAPI()
		tv := newCancelView(t, fake)
		tv.press("x")
		// The run completes while the question shows: enter still sends.
		runs := testRuns()
		runs[1].Status, runs[1].Conclusion = "completed", "success"
		fake.Runs["owner/repo"] = runs
		tv.send(refreshTickMsg{})
		fake.Errs["CancelRun"] = &api.HTTPError{StatusCode: status, Message: "Cannot cancel a completed run"}
		tv.press("enter")
		if fake.CallCount("CancelRun") != 1 {
			t.Error("nothing was sent")
		}
		if !strings.HasPrefix(tv.status, "Can't cancel CI #11: Cannot cancel a completed run") ||
			strings.Contains(tv.status, "write access") != access {
			t.Errorf("status %d: %q", status, tv.status)
		}
	}
}

func TestCancelNotPossible(t *testing.T) {
	fake := newTestRunsAPI()
	check := func(tv *testView, want string) {
		t.Helper()
		tv.press("x")
		if tv.cancelling != nil || tv.status != want {
			t.Errorf("question %v, status %q, want %q", tv.cancelling, tv.status, want)
		}
	}
	check(newRerunView(t, fake), "CI #12 has already completed")
	tv := newTestView(t, fake, 140, 30)
	tv.press("down")
	check(tv, "Cancelling a run needs a token: run gh auth login, or pass --github-token")
	fake.Runs["owner/repo"] = []github.WorkflowRun{}
	check(newRerunView(t, fake), "")
}

func TestCancelActsOnItsRun(t *testing.T) {
	fake := newTestRunsAPI()
	tv := newCancelView(t, fake)
	tv.press("x")
	fake.Runs["owner/repo"] = testRuns()[:1]
	tv.send(refreshTickMsg{})
	if run, _ := tv.selectedRun(); run.ID != 1 || footer(tv) != cancelQuestionText {
		t.Fatalf("run %d selected, footer %q", run.ID, footer(tv))
	}
	tv.press("enter")
	if !slices.Equal(fake.Cancels, []githubtest.Cancel{{RunID: 2}}) {
		t.Errorf("sent %+v", fake.Cancels)
	}
}

func TestCancelQuestionHasTheKeyboard(t *testing.T) {
	for _, key := range []string{">", "<", "r", "q"} {
		fake := newReposAPI()
		tr := newTestRepos(t, fake, runsViewOptions{hasToken: true}, 140, 30, "o/b", "o/a") // on a run in progress
		tr.press("x", key)
		if tr.shown != 0 || tr.picker != nil || tr.quit || tr.view().cancelling != nil || len(fake.Cancels) != 0 {
			t.Errorf("%s: repository %d shown, list %v, quit %v, sent %+v", key, tr.shown, tr.picker, tr.quit, fake.Cancels)
		}
	}

	fake := newReposAPI()
	tr := newTestRepos(t, fake, runsViewOptions{hasToken: true}, 140, 30, "o/b", "o/a")
	tr.press("x")
	_, send := tr.Update(keyMsg("enter"))
	tr.press(">")
	a := tr.screen()
	tr.run(send)
	if got := tr.screen(); got != a {
		t.Errorf("b's response changed a:\n%s\n%s", a, got)
	}
	tr.press("<")
	if got := tr.footer(); got != " Asked GitHub to cancel CI #11" {
		t.Errorf("footer %q", got)
	}
}

func TestCancelQuestionFits(t *testing.T) {
	for _, width := range []int{60, 40, 22} {
		tv := newTestViewWith(t, newTestRunsAPI(), runsViewOptions{limit: 50, hasToken: true}, width, 30)
		tv.press("down", "x")
		for _, word := range []string{"Cancel", "Force"} {
			_ = tv.screen()
			if got := footer(tv); !strings.Contains(got, word) || !strings.Contains(got, "enter") ||
				!strings.Contains(got, "esc") || strings.Contains(got, "…") {
				t.Errorf("width %d: footer %q", width, got)
			}
			tv.press("enter", "x")
		}
	}
}
