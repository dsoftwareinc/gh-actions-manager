package workflows

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/cmdutil"
	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

const workflowsDir = ".github/workflows"

// actionFiles are the names of an action's file. GitHub takes the first there is.
var actionFiles = []string{"action.yml", "action.yaml"}

// errOutsideRepo is the error of reading an action that isn't in the repository.
var errOutsideRepo = errors.New("outside the repository")

// errNoGit is the error of listing the actions of a folder outside git: nothing says what belongs to the project.
var errNoGit = errors.New("--all-actions needs a git repository")

// repository is where workflows and actions are read from and written to: a local clone or a remote GitHub repository.
// Their paths are slash-separated and relative to the repository root.
type repository interface {
	String() string
	IsRemote() bool
	WorkflowPaths() ([]string, error)
	// ReadFile returns the content of a file, or an error wrapping fs.ErrNotExist if there is none.
	ReadFile(path string) ([]byte, error)
	WriteFile(path string, content []byte, commitMsg string) error
	// ReadAction returns the path and the content of the file of the action in dir. The error wraps fs.ErrNotExist if
	// there is none, and errOutsideRepo if dir or a symbolic link leaves the repository, also for a submodule or
	// another clone inside it.
	ReadAction(dir string) (p string, content []byte, err error)
	// ActionPaths returns the paths of all the files that define an action, sorted, without symbolic links. truncated is
	// set if some may be missing, as GitHub cut the list of a remote repository's files short.
	ActionPaths() (paths []string, truncated bool, err error)
	// ResolveWorkflow turns a workflow or an action given on the command line into a path: that of a file, given by
	// its path or, in .github/workflows, by its bare name, or that of an action's folder.
	ResolveWorkflow(arg string) string
}

// openRepo opens a local directory (the enclosing git repository's root, if there is one) or a remote one, given as
// OWNER/REPO or its URL. getAPI is only called for remote repositories, and apiHost, which returns its host, after it.
func openRepo(arg string, getAPI func() (github.API, error), apiHost func() string) (repository, error) {
	if info, err := os.Stat(arg); err == nil && info.IsDir() {
		dir, err := filepath.Abs(arg)
		if err != nil {
			return nil, err
		}
		if root := cmdutil.FindGitRoot(dir); root != "" {
			return localRepo{root: root}, nil
		}
		if !cmdutil.IsRemoteRepoName(arg) {
			return localRepo{root: dir}, nil
		}
	}
	if _, _, ok := cmdutil.ParseRemoteRepo(arg); !ok {
		return nil, cmdutil.NotARepoError(arg)
	}
	api, err := getAPI()
	if err != nil {
		return nil, err
	}
	name, err := cmdutil.RemoteRepoName(arg, apiHost())
	if err != nil {
		return nil, err
	}
	if err := api.CheckRepo(name); errors.Is(err, github.ErrNotFound) {
		return nil, fmt.Errorf("repository %s not found, or the token can't access it", name)
	} else if err != nil {
		return nil, err
	}
	return &remoteRepo{name: name, api: api, shas: make(map[string]string)}, nil
}

func isYAMLFile(name string) bool {
	return strings.HasSuffix(name, ".yml") || strings.HasSuffix(name, ".yaml")
}

type localRepo struct {
	root string
}

func (r localRepo) String() string { return r.root }
func (r localRepo) IsRemote() bool { return false }

func (r localRepo) WorkflowPaths() ([]string, error) {
	entries, err := os.ReadDir(r.abs(workflowsDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, e := range entries {
		if !e.IsDir() && isYAMLFile(e.Name()) {
			paths = append(paths, path.Join(workflowsDir, e.Name()))
		}
	}
	return paths, nil
}

func (r localRepo) abs(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(r.root, filepath.FromSlash(p))
}

func (r localRepo) ReadFile(p string) ([]byte, error) {
	content, err := os.ReadFile(r.abs(p))
	if info, statErr := os.Stat(r.abs(p)); err != nil && statErr == nil && info.IsDir() {
		return nil, fmt.Errorf("%s is a folder: %w", p, fs.ErrNotExist)
	}
	return content, err
}

func (r localRepo) WriteFile(p string, content []byte, _ string) error {
	file := r.abs(p)
	info, err := os.Stat(file)
	if err != nil {
		return err
	}
	return os.WriteFile(file, content, info.Mode().Perm())
}

func (r localRepo) ReadAction(dir string) (string, []byte, error) {
	if !filepath.IsLocal(filepath.FromSlash(dir)) {
		return "", nil, fmt.Errorf("%s: %w", dir, errOutsideRepo)
	}
	root, err := filepath.EvalSymlinks(r.root)
	if err != nil {
		return "", nil, err
	}
	for _, name := range actionFiles {
		file, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(dir), name))
		if errors.Is(err, fs.ErrPermission) {
			return "", nil, err
		}
		if err != nil {
			continue // also a dir that is a file, or a link to itself
		}
		rel, err := filepath.Rel(root, file)
		if err != nil || !filepath.IsLocal(rel) || inNestedRepo(root, filepath.Dir(rel)) {
			return "", nil, fmt.Errorf("%s: %w", path.Join(dir, name), errOutsideRepo)
		}
		if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
			continue
		}
		content, err := os.ReadFile(file)
		return filepath.ToSlash(rel), content, err
	}
	return "", nil, fmt.Errorf("action %s in %s: %w", dir, r, fs.ErrNotExist)
}

// inNestedRepo reports whether dir, relative to root, is in a git repository inside the one at root: a submodule, or
// another clone.
func inNestedRepo(root, dir string) bool {
	for ; dir != "."; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(root, dir, ".git")); err == nil {
			return true
		}
	}
	return false
}

// ActionPaths looks among the files that git tracks and the new ones it doesn't ignore.
func (r localRepo) ActionPaths() ([]string, bool, error) {
	if cmdutil.FindGitRoot(r.root) == "" {
		return nil, false, errNoGit
	}
	out, err := exec.Command("git", "-C", r.root, "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
		said, _, _ := strings.Cut(string(exitErr.Stderr), "\n")
		return nil, false, fmt.Errorf("listing the files of %s: %s", r, said)
	}
	if err != nil {
		return nil, false, fmt.Errorf("listing the files of %s with git: %w", r, err)
	}
	root, err := filepath.EvalSymlinks(r.root)
	if err != nil {
		return nil, false, err
	}
	var files []string
	for _, p := range strings.Split(string(out), "\x00") {
		if !isActionFile(p) {
			continue
		}
		// A file that has been deleted is still tracked, and so is one whose folder has become a link.
		file := filepath.Join(root, filepath.FromSlash(p))
		resolved, err := filepath.EvalSymlinks(file)
		if err != nil || resolved != file {
			continue
		}
		if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() {
			files = append(files, p)
		}
	}
	return actionPaths(files), false, nil
}

// ResolveWorkflow looks for arg relative to the current directory, then to the repository root, then in
// .github/workflows. A folder counts if it has an action's file.
func (r localRepo) ResolveWorkflow(arg string) string {
	for _, candidate := range []string{arg, r.abs(arg), r.abs(path.Join(workflowsDir, filepath.ToSlash(arg)))} {
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() && !hasAction(candidate) {
			continue
		}
		abs, err := filepath.Abs(candidate)
		if err != nil {
			return candidate
		}
		if rel, err := filepath.Rel(r.root, abs); err == nil && filepath.IsLocal(rel) {
			return filepath.ToSlash(rel)
		}
		return abs
	}
	return arg
}

// hasAction reports whether a local folder has an action's file.
func hasAction(dir string) bool {
	return slices.ContainsFunc(actionFiles, func(name string) bool {
		info, err := os.Stat(filepath.Join(dir, name))
		return err == nil && info.Mode().IsRegular()
	})
}

type remoteRepo struct {
	name string
	api  github.API

	mu   sync.Mutex
	shas map[string]string // path -> blob SHA of the content last read, needed to update the file
}

func (r *remoteRepo) String() string { return r.name }
func (r *remoteRepo) IsRemote() bool { return true }

func (r *remoteRepo) WorkflowPaths() ([]string, error) {
	files, err := r.api.ListDir(r.name, workflowsDir)
	if errors.Is(err, github.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, f := range files {
		if isYAMLFile(f) {
			paths = append(paths, f)
		}
	}
	sort.Strings(paths)
	return paths, nil
}

func (r *remoteRepo) ReadFile(p string) ([]byte, error) {
	content, sha, err := r.api.GetFile(r.name, p)
	if errors.Is(err, github.ErrNotFound) {
		return nil, fmt.Errorf("%s in %s: %w", p, r.name, fs.ErrNotExist)
	}
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.shas[p] = sha
	r.mu.Unlock()
	return content, nil
}

func (r *remoteRepo) WriteFile(p string, content []byte, commitMsg string) error {
	r.mu.Lock()
	sha, ok := r.shas[p]
	r.mu.Unlock()
	if !ok {
		if _, err := r.ReadFile(p); err != nil {
			return err
		}
		r.mu.Lock()
		sha = r.shas[p]
		r.mu.Unlock()
	}
	return r.api.PutFile(r.name, p, commitMsg, content, sha)
}

func (r *remoteRepo) ReadAction(dir string) (string, []byte, error) {
	if !filepath.IsLocal(filepath.FromSlash(dir)) {
		return "", nil, fmt.Errorf("%s: %w", dir, errOutsideRepo)
	}
	for _, name := range actionFiles {
		p := path.Join(dir, name)
		content, err := r.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		return p, content, err
	}
	return "", nil, fmt.Errorf("action %s in %s: %w", dir, r, fs.ErrNotExist)
}

func (r *remoteRepo) ActionPaths() ([]string, bool, error) {
	branch, err := r.api.DefaultBranch(r.name)
	if err != nil {
		return nil, false, err
	}
	files, truncated, err := r.api.ListFiles(r.name, branch)
	return actionPaths(files), truncated, err
}

func (r *remoteRepo) ResolveWorkflow(arg string) string {
	p, prefixed := strings.CutPrefix(filepath.ToSlash(arg), "./")
	switch {
	case p == "" || p == ".":
		return "."
	case prefixed && (isActionFile(p) || !isYAMLFile(p)): // as workflows name an action
		return p
	case !strings.Contains(p, "/"):
		return path.Join(workflowsDir, p)
	}
	return p
}
