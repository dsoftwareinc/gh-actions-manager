package workflows

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v4"
)

// usesFile is a parsed file that uses actions: a workflow, or an action of the repository.
type usesFile struct {
	Path    string   // slash-separated, relative to the repository root
	Name    string   // the workflow's or the action's name, or Path when it has none
	Uses    []string // `uses` values of its steps and jobs, without duplicates, in order of appearance
	Content []byte
	Action  bool // it is an action's file, not a workflow
}

// usesList collects `uses` values, without duplicates.
type usesList struct {
	values []string
	seen   map[string]bool
}

func (l *usesList) add(value string) {
	if value == "" || l.seen[value] {
		return
	}
	if l.seen == nil {
		l.seen = make(map[string]bool)
	}
	l.seen[value] = true
	l.values = append(l.values, value)
}

// parseWorkflow returns the name of a workflow and the `uses` values of its steps, and of the jobs that call a reusable
// workflow.
func parseWorkflow(content []byte) (name string, uses []string, err error) {
	var doc struct {
		Name string    `yaml:"name"`
		Jobs yaml.Node `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return "", nil, err
	}
	var list usesList
	if doc.Jobs.Kind == yaml.MappingNode {
		// Walk the node instead of decoding into a map, to keep the jobs in file order.
		for i := 0; i+1 < len(doc.Jobs.Content); i += 2 {
			var job struct {
				Uses  string `yaml:"uses"`
				Steps []struct {
					Uses string `yaml:"uses"`
				} `yaml:"steps"`
			}
			if err := doc.Jobs.Content[i+1].Decode(&job); err != nil {
				return "", nil, fmt.Errorf("job %s: %w", doc.Jobs.Content[i].Value, err)
			}
			list.add(job.Uses)
			for _, step := range job.Steps {
				list.add(step.Uses)
			}
		}
	}
	return doc.Name, list.values, nil
}

// parseAction returns the name of an action and, if it is a composite one, the `uses` values of its steps. Other
// actions, in JavaScript or Docker, have no steps.
func parseAction(content []byte) (name string, uses []string, composite bool, err error) {
	var doc struct {
		Name string `yaml:"name"`
		Runs struct {
			Using string    `yaml:"using"`
			Steps yaml.Node `yaml:"steps"`
		} `yaml:"runs"`
	}
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return "", nil, false, err
	}
	if !strings.EqualFold(doc.Runs.Using, "composite") {
		return doc.Name, nil, false, nil
	}
	var steps []struct {
		Uses string `yaml:"uses"`
	}
	if !doc.Runs.Steps.IsZero() {
		if err := doc.Runs.Steps.Decode(&steps); err != nil {
			return "", nil, false, fmt.Errorf("steps: %w", err)
		}
	}
	var list usesList
	for _, step := range steps {
		list.add(step.Uses)
	}
	return doc.Name, list.values, true, nil
}

// isActionFile reports whether the file at p defines an action. In .github/workflows, any YAML file is a workflow.
func isActionFile(p string) bool {
	name := path.Base(p)
	return (name == "action.yml" || name == "action.yaml") && path.Dir(p) != workflowsDir
}

// localActionDir returns the folder of the action a `uses: ./path` value names, from the repository's root: "." for the
// root, and a path that isn't local for one that leaves the repository. ok is false for any other value, and for a
// workflow of the repository.
func localActionDir(uses string) (dir string, ok bool) {
	rest, ok := strings.CutPrefix(uses, "./")
	if !ok {
		return "", false
	}
	dir = path.Clean(rest)
	return dir, path.Dir(dir) != workflowsDir || !isYAMLFile(dir)
}

// isVersionedAction reports whether a `uses` value references a release that can be checked for updates, i.e.
// OWNER/REPO[/PATH]@REF, as opposed to a local action or workflow (./path) or a Docker image.
func isVersionedAction(uses string) bool {
	return strings.Contains(uses, "@") && !strings.HasPrefix(uses, "./") && !strings.HasPrefix(uses, "docker://")
}

// applyUpdates rewrites `name@current` references to `name@latest` for every update with a latest version.
// References are only replaced as a whole: updating actions/checkout@v4 leaves actions/checkout@v4.1.0 alone. A commit
// SHA is replaced with the SHA of the latest version, see updatePin.
func applyUpdates(content string, updates []actionVersion) string {
	for _, u := range updates {
		if u.Latest == "" {
			continue
		}
		if u.LatestSHA != "" {
			content = updatePin(content, u)
			continue
		}
		re := regexp.MustCompile(`(?m)(^|[\s"'])` + regexp.QuoteMeta(u.Name+"@"+u.Current) + `($|[\s"',}\]])`)
		replacement := "${1}" + strings.ReplaceAll(u.Name+"@"+u.Latest, "$", "$$") + "${2}"
		content = re.ReplaceAllString(content, replacement)
	}
	return content
}

// versionComment matches the start of a comment that names the version of the SHA before it: # v4.1.0, or # tag=v4.
var versionComment = regexp.MustCompile(`^([ \t]*#[ \t]*(?:tag=)?)(?:v\d+(?:\.\d+)*|\d+(?:\.\d+)+)(?:[-+][\w.+-]+)?\b`)

// updatePin moves an action pinned to a commit SHA to the SHA of its latest version, so that it stays pinned. The
// version goes in the comment after it: in place of the old one, or in a new comment if nothing follows the SHA.
func updatePin(content string, u actionVersion) string {
	re := regexp.MustCompile(`(?m)(^|[\s"'])` + regexp.QuoteMeta(u.Name+"@"+u.Current) + `(["']?)([ \t\r,}\]].*)?$`)
	return re.ReplaceAllStringFunc(content, func(match string) string {
		groups := re.FindStringSubmatch(match)
		before, quote, rest := groups[1], groups[2], groups[3]
		switch {
		case strings.TrimSpace(rest) == "":
			rest = " # " + u.Latest + rest
		case versionComment.MatchString(rest):
			prefix := versionComment.FindStringSubmatch(rest)[1]
			rest = prefix + u.Latest + versionComment.ReplaceAllLiteralString(rest, "")
		}
		return before + u.Name + "@" + u.LatestSHA + quote + rest
	})
}
