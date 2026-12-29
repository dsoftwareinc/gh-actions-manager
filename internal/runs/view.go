package runs

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/cmdutil"
	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

// pane is one of the panes of the runs view.
type pane int

const (
	paneRuns pane = iota
	paneJobs
	paneLog
	paneArtifacts // hidden unless the selected run has artifacts
)

// runsView is the interactive view of a repository's workflow runs: the runs, the jobs of the selected run, and the
// log of the selected job. It refreshes every interval.
//
// Requests run in tea.Cmds, off the update loop. Each response says what it was for (a run, a job), and one that
// arrives after the selection moved on is cached but not shown.
type runsView struct {
	api      github.API
	repo     string
	filter   runsFilter
	commit   string // the full SHA of the filter's commit, or of its pull request's latest one, once known
	limit    int
	interval time.Duration // between refreshes, 0 for none
	// debounce delays loading what a new selection needs, so that moving through a list doesn't send a request
	// for every row passed. 0 loads at once.
	debounce time.Duration
	now      func() time.Time
	loc      *time.Location // for the log's timestamps

	oneOfSeveral bool      // it is in a reposView, so its title opens the list of the repositories
	hidden       bool      // another repository is shown: only the runs are kept up to date, for the list's icon
	hiddenTicks  int       // the intervals passed since it was hidden
	deferred     []tea.Msg // what arrived meanwhile, handled when it is shown again

	width, height int
	focus         pane
	zoomed        bool
	help          bool
	helpOffset    int    // the first line of the keys screen shown
	status        string // a message for the user, shown in the footer until the next key

	marks      map[int64]*mark // the runs to tell the user about, by ID (see notify.go)
	markStatus string          // the status that marking a run left
	told       string          // what the footer last said of marked runs
	untold     []string        // what happened to marked runs while hidden, for the footer that shows
	canNotify  *bool           // whether the terminal shows notifications, nil until it says so
	alerter    alerter

	runs        []github.WorkflowRun
	runsLoaded  bool
	runsLoading bool
	runsErr     error
	runsSeq     int // counts the requests for the runs: only the response to the last one is shown
	refreshedAt time.Time
	runList     listCursor

	// Older runs load as the selection nears the end (see runpages.go).
	runsTotal    int  // the runs there are, as GitHub counts them, never fewer than those loaded
	runsEnd      bool // GitHub gives no more after those loaded
	olderLoading bool // more have been asked for
	runsWanted   int  // the runs loaded when it was last shown, as a hidden view may keep fewer

	// The jobs of the selected run.
	jobsRunID   int64
	jobs        []github.Job
	jobsLoaded  bool
	jobsLoading bool
	jobsErr     error
	jobsUpdated time.Time // the run's UpdatedAt when jobs were loaded
	jobsTotal   int       // the run's jobs, as GitHub counts them, never fewer than those loaded
	jobsPages   int       // the pages of jobs loaded (see jobpages.go)
	moreJobs    bool      // the next page of jobs has been asked for
	jobsCache   map[jobsKey]jobsSnapshot
	attempt     int            // the attempt of the run shown, 0 for the latest (see attempts.go)
	expanded    map[int64]bool // jobs whose steps are listed
	rows        []jobRow
	jobList     listCursor
	awaited     awaitedJobs // those of another attempt of the run, looked for by name
	jobChosen   bool        // the user chose the job selected, or its steps, since the run was selected

	// The log of the selected job.
	logJob     github.Job // the job the log pane is about, zero if none
	log        *jobLog    // nil until loaded; never loaded while the job runs, as GitHub has no log for it yet
	logLoading bool
	logErr     error
	logCache   *logCache
	textPane               // the log as shown
	stepLines  map[int]int // step number -> index of its title in lines
	errorLines []int       // indexes of the error lines, or of the failed steps' titles if there are none
	timestamps bool

	// The workflow file of the selected run, which the log pane shows instead of the log when fileShown is set.
	fileShown bool
	file      textPane
	fileKey   fileKey
	fileAt    fileSelection
	files     map[fileKey]*workflowFile

	// The errors of the selected run's failed jobs, shown instead of the log or the file when failuresShown is set.
	failuresShown bool
	failures      *failuresList           // of the selected run, nil until it is shown
	failureCache  map[int64]failureResult // job ID -> what its log says
	jumpAfterLoad *logTarget              // where to go in the log about to show, nil for its first error

	artifacts    map[int64]artifactsSnapshot // run ID -> its artifacts
	artifactList listCursor
	downloads    *downloads
	downloadDir  string
	hasToken     bool
	quitAsked    bool // q was pressed while artifacts were being downloaded

	deployments map[int64]deploymentsSnapshot // run ID -> what it waits for
	approval    *approval                     // the prompt that has the keyboard, nil if none

	cancelling  *cancelQuestion // the question that has the keyboard, nil if none
	cancelAsked map[int64]int   // run ID -> its attempt that GitHub agreed to cancel

	window        window            // the window over the panes, which has the keyboard, nil if none
	startedRun    int64             // the run just started by hand, to select when it appears, 0 if none
	startedStatus string            // what the footer said about it, until the runs have reloaded
	rerun         *rerunAttempt     // the attempt just re-run, until the runs and jobs have reloaded, nil if none
	recheck       time.Duration     // before the runs are asked for again, when they don't have a new attempt yet
	seen          seenValues        // what completes the windows' text fields
	workflowNames map[string]string // workflow ID -> its file name, else its name, for the header

	search    textinput.Model
	searching bool // the search input has the keyboard

	// seq counts selection changes per pane: a debounced load for an older selection is dropped.
	seq [3]int
}

type jobsSnapshot struct {
	jobs         []github.Job
	updated      time.Time
	total, pages int
}

// jobRow is a row of the jobs tree: a group of jobs (job names are paths, "build / test"), a job, or a step of
// an expanded job.
type jobRow struct {
	depth  int
	label  string
	job    int          // index in jobs, -1 for a group
	step   *github.Step // set for a step row
	status string
	// conclusion of the job or step; for a group, the status and conclusion summarize its jobs'.
	conclusion string
}

func (r jobRow) selectable() bool { return r.job >= 0 }

// listCursor is the selected row of a list and the first row shown.
type listCursor struct {
	index, offset int
}

type (
	runsMsg struct {
		seq    int
		list   runsList
		commit string // the SHA the runs are for, if the filter has a commit or a pull request
		err    error
	}
	jobsMsg struct {
		runID   int64
		attempt int // 0 for the latest
		updated time.Time
		// from and to are the pages the jobs are from: from 1, they replace the jobs known.
		from, to int
		jobs     []github.Job
		total    int
		err      error
	}
	logMsg struct {
		job github.Job
		log *jobLog
		err error
	}
	refreshTickMsg struct{}
	// loadMsg runs load if the selection of pane hasn't changed since it was sent.
	loadMsg struct {
		pane pane
		seq  int
		load func() tea.Cmd
	}
)

type runsViewOptions struct {
	filter   runsFilter
	limit    int
	interval time.Duration
	debounce time.Duration
	// downloadDir is the folder the artifacts are downloaded into.
	downloadDir string
	hasToken    bool // requests carry a token, which some need even for a public repository
	// recheck is the wait before asking for the runs once more, if they don't have the new attempt after a re-run.
	recheck time.Duration
	alerter alerter
}

func newRunsView(api github.API, repo string, opts runsViewOptions) *runsView {
	search := newTextInput("/")
	search.Placeholder = "search, enter to find, esc to cancel"
	return &runsView{
		api:       api,
		repo:      repo,
		filter:    opts.filter,
		limit:     opts.limit,
		interval:  opts.interval,
		debounce:  opts.debounce,
		now:       time.Now,
		loc:       time.Local,
		jobsCache: map[jobsKey]jobsSnapshot{},
		expanded:  map[int64]bool{},
		logCache:  newLogCache(20),
		textPane:  newTextPane(),
		file:      newTextPane(),
		files:     map[fileKey]*workflowFile{},

		artifacts:   map[int64]artifactsSnapshot{},
		downloads:   newDownloads(),
		downloadDir: opts.downloadDir,
		hasToken:    opts.hasToken,
		recheck:     opts.recheck,
		alerter:     opts.alerter,

		marks:         map[int64]*mark{},
		failureCache:  map[int64]failureResult{},
		deployments:   map[int64]deploymentsSnapshot{},
		cancelAsked:   map[int64]int{},
		workflowNames: map[string]string{},
		search:        search,
	}
}

// newTextInput returns a text input in the view's colors. Its cursor doesn't blink.
func newTextInput(prompt string) textinput.Model {
	input := textinput.New()
	input.Prompt = prompt
	styles := textinput.DefaultStyles(true)
	styles.Cursor.Blink = false
	for _, state := range []*textinput.StyleState{&styles.Focused, &styles.Blurred} {
		state.Prompt, state.Text = styleAccent, lipgloss.NewStyle()
		state.Placeholder, state.Suggestion = styleFaint, styleFaint
	}
	input.SetStyles(styles)
	return input
}

// setInputWidth fits an input, and scrolls its text so that the cursor stays in sight.
func setInputWidth(input *textinput.Model, width int) {
	input.SetWidth(width)
	input.SetCursor(input.Position())
}

func (v *runsView) Init() tea.Cmd {
	return tea.Batch(v.loadRuns(), v.scheduleRefresh())
}

func (v *runsView) scheduleRefresh() tea.Cmd {
	if v.interval <= 0 {
		return nil
	}
	return tea.Tick(v.interval, func(time.Time) tea.Msg { return refreshTickMsg{} })
}

func (v *runsView) loadRuns() tea.Cmd {
	v.runsLoading, v.olderLoading = true, false
	v.runsSeq++
	seq, api, repo, filter, commit := v.runsSeq, v.api, v.repo, v.filter, v.commit
	limit, wanted, known, hidden := v.limit, max(v.limit, v.runsWanted), v.runs, v.hidden
	return func() tea.Msg {
		resolved, err := resolveFilter(api, repo, filter, commit)
		if err != nil {
			return runsMsg{seq: seq, err: err}
		}
		if resolved.Commit != commit { // the pull request has another one
			known, wanted = nil, limit
		}
		if resolved.Status != "" {
			limit = wanted
		}
		refresh := refreshRuns
		if hidden {
			refresh = refreshHiddenRuns
		}
		list, err := refresh(api, repo, resolved, limit, known)
		list.runs = printableRuns(list.runs)
		return runsMsg{seq: seq, list: list, commit: resolved.Commit, err: err}
	}
}

// printableRuns makes the names of runs safe to draw: anyone who opens a pull request chooses its title.
func printableRuns(runs []github.WorkflowRun) []github.WorkflowRun {
	runs = slices.Clone(runs)
	for i := range runs {
		r := &runs[i]
		r.Name, r.DisplayTitle = cmdutil.Printable(r.Name), cmdutil.Printable(firstLine(r.DisplayTitle))
	}
	return runs
}

func printableJobs(jobs []github.Job) []github.Job {
	jobs = slices.Clone(jobs)
	for i := range jobs {
		j := &jobs[i]
		j.Name, j.Steps = cmdutil.Printable(j.Name), slices.Clone(j.Steps)
		for k := range j.Steps {
			j.Steps[k].Name = cmdutil.Printable(j.Steps[k].Name)
		}
	}
	return jobs
}

// loadJobs loads the jobs of the attempt shown of a run, and what else shows with them: the run's artifacts and the
// deployments it waits for. The jobs of an earlier attempt never change, so they only load once.
func (v *runsView) loadJobs(run github.WorkflowRun) tea.Cmd {
	if v.attempt > 0 && v.jobsLoaded {
		return v.followEarlierAttempt(run)
	}
	v.jobsLoading = true
	pages, attempt := max(v.jobsPages, 1), v.attempt
	list, untilFailure := v.listJobs(jobsKey{run.ID, attempt}), attempt > 0 || failed(run.Conclusion)
	return tea.Batch(func() tea.Msg {
		jobs, last, total, err := fetchJobs(list, pages, untilFailure)
		return jobsMsg{runID: run.ID, attempt: attempt, updated: run.UpdatedAt, from: 1, to: last,
			jobs: printableJobs(jobs), total: total, err: err}
	}, v.loadArtifacts(run), v.loadDeployments(run))
}

func (v *runsView) loadLog(j github.Job) tea.Cmd {
	v.logLoading = true
	api, repo := v.api, v.repo
	return func() tea.Msg {
		log, err := fetchLog(api, repo, j)
		return logMsg{job: j, log: log, err: err}
	}
}

func fetchLog(api github.API, repo string, j github.Job) (*jobLog, error) {
	body, err := api.JobLog(repo, j.ID)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return parseJobLog(body, j)
}

// later runs load after the debounce delay, unless the selection of p changes in between.
func (v *runsView) later(p pane, load func() tea.Cmd) tea.Cmd {
	if v.debounce <= 0 {
		return load()
	}
	seq := v.seq[p]
	return tea.Tick(v.debounce, func(time.Time) tea.Msg { return loadMsg{pane: p, seq: seq, load: load} })
}

func (v *runsView) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if v.hidden && deferWhileHidden(msg) {
		v.deferred = append(v.deferred, msg)
		return v, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		v.width, v.height = msg.Width, msg.Height
		v.resize()
		return v, nil
	case tea.KeyPressMsg:
		return v, v.handleKey(msg)
	case tea.MouseClickMsg:
		return v, v.handleClick(tea.Mouse(msg))
	case tea.MouseWheelMsg:
		return v, v.handleWheel(msg)
	case runsMsg:
		return v, v.runsLoaded_(msg)
	case markedRunMsg:
		return v, v.markedRunLoaded(msg)
	case tea.NotificationSupportMsg:
		v.notificationSupport(msg)
		return v, nil
	case olderRunsMsg:
		v.olderRunsLoaded(msg)
		return v, nil
	case jobsMsg:
		cmd := v.jobsLoaded_(msg)
		return v, tea.Batch(cmd, v.followFailures())
	case logMsg:
		v.logLoaded(msg)
		return v, nil
	case failureMsg:
		return v, v.failureLoaded(msg)
	case artifactsMsg:
		v.artifactsLoaded(msg)
		return v, nil
	case downloadProgressMsg:
		msg.d.received = msg.received
		return v, func() tea.Msg { return msg.d.next(msg.received) }
	case downloadDoneMsg:
		v.downloadDone(msg)
		return v, nil
	case logSavedMsg:
		v.logSaved(msg)
		return v, nil
	case deploymentsMsg:
		v.deploymentsLoaded(msg)
		return v, nil
	case reviewedMsg:
		return v, v.reviewed(msg)
	case workflowsMsg:
		v.workflowsLoaded(msg)
		return v, nil
	case dispatchFoundMsg:
		return v, msg.window.found(msg)
	case dispatchInputsMsg:
		msg.window.inputsLoaded(msg)
		return v, nil
	case dispatchBranchMsg:
		if msg.seq != msg.window.branchSeq {
			return v, nil
		}
		return v, msg.window.loadInputs()
	case dispatchedMsg:
		return v, v.dispatched(msg)
	case rerunMsg:
		return v, v.rerunDone(msg)
	case cancelledMsg:
		return v, v.cancelDone(msg)
	case recheckMsg:
		return v, v.reloadRun(msg.run)
	case fileMsg:
		return v, v.fileLoaded(msg)
	case loadMsg:
		if msg.seq != v.seq[msg.pane] {
			return v, nil
		}
		return v, msg.load()
	case refreshTickMsg:
		var cmd tea.Cmd
		if v.hidden {
			v.hiddenTicks++
		}
		if !v.runsLoading && !v.olderLoading && v.hiddenTicks%hiddenRefresh == 0 {
			cmd = v.loadRuns()
		} else if v.hidden && !v.runsLoading {
			cmd = v.askMarked(nil)
		}
		return v, tea.Batch(cmd, v.scheduleRefresh())
	}
	// Anything else is for the input that has the keyboard, such as pasted text.
	var cmd tea.Cmd
	switch {
	case v.searching:
		v.search, cmd = v.search.Update(msg)
	case v.approval != nil:
		v.approval.comment, cmd = v.approval.comment.Update(msg)
	case v.window != nil:
		cmd = v.window.update(msg)
	}
	return v, cmd
}

func (v *runsView) runsLoaded_(msg runsMsg) tea.Cmd {
	if msg.seq != v.runsSeq {
		return nil
	}
	v.runsLoading = false
	if msg.err != nil {
		v.runsErr = msg.err
		return v.askMarked(nil)
	}
	runs := msg.list.runs
	v.commit = msg.commit
	v.seen.add(runs)
	selected, hadSelection := v.selectedRun()
	v.countRuns(runs, msg.list.total)
	v.runs, v.runsLoaded, v.runsErr, v.refreshedAt = runs, true, nil, v.now()
	v.runList.index = 0
	if hadSelection {
		for i, r := range v.runs {
			if r.ID == selected.ID {
				v.runList.index = i
			}
		}
	}
	v.selectStartedRun()
	v.clampRuns()
	cmd := tea.Batch(v.rerunReloaded(true, false), v.checkMarks(runs[:msg.list.fresh]))
	if v.hidden {
		return cmd
	}
	v.runsWanted = len(v.runs)
	return tea.Batch(cmd, v.followRuns(), v.loadOlderRuns())
}

// followRuns shows the jobs of the selected run once the runs have loaded, reloading them if they may have changed.
func (v *runsView) followRuns() tea.Cmd {
	run, ok := v.selectedRun()
	if !ok {
		v.clearJobs()
		return nil
	}
	if run.ID != v.jobsRunID {
		return v.runSelectionChanged()
	}
	if v.attempt > 0 {
		return v.followEarlierAttempt(run)
	}
	// The selected run is the same: reload its jobs if they may have changed, once a page that loads has arrived.
	switch {
	case v.jobsLoading, v.moreJobs:
		return nil
	case run.Status == "completed" && v.jobsLoaded && run.UpdatedAt.Equal(v.jobsUpdated):
		return v.loadMissingArtifacts(run)
	}
	return v.loadJobs(run)
}

func (v *runsView) jobsLoaded_(msg jobsMsg) (cmd tea.Cmd) {
	if msg.from > 1 {
		return v.moreJobsLoaded(msg)
	}
	snapshot := jobsSnapshot{jobs: msg.jobs, updated: msg.updated, total: msg.total, pages: msg.to}
	key := jobsKey{msg.runID, msg.attempt}
	if key != v.shownKey() {
		if msg.err == nil {
			v.jobsCache[key] = snapshot
		}
		return nil
	}
	v.jobsLoading = false
	defer func() { cmd = tea.Batch(cmd, v.rerunReloaded(false, msg.attempt == 0)) }()
	if msg.err != nil {
		v.jobsErr = msg.err
		return nil
	}
	v.jobsCache[key] = snapshot
	selectedJob, selectedStep := v.selectedJobAndStep()
	firstLoad := !v.jobsLoaded
	v.awaitGone(msg.jobs)
	v.jobs, v.jobsLoaded, v.jobsErr, v.jobsUpdated = msg.jobs, true, nil, msg.updated
	v.jobsTotal, v.jobsPages = msg.total, msg.to
	v.expandAwaited()
	v.buildRows()
	if !v.selectAwaited() && (firstLoad || !v.selectJob(selectedJob, selectedStep)) {
		v.selectDefaultJob()
	}
	return v.jobSelectionChanged()
}

func (v *runsView) logLoaded(msg logMsg) {
	if msg.err == nil {
		v.logCache.put(msg.job.ID, msg.log)
	}
	if msg.job.ID != v.logJob.ID {
		return
	}
	v.logLoading = false
	if msg.err != nil {
		v.logErr = msg.err
		v.renderLog(false)
		return
	}
	v.log, v.logErr = msg.log, nil
	v.renderLog(false)
	v.reveal()
}

// runSelectionChanged shows the jobs of the newly selected run, those of its latest attempt.
func (v *runsView) runSelectionChanged() tea.Cmd {
	run, ok := v.selectedRun()
	if !ok {
		v.clearJobs()
		return nil
	}
	if run.ID == v.jobsRunID {
		return nil
	}
	v.attempt, v.artifactList, v.awaited, v.jobChosen = 0, listCursor{}, awaitedJobs{}, false
	return v.showJobs(run)
}

// showJobs shows the jobs of the attempt shown of a run: at once if they are cached, and reloaded unless the cached
// ones are those of the run as it is now.
func (v *runsView) showJobs(run github.WorkflowRun) tea.Cmd {
	v.seq[paneRuns]++
	snapshot, cached := v.jobsCache[jobsKey{run.ID, v.attempt}]
	v.jobsRunID, v.jobs, v.jobsLoaded, v.jobsUpdated, v.jobsErr = run.ID, snapshot.jobs, cached, snapshot.updated, nil
	v.jobsTotal, v.jobsPages = snapshot.total, snapshot.pages
	// A reload asks for the pages known, so no page is asked for meanwhile.
	upToDate := cached && (v.attempt > 0 || run.Status == "completed" && snapshot.updated.Equal(run.UpdatedAt))
	v.jobsLoading, v.moreJobs = !upToDate, false
	v.jobList = listCursor{}
	v.resize() // the artifacts pane comes and goes with the run
	v.expandAwaited()
	v.buildRows()
	if !v.selectAwaited() {
		v.selectDefaultJob()
	}
	cmd := tea.Batch(v.jobSelectionChanged(), v.failuresOfNewRun())
	if upToDate {
		return tea.Batch(cmd, v.later(paneRuns, func() tea.Cmd { return v.loadMissingArtifacts(run) }))
	}
	return tea.Batch(cmd, v.later(paneRuns, func() tea.Cmd { return v.loadJobs(run) }))
}

func (v *runsView) clearJobs() {
	v.seq[paneRuns]++
	v.jobsRunID, v.attempt, v.jobs, v.jobsLoaded, v.jobsLoading, v.jobsErr = 0, 0, nil, false, false, nil
	v.jobsTotal, v.jobsPages, v.moreJobs = 0, 0, false
	v.rows, v.jobList, v.awaited = nil, listCursor{}, awaitedJobs{}
	v.resize()
	v.jobSelectionChanged()
	v.failuresOfNewRun()
}

// jobSelectionChanged shows the log of the selected job, and its definition when the workflow file shows. Near the
// end of the jobs loaded, it loads more.
func (v *runsView) jobSelectionChanged() tea.Cmd {
	return tea.Batch(v.showSelectedLog(), v.syncFile(), v.loadMoreJobs())
}

// showSelectedLog shows the log of the selected job, loading it if needed. A job that hasn't completed has
// no log yet: its steps are shown instead, and its log is loaded once a refresh finds it completed.
func (v *runsView) showSelectedLog() tea.Cmd {
	j, ok := v.selectedJob()
	if !ok {
		v.seq[paneJobs]++
		v.logJob, v.log, v.logErr, v.logLoading = github.Job{}, nil, nil, false
		v.renderLog(false)
		return nil
	}
	same := j.ID == v.logJob.ID
	statusChanged := j.Status != v.logJob.Status
	if !same {
		v.seq[paneJobs]++
		v.log, v.logErr, v.logLoading = nil, nil, false
		v.clearSearch()
	}
	v.logJob = j
	if v.jumpAfterLoad != nil && v.jumpAfterLoad.job != j.ID {
		v.jumpAfterLoad = nil
	}
	switch {
	case same && (v.log != nil || v.logLoading || (v.logErr != nil && !statusChanged)):
		if v.log == nil {
			v.renderLog(true)
		}
		return nil
	case j.Status != "completed":
		v.renderLog(same)
		return nil
	}
	if log, ok := v.logCache.get(j.ID); ok {
		v.log, v.logErr = log, nil
		v.renderLog(false)
		v.reveal()
		return nil
	}
	v.logLoading, v.logErr = true, nil
	v.renderLog(false)
	return v.later(paneJobs, func() tea.Cmd { return v.loadLog(j) })
}

// copyRunURL copies the address of the selected run, or of the earlier attempt shown, to the clipboard, with OSC 52,
// and says so in the footer.
func (v *runsView) copyRunURL() tea.Cmd {
	run, ok := v.selectedRun()
	if !ok || run.HTMLURL == "" {
		return nil
	}
	url := run.HTMLURL
	if v.attempt > 0 {
		url += fmt.Sprintf("/attempts/%d", v.attempt)
	}
	return v.copyURL(url)
}

func (v *runsView) copyURL(url string) tea.Cmd {
	if url == "" {
		return nil
	}
	v.status = "Copied " + url + " to the clipboard"
	return tea.SetClipboard(url)
}

// selectRun moves the selection to a run, or to the first one if it isn't in the list, without loading anything.
func (v *runsView) selectRun(id int64) {
	v.startedRun = 0
	v.runList.index = max(0, slices.IndexFunc(v.runs, func(r github.WorkflowRun) bool { return r.ID == id }))
	v.clampRuns()
}

func (v *runsView) selectedRun() (github.WorkflowRun, bool) {
	if v.runList.index < 0 || v.runList.index >= len(v.runs) {
		return github.WorkflowRun{}, false
	}
	return v.runs[v.runList.index], true
}

func (v *runsView) selectedJob() (github.Job, bool) {
	if v.jobList.index < 0 || v.jobList.index >= len(v.rows) || !v.rows[v.jobList.index].selectable() {
		return github.Job{}, false
	}
	return v.jobs[v.rows[v.jobList.index].job], true
}

// selectedJobAndStep returns the ID of the selected job and the number of the selected step, 0 if none.
func (v *runsView) selectedJobAndStep() (int64, int) {
	j, ok := v.selectedJob()
	if !ok {
		return 0, 0
	}
	if s := v.rows[v.jobList.index].step; s != nil {
		return j.ID, s.Number
	}
	return j.ID, 0
}

// selectJob selects the row of a job, or of one of its steps if stepNumber isn't 0 and the step is listed.
func (v *runsView) selectJob(jobID int64, stepNumber int) bool {
	found := false
	for i, r := range v.rows {
		if !r.selectable() || v.jobs[r.job].ID != jobID {
			continue
		}
		if r.step == nil && !found {
			v.jobList.index, found = i, true
		}
		if r.step != nil && r.step.Number == stepNumber {
			v.jobList.index = i
		}
	}
	v.clampJobs()
	return found
}

// selectDefaultJob selects the job worth looking at first: the first that failed, else the first running, else
// the first.
func (v *runsView) selectDefaultJob() {
	best, bestRank := -1, 0
	for i, r := range v.rows {
		if !r.selectable() || r.step != nil {
			continue
		}
		rank := 1
		switch j := v.jobs[r.job]; {
		case failed(j.Conclusion):
			rank = 3
		case j.Status == "in_progress":
			rank = 2
		}
		if rank > bestRank {
			best, bestRank = i, rank
		}
	}
	v.jobList.index = max(best, 0)
	v.clampJobs()
}

func failed(conclusion string) bool {
	return conclusion == "failure" || conclusion == "timed_out" || conclusion == "startup_failure"
}

func (v *runsView) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	v.status = ""
	if v.searching {
		return v.handleSearchKey(msg)
	}
	if v.approval != nil {
		return v.handleApprovalKey(msg)
	}
	if v.window != nil {
		return v.window.handleKey(msg)
	}
	if v.cancelling != nil {
		return v.handleCancelKey(key)
	}
	if key == "ctrl+c" {
		return tea.Quit
	}
	asked := v.quitQuestionShows()
	v.quitAsked = false
	if asked {
		if key == "q" {
			return tea.Quit
		}
		return nil
	}
	if key == "q" {
		return v.askToQuit()
	}
	if v.help {
		v.handleHelpKey(key)
		return nil
	}
	switch key {
	case "?":
		v.help, v.helpOffset = true, 0
		return nil
	case "1", "2", "3":
		v.setFocus(pane(key[0] - '1'))
		return nil
	case "4":
		v.focusArtifacts()
		return nil
	case "tab":
		v.focusNext(1)
		return nil
	case "shift+tab":
		v.focusNext(-1)
		return nil
	case "z":
		v.zoomed = !v.zoomed
		v.resize()
		return nil
	case "esc":
		switch {
		case v.text().query != "":
			v.text().clearSearch()
			v.renderText(true)
		case v.failuresShown:
			return v.toggleFailures()
		case v.zoomed:
			v.zoomed = false
			v.resize()
		}
		return nil
	case "R":
		return v.refresh()
	case "v":
		return v.toggleFile()
	case "F":
		return v.toggleFailures()
	case "y":
		return v.copyRunURL()
	case "Y":
		return v.copyStep()
	case "m":
		if run, ok := v.selectedRun(); ok {
			return v.toggleMark(run)
		}
		return nil
	case "{":
		return v.moveAttempt(-1)
	case "}":
		return v.moveAttempt(1)
	case "a":
		return v.startApproval()
	case "ctrl+r":
		return v.openRerun()
	case "x":
		return v.askToCancel()
	}
	switch v.focus {
	case paneRuns:
		return v.handleRunsKey(key)
	case paneJobs:
		return v.handleJobsKey(key)
	case paneArtifacts:
		return v.handleArtifactsKey(key)
	default:
		return v.handleLogKey(key)
	}
}

// handleClick focuses the pane clicked, and selects the run, job or step clicked, as the keys would. A click closes
// the keys or the question to cancel a run, and is ignored while an input has the keyboard.
func (v *runsView) handleClick(m tea.Mouse) tea.Cmd {
	if m.Button != tea.MouseLeft {
		return nil
	}
	v.status, v.quitAsked = "", false
	switch {
	case v.searching || v.approval != nil || v.window != nil:
		return nil
	case v.cancelling != nil:
		v.cancelling = nil
		return nil
	case v.help:
		v.help = false
		return nil
	}
	p, col, row, ok := v.paneAt(m.X, m.Y)
	if !ok {
		return nil
	}
	v.setFocus(p)
	if w, h := v.innerSize(p); col < 0 || col >= w || row < 0 || row >= h {
		return nil // the border
	}
	switch p {
	case paneRuns:
		return v.clickRun(row)
	case paneJobs:
		return v.clickJob(col, row)
	case paneArtifacts:
		v.clickArtifact(row)
	case paneLog:
		if v.failuresShown {
			v.clickFailure(row)
		}
	}
	return nil
}

// handleWheel scrolls the pane under the pointer, without focusing it: a notch moves the selection of the runs or the
// jobs, or of the list of failures, by one, and the log scrolls as its viewport does, sideways too.
func (v *runsView) handleWheel(m tea.MouseWheelMsg) tea.Cmd {
	delta := 0
	switch m.Button {
	case tea.MouseWheelDown:
		delta = 1
	case tea.MouseWheelUp:
		delta = -1
	}
	if v.help {
		v.scrollHelp(3 * delta)
		return nil
	}
	if v.window != nil {
		return nil
	}
	p, _, _, ok := v.paneAt(m.X, m.Y)
	if !ok {
		return nil
	}
	switch {
	case p == paneLog && v.failuresShown && delta != 0 && !m.Mod.Contains(tea.ModShift):
		v.failures.selectNear(v.failures.selected+delta, delta)
		return nil
	case p == paneLog:
		p := v.text()
		p.viewport, _ = p.viewport.Update(m)
		if delta != 0 {
			p.lastJump = jump{}
		}
		return nil
	case delta == 0:
		return nil
	case p == paneRuns:
		v.runList.index += delta
		return v.runsMoved()
	case p == paneArtifacts:
		v.artifactList.index += delta
		v.clampArtifacts()
		return nil
	default:
		v.moveJobCursor(delta)
		cmd := v.jobSelectionChanged()
		v.scrollToSelectedStep()
		return cmd
	}
}

// clickRun selects the run drawn on a line of the runs pane, each run taking two.
func (v *runsView) clickRun(row int) tea.Cmd {
	i := v.runList.offset + row/2
	if row/2 >= v.innerHeight(paneRuns)/2 || i >= len(v.runs) {
		return nil
	}
	v.runList.index = i
	return v.runsMoved()
}

// clickJob selects the job or step drawn on a line of the jobs pane. A click on a job's ▸ or ▾ also shows or hides
// its steps.
func (v *runsView) clickJob(col, row int) tea.Cmd {
	i := v.jobList.offset + row
	if i >= len(v.rows) || !v.rows[i].selectable() {
		return nil
	}
	r := v.rows[i]
	v.jobList.index = i
	v.choseJob()
	v.clampJobs()
	// The toggle follows the marker and the indent (see jobLines).
	if j := v.jobs[r.job]; r.step == nil && len(j.Steps) > 0 && (col == 1+2*r.depth || col == 2+2*r.depth) {
		v.setExpanded(!v.expanded[j.ID])
	}
	cmd := v.jobSelectionChanged()
	v.scrollToSelectedStep()
	return cmd
}

// setFocus focuses p, which also takes the window when only the focused pane shows: zoomed, or on a short window.
func (v *runsView) setFocus(p pane) {
	v.focus = p
	v.resize()
}

// focusNext focuses the next (delta 1) or previous (-1) pane, in the order of their numbers.
func (v *runsView) focusNext(delta int) {
	panes := []pane{paneRuns, paneJobs, paneLog}
	if v.artifactsFit() {
		panes = append(panes, paneArtifacts)
	}
	v.setFocus(panes[(int(v.focus)+delta+len(panes))%len(panes)])
}

// refresh reloads the runs, the selected run's jobs, and the log or the workflow file shown if it failed to load.
func (v *runsView) refresh() tea.Cmd {
	var cmds []tea.Cmd
	if !v.runsLoading && !v.olderLoading {
		cmds = append(cmds, v.loadRuns())
	}
	if run, ok := v.selectedRun(); ok && !v.jobsLoading && !v.moreJobs {
		cmds = append(cmds, v.loadJobs(run))
	}
	if v.logErr != nil && v.logJob.Status == "completed" && !v.logLoading {
		v.logErr = nil
		cmds = append(cmds, v.loadLog(v.logJob))
		v.renderLog(false)
	}
	return tea.Batch(append(cmds, v.retryFile(), v.retryFailures())...)
}

func (v *runsView) handleRunsKey(key string) tea.Cmd {
	page := max(1, v.innerHeight(paneRuns)/2)
	switch key {
	case "up", "k":
		v.runList.index--
	case "down", "j":
		v.runList.index++
	case "pgup", "ctrl+b":
		v.runList.index -= page
	case "pgdown", "ctrl+f", "space":
		v.runList.index += page
	case "home", "g":
		v.runList.index = 0
	case "end", "G":
		v.runList.index = len(v.runs) - 1
	case "enter", "right", "l":
		v.setFocus(paneJobs)
		return nil
	case "/":
		return v.openFilter()
	case "d":
		return v.openDispatch()
	default:
		return nil
	}
	return v.runsMoved()
}

func (v *runsView) handleJobsKey(key string) tea.Cmd {
	switch key {
	case "up", "k":
		v.moveJobCursor(-1)
	case "down", "j":
		v.moveJobCursor(1)
	case "home", "g":
		v.jobList.index = -1
		v.moveJobCursor(1)
	case "end", "G":
		v.jobList.index = len(v.rows)
		v.moveJobCursor(-1)
	case "right", "l":
		v.setExpanded(true)
	case "left", "h":
		if !v.setExpanded(false) {
			v.setFocus(paneRuns)
		}
	case "space":
		j, ok := v.selectedJob()
		if !ok {
			return nil
		}
		v.setExpanded(!v.expanded[j.ID])
	case "s":
		return v.saveLog()
	case "enter":
		v.setFocus(paneLog)
		v.scrollToSelectedStep()
		return nil
	default:
		return nil
	}
	cmd := v.jobSelectionChanged()
	v.scrollToSelectedStep()
	return cmd
}

// moveJobCursor moves to the next selectable row in direction delta (1 or -1), if there is one.
func (v *runsView) moveJobCursor(delta int) {
	v.choseJob()
	for i := v.jobList.index + delta; i >= 0 && i < len(v.rows); i += delta {
		if v.rows[i].selectable() {
			v.jobList.index = i
			break
		}
	}
	v.clampJobs()
}

// setExpanded lists or hides the steps of the selected job, and reports whether that changed anything.
func (v *runsView) setExpanded(expanded bool) bool {
	j, ok := v.selectedJob()
	if !ok || v.expanded[j.ID] == expanded {
		return false
	}
	v.expanded[j.ID] = expanded
	v.choseJob()
	v.buildRows()
	v.selectJob(j.ID, 0)
	return true
}

func (v *runsView) scrollToSelectedStep() {
	if _, n := v.selectedJobAndStep(); n > 0 {
		if line, ok := v.stepLines[n]; ok {
			v.scrollToLine(line, 0)
		}
	}
}

func (v *runsView) handleLogKey(key string) tea.Cmd {
	if v.failuresShown {
		return v.handleFailuresKey(key)
	}
	if v.text().scroll(key) {
		return nil
	}
	lv := &v.text().viewport
	switch key {
	case "left", "h":
		lv.ScrollLeft(8)
	case "right", "l":
		lv.ScrollRight(8)
	case "w":
		lv.SoftWrap = !lv.SoftWrap
		lv.SetXOffset(0)
		if v.fileShown {
			v.renderFile(true)
		}
	case "t":
		if v.fileShown {
			return nil
		}
		v.timestamps = !v.timestamps
		top := v.lineAtTop()
		v.renderLog(false)
		v.scrollToLine(top, 0)
	case "]":
		v.jumpToStep(1)
	case "[":
		v.jumpToStep(-1)
	case "e", "E":
		if v.fileShown {
			return nil
		}
		v.jumpTo(v.errorLines, map[string]int{"e": 1, "E": -1}[key], "error")
	case "n":
		v.jumpTo(v.text().matches, 1, "match")
	case "N":
		v.jumpTo(v.text().matches, -1, "match")
	case "s":
		return v.saveLog()
	case "/":
		return v.startSearch()
	}
	return nil
}

// startSearch gives the keyboard to the search of the log pane.
func (v *runsView) startSearch() tea.Cmd {
	v.searching = true
	v.search.SetValue(v.text().query)
	v.search.CursorEnd()
	return v.search.Focus()
}

func (v *runsView) handleSearchKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "ctrl+c":
		v.searching = false
		v.search.Blur()
		return nil
	case "enter":
		v.searching = false
		v.search.Blur()
		p := v.text()
		p.clearSearch()
		p.query = v.search.Value()
		v.renderText(true)
		switch {
		case p.query == "":
		case len(p.matches) == 0:
			v.status = fmt.Sprintf("No match for %q", p.query)
		case v.failuresShown:
			v.nextFailureMatch(1)
		default:
			v.jumpTo(p.matches, 1, "match")
		}
		return nil
	}
	var cmd tea.Cmd
	v.search, cmd = v.search.Update(msg)
	return cmd
}

// jumpTo scrolls the log pane to the next (delta 1) or previous (-1) of lines, and says which one it is.
func (v *runsView) jumpTo(lines []int, delta int, what string) {
	i, ok := v.text().jumpTo(lines, delta, what)
	switch {
	case ok:
		v.status = fmt.Sprintf("%s%s %d of %d", strings.ToUpper(what[:1]), what[1:], i+1, len(lines))
	case v.fileShown:
		v.status = "No " + what + " in this file"
	default:
		v.status = "No " + what + " in this log"
	}
}

// jumpToStep scrolls to the title of the next or previous step, or to the next or previous job of the workflow file.
func (v *runsView) jumpToStep(delta int) {
	if v.fileShown {
		v.file.jumpToTitle(v.fileJobLines(), delta)
		return
	}
	var titles []int
	for _, s := range v.logJobSteps() {
		if line, ok := v.stepLines[s.Number]; ok {
			titles = append(titles, line)
		}
	}
	v.jumpToTitle(titles, delta)
}

func (v *runsView) logJobSteps() []github.Step {
	if v.log != nil {
		steps := make([]github.Step, len(v.log.steps))
		for i, s := range v.log.steps {
			steps[i] = s.step
		}
		return steps
	}
	return v.logJob.Steps
}

// revealFailure scrolls a failed job's log to its first error, with the lines before it, which usually say
// what went wrong.
func (v *runsView) revealFailure() {
	if !failed(v.logJob.Conclusion) || len(v.errorLines) == 0 {
		return
	}
	v.revealLine(v.errorLines[0])
}

func (v *runsView) revealLine(line int) {
	v.jumpBelow(line, v.viewport.Height()*2/3)
}

func (v *runsView) clampRuns() {
	v.runList.index = min(max(v.runList.index, 0), max(len(v.runs)-1, 0))
	height := v.innerHeight(paneRuns)
	visible, shown, n := max(1, height/2), v.runList.index, len(v.runs)
	if v.runsEndLine() != "" && visible > 1 && height%2 == 0 { // it is in sight with the last run
		if shown == n-1 {
			shown++
		}
		n++
	}
	v.runList.offset = clampOffset(v.runList.offset, shown, visible, n)
}

func (v *runsView) clampJobs() {
	v.jobList.index = min(max(v.jobList.index, 0), max(len(v.rows)-1, 0))
	visible := max(1, v.innerHeight(paneJobs))
	shown, n := v.jobList.index, len(v.rows)
	if v.moreJobs { // the row saying so ends the list, in sight with the last job
		if shown == n-1 {
			shown++
		}
		n++
	}
	v.jobList.offset = clampOffset(v.jobList.offset, shown, visible, n)
}

// clampOffset returns the first row to show so that index is visible, scrolling as little as possible.
func clampOffset(offset, index, visible, n int) int {
	if index < offset {
		offset = index
	}
	if index >= offset+visible {
		offset = index - visible + 1
	}
	return max(0, min(offset, n-visible))
}

// resize fits the panes to the window.
func (v *runsView) resize() {
	if v.focus == paneArtifacts && !v.artifactsFit() {
		v.focus = paneJobs
	}
	l := v.layout()
	panes := []*textPane{&v.textPane, &v.file}
	if v.failures != nil {
		panes = append(panes, &v.failures.pane)
	}
	for _, p := range panes {
		p.viewport.SetWidth(max(0, l.log.w-2))
		p.viewport.SetHeight(max(0, l.log.h-2))
	}
	setInputWidth(&v.search, max(10, v.width-4))
	v.clampRuns()
	v.clampJobs()
	v.clampArtifacts()
	if v.failures != nil {
		v.failures.showSelected()
	}
}

// logErrorText explains why a job's log couldn't be loaded.
func logErrorText(err error) string {
	if errors.Is(err, github.ErrNotFound) {
		return "GitHub has no log for this job: logs are deleted after the repository's retention period."
	}
	return "Can't load the log: " + err.Error()
}
