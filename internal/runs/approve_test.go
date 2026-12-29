package runs

import (
	"net/http"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github/githubtest"
)

func environment(id int64, name string, mine bool, reviewers ...github.Reviewer) github.PendingDeployment {
	return github.PendingDeployment{Environment: github.Environment{ID: id, Name: name}, CurrentUserCanApprove: mine,
		Reviewers: reviewers}
}

func reviewer(kind, name string) github.Reviewer {
	r := github.Reviewer{Type: kind}
	if kind == "Team" {
		r.Reviewer.Slug = name
	} else {
		r.Reviewer.Login = name
	}
	return r
}

// newWaitingAPI has a run, CI #12, that waits for production and staging.
func newWaitingAPI() *githubtest.Fake {
	fake := newTestRunsAPI()
	runs := testRuns()
	runs[0].Status, runs[0].Conclusion = "waiting", ""
	fake.Runs["owner/repo"] = runs
	fake.Deployments[1] = []github.PendingDeployment{
		environment(100, "production", true), environment(200, "staging", true)}
	return fake
}

func approvalWin(t *testing.T, tv *testView) *approvalWindow {
	t.Helper()
	w, ok := tv.window.(*approvalWindow)
	if !ok {
		t.Fatalf("window %v, footer %q", tv.window, footer(tv))
	}
	return w
}

func footer(tv *testView) string { return strings.TrimSpace(ansi.Strip(tv.renderFooter())) }

func TestWaitingRunShowsItsEnvironments(t *testing.T) {
	fake := newWaitingAPI()
	fake.Runs["owner/repo"][1].Status = "waiting"
	tv := newTestView(t, fake, 160, 30)
	screen := tv.screen()
	for _, want := range []string{"waiting · production, staging", "Jobs · CI #12 · waiting for production, staging", "a approve"} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen lacks %q:\n%s", want, screen)
		}
	}
	if n := fake.CallCount("PendingDeployments"); n != 1 {
		t.Errorf("%d requests for the deployments, want one: the selected run's", n)
	}
	tv.send(refreshTickMsg{})
	if n := fake.CallCount("PendingDeployments"); n != 2 {
		t.Errorf("%d requests after a refresh, want 2", n)
	}
	tv.press("3")
	if strings.Contains(footer(tv), "a approve") {
		t.Errorf("the log's hints: %q", footer(tv))
	}
}

func TestApprove(t *testing.T) {
	for _, tc := range []struct{ key, state, status string }{
		{"enter", "approved", "Approved production, staging for CI #12"},
		{"ctrl+r", "rejected", "Rejected production, staging for CI #12"},
	} {
		t.Run(tc.state, func(t *testing.T) {
			fake := newWaitingAPI()
			tv := newTestView(t, fake, 160, 30)
			tv.press("3", "a")
			approvalWin(t, tv)
			tv.typeText("ok q1")
			screen := words(tv.screen())
			for _, want := range []string{"Approve CI #12", "comment ok q1",
				"Approves or rejects the deployments to production, staging.",
				"enter approve · ctrl+r reject · esc cancel"} {
				if !strings.Contains(screen, want) {
					t.Errorf("screen lacks %q:\n%s", want, tv.screen())
				}
			}
			if len(fake.Reviews) != 0 || tv.focus != paneLog || tv.quit {
				t.Fatalf("typing acted on the view: %v, focus %d", fake.Reviews, tv.focus)
			}
			listRuns, listJobs := fake.CallCount("ListRuns"), fake.CallCount("ListJobs")
			tv.press(tc.key)
			if len(fake.Reviews) != 1 {
				t.Fatalf("reviews: %v", fake.Reviews)
			}
			r := fake.Reviews[0]
			if r.RunID != 1 || len(r.EnvironmentIDs) != 2 || r.EnvironmentIDs[0] != 100 || r.State != tc.state || r.Comment != "ok q1" {
				t.Errorf("review = %+v", r)
			}
			if tv.window != nil || footer(tv) != tc.status {
				t.Errorf("window %v, status %q, want %q", tv.window, footer(tv), tc.status)
			}
			if fake.CallCount("ListRuns") != listRuns+1 || fake.CallCount("ListJobs") != listJobs+1 {
				t.Errorf("the runs and jobs should reload once: %d, %d", fake.CallCount("ListRuns")-listRuns,
					fake.CallCount("ListJobs")-listJobs)
			}
		})
	}
}

func TestApproveCancel(t *testing.T) {
	fake := newWaitingAPI()
	for _, key := range []string{"esc", "ctrl+c"} {
		tv := newTestView(t, fake, 160, 30)
		tv.press("a", key)
		if tv.window != nil || tv.quit || len(fake.Reviews) != 0 {
			t.Errorf("%s: window %v, quit %v, reviews %v", key, tv.window, tv.quit, fake.Reviews)
		}
	}
}

func TestApproveOnlyMine(t *testing.T) {
	fake := newWaitingAPI()
	fake.Deployments[1][1].CurrentUserCanApprove = false
	fake.Deployments[1][0].WaitTimer = 10
	fake.Deployments[1][0].WaitTimerStartedAt = at("09:59:00") // the view's clock says 10:05
	tv := newTestView(t, fake, 200, 30)
	tv.press("a")
	screen := words(ansi.Strip(drawWindow(tv.window, "", windowWidth, 20)))
	for _, want := range []string{"Approves or rejects the deployment to production (4m wait timer left).",
		"Others review staging."} {
		if !strings.Contains(screen, want) {
			t.Errorf("screen lacks %q:\n%s", want, tv.screen())
		}
	}
	tv.press("enter")
	if len(fake.Reviews) != 1 || len(fake.Reviews[0].EnvironmentIDs) != 1 || fake.Reviews[0].Comment != "" {
		t.Errorf("reviews = %+v", fake.Reviews)
	}
}

func TestApproveWindowFits(t *testing.T) {
	for _, size := range [][2]int{{120, 30}, {80, 24}, {40, 30}, {60, 10}} {
		tv := newTestView(t, newWaitingAPI(), size[0], size[1])
		tv.press("a")
		tv.typeText(strings.Repeat("a long comment ", 10) + "end")
		screen := words(tv.screen())
		for _, want := range []string{"comment", "end", "production, staging", "enter approve",
			"ctrl+r reject", "esc cancel"} {
			if !strings.Contains(screen, want) {
				t.Errorf("%v: the window lacks %q:\n%s", size, want, tv.screen())
			}
		}
	}
}

func TestApprovePaste(t *testing.T) {
	fake := newWaitingAPI()
	tv := newTestView(t, fake, 160, 30)
	tv.press("a")
	tv.send(tea.PasteMsg{Content: "Ship it"})
	tv.press("enter")
	if len(fake.Reviews) != 1 || fake.Reviews[0].Comment != "Ship it" {
		t.Errorf("reviews = %+v", fake.Reviews)
	}
}

func TestApproveSendsOnce(t *testing.T) {
	fake := newWaitingAPI()
	tv := newTestView(t, fake, 160, 30)
	tv.press("a")
	w := approvalWin(t, tv)
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	_, cmd := tv.Update(enter)
	if screen := words(tv.screen()); !strings.Contains(screen, "Approving production, staging…") {
		t.Errorf("screen:\n%s", tv.screen())
	}
	if _, again := tv.Update(enter); again != nil {
		t.Error("a second enter sent the review again")
	}
	tv.press("esc")
	if tv.window != window(w) {
		t.Error("esc closed the window before GitHub answered")
	}
	tv.run(cmd)
	if tv.window != nil || len(fake.Reviews) != 1 {
		t.Errorf("window %v, reviews %+v", tv.window, fake.Reviews)
	}
}

func TestApproveRefused(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   []string
	}{
		{http.StatusUnprocessableEntity, []string{"Can't approve production, staging: Comment is required"}},
		{http.StatusForbidden, []string{"Can't approve production, staging: Comment is required", "required reviewer", "repo scope"}},
		{http.StatusNotFound, []string{"required reviewer"}},
	} {
		fake := newWaitingAPI()
		tv := newTestView(t, fake, 240, 30)
		fake.Errs["ReviewDeployments"] = &api.HTTPError{StatusCode: tc.status, Message: "Comment is required"}
		tv.press("a")
		tv.typeText("ok")
		tv.press("enter")
		screen := words(tv.screen())
		for _, want := range append(tc.want, "comment ok") { // it stays open, with what was typed
			if !strings.Contains(screen, want) {
				t.Errorf("%d: screen lacks %q:\n%s", tc.status, want, tv.screen())
			}
		}
		delete(fake.Errs, "ReviewDeployments")
		tv.typeText("ay")
		tv.press("enter")
		if tv.window != nil || len(fake.Reviews) == 0 || fake.Reviews[len(fake.Reviews)-1].Comment != "okay" {
			t.Errorf("%d: window %v, reviews %+v", tc.status, tv.window, fake.Reviews)
		}
	}
}

func TestNothingToApprove(t *testing.T) {
	tv := newTestView(t, newTestRunsAPI(), 160, 30)
	tv.press("a")
	if got := footer(tv); got != "CI #12 isn't waiting for approval" {
		t.Errorf("status %q", got)
	}

	fake := newWaitingAPI()
	fake.Deployments[1] = []github.PendingDeployment{
		environment(100, "production", false, reviewer("User", "octocat"), reviewer("Team", "ops"))}
	tv = newTestView(t, fake, 160, 30)
	tv.press("a")
	if got := footer(tv); got != "Only octocat, ops can approve production" || tv.window != nil {
		t.Errorf("status %q", got)
	}
	fake.Deployments[1] = []github.PendingDeployment{environment(100, "production", false)} // a wait timer alone
	tv.press("R", "a")
	if got := footer(tv); got != "production has no reviewers: nothing to approve" {
		t.Errorf("status %q", got)
	}

	tv.deployments = map[int64]deploymentsSnapshot{}
	tv.press("a")
	if got := footer(tv); got != "Loading the deployments of CI #12…" {
		t.Errorf("status %q", got)
	}
}

func TestDeploymentsNotShownOnceTheRunMovesOn(t *testing.T) {
	fake := newWaitingAPI()
	tv := newTestView(t, fake, 160, 30)
	fake.Runs["owner/repo"] = testRuns()
	fake.Runs["owner/repo"][0].Status, fake.Runs["owner/repo"][0].UpdatedAt = "in_progress", at("10:06:00")
	tv.send(refreshTickMsg{})
	if screen := tv.screen(); strings.Contains(screen, "production") {
		t.Errorf("screen:\n%s", screen)
	}
}
