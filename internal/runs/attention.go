package runs

import (
	"cmp"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

// attentionKind is why a run needs the user, in the order the kinds are listed.
type attentionKind int

const (
	kindWaiting attentionKind = iota
	kindFailed
	kindRunning
)

type attention struct {
	run  github.WorkflowRun
	kind attentionKind
}

// needAttention returns the runs of a repository, given newest first, that go on, wait for someone, or failed, unless a
// later run of the same workflow for the same branch and event has passed. A run that was cancelled or skipped says
// nothing about the failure before it.
func needAttention(runs []github.WorkflowRun) []attention {
	type line struct{ workflow, repo, branch, event string }
	settled := map[line]bool{} // by a later run
	var list []attention
	for _, r := range runs {
		// The workflows that GitHub manages can share a name, and forks the name of a branch.
		l := line{cmp.Or(r.Path, r.Name), r.HeadRepository.FullName, r.HeadBranch, r.Event}
		switch {
		case r.Status == "waiting":
			list = append(list, attention{r, kindWaiting})
		case r.Status != "completed":
			list = append(list, attention{r, kindRunning})
		case r.Conclusion == "cancelled", r.Conclusion == "skipped", r.Conclusion == "stale", settled[l]:
		default:
			settled[l] = true
			if r.Conclusion == "action_required" {
				list = append(list, attention{r, kindWaiting})
			} else if failed(r.Conclusion) {
				list = append(list, attention{r, kindFailed})
			}
		}
	}
	return list
}
