package workflows

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github/githubtest"
)

func noAPI() (github.API, error) {
	return nil, errors.New("the API must not be used for local repositories")
}

func onGitHub() string { return "github.com" }

func TestOpenRepoLocal(t *testing.T) {
	root := newLocalRepo(t)
	repo, err := openRepo(root, noAPI, onGitHub)
	if err != nil {
		t.Fatal(err)
	}
	if repo.IsRemote() || repo.String() != root {
		t.Errorf("got %v (remote: %v), want local %s", repo, repo.IsRemote(), root)
	}
}

func TestOpenRepoFromSubdirectoryFindsRoot(t *testing.T) {
	root := newLocalRepo(t)
	sub := filepath.Join(root, "docs", "guide")
	mustMkdir(t, sub)
	repo, err := openRepo(sub, noAPI, onGitHub)
	if err != nil {
		t.Fatal(err)
	}
	if repo.String() != root {
		t.Errorf("got %s, want %s", repo, root)
	}
}

func TestOpenRepoDirectoryOutsideGit(t *testing.T) {
	dir := t.TempDir()
	repo, err := openRepo(dir, noAPI, onGitHub)
	if err != nil {
		t.Fatal(err)
	}
	if repo.IsRemote() || repo.String() != dir {
		t.Errorf("got %v, want local %s", repo, dir)
	}
}

func TestOpenRepoRemote(t *testing.T) {
	api := githubtest.NewFake()
	api.AddFile("owner/repo", "README.md", "")
	t.Chdir(t.TempDir())
	repo, err := openRepo("owner/repo", func() (github.API, error) { return api, nil }, onGitHub)
	if err != nil {
		t.Fatal(err)
	}
	if !repo.IsRemote() || repo.String() != "owner/repo" {
		t.Errorf("got %v, want remote owner/repo", repo)
	}
}

func TestOpenRepoURL(t *testing.T) {
	api := githubtest.NewFake()
	api.AddFile("owner/repo", "README.md", "")
	getAPI := func() (github.API, error) { return api, nil }
	t.Chdir(t.TempDir())
	for _, arg := range []string{
		"https://github.com/owner/repo", "github.com/owner/repo", "https://github.com/owner/repo.git",
	} {
		repo, err := openRepo(arg, getAPI, onGitHub)
		if err != nil {
			t.Errorf("openRepo(%q): %v", arg, err)
			continue
		}
		if !repo.IsRemote() || repo.String() != "owner/repo" {
			t.Errorf("openRepo(%q) = %v, want remote owner/repo", arg, repo)
		}
	}
	onEnterprise := func() string { return "github.example.com" }
	if _, err := openRepo("https://github.com/owner/repo", getAPI, onEnterprise); err == nil ||
		!strings.Contains(err.Error(), "github.example.com") {
		t.Errorf("URL on another host: err = %v", err)
	}
}

func TestOpenRepoDirectoryNamedLikeURL(t *testing.T) {
	t.Chdir(t.TempDir())
	mustMkdir(t, filepath.FromSlash("github.com/owner/repo"))
	repo, err := openRepo("github.com/owner/repo", noAPI, onGitHub)
	if err != nil {
		t.Fatal(err)
	}
	if repo.IsRemote() {
		t.Errorf("got remote %v, want the local directory", repo)
	}
}

func TestOpenRepoRemoteNotFound(t *testing.T) {
	t.Chdir(t.TempDir())
	_, err := openRepo("owner/missing", func() (github.API, error) { return githubtest.NewFake(), nil }, onGitHub)
	if err == nil || !strings.Contains(err.Error(), "repository owner/missing not found") {
		t.Errorf("got %v", err)
	}
}

func TestOpenRepoInvalid(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, arg := range []string{"./local-but-missing", "../x", "owner/.", "-owner/repo", "/nonexistent/path/xyz", "owner", "a/b/c"} {
		if _, err := openRepo(arg, noAPI, onGitHub); err == nil {
			t.Errorf("openRepo(%q) did not fail", arg)
		}
	}
}

func TestLocalWorkflowPaths(t *testing.T) {
	root := newLocalRepo(t)
	dir := filepath.Join(root, ".github", "workflows")
	writeFile(t, filepath.Join(dir, "b.yaml"), "")
	writeFile(t, filepath.Join(dir, "notes.txt"), "")
	mustMkdir(t, filepath.Join(dir, "sub.yml"))
	paths, err := localRepo{root: root}.WorkflowPaths()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{".github/workflows/b.yaml", ".github/workflows/ci.yml"}; !slices.Equal(paths, want) {
		t.Errorf("got %v, want %v", paths, want)
	}
}

func TestLocalWorkflowPathsWithoutWorkflowsDir(t *testing.T) {
	paths, err := localRepo{root: t.TempDir()}.WorkflowPaths()
	if err != nil || len(paths) != 0 {
		t.Errorf("got %v, %v; want no paths", paths, err)
	}
}

func TestLocalReadWriteFile(t *testing.T) {
	root := newLocalRepo(t)
	repo := localRepo{root: root}
	content, err := repo.ReadFile(".github/workflows/ci.yml")
	if err != nil || string(content) != sampleWorkflow {
		t.Fatalf("got %q, %v", content, err)
	}
	updated := "name: Ünïcödé CI\n"
	if err := repo.WriteFile(".github/workflows/ci.yml", []byte(updated), "ignored"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(root, ".github", "workflows", "ci.yml")); got != updated {
		t.Errorf("got %q, want %q", got, updated)
	}
	if _, err := repo.ReadFile(".github/workflows/missing.yml"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("reading a missing workflow returned %v, want fs.ErrNotExist", err)
	}
}

func TestLocalResolveWorkflow(t *testing.T) {
	root := newLocalRepo(t)
	repo := localRepo{root: root}
	abs := filepath.Join(root, ".github", "workflows", "ci.yml")
	for _, arg := range []string{"ci.yml", ".github/workflows/ci.yml", abs} {
		if got := repo.ResolveWorkflow(arg); got != ".github/workflows/ci.yml" {
			t.Errorf("ResolveWorkflow(%q) = %q", arg, got)
		}
	}
	t.Chdir(filepath.Join(root, ".github"))
	if got := repo.ResolveWorkflow("workflows/ci.yml"); got != ".github/workflows/ci.yml" {
		t.Errorf("ResolveWorkflow relative to the working directory = %q", got)
	}
	outside := filepath.Join(t.TempDir(), "other.yml")
	writeFile(t, outside, sampleWorkflow)
	if got := repo.ResolveWorkflow(outside); got != outside {
		t.Errorf("ResolveWorkflow(%q) = %q", outside, got)
	}
	if got := repo.ResolveWorkflow("missing.yml"); got != "missing.yml" {
		t.Errorf("ResolveWorkflow(missing.yml) = %q", got)
	}
}

func TestRemoteRepo(t *testing.T) {
	api := githubtest.NewFake()
	api.AddFile("owner/repo", ".github/workflows/ci.yml", sampleWorkflow)
	api.AddFile("owner/repo", ".github/workflows/a.yaml", "name: A\n")
	api.AddFile("owner/repo", ".github/workflows/README.md", "")
	api.AddFile("owner/repo", "README.md", "")
	repo := &remoteRepo{name: "owner/repo", api: api, shas: map[string]string{}}

	paths, err := repo.WorkflowPaths()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{".github/workflows/a.yaml", ".github/workflows/ci.yml"}; !slices.Equal(paths, want) {
		t.Errorf("got %v, want %v", paths, want)
	}

	content, err := repo.ReadFile(".github/workflows/ci.yml")
	if err != nil || string(content) != sampleWorkflow {
		t.Fatalf("got %q, %v", content, err)
	}
	if err := repo.WriteFile(".github/workflows/ci.yml", []byte("updated"), "chore: update"); err != nil {
		t.Fatal(err)
	}
	// Writing a workflow that wasn't read first fetches its SHA.
	if err := repo.WriteFile(".github/workflows/a.yaml", []byte("updated a"), "chore: update"); err != nil {
		t.Fatal(err)
	}
	want := []githubtest.FilePut{
		{Repo: "owner/repo", Path: ".github/workflows/ci.yml", Message: "chore: update", Content: "updated",
			SHA: "sha-of-.github/workflows/ci.yml"},
		{Repo: "owner/repo", Path: ".github/workflows/a.yaml", Message: "chore: update", Content: "updated a",
			SHA: "sha-of-.github/workflows/a.yaml"},
	}
	if !slices.Equal(api.Puts, want) {
		t.Errorf("got puts %v, want %v", api.Puts, want)
	}
	if _, err := repo.ReadFile(".github/workflows/missing.yml"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("reading a missing workflow returned %v, want fs.ErrNotExist", err)
	}
}

func TestRemoteRepoWithoutWorkflows(t *testing.T) {
	repo := &remoteRepo{name: "owner/empty", api: githubtest.NewFake(), shas: map[string]string{}}
	paths, err := repo.WorkflowPaths()
	if err != nil || len(paths) != 0 {
		t.Errorf("got %v, %v; want no paths", paths, err)
	}
}

func TestRemoteResolveWorkflow(t *testing.T) {
	repo := &remoteRepo{name: "owner/repo"}
	tests := map[string]string{
		"ci.yml":                     ".github/workflows/ci.yml",
		".github/workflows/ci.yml":   ".github/workflows/ci.yml",
		"./.github/workflows/ci.yml": ".github/workflows/ci.yml",
		"./ci.yml":                   ".github/workflows/ci.yml",
		"./setup":                    "setup",
		"./action.yml":               "action.yml",
		"setup/":                     "setup/",
		"./":                         ".",
	}
	for arg, want := range tests {
		if got := repo.ResolveWorkflow(arg); got != want {
			t.Errorf("ResolveWorkflow(%q) = %q, want %q", arg, got, want)
		}
	}
}

func TestMain(m *testing.M) {
	// Keep tests independent of the developer's environment.
	for _, v := range []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_HOST", "NO_COLOR", "CLICOLOR_FORCE"} {
		os.Unsetenv(v)
	}
	os.Exit(m.Run())
}

func TestReadAction(t *testing.T) {
	files := map[string]string{
		"both/action.yml": "yml", "both/action.yaml": "yaml", "yaml/action.yaml": "yaml only", "action.yml": "root",
		"none/README.md": "",
	}
	local := newLocal(t, files)
	remote, api := newRemote(files)
	check := func(t *testing.T, repo repository, dir, wantPath, wantContent string) {
		t.Helper()
		p, content, err := repo.ReadAction(dir)
		if err != nil || p != wantPath || string(content) != wantContent {
			t.Errorf("ReadAction(%q) = %q, %q, %v; want %q, %q", dir, p, content, err, wantPath, wantContent)
		}
	}
	checkErr := func(t *testing.T, repo repository, dir string, want error) {
		t.Helper()
		if p, _, err := repo.ReadAction(dir); !errors.Is(err, want) {
			t.Errorf("ReadAction(%q) = %q, %v; want %v", dir, p, err, want)
		}
	}
	for name, repo := range map[string]repository{"local": local, "remote": remote} {
		t.Run(name, func(t *testing.T) {
			check(t, repo, "both", "both/action.yml", "yml")
			check(t, repo, "yaml", "yaml/action.yaml", "yaml only")
			check(t, repo, ".", "action.yml", "root")
			checkErr(t, repo, "none", fs.ErrNotExist)
			checkErr(t, repo, "missing", fs.ErrNotExist)
			calls := api.CallCount("GetFile")
			checkErr(t, repo, "../x", errOutsideRepo)
			checkErr(t, repo, "/etc", errOutsideRepo)
			if api.CallCount("GetFile") != calls {
				t.Error("a path outside the repository was requested")
			}
		})
	}

	t.Run("remote commit", func(t *testing.T) {
		check(t, remote, "both", "both/action.yml", "yml")
		if err := remote.WriteFile("both/action.yml", []byte("new"), "message"); err != nil {
			t.Fatal(err)
		}
		want := githubtest.FilePut{Repo: "owner/repo", Path: "both/action.yml", Message: "message", Content: "new",
			SHA: "sha-of-both/action.yml"}
		if !slices.Equal(api.Puts, []githubtest.FilePut{want}) {
			t.Errorf("commits %+v", api.Puts)
		}
	})

	t.Run("links", func(t *testing.T) {
		outside := t.TempDir()
		writeFile(t, filepath.Join(outside, "action.yml"), "outside")
		in := func(p string) string { return filepath.Join(local.root, filepath.FromSlash(p)) }
		symlink(t, outside, in("link-out"))
		symlink(t, filepath.Join(outside, "action.yml"), in("file-link-out/action.yml"))
		symlink(t, in("both"), in("link-in"))
		symlink(t, in("loop"), in("loop"))
		checkErr(t, local, "link-out", errOutsideRepo)
		checkErr(t, local, "file-link-out", errOutsideRepo)
		check(t, local, "link-in", "both/action.yml", "yml")
		checkErr(t, local, "loop", fs.ErrNotExist)

		root := filepath.Join(t.TempDir(), "root")
		symlink(t, local.root, root)
		check(t, localRepo{root: root}, "both", "both/action.yml", "yml")
	})

	t.Run("other repositories", func(t *testing.T) {
		in := func(p string) string { return filepath.Join(local.root, filepath.FromSlash(p)) }
		writeFile(t, in("submodule/.git"), "gitdir: ../.git/modules/submodule\n")
		writeFile(t, in("submodule/setup/action.yml"), "")
		mustMkdir(t, in("clone/.git"))
		writeFile(t, in("clone/action.yml"), "")
		checkErr(t, local, "submodule/setup", errOutsideRepo)
		checkErr(t, local, "clone", errOutsideRepo)
	})

	t.Run("not files", func(t *testing.T) {
		mustMkdir(t, filepath.Join(local.root, "folder", "action.yml"))
		checkErr(t, local, "folder", fs.ErrNotExist)
		checkErr(t, local, "both/action.yml", fs.ErrNotExist)
	})
}
