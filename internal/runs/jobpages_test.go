package runs

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github/githubtest"
)

// pagedJobs is a github.API whose ListJobs serves pages, and records the pages asked for.
type pagedJobs struct {
	github.API
	pages [][]github.Job
	total int
	err   map[int]error // page -> its error
	asked []int
}

func (p *pagedJobs) ListJobs(_ string, _ int64, page int) ([]github.Job, int, error) {
	p.asked = append(p.asked, page)
	if err := p.err[page]; err != nil {
		return nil, 0, err
	}
	if page > len(p.pages) {
		return nil, p.total, nil
	}
	return p.pages[page-1], p.total, nil
}

func jobIDs(jobs []github.Job) []int64 {
	ids := make([]int64, len(jobs))
	for i, j := range jobs {
		ids[i] = j.ID
	}
	return ids
}

func TestAppendJobs(t *testing.T) {
	got := appendJobs([]github.Job{{ID: 1}, {ID: 2}}, []github.Job{{ID: 2}, {ID: 3}})
	if ids := jobIDs(got); !slices.Equal(ids, []int64{1, 2, 3}) {
		t.Errorf("IDs = %v, want [1 2 3]", ids)
	}
}

func TestFetchJobs(t *testing.T) {
	ok := func(id int64) github.Job { return github.Job{ID: id, Status: "completed", Conclusion: "success"} }
	bad := github.Job{ID: 3, Status: "completed", Conclusion: "failure"}
	three := [][]github.Job{{ok(1), ok(2)}, {ok(3), ok(4)}, {ok(5), ok(6)}}
	tests := []struct {
		name         string
		pages        [][]github.Job
		total        int
		fetch        int
		untilFailure bool
		err          map[int]error
		want         []int64
		last         int
		wantTotal    int
		asked        []int
	}{
		{name: "first page", pages: three, total: 6, fetch: 1,
			want: []int64{1, 2}, last: 1, wantTotal: 6, asked: []int{1}},
		{name: "two pages", pages: three, total: 6, fetch: 2,
			want: []int64{1, 2, 3, 4}, last: 2, wantTotal: 6, asked: []int{1, 2}},
		{name: "until the failure", pages: [][]github.Job{{ok(1), ok(2)}, {bad, ok(4)}, {ok(5), ok(6)}}, total: 6,
			fetch: 1, untilFailure: true, want: []int64{1, 2, 3, 4}, last: 2, wantTotal: 6, asked: []int{1, 2}},
		{name: "no failure: all", pages: three, total: 6, fetch: 1, untilFailure: true,
			want: []int64{1, 2, 3, 4, 5, 6}, last: 3, wantTotal: 6, asked: []int{1, 2, 3}},
		{name: "total too high", pages: three, total: 8, fetch: 5,
			want: []int64{1, 2, 3, 4, 5, 6}, last: 3, wantTotal: 6, asked: []int{1, 2, 3, 4}},
		{name: "repeated job", pages: [][]github.Job{{ok(1), ok(2)}, {ok(2), ok(3)}}, total: 4, fetch: 2,
			want: []int64{1, 2, 3}, last: 2, wantTotal: 4, asked: []int{1, 2}},
		{name: "error", pages: three, total: 6, fetch: 2, err: map[int]error{2: errors.New("boom")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api := &pagedJobs{pages: tt.pages, total: tt.total, err: tt.err}
			jobs, last, total, err := fetchJobs(func(page int) ([]github.Job, int, error) {
				return api.ListJobs("owner/repo", 1, page)
			}, tt.fetch, tt.untilFailure)
			if tt.err != nil {
				if err == nil {
					t.Error("want an error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if ids := jobIDs(jobs); !slices.Equal(ids, tt.want) || last != tt.last || total != tt.wantTotal {
				t.Errorf("got IDs %v, last page %d, total %d; want %v, %d, %d", ids, last, total, tt.want, tt.last,
					tt.wantTotal)
			}
			if !slices.Equal(api.asked, tt.asked) {
				t.Errorf("asked for pages %v, want %v", api.asked, tt.asked)
			}
		})
	}
}

// manyJobs returns n completed, successful jobs of a run, named "job 01" to "job n", with IDs runID*1000+i.
func manyJobs(runID int64, n int) []github.Job {
	jobs := make([]github.Job, n)
	for i := range jobs {
		jobs[i] = github.Job{ID: runID*1000 + int64(i+1), RunID: runID, Name: fmt.Sprintf("job %02d", i+1),
			Status: "completed", Conclusion: "success", StartedAt: at("10:00:00"), CompletedAt: at("10:00:10")}
	}
	return jobs
}

// manyJobsAPI is a fake with two runs, newest first: run 3 (CI #13, with conclusion, in progress if it is "") with n
// jobs, and run 4 (CI #14, successful) with 2. Its pages hold 10 jobs.
func manyJobsAPI(n int, conclusion string) *githubtest.Fake {
	api := githubtest.NewFake()
	api.JobsPerPage = 10
	status := "completed"
	if conclusion == "" {
		status = "in_progress"
	}
	api.Runs["owner/repo"] = []github.WorkflowRun{
		{ID: 3, Name: "CI", DisplayTitle: "Many jobs", RunNumber: 13, Status: status, Conclusion: conclusion,
			RunStartedAt: at("10:00:00"), UpdatedAt: at("10:01:00")},
		{ID: 4, Name: "CI", DisplayTitle: "Few jobs", RunNumber: 14, Status: "completed", Conclusion: "success",
			RunStartedAt: at("09:00:00"), UpdatedAt: at("09:01:00")},
	}
	api.Jobs[3] = manyJobs(3, n)
	api.Jobs[4] = manyJobs(4, 2)
	return api
}

func TestRunsViewLoadsTheFirstPageOfJobs(t *testing.T) {
	api := manyJobsAPI(25, "success")
	tv := newTestView(t, api, 140, 20) // the jobs pane shows 7 rows
	if len(tv.jobs) != 10 || api.CallCount("ListJobs") != 1 {
		t.Errorf("%d jobs loaded in %d requests, want 10 in 1", len(tv.jobs), api.CallCount("ListJobs"))
	}
	if screen := tv.screen(); !strings.Contains(screen, "[2] 10/25 Jobs · CI #13") {
		t.Errorf("the title should count the jobs loaded and the run's:\n%s", screen)
	}
	tv.press("down")
	if screen := tv.screen(); !strings.Contains(screen, "[2] 2 Jobs · CI #14") {
		t.Errorf("the title should count the run's jobs, all loaded:\n%s", screen)
	}
}

func TestRunsViewLooksForTheFailedJob(t *testing.T) {
	api := manyJobsAPI(35, "failure")
	api.Jobs[3][11].Conclusion = "failure" // job 12, on the second page
	tv := newTestView(t, api, 140, 20)
	if len(tv.jobs) != 20 || api.CallCount("ListJobs") != 2 || tv.selectedJobName() != "job 12" {
		t.Errorf("%d jobs loaded in %d requests, %q selected; want 20 in 2, job 12", len(tv.jobs),
			api.CallCount("ListJobs"), tv.selectedJobName())
	}
	if screen := tv.screen(); !strings.Contains(screen, "[2] 20/35 Jobs · CI #13") {
		t.Errorf("the title should count the jobs loaded:\n%s", screen)
	}

	// A failed run none of whose jobs failed loads them all.
	api = manyJobsAPI(25, "failure")
	tv = newTestView(t, api, 140, 20)
	if len(tv.jobs) != 25 || api.CallCount("ListJobs") != 3 {
		t.Errorf("%d jobs loaded in %d requests, want 25 in 3", len(tv.jobs), api.CallCount("ListJobs"))
	}
	if screen := tv.screen(); !strings.Contains(screen, "[2] 25 Jobs · CI #13") {
		t.Errorf("the title should count the run's jobs:\n%s", screen)
	}
}

func TestJobsCount(t *testing.T) {
	tests := []struct {
		loaded      bool
		jobs, total int
		want        string
	}{
		{false, 0, 0, ""},
		{true, 0, 0, ""},
		{true, 100, 500, "100/500 Jobs"},
		{true, 500, 500, "500 Jobs"},
		{true, 1, 1, "1 Job"},
	}
	for _, tt := range tests {
		v := &runsView{jobsLoaded: tt.loaded, jobs: make([]github.Job, tt.jobs), jobsTotal: tt.total}
		if got := v.jobsCount(); got != tt.want {
			t.Errorf("%d of %d jobs (loaded %v): %q, want %q", tt.jobs, tt.total, tt.loaded, got, tt.want)
		}
	}
}

func TestRunsViewLoadsMoreJobsNearTheEnd(t *testing.T) {
	api := manyJobsAPI(25, "success")
	tv := newTestView(t, api, 140, 20) // 7 rows show
	tv.press("2", "down", "down")
	if n := api.CallCount("ListJobs"); n != 1 {
		t.Errorf("%d requests, want 1: row 3 of 10 is more than a screenful from the end", n)
	}
	tv.press("down")
	if len(tv.jobs) != 20 || tv.selectedJobName() != "job 04" || !strings.Contains(tv.screen(), "[2] 20/25 Jobs") {
		t.Errorf("a screenful from the end: %d jobs, %q selected; want 20, job 04:\n%s", len(tv.jobs),
			tv.selectedJobName(), tv.screen())
	}
	tv.press("G")
	if len(tv.jobs) != 25 || tv.selectedJobName() != "job 20" || !strings.Contains(tv.screen(), "[2] 25 Jobs · CI #13") {
		t.Errorf("at the end: %d jobs, %q selected; want 25, job 20:\n%s", len(tv.jobs), tv.selectedJobName(),
			tv.screen())
	}
	tv.press("G")
	if n := api.CallCount("ListJobs"); n != 3 {
		t.Errorf("%d requests, want 3: nothing more to load", n)
	}

	// The wheel moves the selection, and loads the same way.
	api = manyJobsAPI(25, "success")
	tv = newTestView(t, api, 140, 20)
	for range 3 {
		tv.wheel(5, 12, tea.MouseWheelDown) // over the jobs pane
	}
	if len(tv.jobs) != 20 {
		t.Errorf("after 3 turns of the wheel: %d jobs, want 20", len(tv.jobs))
	}

	// A page that fails to load is asked for again at the next move.
	api = manyJobsAPI(25, "success")
	tv = newTestView(t, api, 140, 20)
	api.Errs["ListJobs"] = errors.New("boom")
	tv.press("2", "G")
	if screen := tv.screen(); !strings.Contains(screen, "Can't load more jobs: boom") || len(tv.jobs) != 10 ||
		tv.moreJobs {
		t.Errorf("after an error: %d jobs, loading %v:\n%s", len(tv.jobs), tv.moreJobs, screen)
	}
	delete(api.Errs, "ListJobs")
	tv.press("up")
	if len(tv.jobs) != 20 {
		t.Errorf("after the next move: %d jobs, want 20", len(tv.jobs))
	}
}

func TestRunsViewShowsMoreJobsLoading(t *testing.T) {
	tv := newTestView(t, manyJobsAPI(25, "success"), 140, 20)
	tv.press("2")
	_, cmd := tv.Update(keyMsg("G")) // asked for, not answered yet
	if screen := tv.screen(); !strings.Contains(screen, "Loading more jobs…") || !strings.Contains(screen, "job 10") {
		t.Errorf("the last job and the row saying more load should show:\n%s", screen)
	}
	tv.run(cmd)
	if screen := tv.screen(); strings.Contains(screen, "Loading more jobs…") || len(tv.jobs) != 20 {
		t.Errorf("once loaded: %d jobs:\n%s", len(tv.jobs), screen)
	}
}

func TestRunsViewRefreshesTheLoadedPagesOfJobs(t *testing.T) {
	api := manyJobsAPI(25, "") // running
	tv := newTestView(t, api, 140, 20)
	tv.press("2", "G")
	calls := api.CallCount("ListJobs")
	api.Jobs[3] = manyJobs(3, 30)
	tv.send(refreshTickMsg{})
	if n := api.CallCount("ListJobs") - calls; n != 2 || len(tv.jobs) != 20 || tv.selectedJobName() != "job 10" {
		t.Errorf("refreshed in %d requests: %d jobs, %q selected; want 2, 20, job 10", n, len(tv.jobs),
			tv.selectedJobName())
	}
	if screen := tv.screen(); !strings.Contains(screen, "[2] 20/30 Jobs") {
		t.Errorf("the count should follow the run's:\n%s", screen)
	}
}

func lastJobName(tv *testView) string {
	if len(tv.jobs) == 0 {
		return ""
	}
	return tv.jobs[len(tv.jobs)-1].Name
}

func TestRunsViewDropsStalePagesOfJobs(t *testing.T) {
	tv := newTestView(t, manyJobsAPI(25, "success"), 140, 20)
	tv.press("2")
	_, cmd := tv.Update(keyMsg("G"))
	tv.press("1", "down") // run 4
	tv.run(cmd)           // run 3's second page arrives
	if tv.jobsRunID != 4 || len(tv.jobs) != 2 {
		t.Errorf("jobs of run %d: %d, want run 4's 2", tv.jobsRunID, len(tv.jobs))
	}
	tv.press("up")
	if got := lastJobName(tv); len(tv.jobs) != 10 || got != "job 10" {
		t.Errorf("back to run 3: %d jobs up to %q, want 10 up to job 10: the page was neither shown nor cached",
			len(tv.jobs), got)
	}

	page2 := manyJobs(3, 25)[10:20]
	tv.jobsLoading = true // a reload is on its way
	tv.send(jobsMsg{runID: 3, from: 2, to: 2, jobs: page2, total: 25})
	if got := lastJobName(tv); len(tv.jobs) != 10 || got != "job 10" {
		t.Errorf("a page during a reload: %d jobs up to %q, want 10 up to job 10", len(tv.jobs), got)
	}
	tv.jobsLoading = false
	tv.send(jobsMsg{runID: 3, from: 3, to: 3, jobs: page2, total: 25}) // doesn't follow page 1
	if got := lastJobName(tv); len(tv.jobs) != 10 || got != "job 10" {
		t.Errorf("a page after a missing one: %d jobs up to %q, want 10 up to job 10", len(tv.jobs), got)
	}

	// A refresh doesn't reload the jobs while a page loads.
	tv.press("2")
	tv.Update(keyMsg("G"))
	tv.Update(keyMsg("R"))
	if tv.jobsLoading {
		t.Error("a refresh shouldn't reload the jobs while a page loads")
	}
}
