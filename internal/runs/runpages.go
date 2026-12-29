package runs

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

// The runs load a page at a time as the selection nears the end of those loaded, as a run's jobs do. A refresh only
// asks for the newest ones, and joins the older ones known to them.

const (
	runsPerPage = 100
	// maxFilteredRuns is how many runs GitHub gives with a filter, whatever the total it says.
	maxFilteredRuns = 1000
	// maxPages is how many pages are read at most to find the runs known among those that started since.
	maxPages = 3
)

// limitedByGitHub reports whether GitHub gives only the first runs that match a filter: any but a workflow alone.
func limitedByGitHub(filter github.RunFilter) bool {
	filter.Workflow = ""
	return filter != github.RunFilter{}
}

// joinRuns adds to the newest runs those of known that follow the last one that both have. Without one there may be
// others in between: it returns newest alone, and false.
func joinRuns(newest, known []github.WorkflowRun) (runs []github.WorkflowRun, joined bool) {
	if len(known) == 0 {
		return newest, true
	}
	last := lastKnown(newest, known)
	if last < 0 {
		return newest, false
	}
	have := map[int64]bool{}
	for _, r := range newest {
		have[r.ID] = true
	}
	runs = slices.Clip(newest)
	for _, r := range known[last+1:] {
		if !have[r.ID] {
			runs = append(runs, r)
		}
	}
	return runs, true
}

// lastKnown returns the place in known of the last of its runs that runs has too, -1 if there is none.
func lastKnown(runs, known []github.WorkflowRun) int {
	have := make(map[int64]bool, len(runs))
	for _, r := range runs {
		have[r.ID] = true
	}
	for i := len(known) - 1; i >= 0; i-- {
		if have[known[i].ID] {
			return i
		}
	}
	return -1
}

// newerRuns returns how many of runs come before those older than every one known: all of them if none is known.
func newerRuns(runs, known []github.WorkflowRun) int {
	if len(known) == 0 {
		return len(runs)
	}
	oldest := known[len(known)-1].ID
	if i := slices.IndexFunc(runs, func(r github.WorkflowRun) bool { return r.ID < oldest }); i >= 0 { // IDs go up
		return i
	}
	return len(runs)
}

// appendRuns adds to runs those of more it doesn't have, as the runs shift from a page to the next when others start.
func appendRuns(runs, more []github.WorkflowRun) []github.WorkflowRun {
	have := make(map[int64]bool, len(runs))
	for _, r := range runs {
		have[r.ID] = true
	}
	runs = slices.Clip(runs)
	for _, r := range more {
		if !have[r.ID] {
			have[r.ID] = true
			runs = append(runs, r)
		}
	}
	return runs
}

// runsList is an answer to a refresh: the runs to show, of which the first fresh are as they are now, and how many
// there are.
type runsList struct {
	runs  []github.WorkflowRun
	fresh int
	total int
}

// refreshRuns returns the runs to show in place of known: the newest limit, and the older ones known, up to date if
// they hadn't completed. When too many started since to reach those known, it leaves them out. With a status in the
// filter it returns no more than limit, as those known may not have that status anymore.
func refreshRuns(api github.API, repo string, filter github.RunFilter, limit int, known []github.WorkflowRun) (
	runsList, error) {
	runs, total, err := api.ListRuns(repo, filter, limit)
	if err != nil || filter.Status != "" || len(runs) < limit {
		return runsList{runs, len(runs), total}, err
	}
	unfinished := -1 // the last run known that could have changed
	for i, r := range known {
		if r.Status != "completed" {
			unfinished = i
		}
	}
	for page := limit/runsPerPage + 1; ; page++ {
		if n := newerRuns(runs, known); n < len(runs) { // those known that GitHub didn't give are gone
			n = max(n, limit)
			return runsList{runs[:n], n, total}, nil
		}
		joined, ok := joinRuns(runs, known)
		if ok && lastKnown(runs, known) >= unfinished ||
			!ok && page > limit/runsPerPage+maxPages ||
			limitedByGitHub(filter) && page > maxFilteredRuns/runsPerPage {
			return runsList{joined, len(runs), total}, nil
		}
		more, n, err := api.ListRunsPage(repo, filter, page)
		if err != nil {
			return runsList{}, err
		}
		runs, total = appendRuns(runs, more), n
		if len(more) < runsPerPage { // GitHub has no more: those known that it didn't give are gone
			return runsList{runs, len(runs), total}, nil
		}
	}
}

// refreshHiddenRuns returns the runs a hidden repository keeps, for its icon and until it is shown again: the newest,
// from a single request, and those known if there is none in between.
func refreshHiddenRuns(api github.API, repo string, filter github.RunFilter, limit int, known []github.WorkflowRun) (
	runsList, error) {
	limit = min(limit, maxHiddenRuns)
	runs, total, err := api.ListRuns(repo, filter, limit)
	list := runsList{runs, len(runs), total}
	if err != nil || filter.Status != "" || len(runs) < limit {
		return list, err
	}
	list.runs, _ = joinRuns(runs, known)
	list.runs = list.runs[:min(len(list.runs), max(limit, len(known)))]
	return list, nil
}

// countRuns sets how many runs there are when runs replace those shown. If all had loaded, they still have.
func (v *runsView) countRuns(runs []github.WorkflowRun, total int) {
	sameEnd := v.runsEnd && len(runs) > 0 && len(v.runs) > 0 && runs[len(runs)-1].ID == v.runs[len(v.runs)-1].ID
	if sameEnd && len(v.runs) >= v.runsTotal {
		total = 0 // GitHub counts more than it has
	}
	v.runsEnd, v.runsTotal = sameEnd, max(total, len(runs))
}

// fetchOlderRuns returns the runs that follow the last of known, from the page where they should be, or one of the next
// if others started since. end is set if GitHub gives no more after them, and total is 0 if it wasn't asked.
func fetchOlderRuns(api github.API, repo string, filter github.RunFilter, known []github.WorkflowRun) (
	older []github.WorkflowRun, total int, end bool, err error) {
	first := len(known)/runsPerPage + 1
	for page := first; page < first+maxPages; page++ {
		if limitedByGitHub(filter) && page > maxFilteredRuns/runsPerPage {
			return nil, total, true, nil
		}
		runs, n, err := api.ListRunsPage(repo, filter, page)
		if err != nil {
			return nil, 0, false, err
		}
		total, end = n, len(runs) < runsPerPage
		older = runsAfter(known, runs)
		if len(older) > 0 || end {
			return older, total, end, nil
		}
	}
	return nil, total, false, nil
}

// runsAfter returns the runs of a page that are older than those known. The page can start with newer ones.
func runsAfter(known, page []github.WorkflowRun) []github.WorkflowRun {
	if len(known) == 0 || len(page) == 0 {
		return page
	}
	ids := make(map[int64]bool, len(known))
	for _, r := range known {
		ids[r.ID] = true
	}
	for i := len(page) - 1; i >= 0; i-- {
		if ids[page[i].ID] {
			return page[i+1:]
		}
	}
	if page[0].ID > known[len(known)-1].ID { // IDs go up
		return nil
	}
	return page
}

type olderRunsMsg struct {
	seq   int // the runsSeq of the list they follow
	runs  []github.WorkflowRun
	total int
	end   bool
	err   error
}

// loadOlderRuns asks for older runs once the selection is within a screenful of the last one loaded, unless GitHub has
// no more or a request for the runs is on its way.
func (v *runsView) loadOlderRuns() tea.Cmd {
	switch {
	case v.hidden, !v.runsLoaded, v.runsLoading, v.olderLoading, v.runsEnd, len(v.runs) >= v.runsTotal,
		v.runList.index < len(v.runs)-max(1, v.innerHeight(paneRuns)/2):
		return nil
	}
	v.olderLoading = true
	v.clampRuns()
	seq, api, repo, filter, known := v.runsSeq, v.api, v.repo, v.filter.request(v.commit), v.runs
	return func() tea.Msg {
		runs, total, end, err := fetchOlderRuns(api, repo, filter, known)
		return olderRunsMsg{seq: seq, runs: printableRuns(runs), total: total, end: end, err: err}
	}
}

// olderRunsLoaded adds older runs to those shown, unless the list has been asked for again since.
func (v *runsView) olderRunsLoaded(msg olderRunsMsg) {
	if msg.seq != v.runsSeq {
		return
	}
	v.olderLoading = false
	if msg.err != nil {
		if !v.hidden {
			v.status = "Can't load more runs: " + firstLine(msg.err.Error())
		}
		v.clampRuns()
		return
	}
	v.seen.add(msg.runs)
	v.runs = appendRuns(v.runs, msg.runs)
	if !v.hidden {
		v.runsWanted = len(v.runs)
	}
	v.runsEnd = msg.end
	total := msg.total
	if total == 0 {
		total = v.runsTotal
	}
	if msg.end && !limitedByGitHub(v.filter.request(v.commit)) {
		total = 0 // GitHub counted more than it has
	}
	v.runsTotal = max(total, len(v.runs))
	v.clampRuns()
}

// runsMoved shows the run the user moved to, and loads older ones near the end.
func (v *runsView) runsMoved() tea.Cmd {
	v.startedRun = 0
	v.clampRuns()
	return tea.Batch(v.runSelectionChanged(), v.loadOlderRuns())
}

// runsEndLine is the line that ends the list of the runs, "" for none.
func (v *runsView) runsEndLine() string {
	switch {
	case v.olderLoading:
		return "Loading more runs…"
	case v.runsEnd && len(v.runs) < v.runsTotal:
		return "GitHub lists only the first 1,000 runs of a filter"
	}
	return ""
}
