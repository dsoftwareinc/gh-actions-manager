package workflows

import (
	"bytes"
	"errors"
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
				actions, skipped, err := loadActions(app, repo, workflows)
				if err != nil {
					t.Fatal(err)
				}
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
	actions, _, err := loadActions(app, repo, workflows)
	if err != nil || len(actions) != 1 || actions[0].Path != "a/action.yml" || actions[0].Name != "a/action.yml" {
		t.Errorf("got %+v, %v", actions, err)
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
	if _, _, err := loadActions(app, repo, workflows); err == nil || !strings.Contains(err.Error(), "server error") {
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
