package localstart

import (
	"strings"
	"testing"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
)

const ci, release = ".github/workflows/ci.yml", ".github/workflows/release.yml"

func job(id string, support corev1.LocalJobSupport, needs ...string) *corev1.LocalRunJob {
	return &corev1.LocalRunJob{Id: id, Name: id, Support: support, Needs: needs}
}

var (
	contained = corev1.LocalJobSupport_LOCAL_JOB_SUPPORT_SUPPORTED
	host      = corev1.LocalJobSupport_LOCAL_JOB_SUPPORT_HOST
	cannot    = corev1.LocalJobSupport_LOCAL_JOB_SUPPORT_UNSUPPORTED
)

func lanes() []*corev1.LocalRunLane {
	return []*corev1.LocalRunLane{
		{WorkflowId: ci, WorkflowName: "CI", Jobs: []*corev1.LocalRunJob{
			job("build", contained), job("test", contained, "build"), job("mac", host), job("publish", contained, "mac"), job("win", cannot)}},
		{WorkflowId: release, WorkflowName: "Release", Jobs: []*corev1.LocalRunJob{job("ship", contained)}},
	}
}

func TestWorkflowsAndJobsAreChosenByName(t *testing.T) {
	// A name matches in any case.
	whole, named, err := selection([]Workflow{{Workflow: "ci"}}, lanes())
	if err != nil {
		t.Fatal(err)
	}
	// Every job that can run here except macOS jobs and those that need one.
	if got := strings.Join(whole[ci], ","); got != "build,test" || len(named) != 0 || len(whole[release]) != 0 {
		t.Fatalf("ticks %v, macOS %v", whole, named)
	}
	both, named, err := selection([]Workflow{{Workflow: "ci.yml", Jobs: []string{"test", "mac"}}, {Workflow: "Release"}}, lanes())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(both[ci], ",") != "build,mac,test" || strings.Join(both[release], ",") != "ship" || !named[key(ci, "mac")] {
		t.Fatalf("ticks %v, macOS %v", both, named)
	}
}

func TestSelectionRefusals(t *testing.T) {
	for _, c := range []struct {
		asked []Workflow
		want  string
	}{
		{[]Workflow{{Workflow: "deploy.yml"}}, "No workflow matches deploy.yml. The workspace's workflows: " + ci + ", " + release + "."},
		{[]Workflow{{Workflow: "CI", Jobs: []string{"lint"}}}, ci + " has no job lint. Its jobs: build, test, mac, publish, win."},
		{[]Workflow{{Workflow: "CI", Jobs: []string{"win"}}}, "The job win cannot run here: act does not support it"},
		{[]Workflow{{Workflow: "CI", Jobs: []string{"publish"}}}, "The jobs named need mac, which runs on this Mac. macOS jobs run only when named: name it too."},
	} {
		if _, _, err := selection(c.asked, lanes()); err == nil || err.Error() != c.want {
			t.Errorf("%v: %v, want %q", c.asked, err, c.want)
		}
	}
}
