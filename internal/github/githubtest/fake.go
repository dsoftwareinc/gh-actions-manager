// Package githubtest provides Fake, an in-memory github.API for tests.
package githubtest

import (
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

// Fake is an in-memory github.API. Missing releases, commits and files are reported as github.ErrNotFound.
type Fake struct {
	mu       sync.Mutex
	releases map[string]github.Release    // repo -> latest release
	commits  map[string]github.Commit     // repo@ref -> commit
	files    map[string]map[string]string // repo -> path -> content
	// PullRequests are the SHAs of their latest commits, by number.
	PullRequests map[int]string

	Runs    map[string][]github.WorkflowRun // repo -> runs, newest first
	Jobs    map[int64][]github.Job          // run ID -> jobs
	Logs    map[int64]string                // job ID -> raw log
	filters []github.RunFilter              // the filter of each ListRuns and ListRunsPage call
	limits  []int                           // and its limit
	pages   []int                           // the page of each ListRunsPage call
	Err     error                           // returned by every call when set
	Errs    map[string]error                // method name -> error returned by its calls
	calls   map[string]int                  // method name -> number of calls
	Puts    []FilePut

	OtherRuns map[int64]github.WorkflowRun // what GetRun also finds, by ID
	// RunsTotal is the number of runs GitHub says a repository has, if it isn't that of its Runs.
	RunsTotal map[string]int

	// JobsPerPage is the number of jobs a ListJobs page holds, 0 for 100, as GitHub's.
	JobsPerPage int

	Deployments map[int64][]github.PendingDeployment // run ID -> what it waits for
	Reviews     []Review
	Workflows   map[string][]github.Workflow // repo -> workflows
	Artifacts   map[int64][]github.Artifact  // run ID -> artifacts
	Zips        map[int64]string             // artifact ID -> its zip

	DefaultBranches map[string]string   // repo -> default branch
	Environments    map[string][]string // repo -> environments
	Dispatches      []Dispatch
	DispatchedRun   int64 // the run ID DispatchWorkflow returns

	FilesTruncated bool // what ListFiles says

	AttemptJobs map[Attempt][]github.Job // the jobs of the earlier attempts of the runs

	Reruns  []Rerun
	Cancels []Cancel
}

// Attempt is an attempt of a run, from 1.
type Attempt struct {
	RunID  int64
	Number int
}

// Rerun is a RerunRun, RerunFailedJobs or RerunJob call. RunID is 0 for a job's, and JobID for the others.
type Rerun struct {
	RunID, JobID      int64
	FailedOnly, Debug bool
}

// Cancel is a CancelRun or ForceCancelRun call.
type Cancel struct {
	RunID int64
	Force bool
}

// Dispatch is a DispatchWorkflow call.
type Dispatch struct {
	WorkflowID int64
	Ref        string
	Inputs     map[string]string
}

// Review is a ReviewDeployments call.
type Review struct {
	RunID int64
	github.DeploymentReview
}

type FilePut struct {
	Repo, Path, Message, Content, SHA string
}

func NewFake() *Fake {
	return &Fake{
		releases: map[string]github.Release{},
		commits:  map[string]github.Commit{},
		files:    map[string]map[string]string{},
		Runs:     map[string][]github.WorkflowRun{},
		Jobs:     map[int64][]github.Job{},
		Logs:     map[int64]string{},
		Errs:     map[string]error{},
		calls:    map[string]int{},

		Deployments: map[int64][]github.PendingDeployment{},
		Workflows:   map[string][]github.Workflow{},
		Artifacts:   map[int64][]github.Artifact{},
		Zips:        map[int64]string{},

		PullRequests: map[int]string{},
		RunsTotal:    map[string]int{},
		OtherRuns:    map[int64]github.WorkflowRun{},

		AttemptJobs: map[Attempt][]github.Job{},

		DefaultBranches: map[string]string{},
		Environments:    map[string][]string{},
	}
}

func (f *Fake) AddRelease(repo, tag string, published time.Time) {
	f.releases[repo] = github.Release{Tag: tag, Published: published}
}

func (f *Fake) AddCommit(repo, ref, sha string, date time.Time) {
	f.commits[repo+"@"+ref] = github.Commit{SHA: sha, Date: date}
}

func (f *Fake) AddFile(repo, path, content string) {
	if f.files[repo] == nil {
		f.files[repo] = map[string]string{}
	}
	f.files[repo][path] = content
}

func (f *Fake) record(method string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[method]++
	if err := f.Errs[method]; err != nil {
		return err
	}
	return f.Err
}

func (f *Fake) CallCount(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[method]
}

func (f *Fake) CheckRepo(repo string) error {
	if err := f.record("CheckRepo"); err != nil {
		return err
	}
	if _, ok := f.files[repo]; !ok {
		return fmt.Errorf("repo %s: %w", repo, github.ErrNotFound)
	}
	return nil
}

func (f *Fake) LatestRelease(repo string) (github.Release, error) {
	if err := f.record("LatestRelease"); err != nil {
		return github.Release{}, err
	}
	rel, ok := f.releases[repo]
	if !ok {
		return github.Release{}, fmt.Errorf("release of %s: %w", repo, github.ErrNotFound)
	}
	return rel, nil
}

func (f *Fake) Commit(repo, ref string) (github.Commit, error) {
	if err := f.record("Commit"); err != nil {
		return github.Commit{}, err
	}
	c, ok := f.commits[repo+"@"+ref]
	if !ok {
		return github.Commit{}, fmt.Errorf("commit %s of %s: %w", ref, repo, github.ErrNotFound)
	}
	return c, nil
}

func (f *Fake) PullRequestHead(repo string, number int) (string, error) {
	if err := f.record("PullRequestHead"); err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	sha, ok := f.PullRequests[number]
	if !ok {
		return "", fmt.Errorf("pull request %d of %s: %w", number, repo, github.ErrNotFound)
	}
	return sha, nil
}

func (f *Fake) ListDir(repo, dir string) ([]string, error) {
	if err := f.record("ListDir"); err != nil {
		return nil, err
	}
	files, ok := f.files[repo]
	if !ok {
		return nil, fmt.Errorf("repo %s: %w", repo, github.ErrNotFound)
	}
	var paths []string
	for p := range files {
		if filepath.ToSlash(filepath.Dir(p)) == dir {
			paths = append(paths, p)
		}
	}
	return paths, nil
}

// ListFiles returns the files added with AddFile, whatever the ref.
func (f *Fake) ListFiles(repo, ref string) ([]string, bool, error) {
	if err := f.record("ListFiles"); err != nil {
		return nil, false, err
	}
	return slices.Sorted(maps.Keys(f.files[repo])), f.FilesTruncated, nil
}

func (f *Fake) GetFile(repo, path string) ([]byte, string, error) {
	if err := f.record("GetFile"); err != nil {
		return nil, "", err
	}
	content, ok := f.files[repo][path]
	if !ok {
		return nil, "", fmt.Errorf("file %s of %s: %w", path, repo, github.ErrNotFound)
	}
	return []byte(content), "sha-of-" + path, nil
}

// AddFileAt adds a file as it is at ref, for GetFileAt.
func (f *Fake) AddFileAt(repo, path, ref, content string) { f.AddFile(repo+"@"+ref, path, content) }

func (f *Fake) GetFileAt(repo, path, ref string) ([]byte, error) {
	if err := f.record("GetFileAt"); err != nil {
		return nil, err
	}
	content, ok := f.files[repo+"@"+ref][path]
	if !ok {
		return nil, fmt.Errorf("file %s of %s at %s: %w", path, repo, ref, github.ErrNotFound)
	}
	return []byte(content), nil
}

func (f *Fake) PutFile(repo, path, message string, content []byte, sha string) error {
	if err := f.record("PutFile"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Puts = append(f.Puts, FilePut{repo, path, message, string(content), sha})
	f.files[repo][path] = string(content)
	return nil
}

func (f *Fake) ListRuns(repo string, filter github.RunFilter, limit int) ([]github.WorkflowRun, int, error) {
	if err := f.record("ListRuns"); err != nil {
		return nil, 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.limits = append(f.limits, limit)
	return f.runs(repo, filter, 0, limit)
}

func (f *Fake) ListRunsPage(repo string, filter github.RunFilter, page int) ([]github.WorkflowRun, int, error) {
	if err := f.record("ListRunsPage"); err != nil {
		return nil, 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pages = append(f.pages, page)
	return f.runs(repo, filter, (page-1)*100, page*100)
}

// runs returns the runs from one place to another, and how many there are.
func (f *Fake) runs(repo string, filter github.RunFilter, from, to int) ([]github.WorkflowRun, int, error) {
	f.filters = append(f.filters, filter)
	runs, ok := f.Runs[repo]
	if !ok {
		return nil, 0, fmt.Errorf("repo %s: %w", repo, github.ErrNotFound)
	}
	total := len(runs)
	if n, ok := f.RunsTotal[repo]; ok {
		total = n
	}
	return runs[min(from, len(runs)):min(to, len(runs))], total, nil
}

func (f *Fake) GetRun(repo string, runID int64) (github.WorkflowRun, error) {
	if err := f.record("GetRun"); err != nil {
		return github.WorkflowRun{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.Runs[repo] {
		if r.ID == runID {
			return r, nil
		}
	}
	if r, ok := f.OtherRuns[runID]; ok {
		return r, nil
	}
	return github.WorkflowRun{}, fmt.Errorf("run %d: %w", runID, github.ErrNotFound)
}

// RunPages returns the page of each ListRunsPage call.
func (f *Fake) RunPages() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int(nil), f.pages...)
}

// Filters returns the filter of each ListRuns and ListRunsPage call.
func (f *Fake) Filters() []github.RunFilter {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]github.RunFilter(nil), f.filters...)
}

// Limits returns the limit of each ListRuns call.
func (f *Fake) Limits() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int(nil), f.limits...)
}

func (f *Fake) ListWorkflows(repo string) ([]github.Workflow, error) {
	if err := f.record("ListWorkflows"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Workflows[repo], nil
}

func (f *Fake) ListJobs(repo string, runID int64, page int) ([]github.Job, int, error) {
	if err := f.record("ListJobs"); err != nil {
		return nil, 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	jobs, ok := f.Jobs[runID]
	if !ok {
		return nil, 0, fmt.Errorf("run %d: %w", runID, github.ErrNotFound)
	}
	listed, total := f.jobsPage(jobs, page)
	return listed, total, nil
}

func (f *Fake) ListAttemptJobs(repo string, runID int64, attempt, page int) ([]github.Job, int, error) {
	if err := f.record("ListAttemptJobs"); err != nil {
		return nil, 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	jobs, ok := f.AttemptJobs[Attempt{runID, attempt}]
	if !ok {
		return nil, 0, fmt.Errorf("attempt %d of run %d: %w", attempt, runID, github.ErrNotFound)
	}
	listed, total := f.jobsPage(jobs, page)
	return listed, total, nil
}

// jobsPage returns a page of jobs, and their number.
func (f *Fake) jobsPage(jobs []github.Job, page int) ([]github.Job, int) {
	perPage := f.JobsPerPage
	if perPage == 0 {
		perPage = 100
	}
	start := min(max(page-1, 0)*perPage, len(jobs))
	return jobs[start:min(start+perPage, len(jobs))], len(jobs)
}

func (f *Fake) JobLog(repo string, jobID int64) (io.ReadCloser, error) {
	if err := f.record("JobLog"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	log, ok := f.Logs[jobID]
	if !ok {
		return nil, fmt.Errorf("log of job %d: %w", jobID, github.ErrNotFound)
	}
	return io.NopCloser(strings.NewReader(log)), nil
}

func (f *Fake) PendingDeployments(repo string, runID int64) ([]github.PendingDeployment, error) {
	if err := f.record("PendingDeployments"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Deployments[runID], nil
}

func (f *Fake) ReviewDeployments(repo string, runID int64, review github.DeploymentReview) error {
	if err := f.record("ReviewDeployments"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Reviews = append(f.Reviews, Review{runID, review})
	return nil
}

func (f *Fake) ListArtifacts(repo string, runID int64) ([]github.Artifact, error) {
	if err := f.record("ListArtifacts"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Artifacts[runID], nil
}

func (f *Fake) DownloadArtifact(repo string, artifactID int64) (io.ReadCloser, error) {
	if err := f.record("DownloadArtifact"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	content, ok := f.Zips[artifactID]
	if !ok {
		return nil, fmt.Errorf("artifact %d: %w", artifactID, github.ErrNotFound)
	}
	return io.NopCloser(strings.NewReader(content)), nil
}

func (f *Fake) DefaultBranch(repo string) (string, error) {
	if err := f.record("DefaultBranch"); err != nil {
		return "", err
	}
	return f.DefaultBranches[repo], nil
}

func (f *Fake) ListEnvironments(repo string) ([]string, error) {
	if err := f.record("ListEnvironments"); err != nil {
		return nil, err
	}
	return f.Environments[repo], nil
}

func (f *Fake) DispatchWorkflow(repo string, workflowID int64, ref string, inputs map[string]string) (int64, error) {
	if err := f.record("DispatchWorkflow"); err != nil {
		return 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Dispatches = append(f.Dispatches, Dispatch{workflowID, ref, inputs})
	return f.DispatchedRun, nil
}

func (f *Fake) RerunRun(repo string, runID int64, debug bool) error {
	return f.rerun("RerunRun", Rerun{RunID: runID, Debug: debug})
}

func (f *Fake) RerunFailedJobs(repo string, runID int64, debug bool) error {
	return f.rerun("RerunFailedJobs", Rerun{RunID: runID, FailedOnly: true, Debug: debug})
}

func (f *Fake) RerunJob(repo string, jobID int64, debug bool) error {
	return f.rerun("RerunJob", Rerun{JobID: jobID, Debug: debug})
}

func (f *Fake) rerun(method string, r Rerun) error {
	if err := f.record(method); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Reruns = append(f.Reruns, r)
	return nil
}

func (f *Fake) CancelRun(repo string, runID int64) error {
	return f.cancel("CancelRun", Cancel{RunID: runID})
}

func (f *Fake) ForceCancelRun(repo string, runID int64) error {
	return f.cancel("ForceCancelRun", Cancel{RunID: runID, Force: true})
}

func (f *Fake) cancel(method string, c Cancel) error {
	if err := f.record(method); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Cancels = append(f.Cancels, c)
	return nil
}
