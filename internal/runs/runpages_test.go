package runs

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github/githubtest"
)

// manyRuns returns n runs, newest first: their IDs go down to 1001.
func manyRuns(n int) []github.WorkflowRun {
	runs := make([]github.WorkflowRun, n)
	for i := range runs {
		runs[i] = testRuns()[0]
		runs[i].ID, runs[i].RunNumber = int64(1000+n-i), n-i
	}
	return runs
}

func manyRunsAPI(n int) *githubtest.Fake {
	fake := newTestRunsAPI()
	fake.Runs["owner/repo"] = manyRuns(n)
	return fake
}

func runIDs(runs []github.WorkflowRun) []int64 {
	ids := make([]int64, len(runs))
	for i, r := range runs {
		ids[i] = r.ID
	}
	return ids
}

// wantRuns fails unless the runs shown are the newest n of the API's.
func wantRuns(t *testing.T, tv *testView, fake *githubtest.Fake, n int) {
	t.Helper()
	if got, want := runIDs(tv.runs), runIDs(fake.Runs["owner/repo"][:n]); !slices.Equal(got, want) {
		t.Fatalf("%d runs %v, want the newest %d", len(got), got, n)
	}
}

func TestJoinRuns(t *testing.T) {
	list := func(status string, ids ...int64) (runs []github.WorkflowRun) {
		for _, id := range ids {
			runs = append(runs, github.WorkflowRun{ID: id, Status: status})
		}
		return runs
	}
	for _, tc := range []struct {
		name                string
		newest, known, want []int64
		joined              bool
	}{
		{"overlap", []int64{9, 8, 7}, []int64{8, 7, 6, 5}, []int64{9, 8, 7, 6, 5}, true},
		{"gap", []int64{9, 8}, []int64{7, 6}, []int64{9, 8}, false},
		{"a run new to the list", []int64{9, 8, 7}, []int64{8, 6, 5}, []int64{9, 8, 7, 6, 5}, true},
		{"a run deleted", []int64{9, 7}, []int64{8, 7, 6}, []int64{9, 7, 6}, true},
		{"nothing known", []int64{9, 8}, nil, []int64{9, 8}, true},
	} {
		newest := list("new", tc.newest...)
		runs, joined := joinRuns(newest, list("known", tc.known...))
		if !slices.Equal(runIDs(runs), tc.want) || joined != tc.joined {
			t.Errorf("%s: %v, %v; want %v, %v", tc.name, runIDs(runs), joined, tc.want, tc.joined)
		}
		if !slices.Equal(runs[:len(newest)], newest) {
			t.Errorf("%s: the newest runs should be as they are now", tc.name)
		}
	}
}

func TestFetchOlderRuns(t *testing.T) {
	all := manyRuns(250)
	for _, tc := range []struct {
		name  string
		runs  []github.WorkflowRun // of the API
		known []github.WorkflowRun
		pages []int
		older []github.WorkflowRun
		end   bool
	}{
		{"a small limit", all, all[:30], []int{1}, all[30:100], false},
		{"runs started since", all, all[120:170], []int{1, 2}, all[170:200], false},
		{"the last page", all, all[:200], []int{3}, all[200:], true},
		{"an empty page", all[:200], all[:200], []int{3}, nil, true},
		{"too many started since", manyRuns(500), manyRuns(500)[400:450], []int{1, 2, 3}, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newTestRunsAPI()
			fake.Runs["owner/repo"] = tc.runs
			older, _, end, err := fetchOlderRuns(fake, "owner/repo", github.RunFilter{}, tc.known)
			if err != nil || end != tc.end || !slices.Equal(runIDs(older), runIDs(tc.older)) {
				t.Errorf("%v, end %v, %v; want %v, end %v", runIDs(older), end, err, runIDs(tc.older), tc.end)
			}
			if pages := fake.RunPages(); !slices.Equal(pages, tc.pages) {
				t.Errorf("pages %v, want %v", pages, tc.pages)
			}
		})
	}
}

func TestRunsViewLoadsOlderRuns(t *testing.T) {
	for name, move := range map[string]func(tv *testView){
		"down":   func(tv *testView) { tv.press("down") },
		"G":      func(tv *testView) { tv.press("G") },
		"pgdown": func(tv *testView) { tv.press("pgdown") },
		"wheel":  func(tv *testView) { tv.wheel(5, 3, tea.MouseWheelDown) },
		"click": func(tv *testView) {
			tv.click(5, 2)
			tv.click(5, 1+2*(tv.innerHeight(paneRuns)/2)) // the last run in sight
			tv.press("down")
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := manyRunsAPI(250)
			tv := newTestView(t, fake, 140, 30)
			seen := []int{len(tv.runs)}
			for range 80 {
				atEnd := tv.runList.index+tv.innerHeight(paneRuns)/2 >= len(tv.runs)
				if n := len(tv.runs); n != seen[len(seen)-1] {
					seen = append(seen, n)
					tv.runList.index = n - 15 // skip most of the way
				} else if atEnd && n < 250 {
					t.Fatalf("at %d of %d runs, no more were loaded", tv.runList.index, n)
				}
				move(tv)
			}
			if want := []int{50, 100, 200, 250}; !slices.Equal(seen, want) {
				t.Errorf("runs loaded: %v, want %v", seen, want)
			}
			wantRuns(t, tv, fake, 250)
			if fake.CallCount("ListRuns") != 1 || fake.CallCount("ListRunsPage") != 3 {
				t.Errorf("pages %v", fake.RunPages())
			}
		})
	}
	fake := manyRunsAPI(250)
	tv := newTestView(t, fake, 140, 30)
	tv.press("down", "down", "2", "down", "G")
	if n := fake.CallCount("ListRunsPage"); n != 0 {
		t.Errorf("%d pages asked for far from the end", n)
	}
}

func TestRunsCount(t *testing.T) {
	for _, tc := range []struct {
		n    int
		want string
	}{{250, "[1] 50/250 Runs ─"}, {50, "[1] 50 Runs ─"}, {1, "[1] 1 Run ─"}, {0, "[1] Runs ─"}} {
		if screen := newTestView(t, manyRunsAPI(tc.n), 140, 30).screen(); !strings.Contains(screen, tc.want) {
			t.Errorf("the title lacks %q:\n%s", tc.want, screen)
		}
	}
	tv := newTestView(t, manyRunsAPI(3), 140, 30)
	tv.applyFilter(runsFilter{pr: 1})
	if !strings.Contains(tv.screen(), "[1] Runs ─") {
		t.Errorf("before they load:\n%s", tv.screen())
	}
}

func TestRunsViewShowsOlderRunsLoading(t *testing.T) {
	for _, height := range []int{24, 25, 26, 27, 30, 40} {
		tv := newTestView(t, manyRunsAPI(250), 140, height)
		_, load := tv.Update(keyMsg("G"))
		wantInOrder(t, tv.screen(), "▌  CI #201", "Loading more runs…")
		tv.run(load)
		screen := tv.screen()
		if strings.Contains(screen, "Loading more runs…") || !strings.Contains(screen, "CI #201") {
			t.Errorf("height %d, once loaded:\n%s", height, screen)
		}
	}
	fake := manyRunsAPI(250)
	tv := newTestView(t, fake, 140, 30)
	fake.Errs["ListRunsPage"] = errors.New("boom")
	tv.press("G")
	if footer(tv) != "Can't load more runs: boom" || strings.Contains(tv.screen(), "Loading more runs") {
		t.Errorf("after an error:\n%s", tv.screen())
	}
	delete(fake.Errs, "ListRunsPage")
	tv.press("down")
	wantRuns(t, tv, fake, 100)
}

func TestFilteredRunsEnd(t *testing.T) {
	const atMost = "GitHub lists only the first 1,000 runs of a filter"
	fake := manyRunsAPI(1000)
	fake.RunsTotal["owner/repo"] = 2500
	tv := newTestViewWith(t, fake, runsViewOptions{limit: 950, filter: runsFilter{
		RunFilter: github.RunFilter{Branch: "main"}}}, 140, 30)
	tv.press("G", "G")
	calls := fake.CallCount("ListRunsPage")
	tv.press("G", "down", "up", "down")
	if screen := tv.screen(); !strings.Contains(screen, atMost) || !strings.Contains(screen, "[1] 1000/2500 Runs") {
		t.Errorf("screen:\n%s", screen)
	}
	if n := fake.CallCount("ListRunsPage"); n != calls {
		t.Errorf("%d more pages asked for at the end", n-calls)
	}

	// A workflow alone has no such limit, and GitHub's count can be off.
	fake = manyRunsAPI(1000)
	fake.RunsTotal["owner/repo"] = 1010
	tv = newTestViewWith(t, fake, runsViewOptions{limit: 950, filter: runsFilter{
		RunFilter: github.RunFilter{Workflow: "ci.yml"}}}, 140, 30)
	tv.press("G", "G", "G")
	if screen := tv.screen(); strings.Contains(screen, atMost) || !strings.Contains(screen, "[1] 1000 Runs") {
		t.Errorf("screen:\n%s", screen)
	}
	calls = fake.CallCount("ListRunsPage")
	tv.send(refreshTickMsg{})
	if !strings.Contains(tv.screen(), "[1] 1000 Runs") || fake.CallCount("ListRunsPage") != calls {
		t.Errorf("after a refresh:\n%s", tv.screen())
	}
}

func TestOlderRunsAndTheFilter(t *testing.T) {
	fake := manyRunsAPI(250)
	tv := newTestView(t, fake, 140, 30)
	_, older := tv.Update(keyMsg("G"))
	apply := tv.applyFilter(runsFilter{RunFilter: github.RunFilter{Branch: "main"}})
	tv.run(older)
	if len(tv.runs) != 0 {
		t.Errorf("%d runs of the older filter", len(tv.runs))
	}
	tv.run(apply)
	wantRuns(t, tv, fake, 50)
}

func TestOlderRunsAndRefreshes(t *testing.T) {
	fake := manyRunsAPI(250)
	tv := newTestView(t, fake, 140, 30)
	_, older := tv.Update(keyMsg("G"))
	tv.send(refreshTickMsg{})
	tv.press("R")
	if n := fake.CallCount("ListRuns"); n != 1 {
		t.Errorf("%d refreshes while a page loads", n-1)
	}
	tv.run(older)
	wantRuns(t, tv, fake, 100)
	_, refresh := tv.Update(refreshTickMsg{})
	tv.press("G")
	if n := fake.CallCount("ListRunsPage"); n != 1 {
		t.Errorf("%d pages asked for while the runs load", n-1)
	}
	tv.run(refresh) // and then the page the selection needs
	wantRuns(t, tv, fake, 200)
}

func TestHiddenRepositoriesLoadNoOlderRuns(t *testing.T) {
	fake := newReposAPI()
	fake.Runs["o/a"], fake.Runs["o/b"] = manyRuns(250), manyRuns(250)
	tr := newTestRepos(t, fake, runsViewOptions{limit: 5}, 140, 30, "o/a", "o/b")
	if n := len(tr.repos[1].view.runs); n != 5 {
		t.Errorf("a hidden repository loaded %d runs", n)
	}
	_, older := tr.Update(keyMsg("G"))
	tr.press(">")
	tr.run(older)
	hidden := tr.repos[0].view
	if hidden.olderLoading {
		t.Error("a hidden repository still waits for older runs")
	}
	for range hiddenRefresh {
		tr.send(repoMsg{repo: 0, msg: refreshTickMsg{}})
	}
	if hidden.runsErr != nil || len(hidden.runs) < 100 {
		t.Errorf("%d runs once refreshed", len(hidden.runs))
	}
}

// startRuns adds n runs to the API's, newer than all others.
func startRuns(fake *githubtest.Fake, n int) {
	known := fake.Runs["owner/repo"]
	started := manyRuns(len(known) + n)[:n]
	fake.Runs["owner/repo"] = append(started, known...)
}

func loadedView(t *testing.T, fake *githubtest.Fake, limit, loaded int) *testView {
	t.Helper()
	tv := newTestViewWith(t, fake, runsViewOptions{limit: limit, hasToken: true}, 140, 30)
	for len(tv.runs) < loaded {
		tv.press("G")
	}
	wantRuns(t, tv, fake, loaded)
	return tv
}

func TestRefreshKeepsOlderRuns(t *testing.T) {
	fake := manyRunsAPI(250)
	tv := loadedView(t, fake, 50, 200)
	tv.press("up")
	selected, _ := tv.selectedRun()
	lists, pages := fake.CallCount("ListRuns"), fake.CallCount("ListRunsPage")
	tv.send(refreshTickMsg{})
	wantRuns(t, tv, fake, 200)
	startRuns(fake, 3)
	tv.send(refreshTickMsg{})
	wantRuns(t, tv, fake, 203)
	if run, _ := tv.selectedRun(); run.ID != selected.ID {
		t.Errorf("run %d selected, want %d", run.ID, selected.ID)
	}
	if limits := fake.Limits()[lists:]; !slices.Equal(limits, []int{50, 50}) || fake.CallCount("ListRunsPage") != pages {
		t.Errorf("limits %v, pages %v", limits, fake.RunPages())
	}
	startRuns(fake, 1)
	tv.startedRun = fake.Runs["owner/repo"][0].ID // as d does
	tv.send(refreshTickMsg{})
	if tv.runList.index != 0 || len(tv.runs) != 204 {
		t.Errorf("run %d of %d selected, want the one started", tv.runList.index, len(tv.runs))
	}
}

func TestRefreshReachesTheRunsKnown(t *testing.T) {
	fake := manyRunsAPI(250)
	tv := loadedView(t, fake, 50, 100)
	startRuns(fake, 180)
	tv.send(refreshTickMsg{})
	wantRuns(t, tv, fake, 280)

	startRuns(fake, 500)
	tv.send(refreshTickMsg{})
	wantRuns(t, tv, fake, 300)
	if tv.runList.index != 0 || !strings.Contains(tv.screen(), "300/930 Runs") {
		t.Errorf("run %d selected:\n%s", tv.runList.index, tv.screen())
	}
}

func TestRefreshReachesUnfinishedRuns(t *testing.T) {
	fake := manyRunsAPI(250)
	fake.Runs["owner/repo"][140].Status, fake.Runs["owner/repo"][140].Conclusion = "in_progress", ""
	tv := loadedView(t, fake, 50, 200)
	calls := len(fake.RunPages())
	runs := slices.Clone(fake.Runs["owner/repo"])
	runs[140].Status, runs[140].Conclusion = "completed", "success"
	fake.Runs["owner/repo"] = runs
	tv.send(refreshTickMsg{})
	wantRuns(t, tv, fake, 200)
	if r := tv.runs[140]; r.Conclusion != "success" || !slices.Equal(fake.RunPages()[calls:], []int{1, 2}) {
		t.Errorf("run %+v, pages %v", r, fake.RunPages())
	}
	calls = len(fake.RunPages())
	tv.send(refreshTickMsg{})
	if n := len(fake.RunPages()); n != calls {
		t.Errorf("%d pages read, though every run has completed", n-calls)
	}
}

func TestRefreshStopsPastTheRunsKnown(t *testing.T) {
	fake := manyRunsAPI(5000)
	fake.Runs["owner/repo"][199].Status = "waiting"
	tv := loadedView(t, fake, 50, 200)
	calls := len(fake.RunPages())
	fake.Runs["owner/repo"] = slices.Delete(slices.Clone(fake.Runs["owner/repo"]), 199, 200)
	tv.send(refreshTickMsg{})
	wantRuns(t, tv, fake, 199)
	if pages := fake.RunPages()[calls:]; !slices.Equal(pages, []int{1, 2}) {
		t.Errorf("%d pages read, up to %d", len(pages), slices.Max(pages))
	}
	if tv.runsEnd || tv.runsTotal != 4999 {
		t.Errorf("end %v, %d runs", tv.runsEnd, tv.runsTotal)
	}
}

func TestRefreshWithAStatus(t *testing.T) {
	fake := manyRunsAPI(250)
	filter := runsFilter{RunFilter: github.RunFilter{Status: "in_progress"}}
	tv := newTestViewWith(t, fake, runsViewOptions{limit: 50, filter: filter}, 140, 30)
	tv.press("G")
	wantRuns(t, tv, fake, 100)
	runs := slices.Clone(fake.Runs["owner/repo"])
	fake.Runs["owner/repo"] = slices.Delete(slices.Delete(runs, 90, 91), 2, 3)
	tv.press("g")
	tv.send(refreshTickMsg{})
	wantRuns(t, tv, fake, 100)
	if limits := fake.Limits(); limits[len(limits)-1] != 100 {
		t.Errorf("limits %v", limits)
	}
}

func TestReposRefreshWithAStatus(t *testing.T) {
	fake := newReposAPI()
	fake.Runs["o/a"] = manyRuns(250)
	filter := runsFilter{RunFilter: github.RunFilter{Status: "in_progress"}}
	tr := newTestRepos(t, fake, runsViewOptions{limit: 50, filter: filter}, 140, 30, "o/a", "o/b")
	tr.press("G", "G")
	view := tr.view()
	tr.press(">")
	fake.Runs["o/a"] = fake.Runs["o/a"][20:]
	calls := len(fake.Limits())
	for range hiddenRefresh {
		tr.send(repoMsg{repo: 0, msg: refreshTickMsg{}})
	}
	if limits := fake.Limits()[calls:]; !slices.Equal(limits, []int{100}) ||
		!slices.Equal(runIDs(view.runs), runIDs(fake.Runs["o/a"][:100])) {
		t.Errorf("hidden: limits %v, %d runs", limits, len(view.runs))
	}
	tr.press("<")
	if limits := fake.Limits(); limits[calls+1] != 200 || len(view.runs) != 200 {
		t.Errorf("shown again: limits %v, %d runs", limits, len(view.runs))
	}
}

func TestRefreshOfAnotherCommitStartsAgain(t *testing.T) {
	fake := manyRunsAPI(250)
	fake.PullRequests[15] = commitSHA
	tv := newTestViewWith(t, fake, runsViewOptions{limit: 50, filter: runsFilter{pr: 15}}, 140, 30)
	tv.press("G", "g")
	wantRuns(t, tv, fake, 100)
	if got := lastFilter(fake); got.Commit != commitSHA {
		t.Errorf("older runs asked for with %+v", got)
	}
	fake.PullRequests[15] = commitSHA2
	tv.send(refreshTickMsg{})
	wantRuns(t, tv, fake, 50)
}
