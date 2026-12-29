package runs

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github/githubtest"
)

// newSaveView is a view whose selected job, test, saves its log into the folder returned.
func newSaveView(t *testing.T, api github.API) (*testView, string) {
	t.Helper()
	dir := t.TempDir()
	tv := newTestAPIView(t, api, runsViewOptions{limit: 50, downloadDir: dir, hasToken: true}, 140, 40)
	tv.press("2")
	return tv, dir
}

const savedLog = "ci-12-test-7.log"

func TestLogFileName(t *testing.T) {
	name := func(workflow, job string, id int64) string {
		return logFileName(github.WorkflowRun{Name: workflow, RunNumber: 123}, github.Job{Name: job, ID: id})
	}
	for _, tc := range []struct {
		workflow, job string
		want          string
	}{
		{"CI", "build / linux", "ci-123-build-linux-51.log"},
		{"Été_1.2", "test (ubuntu, 3.12)", "été_1.2-123-test-ubuntu-3.12-51.log"},
		{"../../etc", `..\x`, "etc-123-x-51.log"},
		{"***", "🎉", "workflow-123-job-51.log"},
		{"a\nb", "C:x", "a-b-123-c-x-51.log"},
	} {
		if got := name(tc.workflow, tc.job, 51); got != tc.want {
			t.Errorf("%q, %q: %q, want %q", tc.workflow, tc.job, got, tc.want)
		}
	}
	long := name("CI", strings.Repeat("é", 300), 51)
	if len(long) > 120+len("-51.log") || !strings.HasPrefix(long, "ci-123-éé") || !strings.HasSuffix(long, "é-51.log") {
		t.Errorf("a long name: %q", long)
	}
	if name("CI", "a/b", 1) == name("CI", "a:b", 2) {
		t.Error("two jobs share a file")
	}
}

func TestSaveLog(t *testing.T) {
	for _, pane := range []string{"2", "3"} {
		fake := newTestRunsAPI()
		tv, dir := newSaveView(t, fake)
		tv.press(pane)
		calls := fake.CallCount("JobLog")
		_, cmd := tv.Update(keyMsg("s"))
		if footer(tv) != "Saving the log of test…" {
			t.Errorf("footer %q", footer(tv))
		}
		if _, again := tv.Update(keyMsg("s")); again != nil || footer(tv) != "The log of test is already being saved" {
			t.Errorf("s twice: footer %q", footer(tv))
		}
		tv.run(cmd)
		content, err := os.ReadFile(filepath.Join(dir, savedLog))
		if err != nil || string(content) != testLog {
			t.Errorf("saved %q, %v", content, err)
		}
		if got := files(t, dir); got != savedLog {
			t.Errorf("files: %s", got)
		}
		if want := "Saved the log to ./" + savedLog + " (" + formatSize(int64(len(testLog))) + ")"; footer(tv) != want {
			t.Errorf("footer %q, want %q", footer(tv), want)
		}
		if n := fake.CallCount("JobLog") - calls; n != 1 {
			t.Errorf("%d requests", n)
		}
	}
	tv, dir := newSaveView(t, newTestRunsAPI())
	tv.press("1", "s")
	if got := files(t, dir); got != "" || tv.status != "" {
		t.Errorf("s in the runs pane: files %q, status %q", got, tv.status)
	}
}

func TestSaveNeverOverwrites(t *testing.T) {
	fake := newTestRunsAPI()
	tv, dir := newSaveView(t, fake)
	_, cmd := tv.Update(keyMsg("s"))
	path := filepath.Join(dir, savedLog)
	if err := os.WriteFile(path, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		content, _ := os.ReadFile(path)
		if string(content) != "mine" || files(t, dir) != savedLog || footer(tv) != "./"+savedLog+" already exists" {
			t.Errorf("content %q, files %s, footer %q", content, files(t, dir), footer(tv))
		}
	}
	tv.run(cmd) // it appeared meanwhile
	check()
	calls := fake.CallCount("JobLog")
	tv.press("s")
	check()
	if fake.CallCount("JobLog") != calls {
		t.Error("the log was downloaded for nothing")
	}
}

// brokenLogs is a github.API whose logs stop halfway once broken is set.
type brokenLogs struct {
	*githubtest.Fake
	broken bool
}

func (b *brokenLogs) JobLog(repo string, jobID int64) (io.ReadCloser, error) {
	body, err := b.Fake.JobLog(repo, jobID)
	if err != nil || !b.broken {
		return body, err
	}
	return io.NopCloser(failingReader{strings.NewReader("half")}), nil
}

func TestSaveFails(t *testing.T) {
	const want = "Can't save the log of test: "
	api := &brokenLogs{Fake: newTestRunsAPI()}
	tv, dir := newSaveView(t, api)
	check := func(name string) {
		t.Helper()
		tv.press("s")
		if !strings.HasPrefix(footer(tv), want) || files(t, dir) != "" || len(tv.downloads.logs) != 0 {
			t.Errorf("%s: footer %q, files %s", name, footer(tv), files(t, dir))
		}
	}
	api.broken = true
	check("halfway")
	api.broken = false
	api.Errs["JobLog"] = errors.New("boom")
	check("request")
	delete(api.Errs, "JobLog")
	tv.downloadDir = filepath.Join(dir, "missing")
	check("folder")
}

func TestSaveNotPossible(t *testing.T) {
	tv, dir := newSaveView(t, newTestRunsAPI())
	for _, tc := range []struct{ keys, want string }{
		{"3 v s", "v shows the log again"}, {"v F s", "F shows the log again"},
		{"F 1 down 2 s", "GitHub provides the log of a job once it has completed"},
	} {
		if tv.press(strings.Fields(tc.keys)...); footer(tv) != tc.want {
			t.Errorf("%s: footer %q, want %q", tc.keys, footer(tv), tc.want)
		}
	}
	tv = newTestView(t, newTestRunsAPI(), 140, 30)
	tv.downloadDir = dir
	tv.press("2", "s")
	if want := "Saving a log needs a token: run gh auth login, or pass --github-token"; footer(tv) != want {
		t.Errorf("footer %q", footer(tv))
	}
	if got := files(t, dir); got != "" {
		t.Errorf("files: %s", got)
	}
}

func TestQuitWhileSaving(t *testing.T) {
	tv, dir := newSaveView(t, newTestRunsAPI())
	_, cmd := tv.Update(keyMsg("s"))
	tv.press("q")
	if tv.quit || footer(tv) != "test's log is still downloading: q again to quit and drop it" {
		t.Errorf("quit %v, footer %q", tv.quit, footer(tv))
	}
	tv.downloads.active[50] = &download{artifact: artifact(50, "app")}
	if footer(tv) != "app, test's log are still downloading: q again to quit and drop them" {
		t.Errorf("footer %q", footer(tv))
	}
	delete(tv.downloads.active, 50)
	tv.press("q")
	if !tv.quit {
		t.Error("q twice should quit")
	}
	tv.downloads.stop()
	if msg, ok := cmd().(logSavedMsg); !ok || msg.err == nil || files(t, dir) != "" {
		t.Errorf("after the end: %+v, files %s", msg, files(t, dir))
	}

	// Stopped halfway, it leaves nothing either.
	save := &logSave{job: testJob(), path: filepath.Join(dir, savedLog)}
	halfway := &stoppingLogs{Fake: newTestRunsAPI(), stop: save.cancel}
	if _, err := save.run(halfway, "owner/repo"); err == nil || files(t, dir) != "" {
		t.Errorf("halfway: error %v, files %s", err, files(t, dir))
	}
}

// stoppingLogs is a github.API whose logs call stop once they have been read in part.
type stoppingLogs struct {
	*githubtest.Fake
	stop func()
}

func (s *stoppingLogs) JobLog(string, int64) (io.ReadCloser, error) {
	return io.NopCloser(io.MultiReader(strings.NewReader("half"), readerFunc(func([]byte) (int, error) {
		s.stop()
		return 0, io.EOF
	}))), nil
}

type readerFunc func(p []byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestReposSaveLog(t *testing.T) {
	dir := t.TempDir()
	tr := newTestRepos(t, newReposAPI(), runsViewOptions{downloadDir: dir, hasToken: true}, 160, 30, "o/a", "o/b")
	tr.press("2")
	_, cmd := tr.Update(keyMsg("s"))
	tr.press(">", "q")
	if tr.quit || !strings.Contains(tr.footer(), "test's log is still downloading") {
		t.Errorf("quit %v, footer %q", tr.quit, tr.footer())
	}
	tr.press("1")
	tr.run(tea.Batch(cmd))
	if got := files(t, dir); got != savedLog || len(tr.view().downloads.logs) != 0 {
		t.Errorf("files: %s", got)
	}
}
