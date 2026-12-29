package runs

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github/githubtest"
)

// openFeed goes from the panes to the list of all the repositories.
func (tr *testRepos) openFeed() {
	tr.t.Helper()
	tr.press("r", "g", "enter")
	if !tr.feedShown {
		tr.t.Fatalf("the list of all the repositories didn't open:\n%s", tr.screen())
	}
}

// feedLines are the lines of the list, without its border and the empty ones.
func (tr *testRepos) listed() []string {
	tr.t.Helper()
	var lines []string
	for _, line := range strings.Split(tr.screen(), "\n")[2:] {
		if strings.HasPrefix(line, "╰") {
			break
		}
		if line = strings.TrimSpace(strings.Trim(line, "│")); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func newFeed(t *testing.T, fake *githubtest.Fake, opts runsViewOptions, repos ...string) *testRepos {
	t.Helper()
	if repos == nil {
		repos = []string{"o/a", "o/b", "o/c"}
	}
	tr := newTestRepos(t, fake, opts, 140, 30, repos...)
	tr.openFeed()
	return tr
}

func TestFeedInThePicker(t *testing.T) {
	tr := newTestRepos(t, newReposAPI(), runsViewOptions{}, 140, 30, "o/a", "o/b", "o/shop")
	tr.press("r")
	if rows := tr.rows(); len(rows) != 4 || rows[0] != "   All repositories  2 failed" || rows[1] != "▌✗ o/a" {
		t.Errorf("list %q", rows)
	}
	for typed, want := range map[string]bool{"all": true, "repos": true, "shop": false} {
		tr.press("/")
		tr.typeText(typed)
		if got := strings.Contains(strings.Join(tr.rows(), "\n"), "All repositories"); got != want {
			t.Errorf("%q: list %q", typed, tr.rows())
		}
		tr.press("esc")
	}
	tr.press("/")
	tr.typeText("all")
	tr.press("enter")
	if !tr.feedShown || !strings.Contains(tr.View().WindowTitle, "All repositories") {
		t.Fatalf("screen:\n%s", tr.screen())
	}
	tr.press("r")
	if rows := tr.rows(); rows[0] != "▌  All repositories  2 failed" {
		t.Errorf("the list should open on it: %q", rows)
	}
	tr.press("esc")
	if !tr.feedShown || tr.picker != nil {
		t.Error("esc should only close the list")
	}

	fake := newReposAPI()
	fake.Runs["o/a"] = nil
	tr = newTestRepos(t, fake, runsViewOptions{}, 140, 30, "o/a", "o/c")
	if tr.press("r"); tr.rows()[0] != "   All repositories" {
		t.Errorf("without failures: %q", tr.rows()[0])
	}
}

func TestFeedPickerSearchPrefersARepository(t *testing.T) {
	tr := newTestRepos(t, newReposAPI(), runsViewOptions{}, 140, 30, "o/a", "o/reports", "o/calls")
	for typed, want := range map[string]string{"repo": "o/reports", "all": "All repositories  1 failed"} {
		tr.press("r", "/")
		tr.typeText(typed)
		if got := tr.selected(); !strings.HasPrefix(strings.TrimSpace(got), want[:5]) {
			t.Errorf("%q selects %q, want %q", typed, got, want)
		}
		tr.press("ctrl+c")
	}
}

func TestFeedRuns(t *testing.T) {
	fake := newReposAPI()
	tr := newFeed(t, fake, runsViewOptions{})
	want := []string{
		"▌✗ Fix the flaky test", "▌  o/a · CI #12 · main · push · octocat · 5m ago · 11s",
		"✗ Fix the flaky test", "o/b · CI #12 · main · push · octocat · 5m ago · 11s",
		"● Add a feature", "o/a · CI #11 · feature · pull_request · 1m ago · in progress",
		"● Only in b", "o/b · CI #11 · feature · pull_request · 1m ago · in progress",
		"From the latest 50 runs of each of 3 repositories",
	}
	if got := tr.listed(); !slices.Equal(got, want) {
		t.Errorf("list %q, want %q", got, want)
	}
	if !strings.HasPrefix(tr.header(), " All repositories ▾ · 2 failed · 2 running  ") {
		t.Errorf("header %q", tr.header())
	}

	runs := testRuns()
	runs[1].Status, runs[1].DisplayTitle = "waiting", "Deploy"
	fake.Runs["o/c"] = runs
	tr = newFeed(t, fake, runsViewOptions{})
	if got := tr.listed(); got[0] != "▌○ Deploy" || !strings.HasPrefix(got[2], "✗") ||
		!strings.Contains(tr.header(), "3 failed · 2 running · 1 waiting") {
		t.Errorf("list %q, header %q", got, tr.header())
	}
}

func TestFeedBottomLines(t *testing.T) {
	last := func(tr *testRepos) string { return strings.Join(tr.listed(), "\n") }
	fake := newReposAPI()
	for limit, want := range map[int]string{20: "latest 20 runs", 200: "latest 100 runs"} {
		if got := last(newFeed(t, fake, runsViewOptions{limit: limit})); !strings.Contains(got, want) {
			t.Errorf("--limit %d: %q lacks %q", limit, got, want)
		}
	}
	tr := newFeed(t, fake, runsViewOptions{}, "o/a", "o/b", "o/gone")
	if got := last(tr); !strings.Contains(got, "o/gone: Repository o/gone not found") {
		t.Errorf("one that failed: %q", got)
	}
	for i, want := range []string{"3 repositories, 1 is filtered", "3 repositories, 2 are filtered"} {
		tr.repos[i].view.filter.Branch = "main"
		if got := last(tr); !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}

	tr = &testRepos{reposView: newReposView(fake, []clone{{"a", "o/a"}, {"b", "o/b"}, {"c", "o/c"}},
		runsViewOptions{limit: 50}), t: t}
	tr.send(tea.WindowSizeMsg{Width: 140, Height: 30})
	tr.openFeed()
	if got := last(tr); got != "Loading 3 repositories…" {
		t.Errorf("before any has loaded: %q", got)
	}
	tr.send(repoMsg{repo: 0, msg: tr.repos[0].view.loadRuns()()})
	if got := last(tr); !strings.Contains(got, "Loading 2 more repositories…") {
		t.Errorf("once one has: %q", got)
	}
}

func TestFeedEmpty(t *testing.T) {
	const nothing = "Nothing failed, runs or waits"
	fake := newReposAPI()
	fake.Runs["o/a"], fake.Runs["o/b"] = nil, nil
	if tr := newFeed(t, fake, runsViewOptions{}); tr.listed()[0] != nothing {
		t.Errorf("list %q", tr.listed())
	}
	if tr := newFeed(t, fake, runsViewOptions{}, "o/a", "o/gone"); strings.Contains(tr.screen(), nothing) {
		t.Errorf("one failed to load:\n%s", tr.screen())
	}
	tr := newFeed(t, fake, runsViewOptions{})
	tr.repos[1].view.runsLoaded = false
	if strings.Contains(tr.screen(), nothing) {
		t.Errorf("one still loads:\n%s", tr.screen())
	}
}

func (tr *testRepos) tick() {
	for i := range tr.repos {
		tr.send(repoMsg{repo: i, msg: refreshTickMsg{}})
	}
}

func TestFeedRefresh(t *testing.T) {
	fake := newReposAPI()
	tr := newFeed(t, fake, runsViewOptions{})
	lists, jobs := fake.CallCount("ListRuns"), fake.CallCount("ListJobs")
	for range hiddenRefresh {
		tr.tick()
	}
	if n := fake.CallCount("ListRuns") - lists; n != 3 || fake.CallCount("ListJobs") != jobs {
		t.Errorf("%d requests for runs, %d for jobs", n, fake.CallCount("ListJobs")-jobs)
	}

	tr.press("down", "down") // the one in progress of o/a
	runs := testRuns()
	runs = append([]github.WorkflowRun{runs[0]}, runs...)
	runs[0].ID, runs[0].HeadBranch, runs[0].RunStartedAt = 9, "other", at("10:04:59")
	refresh := func(runs []github.WorkflowRun) {
		fake.Runs["o/a"] = runs
		for range hiddenRefresh {
			tr.tick()
		}
	}
	refresh(runs)
	if row, _ := tr.selectedFeedRow(); tr.feed.index != 3 || row.run.ID != 2 || row.repo != 0 {
		t.Errorf("a run before it: place %d, run %d of repository %d", tr.feed.index, row.run.ID, row.repo)
	}
	refresh(append(slices.Clone(runs[:2]), testRuns()[0])[:2]) // it has gone
	if row, _ := tr.selectedFeedRow(); tr.feed.index != 3 || row.repo != 1 {
		t.Errorf("without it: place %d, run %d of repository %d", tr.feed.index, row.run.ID, row.repo)
	}
	fake.Runs["o/b"] = nil
	refresh(nil)
	if _, ok := tr.selectedFeedRow(); ok || !strings.Contains(tr.screen(), "Nothing failed, runs or waits") {
		t.Errorf("without any run:\n%s", tr.screen())
	}
	refresh(testRuns())
	if row, _ := tr.selectedFeedRow(); row.run.ID != 1 {
		t.Errorf("run %d selected", row.run.ID)
	}
}

func TestFeedLayout(t *testing.T) {
	fake := newReposAPI()
	var repos []string
	for i := range 12 {
		repo := fmt.Sprintf("o/repository-%02d", i)
		repos = append(repos, repo)
		if i%2 == 0 {
			fake.Runs[repo] = testRuns()
		}
	}
	for _, size := range [][2]int{{140, 30}, {80, 24}, {40, 10}, {140, 3}, {140, 5}, {30, 7}} {
		tr := newTestRepos(t, fake, runsViewOptions{}, 140, 30, repos...)
		tr.openFeed()
		tr.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		tr.screen()
		if size[1] < 7 {
			continue
		}
		for range 13 {
			if !strings.Contains(tr.screen(), "▌") {
				t.Errorf("%v: run %d is out of sight:\n%s", size, tr.feed.index, tr.screen())
			}
			tr.press("down")
		}
	}
}

func TestFeedOpensTheRun(t *testing.T) {
	fake := newReposAPI()
	tr := newFeed(t, fake, runsViewOptions{})
	jobs := fake.CallCount("ListJobs")
	for range 3 {
		tr.press("down")
	}
	if fake.CallCount("ListJobs") != jobs {
		t.Error("moving in the list loads jobs")
	}
	tr.press("enter")
	if tr.feedShown || tr.shown != 1 || tr.view().jobsRunID != 2 || tr.view().focus != paneRuns ||
		fake.CallCount("ListJobs") != jobs+1 || !strings.Contains(tr.screen(), "▌● Only in b") {
		t.Errorf("list %v, repository %d, jobs of %d:\n%s", tr.feedShown, tr.shown, tr.view().jobsRunID, tr.screen())
	}
	tr.press("r", "g", "enter")
	if row, _ := tr.selectedFeedRow(); row.repo != 1 || row.run.ID != 2 {
		t.Errorf("back on run %d of repository %d", row.run.ID, row.repo)
	}

	tr.press("g", "down", "enter") // the repository shown before
	if tr.feedShown || tr.shown != 1 || tr.view().jobsRunID != 1 {
		t.Errorf("list %v, repository %d, jobs of %d", tr.feedShown, tr.shown, tr.view().jobsRunID)
	}
	tr.openFeed()
	tr.click(10, 2) // the first run, not selected
	if row, _ := tr.selectedFeedRow(); !tr.feedShown || row.repo != 0 {
		t.Errorf("a click: list %v, repository %d", tr.feedShown, row.repo)
	}
	tr.click(10, 3)
	if tr.feedShown || tr.shown != 0 || tr.view().jobsRunID != 1 {
		t.Errorf("a click on the run selected: list %v, repository %d", tr.feedShown, tr.shown)
	}

	tr.press("down")
	tr.openFeed()
	tr.repos[0].view.runs = tr.repos[0].view.runs[1:]
	if tr.repos[0].view.selectRun(1); tr.repos[0].view.runList.index != 0 {
		t.Error("a run that has gone should lead to the first")
	}
}

func TestFeedOpensTheLatestAttempt(t *testing.T) {
	fake := newAttemptsAPI()
	fake.Runs["owner/repo"][0].Conclusion = "failure"
	fake.Runs["o/b"] = nil
	tr := newTestRepos(t, fake, runsViewOptions{}, 160, 30, "owner/repo", "o/b")
	tr.press("{")
	if view := tr.repos[0].view; view.attempt != 2 {
		t.Fatalf("attempt %d", view.attempt)
	}
	tr.openFeed()
	tr.press("g", "enter")
	if view := tr.repos[0].view; tr.feedShown || view.jobsRunID != 1 || view.attempt != 0 || len(view.jobs) != 2 {
		t.Errorf("list %v, attempt %d of run %d, %d jobs", tr.feedShown, view.attempt, view.jobsRunID, len(view.jobs))
	}
}

func TestFeedKeys(t *testing.T) {
	fake := newReposAPI()
	fake.Runs["o/a"] = manyRuns(40)
	for i := range fake.Runs["o/a"] {
		fake.Runs["o/a"][i].HeadBranch = fmt.Sprint(i) // so that all of them are listed
	}
	tr := newFeed(t, fake, runsViewOptions{})
	rows := len(tr.feedRows())
	for _, tc := range []struct {
		key  string
		want int
	}{{"down", 1}, {"j", 2}, {"up", 1}, {"k", 0}, {"up", 0}, {"pgdown", 12}, {"pgup", 0}, {"G", rows - 1},
		{"down", rows - 1}, {"g", 0}} {
		if tr.press(tc.key); tr.feed.index != tc.want {
			t.Errorf("%s: run %d, want %d", tc.key, tr.feed.index, tc.want)
		}
	}
	tr.send(tea.MouseWheelMsg{X: 5, Y: 5, Button: tea.MouseWheelDown})
	if tr.feed.index != 1 {
		t.Errorf("the wheel: run %d", tr.feed.index)
	}
	for _, key := range []string{"a", "d", "v", "1", "/", "x", "F", "z", "s", "ctrl+r"} {
		before := tr.screen()
		if tr.press(key); tr.screen() != before || !tr.feedShown {
			t.Errorf("%s changes the list:\n%s", key, tr.screen())
		}
	}
	tr.press("y")
	if !strings.Contains(tr.footer(), "Copied https://github.com/owner/repo/actions/runs/1 to the clipboard") {
		t.Errorf("footer %q", tr.footer())
	}
	const hints = " ↑↓ select · enter open · r repo · R refresh · "
	if tr.press("down"); !strings.HasPrefix(tr.footer(), hints) || !strings.Contains(tr.footer(), " · y copy URL · ") {
		t.Errorf("footer %q", tr.footer())
	}
	tr.press("?")
	if !strings.Contains(tr.screen(), "Keys") || !strings.Contains(tr.screen(), "refresh every repository now") {
		t.Errorf("the keys:\n%s", tr.screen())
	}
	if tr.press("?"); strings.Contains(tr.screen(), "refresh every repository now") {
		t.Error("? should close the keys")
	}
	tr.click(5, 0)
	if tr.picker == nil {
		t.Error("a click on the title should open the list of the repositories")
	}
	tr.press("esc", "<")
	if tr.feedShown || tr.shown != 2 {
		t.Errorf("< shows repository %d", tr.shown)
	}
	tr.openFeed()
	if tr.press(">"); tr.feedShown || tr.shown != 0 {
		t.Errorf("> shows repository %d", tr.shown)
	}
	tr.openFeed()
	if tr.press("q"); !tr.quit {
		t.Error("q should quit")
	}
}

func TestFeedQuitAsks(t *testing.T) {
	fake := newArtifactsAPI(t)
	fake.Runs["o/a"], fake.Runs["o/b"] = testRuns(), testRuns()
	tr := newTestRepos(t, fake, runsViewOptions{downloadDir: t.TempDir(), hasToken: true}, 140, 40, "o/a", "o/b")
	tr.press("4")
	_, _ = tr.Update(keyMsg("enter"))
	tr.openFeed()
	tr.press("q")
	if tr.quit || !strings.Contains(tr.footer(), "app-linux is still downloading") {
		t.Errorf("quit %v, footer %q", tr.quit, tr.footer())
	}
	if tr.press("down", "q", "q"); !tr.quit {
		t.Error("q twice should quit")
	}
}

func TestFeedRefreshAll(t *testing.T) {
	fake := newReposAPI()
	tr := newFeed(t, fake, runsViewOptions{})
	tr.repos[1].view.runsLoading = true
	lists := fake.CallCount("ListRuns")
	tr.press("R")
	if n := fake.CallCount("ListRuns") - lists; n != 2 {
		t.Errorf("%d requests, want one per repository that isn't loading", n)
	}
}

func TestFeedKeepsTheViews(t *testing.T) {
	fake := newReposAPI()
	tr := newTestRepos(t, fake, runsViewOptions{}, 140, 30, "o/a", "o/b")
	tr.run(wrapCmd(0, tr.view().applyFilter(runsFilter{RunFilter: github.RunFilter{Branch: "main"}})))
	tr.press("down", "2", "z")
	before := tr.screen()
	tr.openFeed()
	tr.press("r", "down", "enter")
	if tr.feedShown || tr.shown != 0 || tr.screen() != before {
		t.Errorf("before:\n%s\nback:\n%s", before, tr.screen())
	}
}

func TestFeedMark(t *testing.T) {
	fake, told := newReposAPI(), &alerts{}
	tr := newTestRepos(t, fake, runsViewOptions{alerter: told.alerter()}, 140, 30, "o/a", "o/b")
	tr.openFeed()
	tr.press("G") // in progress, of o/b
	view := tr.repos[1].view
	view.interval = time.Second
	tr.press("m")
	if view.marks[2] == nil || !strings.HasPrefix(tr.footer(), " You'll be told when CI #11 finishes") ||
		!strings.Contains(tr.screen(), "Only in b ◆") {
		t.Errorf("%d marks:\n%s", len(view.marks), tr.screen())
	}
	tr.send(tea.NotificationSupportMsg{Supported: false})
	if !strings.HasSuffix(tr.footer(), "(this terminal can only ring its bell)") {
		t.Errorf("footer %q", tr.footer())
	}
	view.interval = 0
	runs := slices.Clone(fake.Runs["o/b"])
	runs[0].Status, runs[0].Conclusion = "completed", "success"
	fake.Runs["o/b"] = runs
	tr.tick()
	if told.rings != 1 || tr.footer() != " CI #11 passed in o/b" {
		t.Errorf("%d rings, footer %q", told.rings, tr.footer())
	}
}
