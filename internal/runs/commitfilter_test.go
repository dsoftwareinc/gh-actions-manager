package runs

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github/githubtest"
)

const (
	commitSHA  = "c0402c9f1d2e3b4a5968778695a4b3c2d1e0f901"
	commitSHA2 = "d1e0f9015968778695a4b3c2c0402c9f1d2e3b4a"
)

func newCommitAPI() *githubtest.Fake {
	fake := newFilterAPI()
	for i := range fake.Runs["owner/repo"] {
		fake.Runs["owner/repo"][i].HeadSHA = commitSHA
	}
	fake.AddCommit("owner/repo", commitSHA[:7], commitSHA, time.Time{})
	fake.PullRequests[15] = commitSHA
	return fake
}

func newCommitView(t *testing.T, fake *githubtest.Fake, filter runsFilter) *testView {
	t.Helper()
	return newTestViewWith(t, fake, runsViewOptions{limit: 50, filter: filter, hasToken: true}, 180, 30)
}

func ofCommit(sha string) runsFilter { return runsFilter{RunFilter: github.RunFilter{Commit: sha}} }

func TestFilterByCommit(t *testing.T) {
	for _, tc := range []struct {
		name, commit string
		calls        int
	}{
		{"short", commitSHA[:7], 1},
		{"full", commitSHA, 0},
		{"upper case", strings.ToUpper(commitSHA[:7]), 1},
		{"full, upper case", strings.ToUpper(commitSHA), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newCommitAPI()
			tv := newCommitView(t, fake, ofCommit(tc.commit))
			tv.send(refreshTickMsg{})
			for _, f := range fake.Filters() {
				if f != (github.RunFilter{Commit: commitSHA}) {
					t.Errorf("filter %+v", f)
				}
			}
			if n := fake.CallCount("Commit"); n != tc.calls || len(tv.runs) != 2 || fake.CallCount("ListRuns") != 2 {
				t.Errorf("%d commits asked for, want %d; %d runs", n, tc.calls, len(tv.runs))
			}
		})
	}

	// Commit also takes a branch.
	fake := newCommitAPI()
	fake.AddCommit("owner/repo", "beef", commitSHA, time.Time{})
	tv := newCommitView(t, fake, ofCommit("beef"))
	const want = "No commit beef in owner/repo, or more than one: type more of it · / to change it"
	if !strings.Contains(words(tv.screen()), want) || fake.CallCount("ListRuns") != 0 {
		t.Errorf("a branch: %d requests for runs\n%s", fake.CallCount("ListRuns"), tv.screen())
	}
	tv = newCommitView(t, newCommitAPI(), ofCommit("1234"))
	if !strings.Contains(words(tv.screen()), "No commit 1234 in owner/repo") {
		t.Errorf("an unknown commit:\n%s", tv.screen())
	}
	fake = newCommitAPI()
	fake.Errs["Commit"] = errors.New("HTTP 500: oops")
	if tv = newCommitView(t, fake, ofCommit("1234")); !strings.Contains(tv.screen(), "HTTP 500: oops") {
		t.Errorf("an error:\n%s", tv.screen())
	}
}

func TestFilterByPullRequest(t *testing.T) {
	fake := newCommitAPI()
	filter := runsFilter{RunFilter: github.RunFilter{Event: "push"}, pr: 15}
	tv := newCommitView(t, fake, filter)
	if got := lastFilter(fake); got != (github.RunFilter{Event: "push", Commit: commitSHA}) {
		t.Errorf("filter %+v", got)
	}
	tv.startedRun, tv.startedStatus = 99, "Started Deploy" // as d does
	tv.send(refreshTickMsg{})
	if want := "Started Deploy: the filter may hide its run"; footer(tv) != want {
		t.Errorf("footer %q, want %q", footer(tv), want)
	}
	tv = newCommitView(t, newCommitAPI(), runsFilter{pr: 99})
	if !strings.Contains(words(tv.screen()), "No pull request #99 in owner/repo · / to change it") {
		t.Errorf("an unknown one:\n%s", tv.screen())
	}
}

func TestFilterFollowsThePullRequest(t *testing.T) {
	fake := newCommitAPI()
	tv := newCommitView(t, fake, runsFilter{pr: 15})
	fake.PullRequests[15] = commitSHA2
	_, refresh := tv.Update(refreshTickMsg{})
	if !strings.Contains(tv.screen(), "pr:#15 (c0402c9)") {
		t.Errorf("before the runs: %s", tv.renderHeader())
	}
	tv.run(refresh)
	if lastFilter(fake).Commit != commitSHA2 || !strings.Contains(tv.screen(), "pr:#15 (d1e0f90)") {
		t.Errorf("filter %+v, header %s", lastFilter(fake), tv.renderHeader())
	}
	fake.Errs["PullRequestHead"] = errors.New("boom")
	tv.send(refreshTickMsg{})
	if len(tv.runs) != 2 || !strings.Contains(tv.screen(), "Can't load the runs: boom") {
		t.Errorf("%d runs:\n%s", len(tv.runs), tv.screen())
	}
}

func TestCommitFilterHeader(t *testing.T) {
	for _, commit := range []string{commitSHA, commitSHA[:7]} {
		tv := newCommitView(t, newCommitAPI(), ofCommit(commit))
		if !strings.Contains(tv.screen(), "commit:c0402c9 ") {
			t.Errorf("%s: %s", commit, tv.renderHeader())
		}
	}
	tv := newTestView(t, newCommitAPI(), 180, 30)
	apply := tv.applyFilter(runsFilter{pr: 15})
	if header := tv.renderHeader(); !strings.Contains(header, "pr:#15") || strings.Contains(header, "(") {
		t.Errorf("before the answer: %s", header)
	}
	tv.run(apply)
	if !strings.Contains(tv.screen(), "pr:#15 (c0402c9)") {
		t.Errorf("after it: %s", tv.renderHeader())
	}
}

func TestCommitFilterDropsStaleRuns(t *testing.T) {
	tv := newCommitView(t, newCommitAPI(), runsFilter{pr: 15})
	_, refresh := tv.Update(refreshTickMsg{})
	apply := tv.applyFilter(ofCommit(commitSHA2))
	tv.run(refresh)
	if tv.runsLoaded || tv.commit != "" {
		t.Errorf("a response for the pull request was shown, with commit %q", tv.commit)
	}
	tv.run(apply)
	if tv.commit != commitSHA2 || !strings.Contains(tv.screen(), "commit:d1e0f90") {
		t.Errorf("commit %q, header %s", tv.commit, tv.renderHeader())
	}
}

func TestHiddenRepositoryResolvesWithItsRuns(t *testing.T) {
	fake := newReposAPI()
	fake.PullRequests[15] = commitSHA
	tr := newTestRepos(t, fake, runsViewOptions{filter: runsFilter{pr: 15}}, 160, 30, "o/a", "o/b", "o/c")
	for range 5 {
		for i := range tr.repos {
			tr.send(repoMsg{repo: i, msg: refreshTickMsg{}})
		}
	}
	if heads, lists := fake.CallCount("PullRequestHead"), fake.CallCount("ListRuns"); heads != lists || lists < 6 {
		t.Errorf("%d pull requests asked for, %d lists of runs", heads, lists)
	}
}

func TestParsePullRequest(t *testing.T) {
	for _, tc := range []struct {
		text string
		want int
	}{{"15", 15}, {"#15", 15}, {" 15 ", 15}, {"", 0}, {" ", 0}} {
		if got, err := parsePullRequest(tc.text); got != tc.want || err != nil {
			t.Errorf("%q: %d, %v; want %d", tc.text, got, err, tc.want)
		}
	}
	for _, text := range []string{"0", "-1", "x", "1.5", "#", "+3", "99999999999999999999"} {
		if got, err := parsePullRequest(text); err == nil {
			t.Errorf("%q: %d, want an error", text, got)
		}
	}
}

func TestCommitAndPullRequestFlags(t *testing.T) {
	for _, tc := range []struct{ commit, pr, want string }{
		{"xyz", "", `--commit must be 4 to 40 hexadecimal digits, got "xyz"`},
		{"abc", "", `--commit must be 4 to 40 hexadecimal digits, got "abc"`},
		{commitSHA + "0", "", `--commit must be 4 to 40 hexadecimal digits, got "` + commitSHA + `0"`},
		{"", "x", `--pr must be a pull request's number, got "x"`},
		{"abcd", "15", "use --commit or --pr, not both"},
	} {
		if _, err := (Options{commit: tc.commit, pr: tc.pr}).runsFilter(); err == nil || err.Error() != tc.want {
			t.Errorf("--commit %q --pr %q: %v, want %s", tc.commit, tc.pr, err, tc.want)
		}
	}
	got, err := (Options{filter: github.RunFilter{Branch: "main"}, commit: " ABCD "}).runsFilter()
	if want := (runsFilter{RunFilter: github.RunFilter{Branch: "main", Commit: "abcd"}}); err != nil || got != want {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
}

func TestFilterWindowCommit(t *testing.T) {
	fake := newCommitAPI()
	tv := newCommitView(t, fake, runsFilter{pr: 15})
	win := func() *filterWindow {
		t.Helper()
		w, ok := tv.window.(*filterWindow)
		if !ok {
			t.Fatalf("the window has closed; filter %+v", tv.filter)
		}
		return w
	}
	calls := fake.CallCount("ListRuns")
	tv.press("/")
	if w := win(); w.pr.value() != "15" || w.commit.value() != "" {
		t.Errorf("commit %q, pull request %q", w.commit.value(), w.pr.value())
	}
	tv.press("enter")
	if tv.window != nil || fake.CallCount("ListRuns") != calls {
		t.Error("an unchanged filter should only close the window")
	}

	tv.press("/")
	tv.run(tv.window.form().focus(slices.Index(tv.window.form().fields, win().commit)))
	tv.typeText("c0")
	tv.press("tab")
	if got := win().commit.value(); got != "c0402c9" {
		t.Errorf("completed to %q", got)
	}
	refused := func(want string) {
		t.Helper()
		if tv.press("enter"); !strings.Contains(words(tv.screen()), want) {
			t.Errorf("the window lacks %q:\n%s", want, tv.screen())
		}
		win()
	}
	refused("Choose a commit or a pull request, not both")
	tv.typeText("z")
	if win().problem != "" {
		t.Errorf("the message stays: %q", win().problem)
	}
	win().pr.setValue("")
	refused("A commit is 4 to 40 hexadecimal digits")
	win().commit.setValue("")
	win().pr.setValue("x")
	refused("A pull request is a number")
	tv.press("ctrl+x", "enter")
	if tv.window != nil || tv.filter.active() {
		t.Errorf("cleared: %+v", tv.filter)
	}
}
