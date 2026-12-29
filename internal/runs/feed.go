package runs

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// The feed is a list of the runs that need attention in all the repositories. It only reads the runs that their views
// have loaded, all of them hidden meanwhile, which refresh as hidden ones do. Its messages to the user are in the
// status of the view shown before it.

const feedTitle = "All repositories"

// feed is the state of the list, kept while a repository is shown.
type feed struct {
	listCursor
	// The run selected, which is followed when the list changes.
	repo int
	run  int64
	help bool // its keys are shown
}

// feedRow is a run of the list.
type feedRow struct {
	repo int
	attention
}

func (r feedRow) is(repo int, run int64) bool { return r.repo == repo && r.run.ID == run }

// feedLimit is how many of the latest runs of each repository the list is made from: those a hidden view refreshes.
func (t *reposView) feedLimit() int { return min(t.repos[0].view.limit, maxHiddenRuns) }

// feedRows returns the runs that need attention: those that wait, then those that failed, then those that go on, each
// newest first.
func (t *reposView) feedRows() []feedRow {
	var rows []feedRow
	for i, r := range t.repos {
		latest := r.view.runs[:min(len(r.view.runs), t.feedLimit())]
		for _, a := range needAttention(latest) {
			rows = append(rows, feedRow{repo: i, attention: a})
		}
	}
	slices.SortStableFunc(rows, func(a, b feedRow) int {
		return cmp.Or(cmp.Compare(a.kind, b.kind), startedAt(b.run).Compare(startedAt(a.run)))
	})
	return rows
}

func countKind(rows []feedRow, kind attentionKind) int {
	n := 0
	for _, r := range rows {
		if r.kind == kind {
			n++
		}
	}
	return n
}

func (t *reposView) showFeed() {
	if t.feedShown {
		return
	}
	t.current().hide()
	t.feedShown, t.feed.help = true, false
	t.followFeed()
}

// followFeed keeps the selection on its run when the list changes, or at its place if the run has left the list.
func (t *reposView) followFeed() {
	if !t.feedShown {
		return
	}
	if i := slices.IndexFunc(t.feedRows(), func(r feedRow) bool { return r.is(t.feed.repo, t.feed.run) }); i >= 0 {
		t.feed.index = i
	}
	t.moveFeed(0)
}

func (t *reposView) moveFeed(delta int) {
	rows := t.feedRows()
	f := &t.feed
	f.index = max(0, min(f.index+delta, len(rows)-1))
	f.offset = clampOffset(f.offset, f.index, t.feedHeight(), len(rows))
	if len(rows) == 0 {
		f.repo, f.run = 0, 0
		return
	}
	f.repo, f.run = rows[f.index].repo, rows[f.index].run.ID
}

func (t *reposView) selectedFeedRow() (feedRow, bool) {
	rows := t.feedRows()
	if len(rows) == 0 {
		return feedRow{}, false
	}
	return rows[min(t.feed.index, len(rows)-1)], true
}

// feedHeight is how many runs, of two lines each, the list shows at once, above the lines that end it.
func (t *reposView) feedHeight() int {
	return max(1, (t.height-4-len(t.feedNotes()))/2)
}

// feedNotes are the lines that end the list: what it is made from, and the repositories that are missing from it. They
// take half of the window at most.
func (t *reposView) feedNotes() []string {
	var loaded, loading, filtered int
	var notes []string
	for _, r := range t.repos {
		v := r.view
		switch {
		case v.runsErr != nil:
			notes = append(notes, styleRed.Render(" "+v.repo+": "+firstLine(v.runsErrorText())))
		case !v.runsLoaded:
			loading++
		}
		if v.runsLoaded {
			loaded++
		}
		if v.filter.active() {
			filtered++
		}
	}
	if loading > 0 {
		more := "more "
		if loaded == 0 {
			more = ""
		}
		text := fmt.Sprintf(" Loading %d %s%s…", loading, more, repositoriesNoun(loading))
		notes = append(notes, styleFaint.Render(text))
	}
	if loaded > 0 {
		from := fmt.Sprintf(" From the latest %d runs of each of %d %s", t.feedLimit(), len(t.repos),
			repositoriesNoun(len(t.repos)))
		switch {
		case filtered == 1:
			from += ", 1 is filtered"
		case filtered > 1:
			from += fmt.Sprintf(", %d are filtered", filtered)
		}
		notes = slices.Insert(notes, 0, styleFaint.Render(from))
	}
	if room := max(1, (t.height-4)/2); len(notes) > room {
		notes = append(notes[:room-1], styleFaint.Render(fmt.Sprintf(" and %d more lines", len(notes)-room+1)))
	}
	return notes
}

func repositoriesNoun(n int) string {
	if n == 1 {
		return "repository"
	}
	return "repositories"
}

// openFeedRun shows the repository of the run selected, on the latest attempt of that run.
func (t *reposView) openFeedRun() tea.Cmd {
	row, ok := t.selectedFeedRow()
	if !ok {
		return nil
	}
	view := t.repos[row.repo].view
	view.selectRun(row.run.ID)
	view.setFocus(paneRuns)
	show := t.show(row.repo)
	return tea.Batch(show, wrapCmd(row.repo, view.showAttempt(0)))
}

func (t *reposView) handleFeedKey(msg tea.KeyPressMsg) tea.Cmd {
	v, key := t.current(), msg.String()
	v.status = ""
	asked := v.quitQuestionShows()
	v.quitAsked = false
	switch {
	case key == "ctrl+c", asked && key == "q":
		return tea.Quit
	case asked:
		return nil
	case key == "q":
		return v.askToQuit()
	case t.feed.help:
		t.feed.help = key != "?" && key != "esc"
		return nil
	}
	page := t.feedHeight()
	switch key {
	case "up", "k":
		t.moveFeed(-1)
	case "down", "j":
		t.moveFeed(1)
	case "pgup", "ctrl+b":
		t.moveFeed(-page)
	case "pgdown", "ctrl+f", "space":
		t.moveFeed(page)
	case "home", "g":
		t.moveFeed(-t.feed.index)
	case "end", "G":
		t.moveFeed(len(t.feedRows()))
	case "enter":
		return t.openFeedRun()
	case "r":
		t.openPicker()
	case "<":
		return t.show(len(t.repos) - 1)
	case ">":
		return t.show(0)
	case "?":
		t.feed.help = true
	case "R":
		return t.refreshAll()
	case "y":
		if row, ok := t.selectedFeedRow(); ok {
			return v.copyURL(row.run.HTMLURL)
		}
	case "m":
		return t.markFeedRun()
	}
	return nil
}

// refreshAll loads the runs of every repository, but those already on their way.
func (t *reposView) refreshAll() tea.Cmd {
	var repos []int
	for i, r := range t.repos {
		if !r.view.runsLoading {
			repos = append(repos, i)
		}
	}
	return tea.Batch(t.loadAll(repos)...)
}

// markFeedRun marks the run selected in its own view, and takes what that says to the list's footer.
func (t *reposView) markFeedRun() tea.Cmd {
	row, ok := t.selectedFeedRow()
	if !ok {
		return nil
	}
	v, view := t.current(), t.repos[row.repo].view
	cmd := view.toggleMark(row.run)
	if view != v {
		v.status, v.markStatus, view.status = view.status, view.markStatus, ""
	}
	return wrapCmd(row.repo, cmd)
}

// clickFeed selects the run clicked, or opens it if it is selected.
func (t *reposView) clickFeed(m tea.Mouse) tea.Cmd {
	if m.Button != tea.MouseLeft {
		return nil
	}
	v := t.current()
	v.status, v.quitAsked = "", false
	switch {
	case t.feed.help:
		t.feed.help = false
		return nil
	case m.Y == 0 && m.X < ansi.StringWidth(feedTitle)+3:
		t.openPicker()
		return nil
	}
	i := t.feed.offset + (m.Y-2)/2
	if m.Y < 2 || (m.Y-2)/2 >= t.feedHeight() || i >= len(t.feedRows()) || m.X < 1 || m.X >= t.width-1 {
		return nil
	}
	if i == t.feed.index {
		return t.openFeedRun()
	}
	t.moveFeed(i - t.feed.index)
	return nil
}

func (t *reposView) renderFeed() string {
	if t.width <= 0 || t.height <= 0 {
		return "Loading…"
	}
	header := t.feedHeader()
	if t.height < 3 {
		return header
	}
	title, lines := "Runs", []string(nil)
	if t.feed.help {
		title, lines = "Keys", renderHelp(feedHelp)
	} else {
		lines = t.feedLines()
	}
	return header + "\n" + box(title, lines, t.width, t.height-2, true) + "\n" + t.feedFooter()
}

func (t *reposView) feedHeader() string {
	rows := t.feedRows()
	title := styleBold.Render(" " + feedTitle + " ▾")
	for _, c := range []struct {
		kind  attentionKind
		words string
	}{{kindFailed, "failed"}, {kindRunning, "running"}, {kindWaiting, "waiting"}} {
		if n := countKind(rows, c.kind); n > 0 {
			title += styleFaint.Render(fmt.Sprintf(" · %d %s", n, c.words))
		}
	}
	loading := false
	var oldest time.Time
	for _, r := range t.repos {
		loading = loading || r.view.runsLoading
		if at := r.view.refreshedAt; !at.IsZero() && (oldest.IsZero() || at.Before(oldest)) {
			oldest = at
		}
	}
	right := ""
	switch {
	case loading:
		right = styleFaint.Render("loading…")
	case !oldest.IsZero():
		right = styleFaint.Render("updated " + oldest.In(t.current().loc).Format("15:04:05"))
	}
	return headerLine(title, right, t.width)
}

func (t *reposView) feedLines() []string {
	rows, notes := t.feedRows(), t.feedNotes()
	var lines []string
	for i := t.feed.offset; i < len(rows) && i < t.feed.offset+t.feedHeight(); i++ {
		row, view := rows[i], t.repos[rows[i].repo].view
		title, details := view.runText(row.run)
		marker := " "
		if i == t.feed.index {
			marker, title = styleAccent.Render("▌"), styleBold.Render(title)
		}
		lines = append(lines, view.runRow(row.run, marker, title, view.repo+" · "+details, t.width-2)...)
	}
	if len(rows) == 0 && !slices.ContainsFunc(t.repos, func(r repoView) bool {
		return r.view.runsErr != nil || !r.view.runsLoaded
	}) {
		lines = append(lines, " Nothing failed, runs or waits")
	}
	return append(lines, notes...)
}

func (t *reposView) feedFooter() string {
	v := t.current()
	switch {
	case v.quitQuestionShows():
		return fit(" "+v.quitQuestion(), t.width)
	case v.status != "":
		return fit(" "+v.status, t.width)
	case t.feed.help:
		return fit(styleFaint.Render(" ? close · q quit"), t.width)
	}
	hints := []string{"↑↓ select", "enter open", "r repo", "R refresh"}
	if row, ok := t.selectedFeedRow(); ok && row.run.Status != "completed" {
		hints = append(hints, "m tell me")
	}
	hints = fitHints(append(hints, "y copy URL"), []string{"? keys", "q quit"}, t.width)
	return fit(styleFaint.Render(" "+strings.Join(hints, " · ")), t.width)
}

var feedHelp = []helpSection{
	{"All repositories", [][2]string{
		{"↑ ↓, k j", "select a run that waits, failed or goes on"},
		{"pgup pgdn, g G", "page, first, last"},
		{"enter", "show the run in its repository (or click it again)"},
		{"r", "choose a repository (or click the title), / searches"},
		{"< >", "the last, the first repository"},
		{"m", "tell me when the run finishes"},
		{"y", "copy the run's URL to the clipboard"},
		{"R", "refresh every repository now"},
		{"q, ctrl+c", "quit"},
	}},
}
