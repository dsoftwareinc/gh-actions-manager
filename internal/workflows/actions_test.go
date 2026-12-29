package workflows

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/cmdutil"
	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github/githubtest"
)

// usingWorkflow is a workflow whose steps use these.
func usingWorkflow(uses ...string) string {
	content := "name: CI\njobs:\n  a:\n    steps:\n      - run: echo hello\n"
	for _, u := range uses {
		content += "      - uses: " + u + "\n"
	}
	return content
}

func TestLoadActions(t *testing.T) {
	const ci, a, b = ".github/workflows/ci.yml", ".github/actions/a", ".github/actions/b"
	for _, tc := range []struct {
		name     string
		files    map[string]string
		want     []string // paths
		skipped  int
		warnings []string // parts of the warnings, one each
	}{
		{name: "nested", files: map[string]string{ci: usingWorkflow("./" + b),
			b + "/action.yml": compositeAction("B", "./"+a), a + "/action.yaml": compositeAction("A")},
			want: []string{a + "/action.yaml", b + "/action.yml"}},
		{name: "each other", files: map[string]string{ci: usingWorkflow("./" + a),
			a + "/action.yml": compositeAction("A", "./"+b), b + "/action.yml": compositeAction("B", "./"+a)},
			want: []string{a + "/action.yml", b + "/action.yml"}},
		{name: "two paths", files: map[string]string{ci: usingWorkflow("./a", "./b/../a", "./a/"),
			"a/action.yml": compositeAction("A")}, want: []string{"a/action.yml"}},
		{name: "unused root", files: map[string]string{ci: usingWorkflow(), "action.yaml": compositeAction("Root")},
			want: []string{"action.yaml"}},
		{name: "used root", files: map[string]string{ci: usingWorkflow("./"), "action.yml": compositeAction("Root")},
			want: []string{"action.yml"}},
		{name: "no root", files: map[string]string{ci: usingWorkflow()}},
		{name: "used missing root", files: map[string]string{ci: usingWorkflow("./")},
			warnings: []string{"not found in the repository"}},
		{name: "reusable workflow", files: map[string]string{
			ci: "jobs:\n  a:\n    uses: ./.github/workflows/x.yml\n", ".github/workflows/x.yml": usingWorkflow()}},
		{name: "JavaScript", files: map[string]string{ci: usingWorkflow("./js"), "js/action.yml": javaScriptAction}},
		{name: "broken", files: map[string]string{ci: usingWorkflow("./a", "./b"), "a/action.yml": "runs: [",
			"b/action.yml": compositeAction("B")}, want: []string{"b/action.yml"}, skipped: 1,
			warnings: []string{"Skipping a/action.yml, it is not a valid action"}},
		{name: "missing", files: map[string]string{ci: usingWorkflow("./missing"),
			".github/workflows/other.yml": usingWorkflow("./missing")},
			warnings: []string{"./missing"}},
		{name: "outside", files: map[string]string{ci: usingWorkflow("./../elsewhere", "./a"),
			"a/action.yml": compositeAction("A")}, want: []string{"a/action.yml"},
			warnings: []string{"outside the repository"}},
	} {
		remote, api := newRemote(tc.files)
		for kind, repo := range map[string]repository{"local": newLocal(t, tc.files), "remote": remote} {
			t.Run(tc.name+", "+kind, func(t *testing.T) {
				var stderr bytes.Buffer
				app := cmdutil.New(&stderr, &stderr, false, false)
				workflows, _, err := loadWorkflows(app, repo)
				if err != nil {
					t.Fatal(err)
				}
				own, err := loadActions(app, repo, workflows)
				if err != nil {
					t.Fatal(err)
				}
				actions, skipped := own.actions, own.skipped
				var paths []string
				for _, action := range actions {
					paths = append(paths, action.Path)
					if !action.Action {
						t.Errorf("%s isn't marked as an action", action.Path)
					}
				}
				if !slices.Equal(paths, tc.want) || skipped != tc.skipped {
					t.Errorf("got %q, %d skipped; want %q, %d", paths, skipped, tc.want, tc.skipped)
				}
				if got := strings.Count(stderr.String(), "WARNING"); got != len(tc.warnings) {
					t.Errorf("%d warnings, want %d:\n%s", got, len(tc.warnings), stderr.String())
				}
				for _, w := range tc.warnings {
					if !strings.Contains(stderr.String(), w) {
						t.Errorf("no warning with %q:\n%s", w, stderr.String())
					}
				}
			})
		}
		if tc.name == "each other" {
			// The three files, once each, then the root's two names.
			if got := api.CallCount("GetFile"); got != 5 {
				t.Errorf("%d files requested, want 5", got)
			}
		}
	}
}

func TestLoadActionsThroughALink(t *testing.T) {
	repo := newLocal(t, map[string]string{
		".github/workflows/ci.yml": usingWorkflow("./link", "./a"), "a/action.yml": compositeAction("")})
	symlink(t, filepath.Join(repo.root, "a"), filepath.Join(repo.root, "link"))
	app := cmdutil.New(&bytes.Buffer{}, &bytes.Buffer{}, false, false)
	workflows, _, err := loadWorkflows(app, repo)
	if err != nil {
		t.Fatal(err)
	}
	own, err := loadActions(app, repo, workflows)
	if err != nil || len(own.actions) != 1 || own.actions[0].Path != "a/action.yml" ||
		own.actions[0].Name != "a/action.yml" {
		t.Errorf("got %+v, %v", own, err)
	}
}

func TestLoadActionsStopsAtAnAPIError(t *testing.T) {
	repo, api := newRemote(map[string]string{".github/workflows/ci.yml": usingWorkflow("./a")})
	app := cmdutil.New(&bytes.Buffer{}, &bytes.Buffer{}, false, false)
	workflows, _, err := loadWorkflows(app, repo)
	if err != nil {
		t.Fatal(err)
	}
	api.Errs["GetFile"] = errors.New("server error")
	if _, err := loadActions(app, repo, workflows); err == nil || !strings.Contains(err.Error(), "server error") {
		t.Errorf("err = %v", err)
	}
}

const setupAction = ".github/actions/setup/action.yml"

// setupFiles are those of a repository whose workflow uses an action of its own.
func setupFiles() map[string]string {
	return map[string]string{
		".github/workflows/ci.yml": usingWorkflow("actions/checkout@v3.5.0", "./.github/actions/setup"),
		setupAction:                compositeAction("Set up the project", "actions/setup-python@v4.0.0"),
	}
}

func TestUpdateActionsComposite(t *testing.T) {
	want := ".github/workflows/ci.yml (CI):\n" +
		"\tactions/checkout            v3.5.0 ==> v4.0.0\n" +
		".github/actions/setup/action.yml (Set up the project):\n" +
		"\tactions/setup-python        v4.0.0 ==> v5.1.0\n"
	updated := strings.Replace(setupFiles()[setupAction], "v4.0.0", "v5.1.0", 1)

	repo := newLocal(t, setupFiles())
	file := filepath.Join(repo.root, filepath.FromSlash(setupAction))
	res := runCmd(t, releasesAPI("v4.0.0", "v5.1.0"), "token", "--repo", repo.root, "update-actions")
	if res.err != nil || res.stdout != want {
		t.Errorf("stdout =\n%s\nwant:\n%s\n%v", res.stdout, want, res.err)
	}
	res = runCmd(t, releasesAPI("v4.0.0", "v5.1.0"), "token", "--repo", repo.root, "update-actions", "--update")
	wantUpdate := want + "Updated workflow in .github/workflows/ci.yml\nUpdated .github/actions/setup/action.yml\n"
	if res.err != nil || res.stdout != wantUpdate {
		t.Errorf("stdout =\n%s\nwant:\n%s\n%v", res.stdout, wantUpdate, res.err)
	}
	if got := readFile(t, file); got != updated {
		t.Errorf("action =\n%s", got)
	}
	if got := readFile(t, ciPath(repo.root)); !strings.Contains(got, "actions/checkout@v4.0.0") {
		t.Errorf("workflow =\n%s", got)
	}

	t.Chdir(t.TempDir())
	api := releasesAPI("v4.0.0", "v5.1.0")
	for p, content := range setupFiles() {
		api.AddFile("owner/repo", p, content)
	}
	res = runCmd(t, api, "token", "--repo", "owner/repo", "update-actions", "-u", "--commit-msg", "ci: bump")
	if res.err != nil || !strings.Contains(res.stdout, "Committed changes to owner/repo:"+setupAction+"\n") ||
		!strings.Contains(res.stdout, "Committed changes to workflow in owner/repo:.github/workflows/ci.yml\n") {
		t.Errorf("stdout =\n%s\n%v", res.stdout, res.err)
	}
	if len(api.Puts) != 2 {
		t.Fatalf("%d commits, want one per file: %+v", len(api.Puts), api.Puts)
	}
	wantPut := githubtest.FilePut{Repo: "owner/repo", Path: setupAction, Message: "ci: bump", Content: updated,
		SHA: "sha-of-" + setupAction}
	if api.Puts[1] != wantPut {
		t.Errorf("commit %+v, want %+v", api.Puts[1], wantPut)
	}
}

func TestUpdateActionsCompositeMajorAndPin(t *testing.T) {
	repo := newLocal(t, setupFiles())
	file := filepath.Join(repo.root, filepath.FromSlash(setupAction))
	res := runCmd(t, releasesAPI("v4.0.0", "v5.1.0"), "token", "--repo", repo.root, "-m", "update-actions", "-u")
	if got := readFile(t, file); res.err != nil || !strings.Contains(got, "actions/setup-python@v5\n") {
		t.Errorf("-m: action =\n%s\n%v", got, res.err)
	}

	writeFile(t, file, compositeAction("Pinned", "actions/checkout@"+shaA+" # v2.1.0"))
	writeFile(t, ciPath(repo.root), usingWorkflow("./.github/actions/setup"))
	res = runCmd(t, shaPinnedAPI("v3.0.0", 1, map[string]int{shaA: 30}), "token", "--repo", repo.root, "update-actions",
		"-u")
	want := compositeAction("Pinned", "actions/checkout@"+shaR+" # v3.0.0")
	if got := readFile(t, file); res.err != nil || got != want {
		t.Errorf("pin: action =\n%s\nwant:\n%s\n%v", got, want, res.err)
	}
}

func TestUpdateActionsRootAction(t *testing.T) {
	repo := newLocal(t, map[string]string{"action.yml": compositeAction("Root", "actions/checkout@v3.5.0")})
	res := runCmd(t, releasesAPI("v4.0.0", "v4.0.0"), "token", "--repo", repo.root, "update-actions")
	if res.err != nil || !strings.Contains(res.stdout, "v3.5.0 ==> v4.0.0") ||
		strings.Contains(res.stderr, "No workflows found") {
		t.Errorf("stdout = %q, stderr = %q, %v", res.stdout, res.stderr, res.err)
	}
	res = runCmd(t, releasesAPI("v4.0.0", "v4.0.0"), "token", "--repo", repo.root, "update-actions", "--check")
	if res.err == nil || !strings.Contains(res.err.Error(), "updates are available") {
		t.Errorf("--check: %v", res.err)
	}
	res = runCmd(t, releasesAPI("v3.5.0", "v4.0.0"), "token", "--repo", repo.root, "update-actions", "--check")
	if res.err != nil {
		t.Errorf("--check, up to date: %v", res.err)
	}

	repo = newLocal(t, map[string]string{"action.yml": javaScriptAction})
	res = runCmd(t, githubtest.NewFake(), "token", "--repo", repo.root, "update-actions")
	if res.err != nil || !strings.Contains(res.stderr, "No workflows found") {
		t.Errorf("JavaScript: stderr = %q, %v", res.stderr, res.err)
	}
	res = runCmd(t, githubtest.NewFake(), "token", "--repo", repo.root, "update-actions", "--check")
	if res.err == nil || !strings.Contains(res.err.Error(), "no workflows found") {
		t.Errorf("JavaScript, --check: %v", res.err)
	}
}

func TestActionPaths(t *testing.T) {
	got := actionPaths([]string{"b/action.yaml", "b/action.yml", "a/action.yaml", "action.yml", "a/action.yaml",
		".github/workflows/action.yml", "a/README.md"})
	if want := []string{"a/action.yaml", "action.yml", "b/action.yml"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLocalActionPaths(t *testing.T) {
	repo := newGitRepo(t, map[string]string{
		"tracked/action.yml": "", "deleted/action.yml": "", "renamed/action.yml": "", "moved/action.yml": "",
		".gitignore": "node_modules\n"})
	in := func(p string) string { return filepath.Join(repo.root, filepath.FromSlash(p)) }
	git(t, repo.root, "", "add", ".")
	for _, p := range []string{"new/action.yml", "mise à jour/action.yml", "node_modules/x/action.yml",
		"renamed/action.yaml"} {
		writeFile(t, in(p), "")
	}
	for _, p := range []string{"deleted", "renamed/action.yml", "moved"} {
		if err := os.RemoveAll(in(p)); err != nil {
			t.Fatal(err)
		}
	}
	// A file with a merge conflict is in the index once per side.
	blob := git(t, repo.root, "conflict", "hash-object", "-w", "--stdin")
	var stages string
	for stage := range 3 {
		stages += fmt.Sprintf("100644 %s %d\tconflict/action.yml\n", blob, stage+1)
	}
	git(t, repo.root, stages, "update-index", "--index-info")
	writeFile(t, in("conflict/action.yml"), "")
	symlink(t, in("tracked/action.yml"), in("link/action.yml"))
	outside := t.TempDir() // which takes the place of a tracked folder
	writeFile(t, filepath.Join(outside, "action.yml"), "")
	symlink(t, outside, in("moved"))

	want := []string{"conflict/action.yml", "mise à jour/action.yml", "new/action.yml", "renamed/action.yaml",
		"tracked/action.yml"}
	got, truncated, err := repo.ActionPaths()
	if err != nil || truncated || !slices.Equal(got, want) {
		t.Errorf("got %q, truncated %v, %v; want %q", got, truncated, err, want)
	}

	if _, _, err := (localRepo{root: t.TempDir()}).ActionPaths(); !errors.Is(err, errNoGit) {
		t.Errorf("outside git: %v", err)
	}
	_, _, err = newLocal(t, nil).ActionPaths()
	if err == nil || errors.Is(err, errNoGit) || !strings.Contains(err.Error(), "not a git repository") {
		t.Errorf("a .git that git refuses: %v", err)
	}
}

func TestRemoteActionPaths(t *testing.T) {
	repo, api := newRemote(map[string]string{"a/action.yml": "", "README.md": "", "action.yaml": ""})
	for _, api.FilesTruncated = range []bool{false, true} {
		got, truncated, err := repo.ActionPaths()
		if want := []string{"a/action.yml", "action.yaml"}; err != nil || !slices.Equal(got, want) ||
			truncated != api.FilesTruncated {
			t.Errorf("got %q, truncated %v, %v; want %q, %v", got, truncated, err, want, api.FilesTruncated)
		}
	}
	if n := api.CallCount("ListFiles"); n != 2 {
		t.Errorf("%d requests for 2 lists", n)
	}
}

// publishedFiles are those of a repository that publishes actions, only one of which its workflow uses.
func publishedFiles() map[string]string {
	return map[string]string{
		".github/workflows/ci.yml": usingWorkflow("actions/checkout@v3.5.0", "./used"),
		"used/action.yml":          compositeAction("Used", "actions/checkout@v3.5.0"),
		"other/action.yml":         compositeAction("Other", "actions/checkout@v3.5.0"),
		"js/action.yml":            javaScriptAction,
	}
}

func remoteWith(api *githubtest.Fake, files map[string]string) *githubtest.Fake {
	for p, content := range files {
		api.AddFile("owner/repo", p, content)
	}
	return api
}

func TestUpdateActionsAll(t *testing.T) {
	want := ""
	for _, file := range []string{".github/workflows/ci.yml (CI)", "other/action.yml (Other)", "used/action.yml (Used)"} {
		want += file + ":\n\tactions/checkout        v3.5.0 ==> v4.0.0\n"
	}
	root := newGitRepo(t, publishedFiles()).root
	api := remoteWith(releasesAPI("v4.0.0", "v4.0.0"), publishedFiles())
	t.Chdir(t.TempDir())
	for _, repo := range []string{root, "owner/repo"} {
		res := runCmd(t, api, "token", "--repo", repo, "update-actions", "--all-actions")
		if res.err != nil || res.stdout != want || strings.Contains(res.stderr, "--all-actions") {
			t.Errorf("%s: stdout =\n%s\nwant:\n%s\nstderr: %s\n%v", repo, res.stdout, want, res.stderr, res.err)
		}
		res = runCmd(t, api, "token", "--repo", repo, "update-actions", "--all-actions", "--update", "--commit-msg", "ci: x")
		if res.err != nil {
			t.Errorf("%s: %v", repo, res.err)
		}
	}
	for p, content := range publishedFiles() {
		updated := strings.ReplaceAll(content, "v3.5.0", "v4.0.0")
		if got := readFile(t, filepath.Join(root, filepath.FromSlash(p))); got != updated {
			t.Errorf("%s =\n%s", p, got)
		}
	}
	var commits []string
	for _, put := range api.Puts {
		commits = append(commits, put.Path+": "+put.Message)
	}
	wantCommits := []string{".github/workflows/ci.yml: ci: x", "other/action.yml: ci: x", "used/action.yml: ci: x"}
	if !slices.Equal(commits, wantCommits) {
		t.Errorf("commits %q, want %q", commits, wantCommits)
	}
}

func TestUpdateActionsAllMajorAndPin(t *testing.T) {
	repo := newGitRepo(t, publishedFiles())
	other := filepath.Join(repo.root, "other", "action.yml")
	res := runCmd(t, releasesAPI("v4.0.0", "v4.0.0"), "token", "--repo", repo.root, "-m", "update-actions",
		"--all-actions", "-u")
	if got := readFile(t, other); res.err != nil || !strings.Contains(got, "actions/checkout@v4\n") {
		t.Errorf("-m: action =\n%s\n%v", got, res.err)
	}
	repo = newGitRepo(t, map[string]string{"other/action.yml": compositeAction("", "actions/checkout@"+shaA+" # v2.1.0")})
	res = runCmd(t, shaPinnedAPI("v3.0.0", 1, map[string]int{shaA: 30}), "token", "--repo", repo.root, "update-actions",
		"--all-actions", "-u")
	got, want := readFile(t, filepath.Join(repo.root, "other", "action.yml")),
		compositeAction("", "actions/checkout@"+shaR+" # v3.0.0")
	if res.err != nil || got != want {
		t.Errorf("pin: action =\n%s\nwant:\n%s\n%v", got, want, res.err)
	}
}

func TestUpdateActionsAllOutsideGit(t *testing.T) {
	root := t.TempDir()
	writeFile(t, ciPath(root), sampleWorkflow)
	res := runCmd(t, releasesAPI("v4.0.0", "v4.0.0"), "token", "--repo", root, "update-actions", "--all-actions")
	if res.err == nil || res.err.Error() != "--all-actions needs a git repository" || res.apiCreated {
		t.Errorf("err = %v, API created: %v", res.err, res.apiCreated)
	}
}

func TestUpdateActionsAllTruncated(t *testing.T) {
	t.Chdir(t.TempDir())
	api := remoteWith(releasesAPI("v3.5.0", "v4.0.0"), publishedFiles())
	api.FilesTruncated = true
	res := runCmd(t, api, "token", "--repo", "owner/repo", "update-actions", "--all-actions")
	if res.err != nil || !strings.Contains(res.stdout, "other/action.yml (Other)") || !strings.Contains(res.stderr,
		"GitHub listed only a part of the files of owner/repo: some actions may be missing, a local clone finds them all") {
		t.Errorf("stdout = %q, stderr = %q, %v", res.stdout, res.stderr, res.err)
	}
	res = runCmd(t, api, "token", "--repo", "owner/repo", "update-actions", "--all-actions", "--check")
	if res.err == nil || !strings.Contains(res.err.Error(), "not every action could be checked") {
		t.Errorf("--check: %v", res.err)
	}
}

func TestUpdateActionsAllBroken(t *testing.T) {
	files := publishedFiles()
	files["other/action.yml"] = "runs: ["
	files["used/action.yml"] = "runs: [" // also found through the workflow, and counted once
	root := newGitRepo(t, files).root
	res := runCmd(t, releasesAPI("v3.5.0", "v4.0.0"), "token", "--repo", root, "update-actions", "--all-actions",
		"--check")
	if res.err == nil || !strings.Contains(res.err.Error(), "2 files could not be checked") {
		t.Errorf("err = %v", res.err)
	}
	for _, p := range []string{"other/action.yml", "used/action.yml"} {
		if n := strings.Count(res.stderr, "Skipping "+p+", it is not a valid action"); n != 1 {
			t.Errorf("%d warnings about %s:\n%s", n, p, res.stderr)
		}
	}
}

func TestUpdateActionsLeftOut(t *testing.T) {
	const one = "1 action that no workflow uses was not checked: add --all-actions to check it\n"
	const two = "2 actions that no workflow uses were not checked: add --all-actions to check them\n"
	update := func(api *githubtest.Fake, repo string, args ...string) cmdResult {
		t.Helper()
		return runCmd(t, api, "token", append([]string{"--repo", repo, "update-actions"}, args...)...)
	}
	files := publishedFiles()
	root := newGitRepo(t, files).root
	res := update(releasesAPI("v4.0.0", "v4.0.0"), root, "--update")
	if res.err != nil || !strings.HasSuffix(res.stderr, one) {
		t.Errorf("stderr = %q, %v", res.stderr, res.err)
	}
	if got := readFile(t, filepath.Join(root, "other", "action.yml")); got != files["other/action.yml"] {
		t.Errorf("an action that no workflow uses was updated:\n%s", got)
	}

	files["another/action.yaml"], files["broken/action.yml"] = compositeAction(""), "runs: ["
	res = update(releasesAPI("v4.0.0", "v4.0.0"), newGitRepo(t, files).root, "--check")
	if res.err == nil || !strings.HasSuffix(res.stderr, two) || strings.Contains(res.stderr, "broken") {
		t.Errorf("--check: stderr = %q, %v", res.stderr, res.err)
	}
	delete(files, ".github/workflows/ci.yml")
	delete(files, "used/action.yml")
	res = update(releasesAPI("v4.0.0", "v4.0.0"), newGitRepo(t, files).root)
	if res.err != nil || !strings.Contains(res.stderr, "No workflows found") || !strings.HasSuffix(res.stderr, two) {
		t.Errorf("without workflows: stderr = %q, %v", res.stderr, res.err)
	}

	quiet := func(name string, res cmdResult) {
		t.Helper()
		if res.err != nil || strings.Contains(res.stderr, "all-actions") {
			t.Errorf("%s: stderr = %q, %v", name, res.stderr, res.err)
		}
	}
	allUsed := publishedFiles()
	delete(allUsed, "other/action.yml")
	quiet("all used", update(releasesAPI("v4.0.0", "v4.0.0"), newGitRepo(t, allUsed).root))
	quiet("a .git that git refuses", update(releasesAPI("v4.0.0", "v4.0.0"), newLocal(t, publishedFiles()).root))
	outside := t.TempDir()
	writeFile(t, ciPath(outside), sampleWorkflow)
	writeFile(t, filepath.Join(outside, "other", "action.yml"), compositeAction(""))
	quiet("outside git", update(releasesAPI("v4.0.0", "v4.0.0"), outside))
	t.Chdir(t.TempDir())
	api := remoteWith(releasesAPI("v4.0.0", "v4.0.0"), publishedFiles())
	quiet("remote", update(api, "owner/repo"))
	if n := api.CallCount("ListFiles"); n != 0 {
		t.Errorf("%d requests for the files of a remote repository", n)
	}
}

func TestUpdateActionsWithoutGit(t *testing.T) {
	root := newGitRepo(t, publishedFiles()).root
	t.Setenv("PATH", t.TempDir())
	res := runCmd(t, releasesAPI("v4.0.0", "v4.0.0"), "token", "--repo", root, "update-actions")
	if res.err != nil || strings.Contains(res.stderr, "all-actions") || strings.Contains(res.stderr, "git\"") {
		t.Errorf("stderr = %q, %v", res.stderr, res.err)
	}
	res = runCmd(t, releasesAPI("v4.0.0", "v4.0.0"), "token", "--repo", root, "update-actions", "--all-actions")
	if res.err == nil || !strings.Contains(res.err.Error(), "git") {
		t.Errorf("--all-actions: %v", res.err)
	}
}

func TestOnlyUpdateActionsTakesAllActions(t *testing.T) {
	root := newLocalRepo(t)
	for _, args := range [][]string{{"list-actions", "ci.yml"}, {"list-workflows"}} {
		res := runCmd(t, githubtest.NewFake(), "", append([]string{"--repo", root}, append(args, "--all-actions")...)...)
		if res.err == nil || !strings.Contains(res.err.Error(), "unknown flag: --all-actions") {
			t.Errorf("%v: %v", args, res.err)
		}
	}
}
