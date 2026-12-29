package runs

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github/githubtest"
)

// alerts records what the user is told.
type alerts struct {
	sent  []tea.Notification
	rings int
}

func (a *alerts) alerter() alerter {
	return alerter{
		send: func(n tea.Notification) tea.Cmd {
			a.sent = append(a.sent, n)
			return nil
		},
		ring: func() tea.Cmd {
			a.rings++
			return nil
		},
	}
}

func (a *alerts) titles() []string {
	var titles []string
	for _, n := range a.sent {
		titles = append(titles, n.Title)
	}
	return titles
}

// newMarkView returns a view that can mark runs, without the ticks that an interval schedules, on run 2.
func newMarkView(t *testing.T, fake *githubtest.Fake, a *alerts) *testView {
	t.Helper()
	tv := newTestViewWith(t, fake, runsViewOptions{limit: 50, alerter: a.alerter()}, 160, 30)
	tv.interval = time.Second
	tv.press("down")
	return tv
}

// setRun changes run 2 of the API, later than before.
func setRun(fake *githubtest.Fake, change func(r *github.WorkflowRun)) {
	runs := slices.Clone(fake.Runs["owner/repo"])
	i := slices.IndexFunc(runs, func(r github.WorkflowRun) bool { return r.ID == 2 })
	change(&runs[i])
	runs[i].UpdatedAt = runs[i].UpdatedAt.Add(time.Minute)
	fake.Runs["owner/repo"] = runs
}

func finish(fake *githubtest.Fake, conclusion string) {
	setRun(fake, func(r *github.WorkflowRun) { r.Status, r.Conclusion = "completed", conclusion })
}

func setStatus(fake *githubtest.Fake, status string) {
	setRun(fake, func(r *github.WorkflowRun) { r.Status, r.Conclusion = status, "" })
}

func TestMark(t *testing.T) {
	const marked = "You'll be told when CI #11 finishes"
	for _, pane := range []string{"1", "2", "3"} {
		tv := newMarkView(t, newTestRunsAPI(), &alerts{})
		tv.press(pane, "m")
		if footer(tv) != marked || !strings.Contains(tv.screen(), "Add a feature ◆") {
			t.Errorf("pane %s: footer %q\n%s", pane, footer(tv), tv.screen())
		}
		tv.press("m")
		if footer(tv) != "CI #11 is no longer marked" || strings.Contains(tv.screen(), "◆") {
			t.Errorf("pane %s, again: footer %q\n%s", pane, footer(tv), tv.screen())
		}
	}
	tv := newMarkView(t, newTestRunsAPI(), &alerts{})
	if tv.press("up", "m"); footer(tv) != "CI #12 has already completed" || len(tv.marks) != 0 {
		t.Errorf("a completed run: footer %q", footer(tv))
	}
	tv.interval = 0
	if tv.press("down", "m"); footer(tv) != "Marking needs automatic refreshes: start without --interval 0" {
		t.Errorf("without refreshes: footer %q", footer(tv))
	}
	fake := newTestRunsAPI()
	fake.Runs["owner/repo"] = nil
	if tv = newMarkView(t, fake, &alerts{}); true {
		tv.press("m")
		if tv.status != "" {
			t.Errorf("without runs: footer %q", footer(tv))
		}
	}

	fake = newTestRunsAPI()
	setRun(fake, func(r *github.WorkflowRun) { r.DisplayTitle = strings.Repeat("long ", 40) })
	tv = newMarkView(t, fake, &alerts{})
	tv.press("m")
	if !strings.Contains(tv.screen(), "… ◆") {
		t.Errorf("a long title:\n%s", tv.screen())
	}
}

func TestMarkHint(t *testing.T) {
	tv := newTestView(t, newTestRunsAPI(), 200, 30)
	if strings.Contains(footer(tv), "m tell me") {
		t.Errorf("a completed run: footer %q", footer(tv))
	}
	if tv.press("down"); !strings.Contains(footer(tv), "tab 1-3 pane · m tell me") {
		t.Errorf("a run in progress: footer %q", footer(tv))
	}
}

func TestNotificationSupport(t *testing.T) {
	const bellOnly = " (this terminal can only ring its bell)"
	tv := newMarkView(t, newTestRunsAPI(), &alerts{})
	tv.press("m")
	tv.send(tea.NotificationSupportMsg{Supported: false})
	if want := "You'll be told when CI #11 finishes" + bellOnly; footer(tv) != want {
		t.Errorf("footer %q, want %q", footer(tv), want)
	}
	tv.press("m", "m") // off, and on again
	if !strings.HasSuffix(footer(tv), bellOnly) {
		t.Errorf("once known: footer %q", footer(tv))
	}
	tv.canNotify = nil
	tv.press("m", "m", "y")
	tv.send(tea.NotificationSupportMsg{Supported: false})
	if strings.Contains(footer(tv), bellOnly) {
		t.Errorf("after another key: footer %q", footer(tv))
	}

	tv.press("m")
	tv.alerter.alwaysRing = true
	yes := true
	tv.canNotify = &yes // so says the terminal that Neovim runs in
	if tv.press("m"); !strings.HasSuffix(footer(tv), "finishes (Neovim can only ring its bell, if belloff lets it)") {
		t.Errorf("in Neovim: footer %q", footer(tv))
	}

	tr := newTestRepos(t, newReposAPI(), runsViewOptions{}, 140, 30, "o/a", "o/b")
	tr.press(">")
	tr.send(tea.NotificationSupportMsg{Supported: true})
	for _, r := range tr.repos {
		if r.view.canNotify == nil || !*r.view.canNotify {
			t.Errorf("%s doesn't know", r.view.repo)
		}
	}
	if !tr.View().ReportFocus || !tv.View().ReportFocus {
		t.Error("the focus of the terminal isn't asked for")
	}
}

func TestMarkedRunEvents(t *testing.T) {
	for conclusion, want := range map[string]string{
		"success": "passed", "failure": "failed", "cancelled": "was cancelled", "timed_out": "timed out",
		"startup_failure": "failed to start", "skipped": "was skipped", "action_required": "needs an action",
		"neutral": "finished: neutral",
	} {
		fake, told := newTestRunsAPI(), &alerts{}
		tv := newMarkView(t, fake, told)
		tv.press("m")
		tv.run(tv.loadRuns())
		if len(told.sent) != 0 {
			t.Fatalf("told %v before anything happened", told.sent)
		}
		finish(fake, conclusion)
		tv.run(tv.loadRuns())
		tv.run(tv.loadRuns())
		n := tea.Notification{Title: "CI #11 " + want, Body: "Add a feature · feature · owner/repo",
			OnlyWhenUnfocused: true}
		if len(told.sent) != 1 || fmt.Sprint(told.sent[0]) != fmt.Sprint(n) || footer(tv) != n.Title {
			t.Errorf("%s: told %+v, footer %q; want %+v", conclusion, told.sent, footer(tv), n)
		}
		if len(tv.marks) != 0 || strings.Contains(tv.screen(), "◆") {
			t.Errorf("%s: the run is still marked", conclusion)
		}
	}

	const waits = "CI #11 waits for approval"
	fake, told := newTestRunsAPI(), &alerts{}
	tv := newMarkView(t, fake, told)
	tv.press("m")
	for i, step := range []struct {
		change func()
		want   []string
	}{
		{func() { setStatus(fake, "waiting") }, []string{waits}},
		{func() { setStatus(fake, "waiting") }, nil},
		{func() { setStatus(fake, "in_progress") }, nil},
		{func() { setStatus(fake, "waiting") }, []string{waits}},
		{func() { // completed, and re-run at once
			setRun(fake, func(r *github.WorkflowRun) { r.Status, r.RunAttempt = "in_progress", 2 })
		}, nil},
		{func() { finish(fake, "success") }, []string{"CI #11 passed"}},
	} {
		told.sent = nil
		step.change()
		tv.run(tv.loadRuns())
		if !slices.Equal(told.titles(), step.want) {
			t.Errorf("step %d: told %v, want %v", i, told.titles(), step.want)
		}
	}

	fake, told = newTestRunsAPI(), &alerts{}
	setStatus(fake, "waiting")
	tv = newMarkView(t, fake, told)
	tv.press("m")
	tv.run(tv.loadRuns())
	if len(told.sent) != 0 {
		t.Errorf("marked while it waits: told %v", told.titles())
	}
}

func TestOneNotificationPerEvent(t *testing.T) {
	fake, told := newTestRunsAPI(), &alerts{}
	tv := newMarkView(t, fake, told)
	tv.press("m")
	old := fake.Runs["owner/repo"][1]
	setStatus(fake, "waiting")
	waiting := fake.Runs["owner/repo"][1]
	for _, run := range []github.WorkflowRun{waiting, old, waiting} { // the answers cross
		tv.send(markedRunMsg{id: 2, run: run})
	}
	finish(fake, "failure")
	refresh := tv.loadRuns()
	for range 2 {
		tv.send(markedRunMsg{id: 2, run: fake.Runs["owner/repo"][1]})
	}
	tv.run(refresh)
	if want := []string{"CI #11 waits for approval", "CI #11 failed"}; !slices.Equal(told.titles(), want) {
		t.Errorf("told %v, want %v", told.titles(), want)
	}
}

func TestSeveralMarkedRunsFinish(t *testing.T) {
	fake, told := newTestRunsAPI(), &alerts{}
	third := testRuns()[1]
	third.ID, third.RunNumber = 3, 10
	fake.Runs["owner/repo"] = append(testRuns(), third)
	tv := newMarkView(t, fake, told)
	tv.press("m", "down", "m")
	finish(fake, "failure")
	fake.Runs["owner/repo"][2].Status, fake.Runs["owner/repo"][2].Conclusion = "completed", "success"
	tv.run(tv.loadRuns())
	if len(told.sent) != 2 || footer(tv) != "CI #10 passed, CI #11 failed" {
		t.Errorf("told %v, footer %q", told.titles(), footer(tv))
	}
}

func TestMarkedRunsFinishInTurn(t *testing.T) {
	tv := newMarkView(t, newTestRunsAPI(), &alerts{})
	finished := func(id int64, conclusion string) {
		run := testRuns()[1]
		run.ID, run.RunNumber = id, int(id)+100
		tv.marks[id] = &mark{run: run}
		run.Status, run.Conclusion = "completed", conclusion
		tv.send(markedRunMsg{id: id, run: run})
	}
	finished(3, "failure")
	finished(4, "success")
	if want := "CI #104 passed, CI #103 failed"; footer(tv) != want {
		t.Errorf("footer %q, want %q", footer(tv), want)
	}
	tv.press("down")
	finished(5, "success")
	if want := "CI #105 passed"; footer(tv) != want {
		t.Errorf("after a key: footer %q, want %q", footer(tv), want)
	}
}

func TestMarkedRunsOfHiddenRepositories(t *testing.T) {
	fake := newReposAPI()
	fake.Runs["o/a"], fake.Runs["o/b"] = testRuns(), testRuns()
	told := &alerts{}
	tr := newTestRepos(t, fake, runsViewOptions{alerter: told.alerter()}, 160, 30, "o/a", "o/b", "o/c")
	finished := func(repo int, conclusion string) {
		run := testRuns()[1]
		tr.repos[repo].view.marks[2] = &mark{run: run}
		run.Status, run.Conclusion = "completed", conclusion
		tr.send(repoMsg{repo: repo, msg: markedRunMsg{id: 2, run: run}})
	}
	tr.press("<") // o/c
	finished(0, "failure")
	finished(1, "success")
	if want := "CI #11 passed in o/b, CI #11 failed in o/a"; strings.TrimSpace(tr.footer()) != want {
		t.Errorf("footer %q, want %q", tr.footer(), want)
	}
	if r := tr.repos[0].view.runs[1]; r.Conclusion != "failure" {
		t.Errorf("the run is still %s in the list", r.Status)
	}
	tr.press("<") // o/b
	finished(1, "success")
	tr.press("<") // o/a, where nothing was told since
	tr.send(repoMsg{repo: 1, msg: tea.WindowSizeMsg{Width: 160, Height: 30}})
	if strings.Contains(tr.footer(), "CI #11 passed") {
		t.Errorf("an old message came back: footer %q", tr.footer())
	}
}

func TestMarkedRunLoadedLate(t *testing.T) { // after a refresh that knows more
	tv := newMarkView(t, newTestRunsAPI(), &alerts{})
	old := tv.runs[1]
	tv.marks[2] = &mark{run: old}
	tv.runs = slices.Clone(tv.runs)
	tv.runs[1].Status, tv.runs[1].UpdatedAt = "waiting", old.UpdatedAt.Add(time.Minute)
	tv.send(markedRunMsg{id: 2, run: old})
	if tv.runs[1].Status != "waiting" {
		t.Errorf("the list went back to %+v", tv.runs[1])
	}
}

func TestMarkedRunOffTheList(t *testing.T) {
	fake, told := newTestRunsAPI(), &alerts{}
	tv := newMarkView(t, fake, told)
	tv.press("m")
	tv.run(tv.loadRuns())
	if n := fake.CallCount("GetRun"); n != 0 {
		t.Errorf("%d requests for a run in the list", n)
	}
	fake.OtherRuns[2] = fake.Runs["owner/repo"][1]
	fake.Runs["owner/repo"] = fake.Runs["owner/repo"][:1]
	tv.run(tv.applyFilter(runsFilter{RunFilter: github.RunFilter{Branch: "main"}}))
	tv.run(tv.loadRuns())
	if n := fake.CallCount("GetRun"); n != 2 || len(tv.marks) != 1 {
		t.Errorf("%d requests in 2 refreshes, %d marks", n, len(tv.marks))
	}
	done := fake.OtherRuns[2]
	done.Status, done.Conclusion = "completed", "success"
	done.UpdatedAt = done.UpdatedAt.Add(time.Minute)
	fake.OtherRuns[2] = done
	fake.Errs["GetRun"] = errors.New("boom")
	tv.run(tv.loadRuns())
	if len(told.sent) != 0 || len(tv.marks) != 1 {
		t.Errorf("after an error: told %v, %d marks", told.titles(), len(tv.marks))
	}
	delete(fake.Errs, "GetRun")
	fake.Errs["ListRuns"] = errors.New("boom") // such as a filter's pull request that doesn't exist
	tv.run(tv.loadRuns())
	if !slices.Equal(told.titles(), []string{"CI #11 passed"}) || len(tv.marks) != 0 {
		t.Errorf("told %v, %d marks", told.titles(), len(tv.marks))
	}

	fake = newTestRunsAPI()
	tv = newMarkView(t, fake, told)
	tv.press("m")
	fake.Runs["owner/repo"] = fake.Runs["owner/repo"][:1]
	tv.run(tv.loadRuns())
	if footer(tv) != "CI #11 no longer exists" || len(tv.marks) != 0 {
		t.Errorf("deleted: footer %q, %d marks", footer(tv), len(tv.marks))
	}
}

func TestMarkedRunAmongOlderOnes(t *testing.T) { // that a refresh joins without asking for them
	fake, told := manyRunsAPI(250), &alerts{}
	tv := newTestViewWith(t, fake, runsViewOptions{limit: 50, alerter: told.alerter()}, 140, 30)
	tv.press("G")
	old := tv.runs[90]
	old.Status = "queued"
	tv.marks[old.ID] = &mark{run: old} // it completed since, and was seen by then
	tv.run(tv.loadRuns())
	if fake.CallCount("GetRun") != 1 || len(told.sent) != 1 {
		t.Errorf("%d requests, told %v", fake.CallCount("GetRun"), told.titles())
	}
}

func TestMarkedRunOfAHiddenRepository(t *testing.T) {
	fake, told := newReposAPI(), &alerts{}
	fake.Runs["o/a"], fake.Runs["o/b"] = testRuns(), testRuns()
	tr := newTestRepos(t, fake, runsViewOptions{alerter: told.alerter()}, 140, 30, "o/a", "o/b")
	hidden := tr.repos[0].view
	hidden.interval = time.Second
	tr.press("down", "m", ">")
	hidden.interval = 0 // so that a refresh doesn't schedule the next one
	tick := func() { tr.send(repoMsg{repo: 0, msg: refreshTickMsg{}}) }
	lists := fake.CallCount("ListRuns")
	for range 3 {
		tick()
	}
	if gets, n := fake.CallCount("GetRun"), fake.CallCount("ListRuns")-lists; gets != 3 || n != 0 {
		t.Errorf("3 intervals: %d requests for the run, %d for the list", gets, n)
	}
	tick()
	if gets, n := fake.CallCount("GetRun"), fake.CallCount("ListRuns")-lists; gets != 3 || n != 1 {
		t.Errorf("4 intervals: %d requests for the run, %d for the list", gets, n)
	}
	runs := testRuns()
	runs[1].Status, runs[1].Conclusion = "completed", "failure"
	fake.Runs["o/a"] = runs
	tick()
	if !slices.Equal(told.titles(), []string{"CI #11 failed"}) ||
		!strings.Contains(tr.footer(), "CI #11 failed in o/a") {
		t.Errorf("told %v, footer %q", told.titles(), tr.footer())
	}
	tr.press("<")
	if strings.Contains(tr.footer(), "CI #11 failed") {
		t.Errorf("told twice: footer %q", tr.footer())
	}
}

func TestBell(t *testing.T) {
	yes, no := true, false
	for _, tc := range []struct {
		name        string
		canNotify   *bool
		alwaysRing  bool
		sent, rings int
	}{
		{"not known", nil, false, 1, 0}, {"supported", &yes, false, 1, 0}, {"not supported", &no, false, 0, 1},
		{"in Neovim", &yes, true, 1, 1}, {"in Neovim, not supported", &no, true, 0, 1},
	} {
		fake, told := newTestRunsAPI(), &alerts{}
		tv := newMarkView(t, fake, told)
		tv.canNotify, tv.alerter.alwaysRing = tc.canNotify, tc.alwaysRing
		tv.press("m")
		finish(fake, "success")
		tv.run(tv.loadRuns())
		if len(told.sent) != tc.sent || told.rings != tc.rings {
			t.Errorf("%s: %d notifications and %d rings, want %d and %d", tc.name, len(told.sent), told.rings, tc.sent,
				tc.rings)
		}
	}
}

func TestQuitWithMarks(t *testing.T) {
	tv := newMarkView(t, newTestRunsAPI(), &alerts{})
	if tv.press("m", "q"); !tv.quit {
		t.Error("q should quit at once")
	}
}
