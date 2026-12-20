package flow

import (
	"strings"
	"testing"
	"time"
)

// waitsFile has a workflow-level group, a job-level group and each form of
// runs-on: a label, a list, a runner group with labels, an expression.
const waitsFile = `name: Deploy
on: push
concurrency:
  group: deploy-${{ github.ref }}
  cancel-in-progress: false
jobs:
  build:
    runs-on: ubuntu-latest
    steps: [{run: make}]
  gpu:
    runs-on: [self-hosted, gpu]
    concurrency: gpu-${{ github.ref }}
    steps: [{run: make}]
  big:
    runs-on:
      group: large
      labels: [linux-x64]
    steps: [{run: make}]
  matrix:
    runs-on: ${{ matrix.os }}
    strategy: {matrix: {os: [ubuntu-latest]}}
    steps: [{run: make}]
`

func TestConcurrencyAndRunsOnAreRead(t *testing.T) {
	w := Parse(".github/workflows/deploy.yml", []byte(waitsFile))
	if w.ParseError != "" || w.Concurrency != "deploy-${{ github.ref }}" {
		t.Fatalf("workflow = %q, %q", w.Concurrency, w.ParseError)
	}
	byID := map[string]Job{}
	for _, j := range w.Jobs {
		byID[j.ID] = j
	}
	for id, want := range map[string]string{
		"build": "ubuntu-latest", "gpu": "self-hosted,gpu", "big": "group: large,linux-x64", "matrix": "${{ matrix.os }}",
	} {
		if got := strings.Join(byID[id].RunsOn, ","); got != want {
			t.Fatalf("%s runs-on = %q, want %q", id, got, want)
		}
	}
	if byID["gpu"].Concurrency != "gpu-${{ github.ref }}" || byID["build"].Concurrency != "" {
		t.Fatalf("job groups = %q, %q", byID["gpu"].Concurrency, byID["build"].Concurrency)
	}
}

func TestAGroupIsMadeFromTheRunsFacts(t *testing.T) {
	ctx := Context{"github.workflow": "Deploy", "github.ref": "refs/heads/main", "github.head_ref": "", "github.event.pull_request.number": float64(12)}
	if got := Interpolate("${{ github.workflow }}-${{ github.event.pull_request.number || github.ref }}", ctx); !got.Known || got.Value != "Deploy-12" {
		t.Fatalf("group = %+v", got)
	}
	if got := Interpolate("${{ github.workflow }}-${{ github.head_ref || github.ref }}", ctx); !got.Known || got.Value != "Deploy-refs/heads/main" {
		t.Fatalf("|| falls through to the ref: %+v", got)
	}
	got := Interpolate("deploy-${{ inputs.env }}-${{ vars.REGION }}", ctx)
	if got.Known || strings.Join(got.Unknown, ",") != "inputs.env,vars.REGION" {
		t.Fatalf("unknown = %+v", got)
	}
	// The ref decides that the expression is true, not which value it has.
	if got := Interpolate("deploy-${{ inputs.env || github.ref }}", ctx); got.Known || strings.Join(got.Unknown, ",") != "inputs.env" {
		t.Fatalf("an unknown operand leaves the value unknown: %+v", got)
	}
	if got := Interpolate("plain", nil); !got.Known || got.Value != "plain" {
		t.Fatalf("plain = %+v", got)
	}
	if got := Interpolate("deploy-${{ github.ref", ctx); got.Known {
		t.Fatalf("an unclosed expression is not known: %+v", got)
	}
}

var waitsNow = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

func mainFacts() RunFacts {
	return RunFacts{Context: Context{"github.ref": "refs/heads/main"}, Event: "push", Active: true}
}

func TestWhyARunWaits(t *testing.T) {
	w := Parse(".github/workflows/deploy.yml", []byte(waitsFile))
	holder := ActiveRun{ID: 812, Number: 812, Workflow: "Deploy", Branch: "main", File: w, Facts: mainFacts()}
	feature := ActiveRun{ID: 813, Number: 813, Workflow: "Deploy", Branch: "feature", File: w,
		Facts: RunFacts{Context: Context{"github.ref": "refs/heads/feature"}}}
	run := WaitingRun{ID: 900, Status: "pending", CreatedAt: waitsNow.Add(-time.Minute), Facts: mainFacts()}

	got, jobs := ExplainWaits(w, run, nil, []ActiveRun{feature, holder}, waitsNow)
	if got == nil || got.Kind != WaitConcurrency || got.Group != "deploy-refs/heads/main" || got.Holder == nil ||
		got.Holder.RunNumber != 812 || got.Holder.Branch != "main" || len(jobs) != 0 {
		t.Fatalf("held = %+v, %v", got, jobs)
	}

	// A run never holds its own group: with no other, no run Runnir read holds it.
	got, _ = ExplainWaits(w, WaitingRun{ID: 812, Status: "pending", Facts: mainFacts()}, nil, []ActiveRun{holder}, waitsNow)
	if got == nil || got.Holder != nil || got.Note != NotHeld {
		t.Fatalf("not held = %+v", got)
	}

	// A group that reads what only the run knows.
	secret := Parse(".github/workflows/deploy.yml", []byte(strings.Replace(waitsFile, "deploy-${{ github.ref }}", "deploy-${{ vars.REGION }}", 1)))
	got, _ = ExplainWaits(secret, run, nil, []ActiveRun{holder}, waitsNow)
	if got == nil || got.Kind != WaitConcurrency || got.Group != "deploy-${{ vars.REGION }}" || strings.Join(got.Unknown, ",") != "vars.REGION" || got.Holder != nil {
		t.Fatalf("unknown = %+v", got)
	}

	// Held, yet the file has no group: the file may differ.
	plain := Parse(".github/workflows/deploy.yml", []byte(strings.Replace(waitsFile, "concurrency:\n  group: deploy-${{ github.ref }}\n  cancel-in-progress: false\n", "", 1)))
	if got, _ := ExplainWaits(plain, run, nil, nil, waitsNow); got == nil || got.Kind != WaitNotKnown || !strings.Contains(got.Note, "no concurrency group") {
		t.Fatalf("no group = %+v", got)
	}

	// Queued with no job: nothing for a while, then not known.
	queued := WaitingRun{ID: 900, Status: "queued", CreatedAt: waitsNow.Add(-time.Minute), Facts: mainFacts()}
	if got, _ := ExplainWaits(w, queued, nil, nil, waitsNow); got != nil {
		t.Fatalf("queued a minute = %+v", got)
	}
	queued.CreatedAt = waitsNow.Add(-10 * time.Minute)
	if got, _ := ExplainWaits(w, queued, nil, nil, waitsNow); got == nil || got.Kind != WaitNotKnown || !got.QueuedSince.Equal(queued.CreatedAt) {
		t.Fatalf("queued long = %+v", got)
	}
}

func TestWhyJobsWait(t *testing.T) {
	w := Parse(".github/workflows/deploy.yml", []byte(waitsFile))
	run := WaitingRun{ID: 900, Status: "in_progress", Facts: mainFacts()}
	holder := ActiveRun{ID: 812, Number: 812, Workflow: "Deploy", Branch: "main", File: w, Facts: mainFacts(), Holding: []string{"gpu"}}
	recent, old := waitsNow.Add(-time.Minute), waitsNow.Add(-10*time.Minute)
	_, waits := ExplainWaits(w, run, []WaitingJob{
		{Name: "build", Status: "queued", QueuedSince: recent},
		{Name: "gpu", Status: "pending", QueuedSince: recent},
		{Name: "big", Status: "queued", QueuedSince: recent},
		{Name: "matrix (ubuntu-latest)", Status: "queued", QueuedSince: old},
	}, []ActiveRun{holder}, waitsNow)
	byJob := map[string]Wait{}
	for _, wait := range waits {
		byJob[wait.JobID] = wait
	}
	if _, ok := byJob["build"]; ok || len(waits) != 3 {
		t.Fatalf("a hosted job queued a minute says nothing: %+v", waits)
	}
	if g := byJob["gpu"]; g.Kind != WaitConcurrency || g.Group != "gpu-refs/heads/main" || g.Holder == nil || g.Holder.RunID != 812 {
		t.Fatalf("gpu = %+v", g)
	}
	if b := byJob["big"]; b.Kind != WaitSelfHosted || strings.Join(b.Labels, ",") != "group: large,linux-x64" || !b.QueuedSince.Equal(recent) {
		t.Fatalf("big = %+v", b)
	}
	if m := byJob["matrix"]; m.Kind != WaitNotKnown || m.Note != ByExpression || strings.Join(m.Labels, ",") != "${{ matrix.os }}" {
		t.Fatalf("matrix = %+v", m)
	}
	if waits[0].JobID != "gpu" || waits[1].JobID != "big" || waits[2].JobID != "matrix" {
		t.Fatalf("not in the file's order: %+v", waits)
	}

	// A run whose job of the group finished, or whose jobs were not read,
	// holds nothing; the run whose job goes on does.
	done := holder
	done.Holding = []string{}
	unread := holder
	unread.ID, unread.Holding = 813, nil
	running := holder
	running.ID, running.Number = 814, 814
	gpu := []WaitingJob{{Name: "gpu", Status: "pending", QueuedSince: recent}}
	if _, waits := ExplainWaits(w, run, gpu, []ActiveRun{done, unread}, waitsNow); len(waits) != 1 || waits[0].Holder != nil || waits[0].Note != NotHeld {
		t.Fatalf("finished or unread holder = %+v", waits)
	}
	if _, waits := ExplainWaits(w, run, gpu, []ActiveRun{done, unread, running}, waitsNow); len(waits) != 1 || waits[0].Holder == nil || waits[0].Holder.RunID != 814 {
		t.Fatalf("the run whose job goes on = %+v", waits)
	}

	// A hosted job queued long is not known, with nothing to add.
	_, waits = ExplainWaits(w, run, []WaitingJob{{Name: "build", Status: "queued", QueuedSince: old}}, nil, waitsNow)
	if len(waits) != 1 || waits[0].Kind != WaitNotKnown || waits[0].Note != "" || strings.Join(waits[0].Labels, ",") != "ubuntu-latest" {
		t.Fatalf("hosted long = %+v", waits)
	}

	// Approval is GitHub's to say; a started job and one no job claims say nothing.
	_, waits = ExplainWaits(w, run, []WaitingJob{
		{Name: "build", Status: "waiting", QueuedSince: old}, {Name: "gpu", Status: "in_progress"}, {Name: "other", Status: "queued", QueuedSince: old},
	}, nil, waitsNow)
	if len(waits) != 0 {
		t.Fatalf("left out = %+v", waits)
	}
}

func TestWorkflowAndJobGroupsShareOneNamespace(t *testing.T) {
	run := WaitingRun{ID: 900, Status: "pending", Facts: mainFacts()}
	// The waiting run's workflow group is held by a job of another run.
	byJob := Parse(".github/workflows/release.yml", []byte(`on: push
jobs:
  ship:
    runs-on: ubuntu-latest
    concurrency: deploy-${{ github.ref }}
    steps: [{run: make}]
`))
	waiting := Parse(".github/workflows/deploy.yml", []byte(`on: push
concurrency: deploy-${{ github.ref }}
jobs:
  build:
    runs-on: ubuntu-latest
    concurrency: ship-${{ github.ref }}
    steps: [{run: make}]
`))
	other := ActiveRun{ID: 812, Number: 812, Workflow: "Release", Branch: "main", File: byJob, Facts: mainFacts(), Holding: []string{"ship"}}
	if got, _ := ExplainWaits(waiting, run, nil, []ActiveRun{other}, waitsNow); got == nil || got.Holder == nil || got.Holder.RunID != 812 {
		t.Fatalf("a job's group holds a workflow: %+v", got)
	}
	// A job waits for a group another run holds at the workflow level.
	byRun := Parse(".github/workflows/ship.yml", []byte(`on: push
concurrency: ship-${{ github.ref }}
jobs:
  go:
    runs-on: ubuntu-latest
    steps: [{run: make}]
`))
	holder := ActiveRun{ID: 813, Number: 813, Workflow: "Ship", Branch: "main", File: byRun, Facts: mainFacts()}
	going := WaitingRun{ID: 900, Status: "in_progress", Facts: mainFacts()}
	_, waits := ExplainWaits(waiting, going, []WaitingJob{{Name: "build", Status: "pending"}}, []ActiveRun{holder}, waitsNow)
	if len(waits) != 1 || waits[0].Holder == nil || waits[0].Holder.RunID != 813 {
		t.Fatalf("a workflow's group holds a job: %+v", waits)
	}
}

func TestAMatrixJobTellsTheWaitOfTheEntryThatSaysMost(t *testing.T) {
	w := Parse(".github/workflows/deploy.yml", []byte(`on: push
jobs:
  test:
    runs-on: ubuntu-latest
    concurrency: test-${{ github.ref }}
    strategy: {matrix: {n: [1, 2]}}
    steps: [{run: make}]
`))
	run := WaitingRun{ID: 900, Status: "in_progress", Facts: mainFacts()}
	holder := ActiveRun{ID: 812, Number: 812, Workflow: "Deploy", Branch: "main", File: w, Facts: mainFacts(), Holding: []string{"test"}}
	for _, since := range []time.Time{waitsNow.Add(-time.Minute), waitsNow.Add(-10 * time.Minute)} {
		_, waits := ExplainWaits(w, run, []WaitingJob{
			{Name: "test (1)", Status: "queued", QueuedSince: since},
			{Name: "test (2)", Status: "pending", QueuedSince: since},
		}, []ActiveRun{holder}, waitsNow)
		// The queued entry has entered the group, so it is the one holding it.
		if len(waits) != 1 || waits[0].Kind != WaitConcurrency || waits[0].Holder != nil || waits[0].Note != SameRun {
			t.Fatalf("queued %v ago = %+v", waitsNow.Sub(since), waits)
		}
	}
}

func TestAJobOfTheRunItselfMayHoldTheGroup(t *testing.T) {
	w := Parse(".github/workflows/deploy.yml", []byte(`on: push
jobs:
  first:
    runs-on: ubuntu-latest
    concurrency: deploy-${{ github.ref }}
    steps: [{run: make}]
  second:
    runs-on: ubuntu-latest
    concurrency: deploy-${{ github.ref }}
    steps: [{run: make}]
`))
	run := WaitingRun{ID: 900, Status: "in_progress", Facts: mainFacts()}
	_, waits := ExplainWaits(w, run, []WaitingJob{{Name: "first", Status: "in_progress"}, {Name: "second", Status: "pending"}}, nil, waitsNow)
	if len(waits) != 1 || waits[0].JobID != "second" || waits[0].Holder != nil || waits[0].Note != SameRun {
		t.Fatalf("a sibling holds = %+v", waits)
	}
	// Once the sibling finished, it holds nothing.
	_, waits = ExplainWaits(w, run, []WaitingJob{{Name: "first", Status: "completed"}, {Name: "second", Status: "pending"}}, nil, waitsNow)
	if len(waits) != 1 || waits[0].Note != NotHeld {
		t.Fatalf("a finished sibling = %+v", waits)
	}
}
