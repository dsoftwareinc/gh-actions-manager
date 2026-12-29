// Package workflows holds the commands about workflow files, update-actions, list-actions and list-workflows, with
// what they share: workflow parsing, the updater, and access to local and remote repositories.
package workflows

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/cmdutil"
)

const defaultCommitMsg = "chore(ci):update actions"

type updateOptions struct {
	update     bool
	check      bool
	allActions bool
	commitMsg  string
}

type workflowJSON struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

type actionJSON struct {
	Name     string `json:"name"`
	Version  string `json:"version"`
	Workflow string `json:"workflow"`
}

func addUpdateFlags(cmd *cobra.Command, opts *updateOptions) {
	cmd.Flags().BoolVarP(&opts.update, "update", "u", false,
		"Update actions in workflows and in the repository's own actions (remote repos: commit the changes, "+
			"local repos: rewrite the files)")
	cmd.Flags().BoolVar(&opts.check, "check", false,
		"Exit with status 1 if any updates are available, without writing changes")
	cmd.Flags().BoolVar(&opts.allActions, "all-actions", false,
		"Check every composite action in the repository, not only those its workflows use")
	cmd.MarkFlagsMutuallyExclusive("check", "update")
	cmd.Flags().StringVar(&opts.commitMsg, "commit-msg", defaultCommitMsg, "Commit message, only used for remote repos")
}

// NewCmds returns the commands about workflow files: update-actions, list-actions and list-workflows.
func NewCmds(a *cmdutil.App) []*cobra.Command {
	var updateOpts updateOptions
	updateCmd := &cobra.Command{
		Use:   "update-actions",
		Short: "Show actions that have updates in repository workflows, and optionally update them",
		Args:  cobra.NoArgs,
		RunE:  func(*cobra.Command, []string) error { return runUpdateActions(a, updateOpts) },
	}
	addUpdateFlags(updateCmd, &updateOpts)

	var listActionsJSON, listWorkflowsJSON bool
	listActionsCmd := &cobra.Command{
		Use:   "list-actions WORKFLOW",
		Short: "List actions in a workflow",
		Long: `List actions in a workflow.

WORKFLOW is a path to the workflow file, or its file name in .github/workflows. It can also be one of the repository's
own actions: the path of its file or of its folder.`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error { return runListActions(a, args[0], listActionsJSON) },
	}
	listActionsCmd.Flags().BoolVar(&listActionsJSON, "json", false, "Print actions as JSON")

	listWorkflowsCmd := &cobra.Command{
		Use:   "list-workflows",
		Short: "List workflows in repository",
		Args:  cobra.NoArgs,
		RunE:  func(*cobra.Command, []string) error { return runListWorkflows(a, listWorkflowsJSON) },
	}
	listWorkflowsCmd.Flags().BoolVar(&listWorkflowsJSON, "json", false, "Print workflows as JSON")
	return []*cobra.Command{updateCmd, listActionsCmd, listWorkflowsCmd}
}

func openRepoArg(a *cmdutil.App) (repository, error) {
	repo, err := openRepo(a.RepoArg, a.GitHub, a.APIHost)
	if err != nil {
		return nil, err
	}
	fmt.Fprintln(a.Stderr,
		a.ErrColor.Style("GitHub Actions CLI, scanning repo in "+repo.String(), cmdutil.Green, cmdutil.Bold))
	return repo, nil
}

// loadWorkflows reads and parses all workflows of a repository, skipping those that can't be read or parsed. It also
// returns how many it skipped.
func loadWorkflows(a *cmdutil.App, repo repository) (workflows []usesFile, skipped int, err error) {
	paths, err := repo.WorkflowPaths()
	if err != nil {
		return nil, 0, err
	}
	for _, p := range paths {
		content, err := repo.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			a.Log.Warnf("Workflow %s not found in %s", p, repo)
			skipped++
			continue
		}
		if err != nil {
			return nil, 0, err
		}
		name, uses, err := parseWorkflow(content)
		if err != nil {
			a.Log.Warnf("Skipping %s, it is not a valid workflow: %v", p, err)
			skipped++
			continue
		}
		if name == "" {
			name = p
		}
		workflows = append(workflows, usesFile{Path: p, Name: name, Uses: uses, Content: content})
	}
	return workflows, skipped, nil
}

// writeJSON writes v to w as one line of JSON. Control characters U+007F to U+009F are escaped as
// \u00XX because encoding/json escapes only those below U+0020, and terminals act on some of them.
func writeJSON(w io.Writer, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	var out strings.Builder
	for _, r := range buf.String() {
		if r >= 0x7f && r <= 0x9f {
			fmt.Fprintf(&out, `\u%04x`, r)
			continue
		}
		out.WriteRune(r)
	}
	_, err := io.WriteString(w, out.String())
	return err
}

func runListWorkflows(a *cmdutil.App, asJSON bool) error {
	repo, err := openRepoArg(a)
	if err != nil {
		return err
	}
	workflows, _, err := loadWorkflows(a, repo)
	if err != nil {
		return err
	}
	if asJSON {
		rows := make([]workflowJSON, 0, len(workflows))
		for _, wf := range workflows {
			rows = append(rows, workflowJSON{Path: wf.Path, Name: wf.Name})
		}
		return writeJSON(a.Stdout, rows)
	}
	for _, wf := range workflows {
		fmt.Fprintf(a.Stdout, "%s - %s\n", cmdutil.Printable(wf.Path), cmdutil.Printable(wf.Name))
	}
	return nil
}

// readNamed reads the file that p, from the command line, names: the file at p, or that of the action in the folder p.
// It returns the file's path.
func readNamed(repo repository, p string) (string, []byte, error) {
	if !isYAMLFile(p) {
		file, content, err := repo.ReadAction(p)
		// A file can have any name, and be anywhere on this computer.
		if err == nil || !errors.Is(err, fs.ErrNotExist) && repo.IsRemote() {
			return file, content, err
		}
		if content, fileErr := repo.ReadFile(p); fileErr == nil || !errors.Is(fileErr, fs.ErrNotExist) {
			return p, content, fileErr
		}
		return p, nil, err
	}
	content, err := repo.ReadFile(p)
	return p, content, err
}

func runListActions(a *cmdutil.App, arg string, asJSON bool) error {
	repo, err := openRepoArg(a)
	if err != nil {
		return err
	}
	p, content, err := readNamed(repo, repo.ResolveWorkflow(arg))
	if errors.Is(err, fs.ErrNotExist) {
		paths, _ := repo.WorkflowPaths()
		return fmt.Errorf("workflow %s not found in %s, possible values: %s", arg, repo, strings.Join(paths, ", "))
	}
	if err != nil {
		return err
	}
	var uses []string
	if isActionFile(p) {
		if _, uses, _, err = parseAction(content); err != nil {
			return fmt.Errorf("%s is not a valid action: %w", p, err)
		}
	} else if _, uses, err = parseWorkflow(content); err != nil {
		return fmt.Errorf("%s is not a valid workflow: %w", p, err)
	}
	if asJSON {
		rows := make([]actionJSON, 0, len(uses))
		for _, u := range uses {
			name, version, _ := strings.Cut(u, "@")
			rows = append(rows, actionJSON{Name: name, Version: version, Workflow: p})
		}
		return writeJSON(a.Stdout, rows)
	}
	for _, u := range uses {
		fmt.Fprintln(a.Stdout, cmdutil.Printable(u))
	}
	return nil
}

func runUpdateActions(a *cmdutil.App, opts updateOptions) error {
	repo, err := openRepoArg(a)
	if err != nil {
		return err
	}
	var actionPaths []string
	truncated := false
	if opts.allActions {
		if actionPaths, truncated, err = repo.ActionPaths(); err != nil {
			return err
		}
	}
	workflows, skippedWorkflows, err := loadWorkflows(a, repo)
	if err != nil {
		return err
	}
	own, err := loadActions(a, repo, workflows)
	if err != nil {
		return err
	}
	if err := loadOtherActions(a, repo, actionPaths, own); err != nil {
		return err
	}
	if !opts.allActions && !repo.IsRemote() {
		defer func() { reportLeftOut(a, leftOut(a, repo, own)) }() // the last line, whatever comes of the check
	}
	a.Log.Infof("Found %d workflows in %s", len(workflows), repo)
	a.Log.Infof("Found %d composite actions of its own", len(own.actions))
	files := slices.Concat(workflows, own.actions)
	skipped := skippedError(skippedWorkflows, own.skipped)
	if truncated {
		a.Log.Warnf("GitHub listed only a part of the files of %s: some actions may be missing, a local clone finds them all",
			repo)
		if skipped == nil {
			skipped = errors.New("not every action could be checked")
		}
	}
	if len(files) == 0 {
		if opts.check {
			if skipped != nil {
				return skipped
			}
			return fmt.Errorf("no workflows found in %s", repo)
		}
		fmt.Fprintf(a.Stderr, "No workflows found in %s\n", repo)
		return nil
	}

	var refs, names []string
	seenRefs, seenNames := make(map[string]bool), make(map[string]bool)
	for _, f := range files {
		for _, u := range f.Uses {
			if !isVersionedAction(u) || seenRefs[u] {
				continue
			}
			seenRefs[u] = true
			refs = append(refs, u)
			if name, _, _ := strings.Cut(u, "@"); !seenNames[name] {
				seenNames[name] = true
				names = append(names, name)
			}
		}
	}
	a.Log.Infof("Found %d actions in use: %s", len(names), strings.Join(names, ", "))

	gh, err := a.GitHub()
	if err != nil {
		return err
	}
	updater := newUpdater(gh, a.MajorOnly, a.Log)
	latest, err := updater.latestVersions(refs)
	if err != nil {
		return err
	}

	versions := make(map[string][]actionVersion, len(files))
	hasUpdates := false
	for _, f := range files {
		for _, u := range f.Uses {
			if !isVersionedAction(u) {
				continue
			}
			v, err := updater.version(u, latest[u])
			if err != nil {
				return err
			}
			versions[f.Path] = append(versions[f.Path], v)
			hasUpdates = hasUpdates || v.Latest != ""
		}
	}
	printVersions(a, files, versions)

	if opts.check && hasUpdates {
		return errors.New("action updates are available")
	}
	if opts.check && skipped != nil {
		return skipped
	}
	if !opts.update {
		return nil
	}
	updated := 0
	for _, f := range files {
		newContent := []byte(applyUpdates(string(f.Content), versions[f.Path]))
		if bytes.Equal(newContent, f.Content) {
			continue
		}
		if err := repo.WriteFile(f.Path, newContent, opts.commitMsg); err != nil {
			return fmt.Errorf("updating %s: %w", f.Path, err)
		}
		updated++
		what := "workflow in "
		if f.Action {
			what = ""
		}
		msg := "Updated " + what + f.Path
		if repo.IsRemote() {
			msg = fmt.Sprintf("Committed changes to %s%s:%s", what, repo, f.Path)
		}
		fmt.Fprintln(a.Stdout, a.Color.Style(cmdutil.Printable(msg), cmdutil.Cyan))
	}
	if updated == 0 {
		fmt.Fprintln(a.Stdout, "All actions are up to date, nothing to update")
	}
	return nil
}

// skippedError is the error of --check when it finds no update, but had to skip files; nil if it didn't.
func skippedError(workflows, actions int) error {
	n, what := workflows+actions, "workflow"
	if actions > 0 {
		what = "file"
	}
	switch n {
	case 0:
		return nil
	case 1:
		return fmt.Errorf("1 %s could not be checked", what)
	}
	return fmt.Errorf("%d %ss could not be checked", n, what)
}

// reportLeftOut says how many composite actions update-actions didn't check, as no workflow uses them.
func reportLeftOut(a *cmdutil.App, n int) {
	switch n {
	case 0:
	case 1:
		fmt.Fprintln(a.Stderr, "1 action that no workflow uses was not checked: add --all-actions to check it")
	default:
		fmt.Fprintf(a.Stderr, "%d actions that no workflow uses were not checked: add --all-actions to check them\n", n)
	}
}

func printVersions(a *cmdutil.App, files []usesFile, versions map[string][]actionVersion) {
	nameWidth, versionWidth := 0, 0
	for _, actions := range versions {
		for _, v := range actions {
			nameWidth = max(nameWidth, len(v.Name))
			versionWidth = max(versionWidth, len(v.Current))
		}
	}
	for _, f := range files {
		path, name := cmdutil.Printable(f.Path), cmdutil.Printable(f.Name)
		fmt.Fprintln(a.Stdout, a.Color.Style(path+" (", cmdutil.BrightBlue)+a.Color.Style(name, cmdutil.BrightCyan)+
			a.Color.Style("):", cmdutil.BrightBlue))
		for _, v := range versions[f.Path] {
			line := cmdutil.Printable(fmt.Sprintf("%-*s %*s", nameWidth+5, v.Name, versionWidth+2, v.Current))
			if v.Latest != "" {
				color := cmdutil.Cyan
				if major(v.Latest) != major(v.Current) {
					color = cmdutil.Red
				}
				line += " ==> " + a.Color.Style(v.Latest, color)
			}
			fmt.Fprintln(a.Stdout, "\t"+line)
		}
	}
}

func major(version string) string {
	m, _, _ := strings.Cut(version, ".")
	return m
}
