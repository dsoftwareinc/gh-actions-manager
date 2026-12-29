package runs

import (
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

// A run's jobs load a page at a time, as a run can have hundreds: the first pages when the run is selected, and
// the next as the selection nears the end of those loaded.

// jobsPage gets a page of the jobs of a run, or of one of its attempts, and how many there are.
type jobsPage func(page int) ([]github.Job, int, error)

// fetchJobs gets the jobs of a run's first pages, and of the pages after them while untilFailure is set and none of
// the jobs failed. It stops once it has the run's jobs, or at an empty page, as GitHub's count can be off. last is the
// last page that had jobs, and total the number of jobs of the run, never less than those fetched.
func fetchJobs(list jobsPage, pages int, untilFailure bool) (jobs []github.Job, last, total int, err error) {
	for page := 1; page <= pages || untilFailure && !slices.ContainsFunc(jobs, jobFailed); page++ {
		more, n, err := list(page)
		if err != nil {
			return nil, 0, 0, err
		}
		if len(more) == 0 {
			return jobs, last, len(jobs), nil
		}
		jobs, last, total = appendJobs(jobs, more), page, n
		if len(jobs) >= total {
			break
		}
	}
	return jobs, last, max(total, len(jobs)), nil
}

func jobFailed(j github.Job) bool { return failed(j.Conclusion) }

// appendJobs adds to known the jobs of more it doesn't have: the jobs can shift from a page to the next between two
// requests.
func appendJobs(known, more []github.Job) []github.Job {
	ids := make(map[int64]bool, len(known))
	for _, j := range known {
		ids[j.ID] = true
	}
	jobs := slices.Clip(known)
	for _, j := range more {
		if !ids[j.ID] {
			ids[j.ID] = true
			jobs = append(jobs, j)
		}
	}
	return jobs
}

// loadMoreJobs asks for the next page of the jobs of the run shown, once the selection is within a screenful of the
// last row loaded.
func (v *runsView) loadMoreJobs() tea.Cmd {
	if v.jobList.index < len(v.rows)-max(1, v.innerHeight(paneJobs)) {
		return nil
	}
	return v.nextJobsPage()
}

// nextJobsPage asks for the next page of the jobs of the run shown, unless all have loaded or a request for them is on
// its way.
func (v *runsView) nextJobsPage() tea.Cmd {
	if !v.jobsLoaded || v.jobsLoading || v.moreJobs || len(v.jobs) >= v.jobsTotal {
		return nil
	}
	v.moreJobs = true
	v.clampJobs()
	key, page := v.shownKey(), v.jobsPages+1
	list := v.listJobs(key)
	return func() tea.Msg {
		jobs, total, err := list(page)
		return jobsMsg{runID: key.run, attempt: key.attempt, from: page, to: page, jobs: printableJobs(jobs),
			total: total, err: err}
	}
}

// moreJobsLoaded adds a page of jobs to those of the run shown. A page that doesn't follow the last one loaded, or
// arrives while a reload is on its way, is dropped: the jobs it would add are those of an older list.
func (v *runsView) moreJobsLoaded(msg jobsMsg) tea.Cmd {
	key := jobsKey{msg.runID, msg.attempt}
	if key != v.shownKey() {
		return nil
	}
	v.moreJobs = false
	switch {
	case v.jobsLoading || msg.from != v.jobsPages+1:
		v.clampJobs()
		return nil
	case msg.err != nil:
		v.status = "Can't load more jobs: " + firstLine(msg.err.Error())
		if v.failures != nil {
			v.failures.pagesFailed = true
		}
		v.clampJobs()
		return nil
	}
	selectedJob, selectedStep := v.selectedJobAndStep()
	v.jobs = appendJobs(v.jobs, msg.jobs)
	v.jobsTotal = len(v.jobs) // an empty page: GitHub counted more than it has
	if len(msg.jobs) > 0 {
		v.jobsPages, v.jobsTotal = msg.to, max(msg.total, len(v.jobs))
	}
	snapshot := v.jobsCache[key]
	snapshot.jobs, snapshot.total, snapshot.pages = v.jobs, v.jobsTotal, v.jobsPages
	v.jobsCache[key] = snapshot
	v.expandAwaited()
	v.buildRows()
	if !v.selectAwaited() {
		v.selectJob(selectedJob, selectedStep)
	}
	return v.jobSelectionChanged()
}

// jobsCount counts the jobs of the run for the jobs pane's title, "100/500 Jobs": those loaded out of the run's,
// until all are.
func (v *runsView) jobsCount() string {
	if !v.jobsLoaded || v.jobsTotal == 0 {
		return ""
	}
	return countOf(len(v.jobs), v.jobsTotal, "Job")
}

// countOf counts what is loaded out of all there is, "100/500 Jobs", until all is: "500 Jobs".
func countOf(loaded, total int, noun string) string {
	switch {
	case loaded < total:
		return fmt.Sprintf("%d/%d %ss", loaded, total, noun)
	case total == 1:
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", total, noun)
}
