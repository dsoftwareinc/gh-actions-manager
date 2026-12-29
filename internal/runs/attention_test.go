package runs

import (
	"slices"
	"testing"

	"github.com/dsoftwareinc/gh-actions-manager/v2/internal/github"
)

func TestNeedAttention(t *testing.T) {
	// run makes a completed run with a conclusion, or one with a status, changed by change.
	run := func(state string, change ...func(r *github.WorkflowRun)) github.WorkflowRun {
		r := github.WorkflowRun{Name: "CI", Path: ".github/workflows/ci.yml", HeadBranch: "main", Event: "push",
			Status: "completed", Conclusion: state, HeadRepository: github.Repository{FullName: "o/a"}}
		if slices.Contains([]string{"in_progress", "queued", "pending", "requested", "waiting"}, state) {
			r.Status, r.Conclusion = state, ""
		}
		for _, c := range change {
			c(&r)
		}
		return r
	}
	type runs = []github.WorkflowRun
	type kinds = map[int]attentionKind // by place in the runs
	for _, tc := range []struct {
		name string
		runs runs
		want kinds
	}{
		{"failure", runs{run("failure")}, kinds{0: kindFailed}},
		{"fixed", runs{run("success"), run("failure")}, nil},
		{"another branch passed", runs{run("success", func(r *github.WorkflowRun) { r.HeadBranch = "x" }), run("failure")},
			kinds{1: kindFailed}},
		{"another event passed", runs{run("success", func(r *github.WorkflowRun) { r.Event = "schedule" }), run("failure")},
			kinds{1: kindFailed}},
		{"a fork's branch passed",
			runs{run("success", func(r *github.WorkflowRun) { r.HeadRepository.FullName = "x/a" }), run("failure")},
			kinds{1: kindFailed}},
		{"another workflow of that name passed",
			runs{run("success", func(r *github.WorkflowRun) { r.Path = "other.yml" }), run("failure")}, kinds{1: kindFailed}},
		{"cancelled", runs{run("cancelled"), run("failure")}, kinds{1: kindFailed}},
		{"skipped", runs{run("skipped"), run("failure")}, kinds{1: kindFailed}},
		{"stale", runs{run("stale"), run("failure")}, kinds{1: kindFailed}},
		{"failed again", runs{run("failure"), run("failure")}, kinds{0: kindFailed}},
		{"running after a failure", runs{run("in_progress"), run("failure")}, kinds{0: kindRunning, 1: kindFailed}},
		{"running after a fix", runs{run("in_progress"), run("success"), run("failure")}, kinds{0: kindRunning}},
		{"queued", runs{run("queued"), run("pending"), run("requested")},
			kinds{0: kindRunning, 1: kindRunning, 2: kindRunning}},
		{"waiting", runs{run("waiting")}, kinds{0: kindWaiting}},
		{"action required", runs{run("action_required")}, kinds{0: kindWaiting}},
		{"action no longer required", runs{run("success"), run("action_required")}, nil},
		{"timed out", runs{run("timed_out")}, kinds{0: kindFailed}},
		{"failed to start", runs{run("startup_failure")}, kinds{0: kindFailed}},
	} {
		for i := range tc.runs {
			tc.runs[i].ID = int64(i)
		}
		got := needAttention(tc.runs)
		if len(got) != len(tc.want) {
			t.Errorf("%s: %d runs, want %d", tc.name, len(got), len(tc.want))
		}
		for _, a := range got {
			if kind, ok := tc.want[int(a.run.ID)]; !ok || a.kind != kind {
				t.Errorf("%s: run %d listed as %d, want %d, %v", tc.name, a.run.ID, a.kind, kind, ok)
			}
		}
	}
}
