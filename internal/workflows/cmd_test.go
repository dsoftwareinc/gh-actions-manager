package workflows

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github/githubtest"
)

func ciPath(root string) string { return filepath.Join(root, ".github", "workflows", "ci.yml") }

func TestListWorkflowsLocal(t *testing.T) {
	root := newLocalRepo(t)
	writeFile(t, filepath.Join(root, ".github", "workflows", "no-name.yml"), "on: [push]\njobs: {}\n")
	writeFile(t, filepath.Join(root, ".github", "workflows", "broken.yml"), "jobs: [")
	writeFile(t, filepath.Join(root, "action.yml"), compositeAction("Root"))
	res := runCmd(t, githubtest.NewFake(), "", "--repo", root, "list-workflows")
	if res.err != nil {
		t.Fatal(res.err)
	}
	want := ".github/workflows/ci.yml - CI\n.github/workflows/no-name.yml - .github/workflows/no-name.yml\n"
	if res.stdout != want {
		t.Errorf("stdout = %q, want %q", res.stdout, want)
	}
	if !strings.Contains(res.stderr, "Skipping .github/workflows/broken.yml") {
		t.Errorf("stderr = %q, want a warning about broken.yml", res.stderr)
	}
	if res.apiCreated || strings.Contains(res.stderr, "token not provided") {
		t.Error("local list-workflows should not need the API")
	}
}

func TestListWorkflowsRemote(t *testing.T) {
	api := githubtest.NewFake()
	api.AddFile("owner/repo", ".github/workflows/ci.yml", sampleWorkflow)
	t.Chdir(t.TempDir())
	res := runCmd(t, api, "token", "--repo", "owner/repo", "list-workflows")
	if res.err != nil {
		t.Fatal(res.err)
	}
	if res.stdout != ".github/workflows/ci.yml - CI\n" {
		t.Errorf("stdout = %q", res.stdout)
	}
}

func TestCommandsTakeURL(t *testing.T) {
	api := githubtest.NewFake()
	api.AddFile("owner/repo", ".github/workflows/ci.yml", sampleWorkflow)
	t.Chdir(t.TempDir())
	for _, args := range [][]string{{"list-workflows"}, {"list-actions", "ci.yml"}, {"update-actions"}} {
		byName := runCmd(t, api, "token", append([]string{"--repo", "owner/repo"}, args...)...)
		byURL := runCmd(t, api, "token", append([]string{"--repo", "https://github.com/owner/repo"}, args...)...)
		if byURL.err != nil || byURL.stdout != byName.stdout || byURL.stdout == "" {
			t.Errorf("%v with a URL: stdout = %q, err = %v; want %q", args, byURL.stdout, byURL.err, byName.stdout)
		}
	}
}

func TestListWorkflowsLocalJSON(t *testing.T) {
	root := newLocalRepo(t)
	writeFile(t, filepath.Join(root, ".github", "workflows", "no-name.yml"), "on: [push]\njobs: {}\n")
	writeFile(t, filepath.Join(root, ".github", "workflows", "broken.yml"), "jobs: [")
	res := runCmd(t, githubtest.NewFake(), "", "--repo", root, "list-workflows", "--json")
	if res.err != nil {
		t.Fatal(res.err)
	}
	want := `[{"path":".github/workflows/ci.yml","name":"CI"},` +
		`{"path":".github/workflows/no-name.yml","name":".github/workflows/no-name.yml"}]` + "\n"
	if res.stdout != want {
		t.Errorf("stdout = %q, want %q", res.stdout, want)
	}
	if res.apiCreated || strings.Contains(res.stderr, "token not provided") {
		t.Error("local list-workflows --json should not need the API")
	}
}

func TestListWorkflowsRemoteJSON(t *testing.T) {
	api := githubtest.NewFake()
	api.AddFile("owner/repo", ".github/workflows/ci.yml", sampleWorkflow)
	t.Chdir(t.TempDir())
	res := runCmd(t, api, "token", "--repo", "owner/repo", "list-workflows", "--json")
	if res.err != nil {
		t.Fatal(res.err)
	}
	if want := `[{"path":".github/workflows/ci.yml","name":"CI"}]` + "\n"; res.stdout != want {
		t.Errorf("stdout = %q, want %q", res.stdout, want)
	}
}

func TestListWorkflowsJSONEmpty(t *testing.T) {
	res := runCmd(t, githubtest.NewFake(), "", "--repo", t.TempDir(), "list-workflows", "--json")
	if res.err != nil {
		t.Fatal(res.err)
	}
	if res.stdout != "[]\n" {
		t.Errorf("stdout = %q, want %q", res.stdout, "[]\n")
	}
}

func TestListActions(t *testing.T) {
	root := newLocalRepo(t)
	for _, arg := range []string{"ci.yml", ".github/workflows/ci.yml", ciPath(root)} {
		res := runCmd(t, githubtest.NewFake(), "", "--repo", root, "list-actions", arg)
		if res.err != nil {
			t.Fatal(res.err)
		}
		if want := "actions/checkout@v3.5.0\nactions/setup-python@v4.0.0\n"; res.stdout != want {
			t.Errorf("list-actions %s: stdout = %q, want %q", arg, res.stdout, want)
		}
	}
}

func TestListActionsMissingWorkflow(t *testing.T) {
	root := newLocalRepo(t)
	res := runCmd(t, githubtest.NewFake(), "", "--repo", root, "list-actions", "missing.yml")
	if res.err == nil || !strings.Contains(res.err.Error(), "possible values: .github/workflows/ci.yml") {
		t.Errorf("got error %v", res.err)
	}
}

func TestListActionsMissingWorkflowJSON(t *testing.T) {
	root := newLocalRepo(t)
	res := runCmd(t, githubtest.NewFake(), "", "--repo", root, "list-actions", "missing.yml", "--json")
	if res.err == nil || !strings.Contains(res.err.Error(), "possible values: .github/workflows/ci.yml") {
		t.Errorf("got error %v", res.err)
	}
	if res.stdout != "" {
		t.Errorf("stdout = %q, want nothing", res.stdout)
	}
}

func TestListActionsRemote(t *testing.T) {
	api := githubtest.NewFake()
	api.AddFile("owner/repo", ".github/workflows/ci.yml", sampleWorkflow)
	t.Chdir(t.TempDir())
	res := runCmd(t, api, "token", "--repo", "owner/repo", "list-actions", "ci.yml")
	if res.err != nil {
		t.Fatal(res.err)
	}
	if want := "actions/checkout@v3.5.0\nactions/setup-python@v4.0.0\n"; res.stdout != want {
		t.Errorf("stdout = %q, want %q", res.stdout, want)
	}
}

func TestListActionsJSON(t *testing.T) {
	root := newLocalRepo(t)
	res := runCmd(t, githubtest.NewFake(), "", "--repo", root, "list-actions", "ci.yml", "--json")
	if res.err != nil {
		t.Fatal(res.err)
	}
	want := `[{"name":"actions/checkout","version":"v3.5.0","workflow":".github/workflows/ci.yml"},` +
		`{"name":"actions/setup-python","version":"v4.0.0","workflow":".github/workflows/ci.yml"}]` + "\n"
	if res.stdout != want {
		t.Errorf("stdout = %q, want %q", res.stdout, want)
	}
}

func TestListActionsJSONRemote(t *testing.T) {
	api := githubtest.NewFake()
	api.AddFile("owner/repo", ".github/workflows/ci.yml", sampleWorkflow)
	t.Chdir(t.TempDir())
	res := runCmd(t, api, "token", "--repo", "owner/repo", "list-actions", "ci.yml", "--json")
	if res.err != nil {
		t.Fatal(res.err)
	}
	want := `[{"name":"actions/checkout","version":"v3.5.0","workflow":".github/workflows/ci.yml"},` +
		`{"name":"actions/setup-python","version":"v4.0.0","workflow":".github/workflows/ci.yml"}]` + "\n"
	if res.stdout != want {
		t.Errorf("stdout = %q, want %q", res.stdout, want)
	}
}

func TestListActionsJSONSplitsNameAndVersion(t *testing.T) {
	root := newLocalRepo(t)
	writeFile(t, ciPath(root), `name: CI
jobs:
  call:
    uses: owner/repo/.github/workflows/build.yml@v1
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: ./.github/actions/setup
      - uses: docker://alpine:3.20
      - uses: actions/checkout@v3.5.0
`)
	res := runCmd(t, githubtest.NewFake(), "", "--repo", root, "list-actions", "ci.yml", "--json")
	if res.err != nil {
		t.Fatal(res.err)
	}
	want := `[{"name":"owner/repo/.github/workflows/build.yml","version":"v1","workflow":".github/workflows/ci.yml"},` +
		`{"name":"./.github/actions/setup","version":"","workflow":".github/workflows/ci.yml"},` +
		`{"name":"docker://alpine:3.20","version":"","workflow":".github/workflows/ci.yml"},` +
		`{"name":"actions/checkout","version":"v3.5.0","workflow":".github/workflows/ci.yml"}]` + "\n"
	if res.stdout != want {
		t.Errorf("stdout = %q, want %q", res.stdout, want)
	}
}

func releasesAPI(checkout, setupPython string) *githubtest.Fake {
	api := githubtest.NewFake()
	api.AddRelease("actions/checkout", checkout, now)
	api.AddRelease("actions/setup-python", setupPython, now)
	return api
}

func TestUpdateActionsDryRun(t *testing.T) {
	root := newLocalRepo(t)
	res := runCmd(t, releasesAPI("v4.0.0", "v4.0.0"), "token", "--repo", root, "update-actions")
	if res.err != nil {
		t.Fatal(res.err)
	}
	want := ".github/workflows/ci.yml (CI):\n" +
		"\tactions/checkout            v3.5.0 ==> v4.0.0\n" +
		"\tactions/setup-python        v4.0.0\n"
	if res.stdout != want {
		t.Errorf("stdout =\n%s\nwant:\n%s", res.stdout, want)
	}
	if got := readFile(t, ciPath(root)); got != sampleWorkflow {
		t.Errorf("dry run modified the workflow:\n%s", got)
	}
}

func TestUpdateActionsCheck(t *testing.T) {
	for _, tt := range []struct {
		name           string
		latestCheckout string
		wantUpdate     bool
	}{
		{name: "new release", latestCheckout: "v4.0.0", wantUpdate: true},
		{name: "up to date", latestCheckout: "v3.5.0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := newLocalRepo(t)
			api := releasesAPI(tt.latestCheckout, "v4.0.0")
			res := runCmd(t, api, "token", "--repo", root, "update-actions", "--check")
			if tt.wantUpdate {
				if res.err == nil || !strings.Contains(res.err.Error(), "updates are available") {
					t.Fatalf("expected the update-available error, got %v", res.err)
				}
				if !strings.Contains(res.stdout, "v3.5.0 ==> v4.0.0") {
					t.Fatalf("update was not listed: %s", res.stdout)
				}
			} else if res.err != nil {
				t.Fatal(res.err)
			}
			if got := readFile(t, ciPath(root)); got != sampleWorkflow {
				t.Errorf("check modified the workflow:\n%s", got)
			}
		})
	}
}

func TestUpdateActionsCheckFailsWhenItCantCheckEverything(t *testing.T) {
	withBroken := newLocalRepo(t)
	writeFile(t, filepath.Join(withBroken, ".github", "workflows", "broken.yml"), "jobs: [")
	onlyBroken := t.TempDir()
	writeFile(t, filepath.Join(onlyBroken, ".github", "workflows", "broken.yml"), "jobs: [")
	brokenAction := newLocal(t, map[string]string{
		".github/workflows/ci.yml": usingWorkflow("./a"), "a/action.yml": "runs: ["}).root
	bothBroken := newLocal(t, map[string]string{".github/workflows/ci.yml": usingWorkflow("./a"),
		"a/action.yml": "runs: [", ".github/workflows/broken.yml": "jobs: ["}).root
	missingAction := newLocal(t, map[string]string{".github/workflows/ci.yml": usingWorkflow("./missing")}).root
	for _, tt := range []struct {
		name, root, wantErr string
	}{
		{name: "a broken workflow", root: withBroken, wantErr: "1 workflow could not be checked"},
		{name: "only a broken workflow", root: onlyBroken, wantErr: "1 workflow could not be checked"},
		{name: "no workflows", root: t.TempDir(), wantErr: "no workflows found"},
		{name: "a broken action", root: brokenAction, wantErr: "1 file could not be checked"},
		{name: "a broken action and a broken workflow", root: bothBroken, wantErr: "2 files could not be checked"},
		{name: "a missing action", root: missingAction},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// Every action that can be checked is up to date.
			res := runCmd(t, releasesAPI("v3.5.0", "v4.0.0"), "token", "--repo", tt.root, "update-actions", "--check")
			if tt.wantErr == "" && res.err != nil ||
				tt.wantErr != "" && (res.err == nil || !strings.Contains(res.err.Error(), tt.wantErr)) {
				t.Errorf("with --check, got error %v, want %q", res.err, tt.wantErr)
			}
			res = runCmd(t, releasesAPI("v3.5.0", "v4.0.0"), "token", "--repo", tt.root, "update-actions")
			if res.err != nil {
				t.Errorf("without --check, got error %v", res.err)
			}
		})
	}
}

func TestUpdateActionsCheckRejectsUpdateFlag(t *testing.T) {
	api := releasesAPI("v4.0.0", "v4.0.0")
	api.AddFile("owner/repo", ".github/workflows/ci.yml", sampleWorkflow)
	res := runCmd(t, api, "token", "--repo", "owner/repo", "update-actions", "--check", "--update")
	if res.err == nil || !strings.Contains(res.err.Error(), "[check update]") {
		t.Errorf("expected the check/update conflict, got %v", res.err)
	}
	if len(api.Puts) != 0 || res.apiCreated {
		t.Errorf("conflicting flags contacted the API or created commits: %+v", api.Puts)
	}
}

func TestUpdateActionsUpdatesLocalFiles(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"subcommand", []string{"update-actions", "--update"}},
		{"subcommand short flag", []string{"update-actions", "-u"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newLocalRepo(t)
			res := runCmd(t, releasesAPI("v4.0.0", "v5.1.0"), "token", append([]string{"--repo", root}, tt.args...)...)
			if res.err != nil {
				t.Fatal(res.err)
			}
			want := strings.NewReplacer("checkout@v3.5.0", "checkout@v4.0.0", "setup-python@v4.0.0", "setup-python@v5.1.0").
				Replace(sampleWorkflow)
			if got := readFile(t, ciPath(root)); got != want {
				t.Errorf("workflow =\n%s\nwant:\n%s", got, want)
			}
			if !strings.Contains(res.stdout, "Updated workflow in .github/workflows/ci.yml") {
				t.Errorf("stdout = %q", res.stdout)
			}
		})
	}
}

func TestUpdateActionsKeepsSHAPins(t *testing.T) {
	for _, args := range [][]string{{"update-actions", "-u"}, {"-m", "update-actions", "-u"}} {
		root := newLocalRepo(t)
		content := "jobs:\n  a:\n    steps:\n      - uses: actions/checkout@%s # %s\n"
		writeFile(t, ciPath(root), fmt.Sprintf(content, shaA, "v2.1.0"))
		res := runCmd(t, shaPinnedAPI("v3.0.0", 1, map[string]int{shaA: 30}), "token",
			append([]string{"--repo", root}, args...)...)
		if res.err != nil {
			t.Fatal(res.err)
		}
		if !strings.Contains(res.stdout, shaA+" ==> v3.0.0") {
			t.Errorf("%v: stdout = %q", args, res.stdout)
		}
		if got, want := readFile(t, ciPath(root)), fmt.Sprintf(content, shaR, "v3.0.0"); got != want {
			t.Errorf("%v: workflow =\n%s\nwant:\n%s", args, got, want)
		}
	}
}

func TestUpdateActionsReusableWorkflow(t *testing.T) {
	root := newLocalRepo(t)
	writeFile(t, ciPath(root), "jobs:\n  a:\n    uses: actions/checkout/.github/workflows/b.yml@v3\n")
	res := runCmd(t, releasesAPI("v4.0.0", "v4.0.0"), "token", "--repo", root, "update-actions", "-u")
	if res.err != nil {
		t.Fatal(res.err)
	}
	if got := readFile(t, ciPath(root)); !strings.Contains(got, "actions/checkout/.github/workflows/b.yml@v4.0.0\n") {
		t.Errorf("workflow =\n%s", got)
	}
}

func TestOutputDropsEscapeSequences(t *testing.T) {
	api := githubtest.NewFake()
	api.AddFile("owner/repo", ".github/workflows/ci.yml",
		"name: \"C\\e]0;title\\aI\\e[2J\\r\"\njobs: {a: {steps: [{uses: \"x/\\e[2Jy@v1\"}, "+
			"{uses: \"./a\\e[2J\"}, {uses: \"./missing\\e[2J\"}, {uses: \"./../out\\e[2J\"}, {uses: \"./broken\\e[2J\"}]}}\n")
	api.AddFile("owner/repo", "a\x1b[2J/action.yml", "name: \"A\\e[2J\"\nruns: {using: composite, "+
		"steps: [{uses: \"x/\\e[2Jz@v1\"}, {uses: \"actions/checkout@v1\"}]}\n")
	api.AddFile("owner/repo", "broken\x1b[2J/action.yml", "runs: [")
	api.AddRelease("actions/checkout", "v4.0.0", now)
	t.Chdir(t.TempDir())
	for _, args := range [][]string{{"list-workflows"}, {"list-actions", "ci.yml"}, {"update-actions"},
		{"update-actions", "-u"}} {
		res := runCmd(t, api, "token", append([]string{"--repo", "owner/repo"}, args...)...)
		if res.err != nil {
			t.Fatal(res.err)
		}
		if strings.ContainsAny(res.stdout+res.stderr, "\x1b\a\r") {
			t.Errorf("%v: stdout = %q, stderr = %q", args, res.stdout, res.stderr)
		}
	}
}

func TestJSONEscapesC1Controls(t *testing.T) {
	root := newLocalRepo(t)
	writeFile(t, ciPath(root), "name: \"\\x7f\\x9b31mfake\"\n"+
		"jobs:\n  build:\n    steps:\n      - uses: \"actions/\\x9bcheckout@v3.5.0\"\n")
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"list-workflows", "--json"},
			`[{"path":".github/workflows/ci.yml","name":"\u007f\u009b31mfake"}]` + "\n"},
		{[]string{"list-actions", "ci.yml", "--json"},
			`[{"name":"actions/\u009bcheckout","version":"v3.5.0","workflow":".github/workflows/ci.yml"}]` + "\n"},
	}
	for _, tt := range tests {
		args := append([]string{"--repo", root}, tt.args...)
		res := runCmd(t, githubtest.NewFake(), "", args...)
		if res.err != nil {
			t.Fatalf("%v: %v", tt.args, res.err)
		}
		if res.stdout != tt.want {
			t.Errorf("%v: stdout = %q, want %q", tt.args, res.stdout, tt.want)
		}
	}
}

func TestUpdateActionsUpToDate(t *testing.T) {
	root := newLocalRepo(t)
	res := runCmd(t, releasesAPI("v3.5.0", "v4.0.0"), "token", "--repo", root, "update-actions", "--update")
	if res.err != nil {
		t.Fatal(res.err)
	}
	if strings.Contains(res.stdout, "==>") || !strings.Contains(res.stdout, "All actions are up to date") {
		t.Errorf("stdout = %q", res.stdout)
	}
	if got := readFile(t, ciPath(root)); got != sampleWorkflow {
		t.Errorf("workflow was modified:\n%s", got)
	}
}

func TestUpdateActionsMajorOnly(t *testing.T) {
	root := newLocalRepo(t)
	res := runCmd(t, releasesAPI("v4.1.2", "v4.2.0"), "token", "--repo", root, "--major-only", "update-actions", "--update")
	if res.err != nil {
		t.Fatal(res.err)
	}
	got := readFile(t, ciPath(root))
	if !strings.Contains(got, "actions/checkout@v4\n") || !strings.Contains(got, "actions/setup-python@v4.0.0\n") {
		t.Errorf("workflow =\n%s", got)
	}
}

func TestUpdateActionsRemoteCommits(t *testing.T) {
	api := releasesAPI("v4.0.0", "v4.0.0")
	api.AddFile("owner/repo", ".github/workflows/ci.yml", sampleWorkflow)
	api.AddFile("owner/repo", ".github/workflows/other.yml", "jobs:\n  a:\n    steps:\n      - uses: actions/setup-python@v4.0.0\n")
	t.Chdir(t.TempDir())
	res := runCmd(t, api, "token", "--repo", "owner/repo", "update-actions", "-u", "--commit-msg", "ci: bump actions")
	if res.err != nil {
		t.Fatal(res.err)
	}
	// other.yml is up to date, so only ci.yml gets a commit.
	if len(api.Puts) != 1 {
		t.Fatalf("got %d commits, want 1: %v", len(api.Puts), api.Puts)
	}
	put := api.Puts[0]
	if put.Path != ".github/workflows/ci.yml" || put.Message != "ci: bump actions" ||
		put.SHA != "sha-of-.github/workflows/ci.yml" || !strings.Contains(put.Content, "actions/checkout@v4.0.0") {
		t.Errorf("got commit %+v", put)
	}
	if !strings.Contains(res.stdout, "Committed changes to workflow in owner/repo:.github/workflows/ci.yml") {
		t.Errorf("stdout = %q", res.stdout)
	}
}

func TestUpdateActionsSkipsLocalAndDockerActions(t *testing.T) {
	root := newLocalRepo(t)
	writeFile(t, ciPath(root), `name: CI
jobs:
  build:
    steps:
      - uses: ./.github/actions/setup
      - uses: docker://alpine:3.20
      - uses: actions/checkout@v3.5.0
`)
	api := releasesAPI("v4.0.0", "v4.0.0")
	res := runCmd(t, api, "token", "--repo", root, "update-actions")
	if res.err != nil {
		t.Fatal(res.err)
	}
	if want := ".github/workflows/ci.yml (CI):\n\tactions/checkout        v3.5.0 ==> v4.0.0\n"; res.stdout != want {
		t.Errorf("stdout = %q, want %q", res.stdout, want)
	}
}

func TestUpdateActionsNoWorkflows(t *testing.T) {
	res := runCmd(t, githubtest.NewFake(), "token", "--repo", t.TempDir(), "update-actions")
	if res.err != nil {
		t.Fatal(res.err)
	}
	if !strings.Contains(res.stderr, "No workflows found") {
		t.Errorf("stderr = %q", res.stderr)
	}
}

func TestTokenResolution(t *testing.T) {
	root := newLocalRepo(t)

	res := runCmd(t, releasesAPI("v4.0.0", "v4.0.0"), "", "--repo", root, "update-actions")
	if res.err != nil {
		t.Fatal(res.err)
	}
	if !strings.Contains(res.stderr, "GitHub connection token not provided") || res.tokenUsed != "" {
		t.Errorf("without a token: stderr = %q, token = %q", res.stderr, res.tokenUsed)
	}

	res = runCmd(t, releasesAPI("v4.0.0", "v4.0.0"), "gh-cli-token", "--repo", root, "update-actions")
	if strings.Contains(res.stderr, "token not provided") || res.tokenUsed != "gh-cli-token" {
		t.Errorf("with a resolved token: stderr = %q, token = %q", res.stderr, res.tokenUsed)
	}

	res = runCmd(t, releasesAPI("v4.0.0", "v4.0.0"), "gh-cli-token", "--repo", root, "--github-token", "flag-token",
		"update-actions")
	if res.tokenUsed != "flag-token" {
		t.Errorf("--github-token: token = %q", res.tokenUsed)
	}
}

func TestVerbosity(t *testing.T) {
	root := newLocalRepo(t)
	res := runCmd(t, releasesAPI("v4.0.0", "v4.0.0"), "token", "--repo", root, "update-actions")
	if strings.Contains(res.stderr, "INFO") {
		t.Errorf("INFO logs shown without -v: %q", res.stderr)
	}
	res = runCmd(t, releasesAPI("v4.0.0", "v4.0.0"), "token", "--repo", root, "-v", "update-actions")
	if !strings.Contains(res.stderr, "INFO Getting latest release for repository: actions/checkout") ||
		strings.Contains(res.stderr, "DEBUG") {
		t.Errorf("-v: stderr = %q", res.stderr)
	}
}

func TestListActionsOfAnAction(t *testing.T) {
	files := setupFiles()
	files["action.yml"] = compositeAction("Root", "actions/checkout@v3.5.0")
	files["js/action.yml"] = javaScriptAction
	files["ci.yml/README.md"] = "a folder named as a workflow"
	root := newLocal(t, files).root
	api := githubtest.NewFake()
	for p, content := range files {
		api.AddFile("owner/repo", p, content)
	}
	t.Chdir(t.TempDir())
	const setup, checkout = "actions/setup-python@v4.0.0\n", "actions/checkout@v3.5.0\n"
	for _, repo := range []string{root, "owner/repo"} {
		for arg, want := range map[string]string{
			setupAction: setup, ".github/actions/setup": setup, "./.github/actions/setup/": setup, "./": checkout,
			".": checkout, "./action.yml": checkout, "js": "", "js/action.yml": "",
			"ci.yml": "actions/checkout@v3.5.0\n./.github/actions/setup\n",
		} {
			if repo != root && (arg == "js" || arg == "./action.yml") {
				continue // a name without a folder is a workflow's there, as nothing says what is in the repository
			}
			res := runCmd(t, api, "", "--repo", repo, "list-actions", arg)
			if res.err != nil || res.stdout != want {
				t.Errorf("%s, list-actions %s: stdout = %q, want %q; %v", repo, arg, res.stdout, want, res.err)
			}
			if repo == root && res.apiCreated {
				t.Errorf("list-actions %s should not need the API", arg)
			}
		}
		for arg, want := range map[string]string{
			".github/actions/setup": `[{"name":"actions/setup-python","version":"v4.0.0","workflow":"` + setupAction + `"}]`,
			"js/action.yml":         "[]",
		} {
			res := runCmd(t, api, "", "--repo", repo, "list-actions", arg, "--json")
			if res.err != nil || res.stdout != want+"\n" {
				t.Errorf("%s, list-actions %s --json: stdout = %q, want %q; %v", repo, arg, res.stdout, want, res.err)
			}
		}
		res := runCmd(t, api, "", "--repo", repo, "list-actions", ".github/actions/missing")
		if res.err == nil || !strings.Contains(res.err.Error(), "possible values: .github/workflows/ci.yml") {
			t.Errorf("%s, a missing action: %v", repo, res.err)
		}
	}

	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "action.yml"), compositeAction("Outside"))
	res := runCmd(t, api, "", "--repo", root, "list-actions", outside)
	if res.err == nil || !strings.Contains(res.err.Error(), "outside the repository") {
		t.Errorf("an action outside the repository: %v", res.err)
	}
}

func TestListActionsPrefersTheCurrentFolder(t *testing.T) {
	root := newLocal(t, setupFiles()).root
	t.Chdir(filepath.Join(root, ".github", "actions"))
	res := runCmd(t, githubtest.NewFake(), "", "list-actions", "setup")
	if res.err != nil || res.stdout != "actions/setup-python@v4.0.0\n" {
		t.Errorf("stdout = %q, %v", res.stdout, res.err)
	}
}

func TestListActionsOfAFileWithAnotherName(t *testing.T) {
	root := newLocal(t, map[string]string{"templates/ci.txt": sampleWorkflow}).root
	res := runCmd(t, githubtest.NewFake(), "", "--repo", root, "list-actions", "templates/ci.txt")
	if res.err != nil || !strings.HasPrefix(res.stdout, "actions/checkout@v3.5.0\n") {
		t.Errorf("stdout = %q, %v", res.stdout, res.err)
	}
}
