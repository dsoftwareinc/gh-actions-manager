package runs

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

// logSave is a job's log on its way to a file. As the files of an artifact, it stays in a hidden folder next to that
// file until it is complete.
type logSave struct {
	job  github.Job
	path string // the file to create

	mu        sync.Mutex // for the fields below and the files, which the command and cancel both use
	cancelled bool
	body      io.ReadCloser
	tmp       string
	file      *os.File
}

type logSavedMsg struct {
	save *logSave
	size int64
	err  error
}

var errFileExists = errors.New("the file already exists")

// maxLogName bounds the name of a log's file before the job's ID, in bytes.
const maxLogName = 120

// logFileName is the name of the file for a job's log: the workflow, the run's number, the job and its ID, which tells
// apart the attempts of a run, and jobs whose names become the same.
func logFileName(run github.WorkflowRun, job github.Job) string {
	name := fmt.Sprintf("%s-%d-%s", fileNamePart(run.Name, "workflow"), run.RunNumber, fileNamePart(job.Name, "job"))
	name, _ = truncateUTF8(name, maxLogName)
	return fmt.Sprintf("%s-%d.log", strings.TrimRight(name, "-."), job.ID)
}

// fileNamePart makes a name someone else chose safe in a file's name on any system.
func fileNamePart(name, fallback string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '.' && r != '_' {
			dash = true
			continue
		}
		if dash {
			b.WriteByte('-')
		}
		dash = false
		b.WriteRune(r)
	}
	if part := strings.Trim(b.String(), "-."); part != "" {
		return part
	}
	return fallback
}

// saveLog saves the log of the selected job in the current folder, or says why it can't. The log is downloaded again,
// as the one shown is cut where it is very long.
func (v *runsView) saveLog() tea.Cmd {
	run, ok := v.selectedRun()
	if !ok {
		return nil
	}
	if !v.hasToken {
		v.status = "Saving a log needs a token: run gh auth login, or pass --github-token"
		return nil
	}
	if v.status = v.noLogReason(); v.status != "" {
		return nil
	}
	save := &logSave{job: v.logJob, path: filepath.Join(v.downloadDir, logFileName(run, v.logJob))}
	switch {
	case v.downloads.logs[save.job.ID] != nil:
		v.status = "The log of " + save.job.Name + " is already being saved"
		return nil
	case exists(save.path):
		v.status = saveErrorText(save, errFileExists)
		return nil
	}
	v.downloads.logs[save.job.ID] = save
	v.status = "Saving the log of " + save.job.Name + "…"
	api, repo := v.api, v.repo
	return func() tea.Msg {
		size, err := save.run(api, repo)
		return logSavedMsg{save: save, size: size, err: err}
	}
}

func (v *runsView) logSaved(msg logSavedMsg) {
	delete(v.downloads.logs, msg.save.job.ID)
	if msg.err != nil {
		v.status = saveErrorText(msg.save, msg.err)
		return
	}
	v.status = fmt.Sprintf("Saved the log to ./%s (%s)", filepath.Base(msg.save.path), formatSize(msg.size))
}

func saveErrorText(save *logSave, err error) string {
	if errors.Is(err, errFileExists) {
		return "./" + filepath.Base(save.path) + " already exists"
	}
	reason := github.ErrorMessage(err)
	status := github.ErrorStatus(err)
	if status == http.StatusNotFound || status == http.StatusGone || errors.Is(err, github.ErrNotFound) {
		reason = logErrorText(github.ErrNotFound)
	}
	return "Can't save the log of " + save.job.Name + ": " + firstLine(reason)
}

// run downloads the log and returns its size. The file gets its name once it is complete.
func (s *logSave) run(api github.API, repo string) (size int64, err error) {
	defer s.cleanUp()
	body, err := api.JobLog(repo, s.job.ID)
	if err != nil {
		return 0, err
	}
	if err := s.begin(body); err != nil {
		return 0, err
	}
	chunk := make([]byte, downloadChunk)
	for {
		// Reading waits for the network: it is done without the lock, so that cancel doesn't wait.
		n, err := io.ReadFull(body, chunk)
		last := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
		if err != nil && !last {
			return 0, err
		}
		size += int64(n)
		if err := s.store(chunk[:n], last); err != nil || last {
			return size, err
		}
	}
}

func (s *logSave) begin(body io.ReadCloser) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.body = body
	if s.cancelled {
		return errCancelled
	}
	var err error
	if s.tmp, err = os.MkdirTemp(filepath.Dir(s.path), "."+filepath.Base(s.path)+".download-*"); err != nil {
		return err
	}
	s.file, err = os.Create(filepath.Join(s.tmp, "log"))
	return err
}

// store writes a chunk, and after the last one gives the file its name.
func (s *logSave) store(chunk []byte, last bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancelled {
		return errCancelled
	}
	if _, err := s.file.Write(chunk); err != nil || !last {
		return err
	}
	if err := s.file.Close(); err != nil {
		return err
	}
	if exists(s.path) { // renaming would replace it
		return errFileExists
	}
	return os.Rename(s.file.Name(), s.path)
}

// cancel stops the download, which writes nothing from then on, and removes its file.
func (s *logSave) cancel() {
	s.mu.Lock()
	s.cancelled = true
	s.mu.Unlock()
	s.cleanUp()
}

func (s *logSave) cleanUp() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.body != nil {
		_ = s.body.Close()
	}
	if s.file != nil {
		_ = s.file.Close()
	}
	if s.tmp != "" {
		_ = os.RemoveAll(s.tmp)
	}
}
