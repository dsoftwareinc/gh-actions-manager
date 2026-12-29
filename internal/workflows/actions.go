package workflows

import (
	"errors"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/cmdutil"
)

// ownActions are the actions of the repository itself.
type ownActions struct {
	actions []usesFile      // the composite ones, sorted by path
	read    map[string]bool // the paths of the files read, those of other actions and broken ones too
	skipped int             // how many files aren't valid
}

// add parses the file of an action, and adds it if it is a composite one. It skips a file that isn't valid, with a
// warning.
func (o *ownActions) add(a *cmdutil.App, p string, content []byte) (action usesFile, ok bool) {
	o.read[p] = true
	name, uses, composite, err := parseAction(content)
	if err != nil {
		a.Log.Warnf("Skipping %s, it is not a valid action: %v", p, err)
		o.skipped++
		return usesFile{}, false
	}
	if !composite {
		return usesFile{}, false
	}
	if name == "" {
		name = p
	}
	action = usesFile{Path: p, Name: name, Uses: uses, Content: content, Action: true}
	o.actions = append(o.actions, action)
	return action, true
}

func (o *ownActions) sort() {
	slices.SortFunc(o.actions, func(a, b usesFile) int { return strings.Compare(a.Path, b.Path) })
}

// loadActions reads the actions of the repository that its workflows use, directly or through each other, and the one
// at its root. It skips, with a warning, those it can't find.
func loadActions(a *cmdutil.App, repo repository, workflows []usesFile) (*ownActions, error) {
	own := &ownActions{read: make(map[string]bool)}
	type reference struct{ dir, uses, from string }
	var queue []reference
	asked := make(map[string]bool)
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
			return nil, err
		case own.read[p]:
			continue
		}
		if action, ok := own.add(a, p, content); ok {
			follow(action)
		}
	}
	own.sort()
	return own, nil
}

// loadOtherActions adds to own the actions among paths that it doesn't have yet.
func loadOtherActions(a *cmdutil.App, repo repository, paths []string, own *ownActions) error {
	var (
		wg       sync.WaitGroup
		contents = make([][]byte, len(paths))
		errs     = make([]error, len(paths))
		sem      = make(chan struct{}, maxConcurrentLookups)
	)
	for i, p := range paths {
		if own.read[p] {
			continue
		}
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			contents[i], errs[i] = repo.ReadFile(p)
		})
	}
	wg.Wait()
	for i, p := range paths {
		switch {
		case own.read[p]:
		case errors.Is(errs[i], fs.ErrNotExist): // it has just been removed
			a.Log.Warnf("Action %s not found in %s", p, repo)
			own.skipped++
		case errs[i] != nil:
			return errs[i]
		default:
			own.add(a, p, contents[i])
		}
	}
	own.sort()
	return nil
}

// leftOut counts the composite actions of a local repository that own doesn't have.
func leftOut(a *cmdutil.App, repo repository, own *ownActions) int {
	paths, _, err := repo.ActionPaths()
	if err != nil {
		a.Log.Debugf("Not looking for the actions that no workflow uses: %v", err)
		return 0
	}
	n := 0
	for _, p := range paths {
		if own.read[p] {
			continue
		}
		if content, err := repo.ReadFile(p); err == nil {
			if _, _, composite, err := parseAction(content); err == nil && composite {
				n++
			}
		}
	}
	return n
}

// actionPaths returns those of files that define an action, sorted. In a folder with both names, action.yml counts, as
// it does for GitHub.
func actionPaths(files []string) []string {
	byDir := make(map[string]string)
	for _, f := range files {
		if dir := path.Dir(f); isActionFile(f) && path.Base(byDir[dir]) != actionFiles[0] {
			byDir[dir] = f
		}
	}
	return slices.Sorted(maps.Values(byDir))
}
