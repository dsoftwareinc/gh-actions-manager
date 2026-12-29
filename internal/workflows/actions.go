package workflows

import (
	"errors"
	"io/fs"
	"slices"
	"strings"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/cmdutil"
)

// loadActions reads and parses the composite actions of the repository that its workflows use, directly or through each
// other, and the one at its root, sorted by path. It skips, with a warning, those it can't find, and those that can't
// be parsed, whose number it returns.
func loadActions(a *cmdutil.App, repo repository, workflows []usesFile) (actions []usesFile, skipped int, err error) {
	type reference struct{ dir, uses, from string }
	var queue []reference
	asked, read := make(map[string]bool), make(map[string]bool) // folders, and paths of files
	follow := func(f usesFile) {
		for _, u := range f.Uses {
			if dir, ok := localActionDir(u); ok && !asked[dir] {
				asked[dir] = true
				queue = append(queue, reference{dir, u, f.Path})
			}
		}
	}
	for _, wf := range workflows {
		follow(wf)
	}
	if !asked["."] {
		asked["."] = true
		queue = append(queue, reference{dir: "."})
	}
	for ; len(queue) > 0; queue = queue[1:] {
		ref := queue[0]
		p, content, err := repo.ReadAction(ref.dir)
		switch {
		case errors.Is(err, fs.ErrNotExist) && ref.uses == "": // no action at the root
			continue
		case errors.Is(err, fs.ErrNotExist): // it may be in a repository that an earlier step checks out
			a.Log.Warnf("Skipping %s, used in %s: not found in the repository", ref.uses, ref.from)
			continue
		case errors.Is(err, errOutsideRepo) && ref.uses == "":
			a.Log.Warnf("Skipping the action at the root: it is %v", err)
			continue
		case errors.Is(err, errOutsideRepo):
			a.Log.Warnf("Skipping %s, used in %s: it is outside the repository", ref.uses, ref.from)
			continue
		case err != nil:
			return nil, 0, err
		case read[p]:
			continue
		}
		read[p] = true
		action, ok, broken := newAction(a, p, content)
		if broken {
			skipped++
		}
		if ok {
			actions = append(actions, action)
			follow(action)
		}
	}
	sortByPath(actions)
	return actions, skipped, nil
}

// newAction parses the file of an action. ok is false if it isn't a composite action, or is broken: not a valid one.
func newAction(a *cmdutil.App, p string, content []byte) (action usesFile, ok, broken bool) {
	name, uses, composite, err := parseAction(content)
	if err != nil {
		a.Log.Warnf("Skipping %s, it is not a valid action: %v", p, err)
		return usesFile{}, false, true
	}
	if name == "" {
		name = p
	}
	return usesFile{Path: p, Name: name, Uses: uses, Content: content, Action: true}, composite, false
}

func sortByPath(files []usesFile) {
	slices.SortFunc(files, func(a, b usesFile) int { return strings.Compare(a.Path, b.Path) })
}
