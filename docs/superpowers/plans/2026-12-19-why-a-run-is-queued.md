# Why a Run Is Queued (B36) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The run graph says why a run, or a job of it, has not started: a concurrency group another run holds, an environment waiting for approval, a runner GitHub does not host, a long wait Runnir cannot explain, or a GitHub Actions incident.

**Architecture:** A pure `flow.ExplainWaits` (next to `ExplainSkips`) reads the run's workflow file, the run's facts, its jobs and the other active runs with their files, and returns the waits. `GetRunWorkflow` adds those waits, the approvals it reads from `pending_deployments`, and, when the app asks, an incident from githubstatus.com through a small cached client. The app maps the new messages, draws a line above the graph for the run, a word on each waiting node and a panel under it (B35's panel, generalized).

**Tech Stack:** Go (Core, `flow`, `github`, `server`), protobuf with buf, Swift 6 / SwiftUI with Swift Testing.

**Spec:** [docs/superpowers/specs/2026-12-19-why-a-run-is-queued-design.md](../specs/2026-12-19-why-a-run-is-queued-design.md)

## Global Constraints

- No new GitHub permission; the runner list is not read.
- "Not known" with the names Runnir lacks; never a guess.
- Recovery only through B13's confirmed Cancel and Re-run and the existing confirmed Approve (`CoreRunAction.approveDeployments`); B36 adds no action of its own.
- The GitHub status check is off by default, turned on in Settings › Runs, never used for Enterprise servers (a server with a non-empty `github.Server.ID`), read at most every five minutes, and the request carries no token and nothing of the user.
- A GitHub-hosted job is "not known" only after `flow.LongQueue` (5 minutes).
- Node words: "group busy", "needs approval", "self-hosted runner", "not known".
- Contracts change in place (no release yet): no new versions, no aliases.
- No AI attribution anywhere: no `Co-Authored-By`, no "Generated with" in commits, code or docs. Commits are signed: `git commit -S`.
- App dropdowns and dialogs only through Runnir's own (`DropdownTests`); every `Button` gets `DesignButtonStyle()` or `.hit` (`PointerCoverageTests`).
- Build and test the app with `-derivedDataPath build/crash`, never the default DerivedData.
- Do not stage `docs/research/pain-*`, `docs/research/pain-tracker.md` or `.telemetry/`.

## File Structure

| File | Change | Responsibility |
| --- | --- | --- |
| `core/internal/flow/workflow.go` | Modify | Read `concurrency` (workflow and job) and `runs-on` |
| `core/internal/flow/expr.go` | Modify | `Interpolate`: a `${{ }}` template's value for a context |
| `core/internal/flow/waits.go` | Create | `ExplainWaits` and its types |
| `core/internal/flow/waits_test.go` | Create | Tests of the three above |
| `core/internal/github/actions.go` | Modify | `PendingDeployment.Reviewers` |
| `core/internal/github/status.go` | Create | `StatusPage`: GitHub Actions on githubstatus.com, cached |
| `core/internal/github/status_test.go` | Create | Its tests |
| `contracts/grpc/runnir/core/v1/runnir_core.proto` | Modify | `check_github_status`, `RunWait`, `JobWait`, `WaitKind`, `WaitEnvironment` |
| `core/internal/gen/...`, `apps/macos/Runnir/IPC/Generated/...` | Regenerate | Generated code |
| `core/internal/server/skips.go` | Modify | `explainSkips` also returns what it read; `runFacts` gains `github.run_id`, `github.run_number` |
| `core/internal/server/waits.go` | Create | `explainWaits`: flow's waits, approvals, the incident |
| `core/internal/server/github.go` | Modify | `GetRunWorkflow` adds the waits |
| `core/internal/server/server.go`, `service.go` | Modify | `Options.GitHubStatusURL`, `service.statusPage` |
| `core/internal/server/waits_test.go` | Create | Fake-server tests for every cause |
| `apps/macos/Runnir/IPC/CoreGitHubModels.swift` | Modify | `CoreRunWait` and friends on `CoreRunWorkflow` |
| `apps/macos/Runnir/IPC/CoreService.swift`, `GRPCCoreService.swift`, `CoreHub.swift` | Modify | `checkGitHubStatus` and the mapping |
| `apps/macos/Runnir/Features/Desktop/RunWaits.swift` | Create | Setting, sentences, line and panel details |
| `apps/macos/Runnir/Features/Desktop/RunGraphViews.swift` | Modify | Line, node words, `JobReasonPanel`, request key |
| `apps/macos/Runnir/Features/Settings/SettingsOverlay.swift` | Modify | The Runs section shows the new toggle |
| `apps/macos/RunnirTests/RunWaitTests.swift` | Create | App tests |
| `apps/macos/RunnirTests/RunGraphTests.swift`, `CoreHubTests.swift`, `CoreProcessSupervisorTests.swift` | Modify | Renamed panel, new protocol parameter |
| `apps/macos/Runnir.xcodeproj/project.pbxproj` | Modify | The two new Swift files |
| `docs/product/mvp-implementation-checklist.md`, `implementation-status.md`, `docs/legal/security-privacy-policy.md`, the spec | Modify | Docs |

---

### Task 1: Read concurrency groups and runs-on; interpolate templates

**Files:**
- Modify: `core/internal/flow/workflow.go` (the `Job` and `Workflow` types, `Parse`, `jobExtras`)
- Modify: `core/internal/flow/expr.go` (add `Text` and `Interpolate` after `Read`)
- Test: `core/internal/flow/waits_test.go` (create)

**Interfaces:**
- Produces: `Workflow.Concurrency string`; `Job.Concurrency string`; `Job.RunsOn []string` (as written; a runner group as `"group: <name>"`); `type Text struct { Value string; Known bool; Read []Value; Unknown, Unsupported []string }`; `func Interpolate(text string, ctx Context) Text`.

- [ ] **Step 1: Write the failing tests**

Create `core/internal/flow/waits_test.go`:

```go
package flow

import (
	"strings"
	"testing"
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
	ctx := Context{"github.workflow": "Deploy", "github.ref": "refs/heads/main", "github.event.pull_request.number": float64(12)}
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
	if got := Interpolate("plain", nil); !got.Known || got.Value != "plain" {
		t.Fatalf("plain = %+v", got)
	}
	if got := Interpolate("deploy-${{ github.ref", ctx); got.Known {
		t.Fatalf("an unclosed expression is not known: %+v", got)
	}
}
```

- [ ] **Step 2: Run them and see them fail**

Run: `cd core && go test ./internal/flow -run 'TestConcurrencyAndRunsOnAreRead|TestAGroupIsMadeFromTheRunsFacts'`
Expected: FAIL to compile: `w.Concurrency undefined`, `undefined: Interpolate`.

- [ ] **Step 3: Read concurrency and runs-on**

In `core/internal/flow/workflow.go`, add to `Job` after `ManualInputs`:

```go
	// Concurrency is the job's own concurrency group as written, ${{ }}
	// kept; empty without one. RunsOn is its runs-on as written: labels,
	// and a runner group as "group: <name>".
	Concurrency string
	RunsOn      []string
```

Add to `Workflow` after `Jobs`:

```go
	// Concurrency is the workflow's concurrency group as written, ${{ }}
	// kept; empty without one.
	Concurrency string
```

In `Parse`, extend the top-level switch:

```go
				case "concurrency":
					workflow.Concurrency = concurrencyGroup(yamlnode.Resolve(top.Content[i+1]))
```

and the job literal:

```go
		workflow.Jobs = append(workflow.Jobs, Job{
			ID: j.ID, Name: j.Name, Needs: j.Needs, Manual: j.Manual, ManualInputs: j.ManualInputs,
			If: extra.If, Environment: extra.Environment, Uses: extra.Uses, Matrix: extra.Matrix,
			Concurrency: extra.Concurrency, RunsOn: extra.RunsOn,
		})
```

In `jobExtras`, add two cases to the job body's switch:

```go
			case "concurrency":
				job.Concurrency = concurrencyGroup(value)
			case "runs-on":
				job.RunsOn = runsOnLabels(value)
```

Add below `jobExtras`:

```go
// concurrencyGroup is a concurrency block's group: the value itself, or
// its group key.
func concurrencyGroup(node *yaml.Node) string {
	switch node.Kind {
	case yaml.ScalarNode:
		return node.Value
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == "group" {
				if v := yamlnode.Resolve(node.Content[i+1]); v.Kind == yaml.ScalarNode {
					return v.Value
				}
			}
		}
	}
	return ""
}

// runsOnLabels is a job's runs-on as written: a label, a list of labels, or a
// mapping of a runner group and labels.
func runsOnLabels(node *yaml.Node) []string {
	if node.Kind != yaml.MappingNode {
		return yamlnode.Scalars(node)
	}
	var out []string
	for i := 0; i+1 < len(node.Content); i += 2 {
		value := yamlnode.Resolve(node.Content[i+1])
		switch node.Content[i].Value {
		case "group":
			if value.Kind == yaml.ScalarNode {
				out = append(out, "group: "+value.Value)
			}
		case "labels":
			out = append(out, yamlnode.Scalars(value)...)
		}
	}
	return out
}
```

- [ ] **Step 4: Add `Interpolate`**

In `core/internal/flow/expr.go`, after `Read`:

```go
// Text is a template with its ${{ }} expressions replaced, and what they
// read, as Interpolate makes it.
type Text struct {
	Value string
	// Known: every expression was read and has a value.
	Known       bool
	Read        []Value
	Unknown     []string
	Unsupported []string
}

// Interpolate replaces each ${{ }} in text with its value for the context,
// as GitHub makes a concurrency group: null is empty, a number has no
// trailing zeros. An expression that reads what the context does not
// have, or that Runnir cannot read, leaves the text not known.
func Interpolate(text string, ctx Context) Text {
	out := Text{Known: true}
	var b strings.Builder
	for {
		start := strings.Index(text, "${{")
		if start < 0 {
			b.WriteString(text)
			break
		}
		end := strings.Index(text[start:], "}}")
		if end < 0 {
			out.Known = false
			break
		}
		b.WriteString(text[:start])
		p := &parser{tokens: tokenize(strings.TrimSpace(text[start+3 : start+end])), ctx: ctx}
		v := p.or()
		for _, r := range p.read {
			if !slices.Contains(out.Read, r) {
				out.Read = append(out.Read, r)
			}
		}
		for _, u := range p.unknown {
			if !slices.Contains(out.Unknown, u) {
				out.Unknown = append(out.Unknown, u)
			}
		}
		for _, u := range p.unsupported {
			if !slices.Contains(out.Unsupported, u) {
				out.Unsupported = append(out.Unsupported, u)
			}
		}
		if p.failed || p.pos != len(p.tokens) || v.unknown {
			out.Known = false
		} else {
			b.WriteString(str(v.value))
		}
		text = text[start+end+2:]
	}
	out.Value = b.String()
	return out
}
```

(`slices` and `strings` are already imported in `expr.go`.)

- [ ] **Step 5: Run the tests and see them pass**

Run: `cd core && go test ./internal/flow`
Expected: PASS (the new tests and every existing `flow` test).

- [ ] **Step 6: Commit**

```bash
git add core/internal/flow/workflow.go core/internal/flow/expr.go core/internal/flow/waits_test.go
git commit -S -m "Core: read concurrency groups and runs-on, and make a group from a run's facts"
```

---

### Task 2: `flow.ExplainWaits`

**Files:**
- Create: `core/internal/flow/waits.go`
- Test: `core/internal/flow/waits_test.go` (append)

**Interfaces:**
- Consumes: Task 1's `Workflow.Concurrency`, `Job.Concurrency`, `Job.RunsOn`, `Interpolate`; the existing `RunFacts`, `RunJobNodes`, `differs`.
- Produces:
  - `const LongQueue = 5 * time.Minute`
  - `type WaitKind int` with `WaitConcurrency`, `WaitApproval`, `WaitSelfHosted`, `WaitNotKnown`, `WaitIncident`
  - `type Holder struct { RunID, RunNumber int64; Workflow, Branch string }`
  - `type Wait struct { JobID string; Kind WaitKind; Group string; Holder *Holder; Unknown []string; Labels []string; QueuedSince time.Time; Note string }`
  - `type WaitingRun struct { ID int64; Status string; CreatedAt time.Time; Facts RunFacts }`
  - `type WaitingJob struct { Name, Status string; QueuedSince time.Time }`
  - `type ActiveRun struct { ID, Number int64; Workflow, Branch string; File Workflow; Facts RunFacts }`
  - `func ExplainWaits(w Workflow, run WaitingRun, jobs []WaitingJob, others []ActiveRun, now time.Time) (*Wait, []Wait)`
  - Notes as constants: `NotHeld`, `ByExpression`.

- [ ] **Step 1: Write the failing tests**

Append to `core/internal/flow/waits_test.go` (add `"time"` to its imports):

```go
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
	holder := ActiveRun{ID: 812, Number: 812, Workflow: "Deploy", Branch: "main", File: w, Facts: mainFacts()}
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
```

- [ ] **Step 2: Run them and see them fail**

Run: `cd core && go test ./internal/flow -run 'TestWhyARunWaits|TestWhyJobsWait'`
Expected: FAIL to compile: `undefined: ActiveRun`, `undefined: ExplainWaits`.

- [ ] **Step 3: Write `waits.go`**

Create `core/internal/flow/waits.go`:

```go
package flow

import (
	"strings"
	"time"
)

// LongQueue is how long a job on a GitHub-hosted runner may stay queued
// before Runnir says that it does not know why.
const LongQueue = 5 * time.Minute

// WaitKind says why a run, or a job of it, has not started.
type WaitKind int

const (
	// WaitConcurrency: its concurrency group is held, by the run named or
	// by one Runnir has not read.
	WaitConcurrency WaitKind = iota + 1
	// WaitApproval: an environment waits for approval. GitHub says which;
	// ExplainWaits does not give it.
	WaitApproval
	// WaitSelfHosted: its runs-on names no GitHub-hosted runner.
	WaitSelfHosted
	// WaitNotKnown: GitHub does not say, and the file does not tell.
	WaitNotKnown
	// WaitIncident: GitHub Actions has an incident; githubstatus.com says.
	WaitIncident
)

// Holder is a run that holds a concurrency group.
type Holder struct {
	RunID, RunNumber int64
	Workflow, Branch string
}

// Wait says why the run, or one job of the file, has not started.
type Wait struct {
	// JobID is the job of the file; empty for the whole run.
	JobID string
	Kind  WaitKind
	// Group is the concurrency group as the run's facts make it; as
	// written when it reads what Runnir does not know, named in Unknown.
	Group   string
	Holder  *Holder
	Unknown []string
	// Labels are the job's runs-on as written.
	Labels      []string
	QueuedSince time.Time
	Note        string
}

// WaitingRun is the run whose waits are told.
type WaitingRun struct {
	ID        int64
	Status    string
	CreatedAt time.Time
	Facts     RunFacts
}

// WaitingJob is a job of the run as GitHub lists it.
type WaitingJob struct {
	Name, Status string
	QueuedSince  time.Time
}

// ActiveRun is another run of the repository that goes on, with the file
// at its commit and its facts: it may hold a concurrency group.
type ActiveRun struct {
	ID, Number       int64
	Workflow, Branch string
	File             Workflow
	Facts            RunFacts
}

const (
	// NotHeld: no run Runnir read holds the group.
	NotHeld = "No run Runnir has read holds this group; it may be an older run or one of another workflow."
	// ByExpression: a job's runs-on is an expression.
	ByExpression = "Its runs-on is set by an expression, so Runnir cannot tell which runner it waits for."
)

// ExplainWaits says why the run, and each job of the file whose run jobs
// wait, has not started: a concurrency group, a runner GitHub does not
// host, or a wait longer than LongQueue Runnir cannot explain. A wait for
// approval is GitHub's to say and is left out, as are jobs that started and
// jobs no job of the file claims. The jobs' waits come in the file's order,
// one a job: that of its first run job that waits.
func ExplainWaits(w Workflow, run WaitingRun, jobs []WaitingJob, others []ActiveRun, now time.Time) (*Wait, []Wait) {
	var runWait *Wait
	switch {
	case run.Status == "pending" && w.Concurrency != "":
		wait := held("", w.Concurrency, run, others, func(o ActiveRun) []string { return []string{o.File.Concurrency} })
		runWait = &wait
	case run.Status == "pending":
		runWait = &Wait{Kind: WaitNotKnown, Note: "GitHub holds the run before it starts, yet the file at this commit has no concurrency group: " + differs}
	case run.Status == "queued" && len(jobs) == 0 && long(run.CreatedAt, now):
		runWait = &Wait{Kind: WaitNotKnown, QueuedSince: run.CreatedAt}
	}
	names := make([]string, len(jobs))
	for i, j := range jobs {
		names[i] = j.Name
	}
	first := map[string]WaitingJob{}
	for i, id := range RunJobNodes(w, names) {
		if _, seen := first[id]; id != "" && !seen && (jobs[i].Status == "queued" || jobs[i].Status == "pending") {
			first[id] = jobs[i]
		}
	}
	var out []Wait
	for _, j := range w.Jobs {
		if job, ok := first[j.ID]; ok {
			if wait, ok := jobWait(j, job, run, others, now); ok {
				out = append(out, wait)
			}
		}
	}
	return runWait, out
}

func jobWait(j Job, job WaitingJob, run WaitingRun, others []ActiveRun, now time.Time) (Wait, bool) {
	if job.Status == "pending" {
		if j.Concurrency == "" {
			return Wait{JobID: j.ID, Kind: WaitNotKnown, QueuedSince: job.QueuedSince,
				Note: "GitHub holds it before it starts, yet the file at this commit gives it no concurrency group: " + differs}, true
		}
		wait := held(j.ID, j.Concurrency, run, others, jobGroups)
		wait.QueuedSince = job.QueuedSince
		return wait, true
	}
	wait := Wait{JobID: j.ID, Labels: j.RunsOn, QueuedSince: job.QueuedSince}
	switch {
	case byExpression(j.RunsOn):
		if !long(job.QueuedSince, now) {
			return Wait{}, false
		}
		wait.Kind, wait.Note = WaitNotKnown, ByExpression
	case len(j.RunsOn) > 0 && !githubHosted(j.RunsOn):
		wait.Kind = WaitSelfHosted
	case long(job.QueuedSince, now):
		wait.Kind = WaitNotKnown
	default:
		return Wait{}, false
	}
	return wait, true
}

// held is a wait for a concurrency group: the other run whose group, as
// groups gives it, is the same (GitHub compares groups without regard to
// case), or what Runnir lacks to tell.
func held(jobID, group string, run WaitingRun, others []ActiveRun, groups func(ActiveRun) []string) Wait {
	wait := Wait{JobID: jobID, Kind: WaitConcurrency, Group: group}
	text := Interpolate(group, run.Facts.Context)
	if !text.Known {
		wait.Unknown = append(append([]string{}, text.Unknown...), text.Unsupported...)
		if len(wait.Unknown) == 0 {
			wait.Note = "Runnir cannot read this group, so it cannot tell which run holds it."
		}
		return wait
	}
	wait.Group = text.Value
	for _, o := range others {
		if o.ID == run.ID {
			continue
		}
		for _, g := range groups(o) {
			if g == "" {
				continue
			}
			if t := Interpolate(g, o.Facts.Context); t.Known && strings.EqualFold(t.Value, text.Value) {
				wait.Holder = &Holder{RunID: o.ID, RunNumber: o.Number, Workflow: o.Workflow, Branch: o.Branch}
				return wait
			}
		}
	}
	wait.Note = NotHeld
	return wait
}

// jobGroups are the job-level groups of a run's file.
func jobGroups(o ActiveRun) []string {
	var out []string
	for _, j := range o.File.Jobs {
		if j.Concurrency != "" {
			out = append(out, j.Concurrency)
		}
	}
	return out
}

// githubHosted: every label names a GitHub-hosted image (ubuntu-24.04,
// macos-latest, windows-2025, and their arm variants). A larger runner
// with a name of its own, which only an admin can list, reads as not
// hosted.
func githubHosted(labels []string) bool {
	for _, l := range labels {
		l = strings.ToLower(strings.TrimSpace(l))
		if !strings.HasPrefix(l, "ubuntu-") && !strings.HasPrefix(l, "macos-") && !strings.HasPrefix(l, "windows-") {
			return false
		}
	}
	return true
}

func byExpression(labels []string) bool {
	for _, l := range labels {
		if strings.Contains(l, "${{") {
			return true
		}
	}
	return false
}

// long: queued since longer than LongQueue; a time GitHub did not give is not.
func long(since, now time.Time) bool {
	return !since.IsZero() && now.Sub(since) > LongQueue
}
```

- [ ] **Step 4: Run the tests and see them pass**

Run: `cd core && go test ./internal/flow && go vet ./internal/flow`
Expected: PASS, no vet output.

- [ ] **Step 5: Commit**

```bash
git add core/internal/flow/waits.go core/internal/flow/waits_test.go
git commit -S -m "Core: explain why a run or its jobs wait, from the file and the active runs"
```

---

### Task 3: Reviewers of a pending deployment; GitHub's status page

**Files:**
- Modify: `core/internal/github/actions.go:61-88` (`PendingDeployment`, `PendingDeployments`)
- Create: `core/internal/github/status.go`
- Test: `core/internal/github/status_test.go` (create)

**Interfaces:**
- Produces:
  - `PendingDeployment.Reviewers []string` (a user's login, a team's name)
  - `const StatusSummaryURL = "https://www.githubstatus.com/api/v2/summary.json"`
  - `type ActionsStatus struct { Operational bool; Title, URL string }`
  - `type StatusPage struct { URL string; HTTP *http.Client; Now func() time.Time; ... }`
  - `func (p *StatusPage) Actions(ctx context.Context) (ActionsStatus, error)`

- [ ] **Step 1: Write the failing tests**

Create `core/internal/github/status_test.go`:

```go
package github

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const degradedSummary = `{"components":[{"name":"Git Operations","status":"operational"},{"name":"Actions","status":"degraded_performance"}],
"incidents":[{"name":"Slow Pages","shortlink":"https://stspg.io/pages","components":[{"name":"Pages"}]},
{"name":"Delayed Actions jobs","shortlink":"https://stspg.io/actions","components":[{"name":"Actions"}]}]}`

func TestTheStatusPageIsReadAtMostEveryFiveMinutes(t *testing.T) {
	var reads atomic.Int64
	body := degradedSummary
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		if r.Header.Get("Authorization") != "" || r.Header.Get("User-Agent") != "Runnir" {
			t.Errorf("the request carries %q, %q", r.Header.Get("Authorization"), r.Header.Get("User-Agent"))
		}
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	page := &StatusPage{URL: server.URL, Now: func() time.Time { return now }}

	got, err := page.Actions(context.Background())
	if err != nil || got.Operational || got.Title != "Delayed Actions jobs" || got.URL != "https://stspg.io/actions" {
		t.Fatalf("degraded = %+v, %v", got, err)
	}
	now = now.Add(4 * time.Minute)
	if again, _ := page.Actions(context.Background()); again != got || reads.Load() != 1 {
		t.Fatalf("within five minutes = %+v, %d reads", again, reads.Load())
	}
	body = `{"components":[{"name":"Actions","status":"operational"}],"incidents":[]}`
	now = now.Add(2 * time.Minute)
	if got, err := page.Actions(context.Background()); err != nil || !got.Operational || got.Title != "" || reads.Load() != 2 {
		t.Fatalf("operational = %+v, %v, %d reads", got, err, reads.Load())
	}
}

func TestAStatusPageWithoutActionsIsAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"components":[{"name":"Pages","status":"major_outage"}]}`))
	}))
	defer server.Close()
	if _, err := (&StatusPage{URL: server.URL}).Actions(context.Background()); err == nil {
		t.Fatal("a summary without Actions says nothing of Actions")
	}
}
```

- [ ] **Step 2: Run them and see them fail**

Run: `cd core && go test ./internal/github -run 'StatusPage'`
Expected: FAIL to compile: `undefined: StatusPage`.

- [ ] **Step 3: Write `status.go`**

Create `core/internal/github/status.go`:

```go
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// StatusSummaryURL is githubstatus.com's summary of GitHub's components.
const StatusSummaryURL = "https://www.githubstatus.com/api/v2/summary.json"

// statusEvery is how long a read of the status page stands.
const statusEvery = 5 * time.Minute

// ActionsStatus is GitHub Actions' state on githubstatus.com.
type ActionsStatus struct {
	// Operational: the Actions component reports no problem.
	Operational bool
	// Title and URL are the open incident's, the first that names Actions
	// or else the first; URL is the status page without one.
	Title, URL string
}

// StatusPage reads GitHub Actions' state from githubstatus.com, at most
// once every five minutes, a failed read included. The request carries no
// token and nothing of the user. The zero value reads StatusSummaryURL.
type StatusPage struct {
	URL  string
	HTTP *http.Client
	Now  func() time.Time

	mu   sync.Mutex
	at   time.Time
	read ActionsStatus
	err  error
}

// Actions is GitHub Actions' state as last read, read again when the last
// read is older than five minutes.
func (p *StatusPage) Actions(ctx context.Context) (ActionsStatus, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	if !p.at.IsZero() && now().Sub(p.at) < statusEvery {
		return p.read, p.err
	}
	p.read, p.err = p.fetch(ctx)
	p.at = now()
	return p.read, p.err
}

func (p *StatusPage) fetch(ctx context.Context) (ActionsStatus, error) {
	address, client := p.URL, p.HTTP
	if address == "" {
		address = StatusSummaryURL
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return ActionsStatus{}, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "Runnir")
	response, err := client.Do(request)
	if err != nil {
		return ActionsStatus{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return ActionsStatus{}, fmt.Errorf("githubstatus.com answered %s", response.Status)
	}
	var body struct {
		Components []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"components"`
		Incidents []struct {
			Name       string `json:"name"`
			Shortlink  string `json:"shortlink"`
			Components []struct {
				Name string `json:"name"`
			} `json:"components"`
		} `json:"incidents"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&body); err != nil {
		return ActionsStatus{}, err
	}
	found := false
	out := ActionsStatus{}
	for _, c := range body.Components {
		if strings.EqualFold(c.Name, "Actions") {
			found, out.Operational = true, c.Status == "operational"
		}
	}
	if !found {
		return ActionsStatus{}, errors.New("githubstatus.com does not list Actions")
	}
	if out.Operational {
		return out, nil
	}
	for _, incident := range body.Incidents {
		names := false
		for _, c := range incident.Components {
			names = names || strings.EqualFold(c.Name, "Actions")
		}
		if out.Title == "" || names {
			out.Title, out.URL = incident.Name, incident.Shortlink
		}
		if names {
			break
		}
	}
	if out.URL == "" {
		out.URL = "https://www.githubstatus.com"
	}
	return out, nil
}
```

- [ ] **Step 4: Add reviewers to pending deployments**

In `core/internal/github/actions.go`, add to `PendingDeployment`:

```go
	// Reviewers may approve it: a user's login, a team's name.
	Reviewers []string
```

and in `PendingDeployments` replace the body type and the loop:

```go
	var body []struct {
		Environment struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"environment"`
		CanApprove bool `json:"current_user_can_approve"`
		Reviewers  []struct {
			Reviewer struct {
				Login string `json:"login"`
				Name  string `json:"name"`
			} `json:"reviewer"`
		} `json:"reviewers"`
	}
	if err := c.get(ctx, repoPath(owner, name, fmt.Sprintf("/actions/runs/%d/pending_deployments", runID)), nil, &body); err != nil {
		return nil, err
	}
	out := make([]PendingDeployment, 0, len(body))
	for _, item := range body {
		deployment := PendingDeployment{EnvironmentID: item.Environment.ID, Environment: item.Environment.Name, CanApprove: item.CanApprove}
		for _, r := range item.Reviewers {
			if who := cmp.Or(r.Reviewer.Login, r.Reviewer.Name); who != "" {
				deployment.Reviewers = append(deployment.Reviewers, who)
			}
		}
		out = append(out, deployment)
	}
	return out, nil
```

Add `"cmp"` to the file's imports.

- [ ] **Step 5: Run the tests and see them pass**

Run: `cd core && go test ./internal/github && go vet ./internal/github`
Expected: PASS (new and existing `github` tests).

- [ ] **Step 6: Commit**

```bash
git add core/internal/github/actions.go core/internal/github/status.go core/internal/github/status_test.go
git commit -S -m "Core: read who may approve a deployment, and GitHub Actions on githubstatus.com"
```

---

### Task 4: The contract and `GetRunWorkflow`'s waits

**Files:**
- Modify: `contracts/grpc/runnir/core/v1/runnir_core.proto:1122-1185`
- Regenerate: `core/internal/gen/runnir/core/v1/*`, `apps/macos/Runnir/IPC/Generated/runnir/core/v1/*`
- Modify: `core/internal/server/skips.go` (`explainSkips` returns what it read; `runFacts`)
- Create: `core/internal/server/waits.go`
- Modify: `core/internal/server/github.go:238-273` (`GetRunWorkflow`)
- Modify: `core/internal/server/server.go` (`Options.GitHubStatusURL`, the `service` literal), `core/internal/server/service.go` (`statusPage` field)
- Test: `core/internal/server/waits_test.go` (create)

**Interfaces:**
- Consumes: Task 2's `flow.ExplainWaits` and types; Task 3's `github.StatusPage`, `PendingDeployment.Reviewers`.
- Produces (proto, Go names): `GetRunWorkflowRequest.CheckGithubStatus bool`; `GetRunWorkflowResponse.RunWait *RunWait`, `.Waits []*JobWait`; `WaitKind_WAIT_KIND_CONCURRENCY|APPROVAL|SELF_HOSTED|NOT_KNOWN|INCIDENT`; `RunWait{Kind, Group, HolderRunId, HolderRunNumber, HolderWorkflow, HolderBranch, Unknown, IncidentTitle, IncidentUrl, Note, QueuedSince}`; `JobWait{JobId, Kind, Group, HolderRunId, HolderRunNumber, HolderWorkflow, HolderBranch, Unknown, Environments []*WaitEnvironment, Labels, QueuedSince, Note}`; `WaitEnvironment{Name, CanApprove, Reviewers}`.
- Swift names generated: `Runnir_Core_V1_RunWait`, `Runnir_Core_V1_JobWait`, `Runnir_Core_V1_WaitEnvironment`, `Runnir_Core_V1_WaitKind` (`.concurrency`, `.approval`, `.selfHosted`, `.notKnown`, `.incident`), fields `jobID`, `holderRunID`, `incidentURL`, `queuedSince`/`hasQueuedSince`, `canApprove`; request `checkGithubStatus`; response `runWait`/`hasRunWait`, `waits`.

- [ ] **Step 1: Change the contract**

In `contracts/grpc/runnir/core/v1/runnir_core.proto`, add to `GetRunWorkflowRequest` after `run_attempt`:

```proto
  // Also ask githubstatus.com whether GitHub Actions has an incident while
  // the run waits (Settings › Runs, B36). Never for an Enterprise server.
  bool check_github_status = 6;
```

Add to `GetRunWorkflowResponse` after `source_note`:

```proto
  // Why the run has not started, for the line above its graph (B36);
  // unset when it started or finished, or when GitHub does not say why yet.
  RunWait run_wait = 7;
  // Why each job of the file that waits has not started, one a job.
  repeated JobWait waits = 8;
```

After `message JobSkip { ... }` add:

```proto
enum WaitKind {
  WAIT_KIND_UNSPECIFIED = 0;
  // Its concurrency group is held: by the run named, or by one Runnir has
  // not read; or the group reads what Runnir does not know.
  WAIT_KIND_CONCURRENCY = 1;
  // An environment waits for approval.
  WAIT_KIND_APPROVAL = 2;
  // Its runs-on names no GitHub-hosted runner.
  WAIT_KIND_SELF_HOSTED = 3;
  // GitHub does not say why, and the file does not tell.
  WAIT_KIND_NOT_KNOWN = 4;
  // githubstatus.com reports an incident with GitHub Actions.
  WAIT_KIND_INCIDENT = 5;
}

message RunWait {
  WaitKind kind = 1;
  // The concurrency group as the run makes it; as written when it reads
  // what Runnir does not know, named in unknown.
  string group = 2;
  // The run that holds the group; 0 when none Runnir read does.
  int64 holder_run_id = 3;
  int64 holder_run_number = 4;
  string holder_workflow = 5;
  string holder_branch = 6;
  repeated string unknown = 7;
  string incident_title = 8;
  string incident_url = 9;
  // A sentence when the kind alone does not say enough.
  string note = 10;
  // Since when GitHub has not started it; unset when not known.
  google.protobuf.Timestamp queued_since = 11;
}

message WaitEnvironment {
  string name = 1;
  // The signed-in user may approve it.
  bool can_approve = 2;
  // Who may approve it: a user's login, a team's name.
  repeated string reviewers = 3;
}

message JobWait {
  // The job's id in the workflow file.
  string job_id = 1;
  WaitKind kind = 2;
  // As in RunWait, for a job-level concurrency group.
  string group = 3;
  int64 holder_run_id = 4;
  int64 holder_run_number = 5;
  string holder_workflow = 6;
  string holder_branch = 7;
  repeated string unknown = 8;
  // For APPROVAL: the environments waiting; empty when they could not be read.
  repeated WaitEnvironment environments = 9;
  // Its runs-on as written.
  repeated string labels = 10;
  google.protobuf.Timestamp queued_since = 11;
  string note = 12;
}
```

- [ ] **Step 2: Regenerate**

Run:

```bash
PATH="$HOME/.cache/runnir-swift-plugins/swift-protobuf/.build/out/Products/Release:$HOME/.cache/runnir-swift-plugins/grpc-swift-protobuf/.build/out/Products/Release:$PATH" scripts/generate-contracts.sh
```

Expected: `buf lint` silent, `git status` shows changes in `core/internal/gen/runnir/core/v1/` and `apps/macos/Runnir/IPC/Generated/runnir/core/v1/` only. `cd core && go build ./...` succeeds.

- [ ] **Step 3: Write the failing server tests**

Create `core/internal/server/waits_test.go`:

```go
//go:build !windows

package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/github"
)

// The "waits" file holds the workflow's group and a job-level group; the
// "jobs" file has the same jobs without the workflow's group; "quiet" has
// neither; "secret" reads a variable; "lonely" has a group no other run has.
const waitsWorkflow = `name: Deploy
on: push
concurrency: deploy-${{ github.event_name }}
jobs:
  build:
    runs-on: ubuntu-latest
    steps: [{run: make}]
  gpu:
    runs-on: [self-hosted, gpu]
    steps: [{run: make}]
  hosted:
    runs-on: ubuntu-latest
    steps: [{run: make}]
  matrix:
    runs-on: ${{ matrix.os }}
    strategy: {matrix: {os: [ubuntu-latest]}}
    steps: [{run: make}]
  release:
    runs-on: ubuntu-latest
    concurrency: release-${{ github.event_name }}
    steps: [{run: make}]
  stage:
    runs-on: ubuntu-latest
    environment: staging
    steps: [{run: make}]
`

func waitsRun(id int64, status, sha string) string {
	return `{"id":` + itoa(id) + `,"workflow_id":7,"name":"Deploy","run_number":` + itoa(id) + `,"run_attempt":1,"event":"push",` +
		`"head_branch":"main","head_sha":"` + sha + `","status":"` + status + `","conclusion":null,` +
		`"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","path":".github/workflows/deploy.yml@refs/heads/main"}`
}

// fakeWaitsGitHub serves runs 900 to 904 that wait, and run 812 that holds
// their groups; status serves githubstatus.com.
type fakeWaitsGitHub struct {
	mu              sync.Mutex
	deploymentsDown bool
	statusReads     atomic.Int64
}

func (f *fakeWaitsGitHub) handler(t *testing.T) http.HandlerFunc {
	runs := map[int64]string{
		812: waitsRun(812, "in_progress", "waits"),
		900: waitsRun(900, "pending", "waits"),
		901: waitsRun(901, "in_progress", "jobs"),
		902: waitsRun(902, "pending", "secret"),
		903: waitsRun(903, "queued", "quiet"),
		904: waitsRun(904, "pending", "lonely"),
	}
	files := map[string]string{
		"waits":  waitsWorkflow,
		"jobs":   strings.Replace(waitsWorkflow, "concurrency: deploy-${{ github.event_name }}\n", "", 1),
		"secret": strings.Replace(waitsWorkflow, "deploy-${{ github.event_name }}", "deploy-${{ vars.REGION }}", 1),
		"lonely": strings.Replace(waitsWorkflow, "deploy-${{ github.event_name }}", "lonely-${{ github.event_name }}", 1),
	}
	// "quiet" has no group at all, so the queued run 903 holds none.
	files["quiet"] = strings.Replace(files["jobs"], "    concurrency: release-${{ github.event_name }}\n", "", 1)
	jobs901 := `{"total_count":6,"jobs":[
{"id":1,"run_id":901,"run_attempt":1,"name":"build","status":"in_progress","started_at":"2026-01-01T00:00:00Z"},
{"id":2,"run_id":901,"run_attempt":1,"name":"gpu","status":"queued","started_at":"2026-01-01T00:00:00Z"},
{"id":3,"run_id":901,"run_attempt":1,"name":"hosted","status":"queued","started_at":"2026-01-01T00:00:00Z"},
{"id":4,"run_id":901,"run_attempt":1,"name":"matrix (ubuntu-latest)","status":"queued","started_at":"2026-01-01T00:00:00Z"},
{"id":5,"run_id":901,"run_attempt":1,"name":"release","status":"pending","started_at":"2026-01-01T00:00:00Z"},
{"id":6,"run_id":901,"run_attempt":1,"name":"stage","status":"waiting","started_at":"2026-01-01T00:00:00Z"}]}`
	return func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		switch {
		case path == "/repos/o/r":
			_, _ = w.Write([]byte(`{"full_name":"o/r","private":true,"visibility":"private","default_branch":"main","html_url":"https://github.com/o/r"}`))
		case path == "/repos/o/r/actions/workflows":
			_, _ = w.Write([]byte(`{"total_count":1,"workflows":[{"id":7,"name":"Deploy","path":".github/workflows/deploy.yml","state":"active"}]}`))
		case path == "/repos/o/r/actions/runs":
			list := []string{runs[904], runs[903], runs[902], runs[901], runs[900], runs[812]}
			_, _ = w.Write([]byte(`{"total_count":6,"workflow_runs":[` + strings.Join(list, ",") + `]}`))
		case path == "/repos/o/r/actions/runs/901/jobs":
			_, _ = w.Write([]byte(jobs901))
		case strings.HasPrefix(path, "/repos/o/r/actions/runs/") && strings.HasSuffix(path, "/jobs"):
			_, _ = w.Write([]byte(`{"total_count":0,"jobs":[]}`))
		case path == "/repos/o/r/actions/runs/901/pending_deployments":
			f.mu.Lock()
			down := f.deploymentsDown
			f.mu.Unlock()
			if down {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			_, _ = w.Write([]byte(`[{"environment":{"id":1,"name":"staging"},"current_user_can_approve":true,"reviewers":[{"type":"User","reviewer":{"login":"octocat"}}]},
{"environment":{"id":2,"name":"production"},"current_user_can_approve":false,"reviewers":[{"type":"Team","reviewer":{"name":"Ops","slug":"ops"}}]}]`))
		case strings.HasPrefix(path, "/repos/o/r/actions/runs/"):
			id := strings.TrimPrefix(path, "/repos/o/r/actions/runs/")
			for runID, body := range runs {
				if itoa(runID) == id {
					_, _ = w.Write([]byte(body))
					return
				}
			}
			w.WriteHeader(http.StatusNotFound)
		case path == "/repos/o/r/contents/.github/workflows/deploy.yml":
			if file, ok := files[r.URL.Query().Get("ref")]; ok {
				_, _ = w.Write([]byte(file))
				return
			}
			w.WriteHeader(http.StatusNotFound)
		case path == "/repos/o/r/pulls":
			_, _ = w.Write([]byte(`[]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func (f *fakeWaitsGitHub) status() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		f.statusReads.Add(1)
		_, _ = w.Write([]byte(`{"components":[{"name":"Actions","status":"partial_outage"}],
"incidents":[{"name":"Delayed Actions jobs","shortlink":"https://stspg.io/actions","components":[{"name":"Actions"}]}]}`))
	}
}

// waitsRig is linkedRig with githubstatus.com served by the fake, the
// repository in a workspace whose saved runs are read once.
func waitsRig(t *testing.T) (corev1.RunnirCoreClient, string, *fakeWaitsGitHub, context.Context) {
	t.Helper()
	fake := &fakeWaitsGitHub{}
	api := httptest.NewServer(fake.handler(t))
	t.Cleanup(api.Close)
	status := httptest.NewServer(fake.status())
	t.Cleanup(status.Close)
	path := socketPath(t)
	stop := startWith(t, path, Options{GitHubBaseURL: api.URL, GitHubStatusURL: status.URL})
	t.Cleanup(func() { _ = stop() })
	client := connect(t, path)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	opened, err := client.OpenRepository(ctx, &corev1.OpenRepositoryRequest{Path: linkedRepository(t, "https://github.com/o/r.git"), WorkspaceId: testWorkspace})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.SetGitHubCredential(ctx, &corev1.SetGitHubCredentialRequest{Token: "ghu_test"}); err != nil {
		t.Fatal(err)
	}
	activity, err := client.RefreshWorkspaceActivity(ctx, &corev1.RefreshWorkspaceActivityRequest{RepositoryId: opened.Repository.Id, Wait: true})
	if err != nil || len(activity.GetRuns()) != 6 {
		t.Fatalf("saved runs = %d, %v", len(activity.GetRuns()), err)
	}
	return client, opened.Repository.Id, fake, ctx
}

func askWaits(t *testing.T, client corev1.RunnirCoreClient, ctx context.Context, id string, run int64, check bool) *corev1.GetRunWorkflowResponse {
	t.Helper()
	got, err := client.GetRunWorkflow(ctx, &corev1.GetRunWorkflowRequest{RepositoryId: id, RunId: run, RunAttempt: 1, CheckGithubStatus: check})
	if err != nil || got.Problem != "" {
		t.Fatalf("run %d = %v, %v", run, got, err)
	}
	return got
}

func TestWhyARunIsQueued(t *testing.T) {
	client, id, fake, ctx := waitsRig(t)

	held := askWaits(t, client, ctx, id, 900, false).RunWait
	if held.GetKind() != corev1.WaitKind_WAIT_KIND_CONCURRENCY || held.Group != "deploy-push" || held.HolderRunId != 812 ||
		held.HolderRunNumber != 812 || held.HolderWorkflow != "Deploy" || held.HolderBranch != "main" {
		t.Fatalf("held = %v", held)
	}
	secret := askWaits(t, client, ctx, id, 902, false).RunWait
	if secret.GetKind() != corev1.WaitKind_WAIT_KIND_CONCURRENCY || secret.Group != "deploy-${{ vars.REGION }}" ||
		strings.Join(secret.Unknown, ",") != "vars.REGION" || secret.HolderRunId != 0 {
		t.Fatalf("secret = %v", secret)
	}
	lonely := askWaits(t, client, ctx, id, 904, false).RunWait
	if lonely.GetKind() != corev1.WaitKind_WAIT_KIND_CONCURRENCY || lonely.HolderRunId != 0 || !strings.Contains(lonely.Note, "No run Runnir has read") {
		t.Fatalf("lonely = %v", lonely)
	}

	// Queued long with no job: not known, and no status read with the check off.
	queued := askWaits(t, client, ctx, id, 903, false).RunWait
	if queued.GetKind() != corev1.WaitKind_WAIT_KIND_NOT_KNOWN || queued.QueuedSince == nil || fake.statusReads.Load() != 0 {
		t.Fatalf("queued = %v, %d status reads", queued, fake.statusReads.Load())
	}
	// With the check on, an incident says more; read once in five minutes.
	for range 2 {
		incident := askWaits(t, client, ctx, id, 903, true).RunWait
		if incident.GetKind() != corev1.WaitKind_WAIT_KIND_INCIDENT || incident.IncidentTitle != "Delayed Actions jobs" ||
			incident.IncidentUrl != "https://stspg.io/actions" {
			t.Fatalf("incident = %v", incident)
		}
	}
	if fake.statusReads.Load() != 1 {
		t.Fatalf("status reads = %d", fake.statusReads.Load())
	}
	// A held group is the reason; the status page is not asked.
	if again := askWaits(t, client, ctx, id, 900, true).RunWait; again.GetKind() != corev1.WaitKind_WAIT_KIND_CONCURRENCY {
		t.Fatalf("held with the check on = %v", again)
	}
}

func TestWhyJobsOfARunWait(t *testing.T) {
	client, id, fake, ctx := waitsRig(t)

	got := askWaits(t, client, ctx, id, 901, false)
	if got.RunWait != nil {
		t.Fatalf("a run going on has no run-level wait: %v", got.RunWait)
	}
	byJob := map[string]*corev1.JobWait{}
	for _, w := range got.Waits {
		byJob[w.JobId] = w
	}
	if len(got.Waits) != 5 || byJob["build"] != nil {
		t.Fatalf("waits = %v", got.Waits)
	}
	if g := byJob["gpu"]; g.GetKind() != corev1.WaitKind_WAIT_KIND_SELF_HOSTED || strings.Join(g.Labels, ",") != "self-hosted,gpu" {
		t.Fatalf("gpu = %v", g)
	}
	if h := byJob["hosted"]; h.GetKind() != corev1.WaitKind_WAIT_KIND_NOT_KNOWN || h.QueuedSince == nil {
		t.Fatalf("hosted = %v", h)
	}
	if m := byJob["matrix"]; m.GetKind() != corev1.WaitKind_WAIT_KIND_NOT_KNOWN || !strings.Contains(m.Note, "expression") {
		t.Fatalf("matrix = %v", m)
	}
	if r := byJob["release"]; r.GetKind() != corev1.WaitKind_WAIT_KIND_CONCURRENCY || r.Group != "release-push" || r.HolderRunId != 812 {
		t.Fatalf("release = %v", r)
	}
	stage := byJob["stage"]
	if stage.GetKind() != corev1.WaitKind_WAIT_KIND_APPROVAL || len(stage.Environments) != 1 || stage.Environments[0].Name != "staging" ||
		!stage.Environments[0].CanApprove || strings.Join(stage.Environments[0].Reviewers, ",") != "octocat" {
		t.Fatalf("stage = %v", stage)
	}

	// A failed read of the deployments says so and keeps the job's wait.
	fake.mu.Lock()
	fake.deploymentsDown = true
	fake.mu.Unlock()
	for _, w := range askWaits(t, client, ctx, id, 901, false).Waits {
		if w.JobId == "stage" && (w.GetKind() != corev1.WaitKind_WAIT_KIND_APPROVAL || len(w.Environments) != 0 || w.Note == "") {
			t.Fatalf("stage with GitHub down = %v", w)
		}
	}
}

func TestTheStatusPageIsNeverAskedForAnEnterpriseServer(t *testing.T) {
	if !wantsStatus(true, github.DotCom("")) {
		t.Fatal("github.com with the check on asks")
	}
	if wantsStatus(false, github.DotCom("")) {
		t.Fatal("the check off never asks")
	}
	if wantsStatus(true, github.Server{ID: "0d9a4e5c-1f6b-4a3e-9c2d-7b8e6f5a4d3c", APIURL: "https://github.example.com/api/v3", WebHost: "github.example.com"}) {
		t.Fatal("an Enterprise server never asks")
	}
}
```

- [ ] **Step 4: Run them and see them fail**

Run: `cd core && go test ./internal/server -run 'TestWhyARunIsQueued|TestWhyJobsOfARunWait|TestTheStatusPageIsNeverAsked'`
Expected: FAIL to compile: `unknown field GitHubStatusURL in struct literal`, `undefined: wantsStatus`.

- [ ] **Step 5: Options and the service field**

In `core/internal/server/server.go`, add to `Options` after `GitHubBaseURL`:

```go
	// GitHubStatusURL overrides githubstatus.com's summary, for tests.
	GitHubStatusURL string
```

and to the `&service{...}` literal in `build`:

```go
		statusPage:       &github.StatusPage{URL: options.GitHubStatusURL},
```

In `core/internal/server/service.go`, add after `gitHubEnvironments`:

```go
	// statusPage reads GitHub Actions' state from githubstatus.com for the
	// runs that wait (B36); nil only in tests that build a service by hand.
	statusPage *github.StatusPage
```

(`github` is already imported in `service.go`; if not, add `"runnir/core/internal/github"`.)

- [ ] **Step 6: Let `explainSkips` hand over what it read**

In `core/internal/server/skips.go`, change `explainSkips` so it also returns a `*runRead`, nil when it read nothing new:

```go
func (s *service) explainSkips(ctx context.Context, request *corev1.GetRunWorkflowRequest, target githubRepo, key workflowFileKey,
	file workflowFile, fresh bool) ([]*corev1.JobSkip, string, *runRead) {
	kept, attempt := file.skips, request.GetRunAttempt()
	known := kept != nil && attempt > 0 && attempt <= kept.attempt
	if known && kept.final {
		return kept.skips, kept.note, nil
	}
	last := func() ([]*corev1.JobSkip, string, *runRead) {
		if known {
			return kept.skips, kept.note, nil
		}
		return nil, "", nil
	}
```

Keep the body as it is down to `saved`, but keep the saved runs: replace

```go
		if saved, err := rt.Saved(ctx); err == nil {
			defaultBranch = saved.DefaultBranch
```

with

```go
		if saved, err := rt.Saved(ctx); err == nil {
			defaultBranch, savedRuns = saved.DefaultBranch, saved.Runs
```

declaring `var savedRuns []github.Run` next to `var defaultBranch string`. Replace the end of the function from `var out []*corev1.JobSkip` with:

```go
	facts := runFacts(run, repository, defaultBranch, pull, refs)
	var out []*corev1.JobSkip
	for _, skip := range flow.ExplainSkips(file.workflow, facts, runJobs) {
		out = append(out, skipMessage(skip))
	}
	note := flow.SourceNote(run.Event)
	if latest, ok := s.workflowFiles.get(key); ok {
		// A run that does not say is in its first attempt.
		latest.skips = &runSkips{attempt: max(run.RunAttempt, 1), final: run.Status == "completed" && jobsOf(run, jobs), skips: out, note: note}
		s.workflowFiles.put(key, latest)
	}
	return out, note, &runRead{run: run, jobs: jobs, saved: savedRuns, facts: facts, repository: repository,
		defaultBranch: defaultBranch, refs: refs}
}
```

In `runFacts`, add the run's id and number to the context literal:

```go
	ctx := flow.Context{
		"github.event_name": run.Event, "github.actor": run.Actor, "github.workflow": run.Name,
		"github.run_attempt": strconv.FormatInt(run.RunAttempt, 10),
		"github.run_id":      strconv.FormatInt(run.ID, 10), "github.run_number": strconv.FormatInt(run.RunNumber, 10),
	}
```

- [ ] **Step 7: Write `waits.go`**

Create `core/internal/server/waits.go`:

```go
package server

import (
	"context"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"runnir/core/internal/flow"
	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/github"
)

// maxHolders bounds the other runs whose files are read, each once, to
// find the holder of a concurrency group.
const maxHolders = 20

// runRead is what explainSkips read of a run: the run and its jobs, the
// workspace's saved runs, and the run's facts, for its waits.
type runRead struct {
	run           github.Run
	jobs          []github.Job
	saved         []github.Run
	facts         flow.RunFacts
	repository    string
	defaultBranch string
	refs          func() (map[string]bool, map[string]bool)
}

// explainWaits says why a run that goes on, or a job of it, has not
// started (B36): what the file and the other active runs tell (flow), the
// environments waiting for approval (GitHub), and, when asked for a
// github.com repository, an incident on githubstatus.com in place of a
// run-level reason Runnir does not know.
func (s *service) explainWaits(ctx context.Context, request *corev1.GetRunWorkflowRequest, target githubRepo, file workflowFile,
	read *runRead) (*corev1.RunWait, []*corev1.JobWait) {
	if read == nil || read.run.Status == "completed" {
		return nil, nil
	}
	run := flow.WaitingRun{ID: read.run.ID, Status: read.run.Status, CreatedAt: read.run.CreatedAt, Facts: read.facts}
	jobs := make([]flow.WaitingJob, 0, len(read.jobs))
	held := run.Status == "pending"
	for _, j := range read.jobs {
		jobs = append(jobs, flow.WaitingJob{Name: j.Name, Status: j.Status, QueuedSince: queuedSince(j, read.run)})
		held = held || j.Status == "pending"
	}
	var others []flow.ActiveRun
	if held {
		others = s.activeRuns(ctx, target, read)
	}
	runWait, waits := flow.ExplainWaits(file.workflow, run, jobs, others, time.Now())
	var out []*corev1.JobWait
	for _, w := range waits {
		out = append(out, jobWaitMessage(w))
	}
	out = append(out, s.approvals(ctx, target, file.workflow, read)...)
	var line *corev1.RunWait
	if runWait != nil {
		line = runWaitMessage(*runWait)
	}
	if (line == nil || line.Kind == corev1.WaitKind_WAIT_KIND_NOT_KNOWN) && s.statusPage != nil &&
		wantsStatus(request.GetCheckGithubStatus(), target.account.Server) && notStarted(read) {
		if status, err := s.statusPage.Actions(ctx); err == nil && !status.Operational {
			line = &corev1.RunWait{Kind: corev1.WaitKind_WAIT_KIND_INCIDENT, IncidentTitle: status.Title, IncidentUrl: status.URL}
		}
	}
	return line, out
}

// wantsStatus: the user turned the check on and the server is github.com;
// an Enterprise server has its own status, which Runnir does not read.
func wantsStatus(check bool, server github.Server) bool { return check && server.ID == "" }

// notStarted: the run, or a job of it, waits to start.
func notStarted(read *runRead) bool {
	if read.run.Status != "in_progress" {
		return true
	}
	return slices.ContainsFunc(read.jobs, func(j github.Job) bool {
		return j.Status == "queued" || j.Status == "pending" || j.Status == "waiting"
	})
}

// queuedSince is when a job was queued: GitHub's started_at, which it sets
// when the job is queued; the run's creation when it does not say.
func queuedSince(j github.Job, run github.Run) time.Time {
	if !j.StartedAt.IsZero() {
		return j.StartedAt
	}
	return run.CreatedAt
}

// activeRuns are the workspace's other saved runs that go on, with the
// file at each one's commit (read once and kept) and its facts.
func (s *service) activeRuns(ctx context.Context, target githubRepo, read *runRead) []flow.ActiveRun {
	var out []flow.ActiveRun
	tried := 0
	for _, r := range read.saved {
		if r.ID == read.run.ID || (r.Status != "in_progress" && r.Status != "queued" && r.Status != "waiting") {
			continue
		}
		if tried == maxHolders {
			break
		}
		tried++
		file, _, _, err := s.runWorkflowFile(ctx, target, r.ID)
		if err != nil || file.workflow.ParseError != "" {
			continue
		}
		out = append(out, flow.ActiveRun{ID: r.ID, Number: r.RunNumber, Workflow: r.Name, Branch: r.Branch, File: file.workflow,
			Facts: runFacts(r, read.repository, read.defaultBranch, nil, read.refs)})
	}
	return out
}

// approvals are the waits of the jobs GitHub holds for an environment's
// approval, with the environments as pending_deployments gives them.
func (s *service) approvals(ctx context.Context, target githubRepo, w flow.Workflow, read *runRead) []*corev1.JobWait {
	names := make([]string, len(read.jobs))
	for i, j := range read.jobs {
		names[i] = j.Name
	}
	nodes := flow.RunJobNodes(w, names)
	var waiting []string
	since := map[string]time.Time{}
	for i, j := range read.jobs {
		if id := nodes[i]; id != "" && j.Status == "waiting" && !slices.Contains(waiting, id) {
			waiting = append(waiting, id)
			since[id] = queuedSince(j, read.run)
		}
	}
	if len(waiting) == 0 {
		return nil
	}
	pending, err := target.account.Client.PendingDeployments(ctx, target.owner, target.name, read.run.ID)
	environments := map[string]string{}
	for _, j := range w.Jobs {
		environments[j.ID] = j.Environment
	}
	var out []*corev1.JobWait
	for _, id := range waiting {
		m := &corev1.JobWait{JobId: id, Kind: corev1.WaitKind_WAIT_KIND_APPROVAL, QueuedSince: stamp(since[id])}
		if err != nil {
			m.Note = "Runnir could not read from GitHub which environments wait for approval."
		}
		for _, p := range forEnvironment(pending, environments[id]) {
			m.Environments = append(m.Environments, &corev1.WaitEnvironment{Name: p.Environment, CanApprove: p.CanApprove, Reviewers: p.Reviewers})
		}
		out = append(out, m)
	}
	return out
}

// forEnvironment is the pending deployments of a job's environment; all of
// them when the file names none, names it by an expression, or names one
// GitHub does not list.
func forEnvironment(pending []github.PendingDeployment, name string) []github.PendingDeployment {
	var out []github.PendingDeployment
	if name != "" && !strings.Contains(name, "${{") {
		for _, p := range pending {
			if strings.EqualFold(p.Environment, name) {
				out = append(out, p)
			}
		}
	}
	if len(out) == 0 {
		return pending
	}
	return out
}

var waitKinds = map[flow.WaitKind]corev1.WaitKind{
	flow.WaitConcurrency: corev1.WaitKind_WAIT_KIND_CONCURRENCY, flow.WaitApproval: corev1.WaitKind_WAIT_KIND_APPROVAL,
	flow.WaitSelfHosted: corev1.WaitKind_WAIT_KIND_SELF_HOSTED, flow.WaitNotKnown: corev1.WaitKind_WAIT_KIND_NOT_KNOWN,
	flow.WaitIncident: corev1.WaitKind_WAIT_KIND_INCIDENT,
}

func runWaitMessage(w flow.Wait) *corev1.RunWait {
	m := &corev1.RunWait{Kind: waitKinds[w.Kind], Group: w.Group, Unknown: w.Unknown, Note: w.Note, QueuedSince: stamp(w.QueuedSince)}
	if h := w.Holder; h != nil {
		m.HolderRunId, m.HolderRunNumber, m.HolderWorkflow, m.HolderBranch = h.RunID, h.RunNumber, h.Workflow, h.Branch
	}
	return m
}

func jobWaitMessage(w flow.Wait) *corev1.JobWait {
	m := &corev1.JobWait{JobId: w.JobID, Kind: waitKinds[w.Kind], Group: w.Group, Unknown: w.Unknown, Labels: w.Labels,
		Note: w.Note, QueuedSince: stamp(w.QueuedSince)}
	if h := w.Holder; h != nil {
		m.HolderRunId, m.HolderRunNumber, m.HolderWorkflow, m.HolderBranch = h.RunID, h.RunNumber, h.Workflow, h.Branch
	}
	return m
}

// stamp is a time for the contract; unset when it is not known.
func stamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}
```

- [ ] **Step 8: `GetRunWorkflow` adds the waits**

In `core/internal/server/github.go`, replace

```go
	if len(out.Jobs) > 0 {
		out.Skips, out.SourceNote = s.explainSkips(ctx, request, target, key, file, fresh)
	}
```

with

```go
	if len(out.Jobs) > 0 {
		var read *runRead
		out.Skips, out.SourceNote, read = s.explainSkips(ctx, request, target, key, file, fresh)
		out.RunWait, out.Waits = s.explainWaits(ctx, request, target, file, read)
	}
```

- [ ] **Step 9: Run the server tests and see them pass**

Run: `cd core && go test ./internal/server -run 'TestWhyARunIsQueued|TestWhyJobsOfARunWait|TestTheStatusPageIsNeverAsked|TestARunsSkippedJobsAreExplained|TestReasonsToldLastStand|TestARunsFactsNameItsRef'`
Expected: PASS.

If `waitsRig` fails with fewer than 6 saved runs, read `core/internal/workspace` for the GitHub paths a sync pass reads (search for `repoPath(` callers used by the pass) and answer each one the fake does not answer, then run again.

- [ ] **Step 10: Run the whole Core**

Run: `cd core && go test ./... && go vet ./... && go build ./...`
Expected: every package `ok`, no vet output.

- [ ] **Step 11: Commit**

```bash
git add contracts/grpc/runnir/core/v1/runnir_core.proto core/internal/gen apps/macos/Runnir/IPC/Generated \
  core/internal/server/skips.go core/internal/server/waits.go core/internal/server/waits_test.go \
  core/internal/server/github.go core/internal/server/server.go core/internal/server/service.go
git commit -S -m "Core: GetRunWorkflow says why a run or its jobs wait"
```

---

### Task 5: The app reads the waits and has the setting

**Files:**
- Modify: `apps/macos/Runnir/IPC/CoreGitHubModels.swift` (after `CoreJobSkip`; `CoreRunWorkflow`)
- Modify: `apps/macos/Runnir/IPC/CoreService.swift:260`, `apps/macos/Runnir/IPC/GRPCCoreService.swift:910-935`, `apps/macos/Runnir/IPC/CoreHub.swift:848-852`
- Create: `apps/macos/Runnir/Features/Desktop/RunWaits.swift` (settings part)
- Modify: `apps/macos/Runnir/Features/Settings/SettingsOverlay.swift:158-159`
- Modify: `apps/macos/RunnirTests/CoreHubTests.swift:107`, `apps/macos/RunnirTests/CoreProcessSupervisorTests.swift:76`
- Create: `apps/macos/RunnirTests/RunWaitTests.swift`
- Modify: `apps/macos/Runnir.xcodeproj/project.pbxproj`

**Interfaces:**
- Consumes: Task 4's generated Swift types.
- Produces:
  - `enum CoreWaitKind: Equatable, Sendable { case concurrency, approval, selfHosted, notKnown, incident }`
  - `struct CoreWaitHolder: Equatable, Sendable { let runID: Int64; let runNumber: Int64; let workflow: String; let branch: String }`
  - `struct CoreWaitEnvironment: Equatable, Sendable { let name: String; let canApprove: Bool; let reviewers: [String] }`
  - `struct CoreRunWait: Equatable, Sendable { var jobID = ""; let kind: CoreWaitKind; var group = ""; var holder: CoreWaitHolder?; var unknown: [String] = []; var environments: [CoreWaitEnvironment] = []; var labels: [String] = []; var queuedSince: Date?; var incidentTitle = ""; var incidentURL: URL?; var note = "" }`
  - `CoreRunWorkflow.runWait: CoreRunWait?`, `.waits: [CoreRunWait]`, `func wait(for jobID: String) -> CoreRunWait?`
  - `GRPCCoreService.map(_: Runnir_Core_V1_RunWait) -> CoreRunWait?`, `map(_: Runnir_Core_V1_JobWait) -> CoreRunWait?`
  - `CoreService.getRunWorkflow(repositoryID:runID:runAttempt:checkGitHubStatus:)`
  - `CoreHub.runWorkflow(workspaceID:runID:runAttempt:checkGitHubStatus:)` with the default `RunWaitSettings.checkGitHubStatus()`
  - `enum RunWaitSettings { static let checkGitHubStatusKey = "runs.checkGitHubStatus"; static func checkGitHubStatus(in: UserDefaults = .standard) -> Bool }`
  - `struct RunWaitSettingsSection: View`

- [ ] **Step 1: Add the files to the Xcode project**

In `apps/macos/Runnir.xcodeproj/project.pbxproj`:

1. In the `PBXBuildFile` section, next to `BB2000000000000000001001`:

```
		BB3600000000000000001001 = {isa = PBXBuildFile; fileRef = BB3600000000000000000001; };
		BB3600000000000000001002 = {isa = PBXBuildFile; fileRef = BB3600000000000000000002; };
```

2. In the `PBXFileReference` section, next to `BB2000000000000000000001`:

```
		BB3600000000000000000001 = {isa = PBXFileReference; lastKnownFileType = sourcecode.swift; path = Runnir/Features/Desktop/RunWaits.swift; sourceTree = SOURCE_ROOT; };
		BB3600000000000000000002 = {isa = PBXFileReference; lastKnownFileType = sourcecode.swift; path = RunnirTests/RunWaitTests.swift; sourceTree = SOURCE_ROOT; };
```

3. In group `B00000000000000000000021`'s `children = (`, insert `BB3600000000000000000001, BB3600000000000000000002, ` at the start.
4. In the app Sources phase `A00000000000000000070001`'s `files = (`, insert `BB3600000000000000001001, ` at the start; in the tests Sources phase `A00000000000000000070002`, insert `BB3600000000000000001002, `.

Check: `grep -c BB36 apps/macos/Runnir.xcodeproj/project.pbxproj` prints `7` (two build files, two references, the group line, two phases).

- [ ] **Step 2: Write the failing tests**

Create `apps/macos/RunnirTests/RunWaitTests.swift`:

```swift
import Foundation
import Testing
@testable import Runnir

@MainActor
@Suite struct RunWaitTests {
    @Test func theCoresWaitsAreMapped() throws {
        let job = try #require(GRPCCoreService.map(Runnir_Core_V1_JobWait.with {
            $0.jobID = "stage"
            $0.kind = .approval
            $0.environments = [.with { $0.name = "staging"; $0.canApprove = true; $0.reviewers = ["octocat"] }]
            $0.queuedSince = .init(date: Date(timeIntervalSince1970: 100))
        }))
        #expect(job.jobID == "stage" && job.kind == .approval)
        #expect(job.environments == [CoreWaitEnvironment(name: "staging", canApprove: true, reviewers: ["octocat"])])
        #expect(job.queuedSince == Date(timeIntervalSince1970: 100))

        let held = try #require(GRPCCoreService.map(Runnir_Core_V1_RunWait.with {
            $0.kind = .concurrency
            $0.group = "deploy-push"
            $0.holderRunID = 812
            $0.holderRunNumber = 812
            $0.holderWorkflow = "Deploy"
            $0.holderBranch = "main"
        }))
        #expect(held.holder == CoreWaitHolder(runID: 812, runNumber: 812, workflow: "Deploy", branch: "main"))
        #expect(held.queuedSince == nil)

        let incident = try #require(GRPCCoreService.map(Runnir_Core_V1_RunWait.with {
            $0.kind = .incident
            $0.incidentTitle = "Delayed Actions jobs"
            $0.incidentURL = "https://stspg.io/actions"
        }))
        #expect(incident.holder == nil && incident.incidentURL == URL(string: "https://stspg.io/actions"))
        #expect(GRPCCoreService.map(Runnir_Core_V1_JobWait()) == nil, "a kind the app does not know is left out")
    }

    @Test func aWorkflowFindsTheWaitOfAJob() {
        let workflow = CoreRunWorkflow(access: .ok, path: ".github/workflows/deploy.yml", jobs: [], problem: "",
                                       waits: [CoreRunWait(jobID: "gpu", kind: .selfHosted, labels: ["self-hosted"])])
        #expect(workflow.wait(for: "gpu")?.kind == .selfHosted)
        #expect(workflow.wait(for: "build") == nil)
    }

    @Test func theStatusCheckIsOffUntilTurnedOn() throws {
        let defaults = try #require(UserDefaults(suiteName: "RunWaitTests-\(UUID().uuidString)"))
        #expect(!RunWaitSettings.checkGitHubStatus(in: defaults))
        defaults.set(true, forKey: RunWaitSettings.checkGitHubStatusKey)
        #expect(RunWaitSettings.checkGitHubStatus(in: defaults))
    }
}
```

- [ ] **Step 3: Run them and see them fail**

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests/RunWaitTests`
Expected: build FAILS: `cannot find 'CoreWaitEnvironment' in scope`, `cannot find 'RunWaitSettings' in scope`.

- [ ] **Step 4: The models**

In `apps/macos/Runnir/IPC/CoreGitHubModels.swift`, after `struct CoreJobSkip { ... }`:

```swift
/// Why a run, or a job of it, has not started, as the Core read it from the
/// file at the run's commit, the active runs, GitHub and, when turned on,
/// githubstatus.com (B36).
enum CoreWaitKind: Equatable, Sendable { case concurrency, approval, selfHosted, notKnown, incident }

/// The run that holds a concurrency group.
struct CoreWaitHolder: Equatable, Sendable {
    let runID: Int64
    let runNumber: Int64
    let workflow: String
    let branch: String
}

/// An environment a job waits for, and who may approve it.
struct CoreWaitEnvironment: Equatable, Sendable {
    let name: String
    /// The signed-in user may approve it.
    let canApprove: Bool
    let reviewers: [String]
}

/// A wait of the whole run (empty `jobID`) or of one job of the file.
struct CoreRunWait: Equatable, Sendable {
    var jobID = ""
    let kind: CoreWaitKind
    /// The concurrency group as the run makes it; as written when it reads
    /// what Runnir does not know, named in `unknown`.
    var group = ""
    var holder: CoreWaitHolder?
    var unknown: [String] = []
    var environments: [CoreWaitEnvironment] = []
    /// The job's runs-on as written.
    var labels: [String] = []
    var queuedSince: Date?
    var incidentTitle = ""
    var incidentURL: URL?
    var note = ""
}
```

In `struct CoreRunWorkflow`, after `var sourceNote = ""`:

```swift
    /// Why the run has not started, for the line above its graph (B36).
    var runWait: CoreRunWait?
    /// Why each job of the file that waits has not started.
    var waits: [CoreRunWait] = []
```

and after `func skip(for:)`:

```swift
    func wait(for jobID: String) -> CoreRunWait? { waits.first { $0.jobID == jobID } }
```

- [ ] **Step 5: The protocol, the mapping and the hub**

In `apps/macos/Runnir/IPC/CoreService.swift:260`:

```swift
    func getRunWorkflow(repositoryID: String, runID: Int64, runAttempt: Int64, checkGitHubStatus: Bool) async throws -> CoreRunWorkflow
```

In `apps/macos/Runnir/IPC/GRPCCoreService.swift`, replace `getRunWorkflow` and add the mappings after `map(_ skip:)`:

```swift
    func getRunWorkflow(repositoryID: String, runID: Int64, runAttempt: Int64, checkGitHubStatus: Bool) async throws -> CoreRunWorkflow {
        let response = try await call {
            try await client.getRunWorkflow(.with {
                $0.repositoryID = repositoryID
                $0.runID = runID
                $0.runAttempt = runAttempt
                $0.checkGithubStatus = checkGitHubStatus
            }, options: Self.options(Self.callTimeout))
        }
        return CoreRunWorkflow(
            access: Self.map(response.status), path: response.workflowPath,
            jobs: response.jobs.map { CoreJob(id: $0.id, name: $0.name, needs: $0.needs, manual: $0.manual, manualInputs: $0.manualInputs) },
            problem: response.problem, skips: response.skips.compactMap(Self.map), sourceNote: response.sourceNote,
            runWait: response.hasRunWait ? Self.map(response.runWait) : nil, waits: response.waits.compactMap(Self.map))
    }
```

```swift
    static func map(_ kind: Runnir_Core_V1_WaitKind) -> CoreWaitKind? {
        let mapped: CoreWaitKind
        switch kind {
        case .concurrency: mapped = .concurrency
        case .approval: mapped = .approval
        case .selfHosted: mapped = .selfHosted
        case .notKnown: mapped = .notKnown
        case .incident: mapped = .incident
        default: return nil
        }
        return mapped
    }

    static func holder(_ runID: Int64, _ number: Int64, _ workflow: String, _ branch: String) -> CoreWaitHolder? {
        runID > 0 ? CoreWaitHolder(runID: runID, runNumber: number, workflow: workflow, branch: branch) : nil
    }

    static func map(_ wait: Runnir_Core_V1_RunWait) -> CoreRunWait? {
        guard let kind = map(wait.kind) else { return nil }
        return CoreRunWait(kind: kind, group: wait.group,
                           holder: holder(wait.holderRunID, wait.holderRunNumber, wait.holderWorkflow, wait.holderBranch),
                           unknown: wait.unknown, queuedSince: wait.hasQueuedSince ? wait.queuedSince.date : nil,
                           incidentTitle: wait.incidentTitle, incidentURL: URL(string: wait.incidentURL), note: wait.note)
    }

    static func map(_ wait: Runnir_Core_V1_JobWait) -> CoreRunWait? {
        guard let kind = map(wait.kind) else { return nil }
        return CoreRunWait(jobID: wait.jobID, kind: kind, group: wait.group,
                           holder: holder(wait.holderRunID, wait.holderRunNumber, wait.holderWorkflow, wait.holderBranch),
                           unknown: wait.unknown,
                           environments: wait.environments.map { CoreWaitEnvironment(name: $0.name, canApprove: $0.canApprove, reviewers: $0.reviewers) },
                           labels: wait.labels, queuedSince: wait.hasQueuedSince ? wait.queuedSince.date : nil, note: wait.note)
    }
```

In `apps/macos/Runnir/IPC/CoreHub.swift`, replace `runWorkflow`:

```swift
    /// The jobs of the workflow file one run used, with their needs, for the
    /// run's graph, why the attempt shown skipped its jobs, and why it or its
    /// jobs wait (B36). Without jobs and with a problem when the file cannot
    /// be read.
    func runWorkflow(workspaceID: UUID, runID: Int64, runAttempt: Int64,
                     checkGitHubStatus: Bool = RunWaitSettings.checkGitHubStatus()) async -> CoreRunWorkflow {
        await ask(workspace: workspaceID) {
            try await $0.getRunWorkflow(repositoryID: $1, runID: runID, runAttempt: runAttempt, checkGitHubStatus: checkGitHubStatus)
        } ?? .failed(.unavailable)
    }
```

Update the two fakes:

`apps/macos/RunnirTests/CoreHubTests.swift:107`:

```swift
    func getRunWorkflow(repositoryID: String, runID: Int64, runAttempt: Int64, checkGitHubStatus: Bool) async throws -> CoreRunWorkflow { lock.withLock { runWorkflowResult } }
```

`apps/macos/RunnirTests/CoreProcessSupervisorTests.swift:76`:

```swift
    func getRunWorkflow(repositoryID: String, runID: Int64, runAttempt: Int64, checkGitHubStatus: Bool) async throws -> CoreRunWorkflow { .failed(.ok) }
```

- [ ] **Step 6: The setting**

Create `apps/macos/Runnir/Features/Desktop/RunWaits.swift`:

```swift
import AppKit
import SwiftUI

/// Settings › Runs: whether a waiting run asks githubstatus.com about
/// GitHub Actions (B36). Off by default; the Core never asks for an
/// Enterprise server.
enum RunWaitSettings {
    static let checkGitHubStatusKey = "runs.checkGitHubStatus"

    static func checkGitHubStatus(in defaults: UserDefaults = .standard) -> Bool {
        defaults.bool(forKey: checkGitHubStatusKey)
    }
}

/// Settings › Runs: the GitHub status check.
struct RunWaitSettingsSection: View {
    @AppStorage(RunWaitSettings.checkGitHubStatusKey) private var checkGitHubStatus = false

    var body: some View {
        Section("Waiting Runs") {
            Toggle(isOn: $checkGitHubStatus) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Check GitHub's status page when a run waits")
                    Text("While a run of a github.com repository waits, Runnir asks githubstatus.com at most every five minutes whether GitHub Actions has an incident. The request carries nothing of yours. Never for Enterprise servers. Off by default.")
                        .font(.system(size: 11)).foregroundStyle(RunnirTheme.secondaryForeground)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }.handPointer()
            .accessibilityIdentifier("check-github-status")
        }
    }
}
```

In `apps/macos/Runnir/Features/Settings/SettingsOverlay.swift`:

```swift
            case .runs:
                ManualRunSettingsSection()
                RunWaitSettingsSection()
```

- [ ] **Step 7: Run the tests and see them pass**

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests/RunWaitTests -only-testing:RunnirTests/CoreHubTests -only-testing:RunnirTests/PointerCoverageTests -only-testing:RunnirTests/DropdownTests`
Expected: `** TEST SUCCEEDED **`.

- [ ] **Step 8: Commit**

```bash
git add apps/macos/Runnir/IPC apps/macos/Runnir/Features/Desktop/RunWaits.swift apps/macos/Runnir/Features/Settings/SettingsOverlay.swift \
  apps/macos/RunnirTests/RunWaitTests.swift apps/macos/RunnirTests/CoreHubTests.swift apps/macos/RunnirTests/CoreProcessSupervisorTests.swift \
  apps/macos/Runnir.xcodeproj/project.pbxproj
git commit -S -m "App: read why a run waits, and a setting for the GitHub status check"
```

---

### Task 6: The line, the node words and the panel

**Files:**
- Modify: `apps/macos/Runnir/Features/Desktop/RunWaits.swift` (append)
- Modify: `apps/macos/Runnir/Features/Desktop/RunGraphViews.swift` (`workflowRequest`, `RunLayerModel.skipJobID` doc, `RunGraphView.body`, `graph`, `nodeButton`, `jobNode`, `SkippedJobPanel` → `JobReasonPanel`)
- Modify: `apps/macos/RunnirTests/RunGraphTests.swift:181-189` (the panel's new name)
- Test: `apps/macos/RunnirTests/RunWaitTests.swift` (append)

**Interfaces:**
- Consumes: Task 5's `CoreRunWait`, `CoreRunWorkflow.runWait`, `.wait(for:)`; the existing `RunActionModel.prepare(_:for:)` and `CoreRunAction.approveDeployments`.
- Produces (in `extension RunGraph`): `waitReason(_:) -> String`, `runWaitSentence(_:now:) -> String`, `waitPanelTitle(job:) -> String`, `waitPanelSentence(_:now:) -> String`, `waitSource(_:path:sha:) -> String`, `minutes(_:now:) -> String`, `holderURL(run:holderID:) -> URL?`, `waitLink(_:run:) -> (title: String, url: URL)?`, `canApprove(_:) -> Bool`, `reviewersLine(_:) -> String`; views `RunWaitLine`, `WaitDetails`; `JobReasonPanel` with `enum Reason { case skip(CoreJobSkip), wait(CoreRunWait) }`.

- [ ] **Step 1: Write the failing tests**

Append inside `RunWaitTests` in `apps/macos/RunnirTests/RunWaitTests.swift`:

```swift
    private let now = Date(timeIntervalSince1970: 1_000_000)

    @Test func aWaitingNodeSaysWhy() {
        #expect(RunGraph.waitReason(CoreRunWait(kind: .concurrency)) == "group busy")
        #expect(RunGraph.waitReason(CoreRunWait(kind: .approval)) == "needs approval")
        #expect(RunGraph.waitReason(CoreRunWait(kind: .selfHosted)) == "self-hosted runner")
        #expect(RunGraph.waitReason(CoreRunWait(kind: .notKnown)) == "not known")
    }

    @Test func theRunLineNamesTheHolderOrWhatRunnirLacks() {
        let holder = CoreWaitHolder(runID: 812, runNumber: 812, workflow: "Deploy", branch: "main")
        #expect(RunGraph.runWaitSentence(CoreRunWait(kind: .concurrency, group: "deploy-push", holder: holder), now: now)
                == "Waiting for run #812 (Deploy, main), which holds the group deploy-push.")
        #expect(RunGraph.runWaitSentence(CoreRunWait(kind: .concurrency, group: "deploy-${{ vars.REGION }}", unknown: ["vars.REGION"]), now: now)
                == "Waiting for its concurrency group. The group reads vars.REGION, which Runnir does not know.")
        let lonely = CoreRunWait(kind: .concurrency, group: "lonely-push",
                                 note: "No run Runnir has read holds this group; it may be an older run or one of another workflow.")
        #expect(RunGraph.runWaitSentence(lonely, now: now)
                == "Waiting for the group lonely-push. No run Runnir has read holds this group; it may be an older run or one of another workflow.")
        #expect(RunGraph.runWaitSentence(CoreRunWait(kind: .incident, incidentTitle: "Delayed Actions jobs"), now: now)
                == "GitHub reports an incident with Actions: Delayed Actions jobs.")
        #expect(RunGraph.runWaitSentence(CoreRunWait(kind: .notKnown, queuedSince: now.addingTimeInterval(-12 * 60 - 5)), now: now)
                == "GitHub has not started this run for 12 minutes, and does not say why.")
    }

    @Test func thePanelSaysWhyAJobWaits() {
        #expect(RunGraph.waitPanelTitle(job: "gpu") == "Why gpu is waiting")
        #expect(RunGraph.waitPanelSentence(CoreRunWait(kind: .selfHosted, labels: ["self-hosted", "gpu"]), now: now)
                == "Waiting for a runner with the labels self-hosted, gpu: a self-hosted or larger runner. Runnir cannot see the runners of this repository.")
        let staging = CoreWaitEnvironment(name: "staging", canApprove: true, reviewers: ["octocat"])
        #expect(RunGraph.waitPanelSentence(CoreRunWait(kind: .approval, environments: [staging]), now: now)
                == "It waits for approval to deploy to staging.")
        #expect(RunGraph.waitPanelSentence(CoreRunWait(kind: .approval, note: "Runnir could not read from GitHub which environments wait for approval."), now: now)
                == "Runnir could not read from GitHub which environments wait for approval.")
        #expect(RunGraph.waitPanelSentence(CoreRunWait(kind: .notKnown, queuedSince: now.addingTimeInterval(-10 * 60)), now: now)
                == "It has been queued for 10 minutes on a GitHub-hosted runner, and GitHub does not say why. The account's limit of jobs at a time, or load on GitHub, can hold such a job.")
        #expect(RunGraph.waitSource(CoreRunWait(kind: .approval), path: ".github/workflows/deploy.yml", sha: "a3f9c21ffff") == "From GitHub.")
        #expect(RunGraph.waitSource(CoreRunWait(kind: .selfHosted), path: ".github/workflows/deploy.yml", sha: "a3f9c21ffff")
                == "Read from deploy.yml at a3f9c21.")
        #expect(RunGraph.canApprove(CoreRunWait(kind: .approval, environments: [staging])))
        #expect(!RunGraph.canApprove(CoreRunWait(kind: .approval, environments: [CoreWaitEnvironment(name: "production", canApprove: false, reviewers: ["Ops"])])))
        #expect(RunGraph.reviewersLine(staging) == "you can approve")
        #expect(RunGraph.reviewersLine(CoreWaitEnvironment(name: "production", canApprove: false, reviewers: ["Ops"])) == "reviewers: Ops")
    }

    @Test func theLineLinksTheHolderOrTheIncident() throws {
        let run = URL(string: "https://github.com/o/r/actions/runs/901")
        #expect(RunGraph.holderURL(run: run, holderID: 812) == URL(string: "https://github.com/o/r/actions/runs/812"))
        #expect(RunGraph.holderURL(run: URL(string: "https://github.com/o/r/actions/runs/901/attempts/2"), holderID: 812)
                == URL(string: "https://github.com/o/r/actions/runs/812"))
        let held = CoreRunWait(kind: .concurrency, holder: CoreWaitHolder(runID: 812, runNumber: 812, workflow: "Deploy", branch: "main"))
        let link = try #require(RunGraph.waitLink(held, run: run))
        #expect(link.title == "Open run #812" && link.url == URL(string: "https://github.com/o/r/actions/runs/812"))
        let incident = try #require(RunGraph.waitLink(CoreRunWait(kind: .incident, incidentURL: URL(string: "https://stspg.io/actions")), run: run))
        #expect(incident.title == "Open the incident")
        #expect(RunGraph.waitLink(CoreRunWait(kind: .notKnown), run: run) == nil)
    }

    private func workflowRun(status: String) -> CoreWorkflowRun {
        CoreWorkflowRun(id: 21, workflowID: 1, name: "CI", displayTitle: "Fix build", runNumber: 1482, event: "push",
                        status: status, conclusion: nil, branch: "main", headSHA: "a3f9c21ffff",
                        actor: "eugene", htmlURL: nil, createdAt: nil, updatedAt: nil, runAttempt: 1)
    }

    @Test func theWaitsAreAskedForAgainWhenAJobStartsOrWaits() {
        let run = workflowRun(status: "in_progress")
        func job(_ status: String) -> CoreRunJob {
            CoreRunJob(id: 2, name: "deploy", status: status, conclusion: nil, startedAt: nil, completedAt: nil, htmlURL: nil, steps: [],
                       workflowJobID: "deploy")
        }
        let queued = RunGraph.workflowRequest(run: run, jobs: [job("queued")])
        #expect(RunGraph.workflowRequest(run: run, jobs: [job("waiting")]) != queued, "a job that waits for approval asks again")
        #expect(RunGraph.workflowRequest(run: run, jobs: [job("in_progress")]) != queued, "a job that starts asks again")
        #expect(RunGraph.workflowRequest(run: workflowRun(status: "queued"), jobs: []) != RunGraph.workflowRequest(run: run, jobs: []),
                "the run starting asks again")
    }
```

- [ ] **Step 2: Run them and see them fail**

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests/RunWaitTests`
Expected: build FAILS: `type 'RunGraph' has no member 'waitReason'`.

- [ ] **Step 3: The sentences, the line and the details**

Append to `apps/macos/Runnir/Features/Desktop/RunWaits.swift`:

```swift
// MARK: Why a run waits

extension RunGraph {
    /// What a waiting node says in place of "waiting" (B36).
    static func waitReason(_ wait: CoreRunWait) -> String {
        switch wait.kind {
        case .concurrency: "group busy"
        case .approval: "needs approval"
        case .selfHosted: "self-hosted runner"
        case .notKnown, .incident: "not known"
        }
    }

    /// The line above the graph: why the whole run has not started.
    static func runWaitSentence(_ wait: CoreRunWait, now: Date = Date()) -> String {
        switch wait.kind {
        case .concurrency:
            return concurrencySentence(wait)
        case .incident:
            return "GitHub reports an incident with Actions: \(wait.incidentTitle.isEmpty ? "see githubstatus.com" : wait.incidentTitle)."
        default:
            if !wait.note.isEmpty { return wait.note }
            return "GitHub has not started this run\(minutes(wait.queuedSince, now: now)), and does not say why."
        }
    }

    static func concurrencySentence(_ wait: CoreRunWait) -> String {
        if !wait.unknown.isEmpty {
            return "Waiting for its concurrency group. The group reads \(wait.unknown.joined(separator: ", ")), which Runnir does not know."
        }
        if let holder = wait.holder {
            return "Waiting for run #\(holder.runNumber) (\(holder.workflow), \(holder.branch)), which holds the group \(wait.group)."
        }
        return wait.note.isEmpty ? "Waiting for the group \(wait.group)." : "Waiting for the group \(wait.group). \(wait.note)"
    }

    static func waitPanelTitle(job: String) -> String { "Why \(job) is waiting" }

    /// The panel's sentence under a waiting node.
    static func waitPanelSentence(_ wait: CoreRunWait, now: Date = Date()) -> String {
        switch wait.kind {
        case .concurrency:
            return concurrencySentence(wait)
        case .approval:
            if !wait.note.isEmpty { return wait.note }
            if wait.environments.isEmpty { return "It waits for an environment's approval." }
            return "It waits for approval to deploy to \(wait.environments.map(\.name).joined(separator: ", "))."
        case .selfHosted:
            return "Waiting for a runner with the labels \(wait.labels.joined(separator: ", ")): a self-hosted or larger runner. Runnir cannot see the runners of this repository."
        case .notKnown:
            if !wait.note.isEmpty { return wait.note }
            return "It has been queued\(minutes(wait.queuedSince, now: now)) on a GitHub-hosted runner, and GitHub does not say why. The account's limit of jobs at a time, or load on GitHub, can hold such a job."
        case .incident:
            return runWaitSentence(wait, now: now)
        }
    }

    /// The panel's last line: where its reason comes from.
    static func waitSource(_ wait: CoreRunWait, path: String, sha: String) -> String {
        wait.kind == .approval ? "From GitHub." : "Read from \(URL(fileURLWithPath: path).lastPathComponent) at \(sha.prefix(7))."
    }

    /// " for 12 minutes" since a time; empty without one or under a minute.
    static func minutes(_ since: Date?, now: Date = Date()) -> String {
        guard let since else { return "" }
        let count = Int(now.timeIntervalSince(since) / 60)
        switch count {
        case ..<1: return ""
        case 1: return " for 1 minute"
        default: return " for \(count) minutes"
        }
    }

    /// The holding run's page on GitHub, next to the run shown.
    static func holderURL(run: URL?, holderID: Int64) -> URL? {
        guard let run, let runs = run.pathComponents.lastIndex(of: "runs"),
              var components = URLComponents(url: run, resolvingAgainstBaseURL: false) else { return nil }
        components.path = "/" + run.pathComponents[1...runs].joined(separator: "/") + "/\(holderID)"
        components.query = nil
        components.fragment = nil
        return components.url
    }

    /// The link a wait offers: the holding run, or the incident.
    static func waitLink(_ wait: CoreRunWait, run: URL?) -> (title: String, url: URL)? {
        if let holder = wait.holder, let url = holderURL(run: run, holderID: holder.runID) {
            return ("Open run #\(holder.runNumber)", url)
        }
        if wait.kind == .incident, let url = wait.incidentURL {
            return ("Open the incident", url)
        }
        return nil
    }

    /// The user may approve one of the environments the job waits for.
    static func canApprove(_ wait: CoreRunWait) -> Bool {
        wait.kind == .approval && wait.environments.contains(where: \.canApprove)
    }

    static func reviewersLine(_ environment: CoreWaitEnvironment) -> String {
        if environment.canApprove { return "you can approve" }
        return environment.reviewers.isEmpty ? "you cannot approve" : "reviewers: \(environment.reviewers.joined(separator: ", "))"
    }
}

/// The line above the run graph: why the whole run has not started (B36).
struct RunWaitLine: View {
    let wait: CoreRunWait
    let run: CoreWorkflowRun
    @Environment(\.openURL) private var openURL

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: wait.kind == .incident ? "exclamationmark.triangle" : "hourglass")
                .foregroundStyle(RunnirTheme.secondaryForeground)
            Text(RunGraph.runWaitSentence(wait)).font(.system(size: 12))
                .fixedSize(horizontal: false, vertical: true).textSelection(.enabled)
            Spacer(minLength: 8)
            if let link = RunGraph.waitLink(wait, run: run.htmlURL) {
                Button(link.title) { openURL(link.url) }.buttonStyle(DesignButtonStyle())
            }
        }
        .padding(.horizontal, 14).padding(.vertical, 10)
        .background(RunnirTheme.surface, in: RoundedRectangle(cornerRadius: 8))
        .overlay(RoundedRectangle(cornerRadius: 8).stroke(RunnirTheme.border))
        .frame(maxWidth: 640, alignment: .leading)
    }
}

/// The evidence under a waiting job's sentence: the group and its holder,
/// the labels, the environments and who may approve them, and Approve…
/// when the user may.
struct WaitDetails: View {
    let wait: CoreRunWait
    let runURL: URL?
    let approve: (() -> Void)?
    @Environment(\.openURL) private var openURL

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if !wait.group.isEmpty { evidence("concurrency group", wait.group) }
            if let link = RunGraph.waitLink(wait, run: runURL) {
                Button(link.title) { openURL(link.url) }.buttonStyle(DesignButtonStyle())
            }
            if !wait.labels.isEmpty { evidence("runs-on", wait.labels.joined(separator: ", ")) }
            ForEach(wait.environments, id: \.name) { environment in
                HStack(spacing: 8) {
                    Text(environment.name).font(.system(size: 12, weight: .medium)).lineLimit(1)
                    Spacer(minLength: 8)
                    Text(RunGraph.reviewersLine(environment)).font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
                }
                .padding(.horizontal, 10).padding(.vertical, 8)
                .background(RunnirTheme.editor, in: RoundedRectangle(cornerRadius: 6))
            }
            if let approve {
                Button("Approve…", action: approve).buttonStyle(DesignButtonStyle())
            }
        }
    }

    private func evidence(_ label: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(label).font(.system(size: 11, weight: .semibold)).foregroundStyle(RunnirTheme.mutedForeground)
            Text(value).font(.system(size: 12, design: .monospaced)).textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}
```

- [ ] **Step 4: Ask again when a job starts or waits**

In `apps/macos/Runnir/Features/Desktop/RunGraphViews.swift`, replace `workflowRequest`:

```swift
    /// When the inspector asks for the run's workflow file again: for another
    /// attempt, when the run starts or finishes, when it skips another job
    /// while it goes on (B35), and when a job not started yet starts or
    /// waits otherwise (B36).
    static func workflowRequest(run: CoreWorkflowRun, jobs: [CoreRunJob]?) -> String {
        let active = run.outcome.isActive
        let skipped = active ? (jobs ?? []).filter { $0.outcome == .skipped }.map(\.id).sorted() : []
        let waiting = active ? (jobs ?? []).filter { $0.outcome == .queued }.map { "\($0.id):\($0.status)" }.sorted() : []
        return "\(run.id)-\(run.runAttempt)-\(active ? run.status : "done")-\(skipped)-\(waiting)"
    }
```

Update the `skipJobID` comment in `RunLayerModel`:

```swift
    /// The skipped or waiting node whose panel is open, by its workflow job id (B35, B36).
    var skipJobID: String?
```

- [ ] **Step 5: Generalize the panel**

Rename `SkippedJobPanel` to `JobReasonPanel` and let it tell a skip or a wait. Replace the struct's stored properties and `body` down to (not including) `@ViewBuilder private var details` with:

```swift
/// Why a job of the run did not run (B35) or has not started (B36): under
/// its node, part of the graph's layout, so nothing is drawn over it.
/// Escape closes it.
struct JobReasonPanel: View {
    enum Reason: Equatable {
        case skip(CoreJobSkip)
        case wait(CoreRunWait)
    }

    static let width: CGFloat = 360

    let title: String
    let reason: Reason
    let source: String
    let close: () -> Void
    /// The run's page, for the holder's link.
    var runURL: URL?
    /// For a wait for approval the user may give: the confirmed Approve.
    var approve: (() -> Void)?
    @State private var escape: Any?
    @State private var host = HostWindow()

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 8) {
                icon
                Text(title).font(.system(size: 13, weight: .semibold)).lineLimit(1)
                Spacer(minLength: 8)
                Button(action: close) {
                    Image(systemName: "xmark").font(.system(size: 10, weight: .semibold)).foregroundStyle(RunnirTheme.mutedForeground)
                        .frame(width: 18, height: 18).contentShape(Rectangle())
                }
                .buttonStyle(.hit).help("Close").accessibilityLabel("Close")
            }
            switch reason {
            case .skip(let skip):
                sentence(RunGraph.panelSentence(skip)).countsUsage(.overlayRunsSkippedJob)
                details(skip)
            case .wait(let wait):
                sentence(RunGraph.waitPanelSentence(wait))
                WaitDetails(wait: wait, runURL: runURL, approve: approve)
            }
            Rectangle().fill(RunnirTheme.border).frame(height: 1)
            Text(source).font(.system(size: 11)).foregroundStyle(RunnirTheme.mutedForeground).fixedSize(horizontal: false, vertical: true)
        }
        .padding(.horizontal, 16).padding(.vertical, 14)
        .frame(width: Self.width, alignment: .leading)
        .background(RunnirTheme.surface, in: RoundedRectangle(cornerRadius: 10))
        .overlay(RoundedRectangle(cornerRadius: 10).stroke(RunnirTheme.border))
        .shadow(color: .black.opacity(0.4), radius: 12, y: 8)
        .background(HostWindow.Reader(host: host))
        .onAppear(perform: watchEscape)
        .onDisappear(perform: stopWatching)
    }

    @ViewBuilder private var icon: some View {
        switch reason {
        case .skip(let skip) where skip.kind == .notInRun:
            Image(systemName: "circle.dashed").font(.system(size: 15)).foregroundStyle(RunnirTheme.mutedForeground)
        case .skip:
            RunOutcomeIcon(outcome: .skipped, size: 15)
        case .wait:
            RunOutcomeIcon(outcome: .queued, size: 15)
        }
    }

    private func sentence(_ text: String) -> some View {
        Text(text).font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
            .fixedSize(horizontal: false, vertical: true)
    }
```

Then change `@ViewBuilder private var details: some View { switch skip.kind {` into `@ViewBuilder private func details(_ skip: CoreJobSkip) -> some View { switch skip.kind {` (its body stays the same; it reads the parameter `skip`). `escapeCloses`, `watchEscape` and `stopWatching` stay as they are.

In `apps/macos/RunnirTests/RunGraphTests.swift`, replace every `SkippedJobPanel.escapeCloses` with `JobReasonPanel.escapeCloses` (five lines, 181 to 189).

- [ ] **Step 6: The graph draws the waits**

In `RunGraphView`:

1. `body`'s stack:

```swift
            VStack(alignment: .leading, spacing: 20) {
                header
                if run.outcome.isActive, let wait = model.workflow?.runWait {
                    RunWaitLine(wait: wait, run: run)
                }
                content
                focusLine
            }
```

2. In `graph(_:)`, replace the `if let id = model.skipJobID, let workflow = model.workflow, let skip = workflow.skip(for: id), ...` block with:

```swift
            // Outside the pan, so that a drag selects its text.
            if let id = model.skipJobID, let workflow = model.workflow,
               let node = layout.columns.joined().first(where: { $0.id == id }), let panel = panel(for: node, workflow: workflow) {
                panel.padding(.leading, RunGraph.panelLeading(nodeMinX: nodeMinX[id] ?? 0, roomWidth: roomWidth,
                                                              panelWidth: JobReasonPanel.width))
            }
```

3. Add below `graph(_:)`:

```swift
    /// The panel of an open node: why it was skipped, else why it waits.
    private func panel(for node: RunGraph.Node, workflow: CoreRunWorkflow) -> JobReasonPanel? {
        if let skip = workflow.skip(for: node.id) {
            return JobReasonPanel(title: RunGraph.panelTitle(job: node.name, skip), reason: .skip(skip),
                                  source: RunGraph.sourceLine(path: workflow.path, sha: run.headSHA, note: workflow.sourceNote),
                                  close: { model.skipJobID = nil })
        }
        guard let wait = waitShown(for: node) else { return nil }
        let approve: (() -> Void)? = RunGraph.canApprove(wait)
            ? { Task { await model.actions.prepare(.approveDeployments, for: run) } } : nil
        return JobReasonPanel(title: RunGraph.waitPanelTitle(job: node.name), reason: .wait(wait),
                              source: RunGraph.waitSource(wait, path: workflow.path, sha: run.headSHA),
                              close: { model.skipJobID = nil }, runURL: run.htmlURL, approve: approve)
    }

    /// A node's wait while it has not started; nil once it starts, even
    /// before the waits are read again.
    private func waitShown(for node: RunGraph.Node) -> CoreRunWait? {
        guard run.outcome.isActive, (node.outcome ?? .queued) == .queued else { return nil }
        return model.workflow?.wait(for: node.id)
    }
```

4. `nodeButton` passes the wait:

```swift
    private func nodeButton(_ node: RunGraph.Node) -> some View {
        jobNode(title: node.title, outcome: node.outcome ?? RunGraph.absentOutcome(runActive: run.outcome.isActive), jobs: node.jobs,
                id: node.id, skip: model.workflow?.skip(for: node.id), wait: waitShown(for: node))
            .onGeometryChange(for: CGFloat.self) { $0.frame(in: .named(Self.columnsSpace)).minX } action: { nodeMinX[node.id] = $0 }
    }
```

5. `jobNode` tells a wait like a skip:

```swift
    /// A job of the run; a skipped or waiting one says why and opens the why panel (B35, B36).
    private func jobNode(title: String, outcome: CoreRunOutcome, jobs: [CoreRunJob], id: String? = nil, skip: CoreJobSkip? = nil,
                         wait: CoreRunWait? = nil) -> some View {
        let target = RunGraph.jobToOpen(jobs)
        let absent = skip?.kind == .notInRun
        let explained = skip != nil || wait != nil
        let selected = (explained && model.skipJobID == id) || (model.jobID != nil && jobs.contains { $0.id == model.jobID })
        let reason = skip.map(RunGraph.reason) ?? wait.map(RunGraph.waitReason)
        return Button {
            if let id, explained {
                model.toggleSkip(id)
            } else if let target {
                model.open(target)
            }
        } label: {
```

and inside the label replace `Text(skip.map(RunGraph.reason) ?? meta(outcome, jobs))` with `Text(reason ?? meta(outcome, jobs))`. Replace the modifiers after `.buttonStyle(.hit)` up to `.contextMenu` with:

```swift
        .disabled(target == nil && !explained)
        .help(skip != nil ? "Why \(title) did not run"
              : wait != nil ? "Why \(title) is waiting"
              : (target == nil ? "This job has not started" : "Read the log of \(title)"))
        .accessibilityLabel(reason.map { "\(title), \($0)" } ?? "\(title), \(outcome.label)")
```

- [ ] **Step 7: Run the tests and see them pass**

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests/RunWaitTests -only-testing:RunnirTests/RunGraphTests -only-testing:RunnirTests/PointerCoverageTests -only-testing:RunnirTests/DropdownTests`
Expected: `** TEST SUCCEEDED **`.

- [ ] **Step 8: Commit**

```bash
git add apps/macos/Runnir/Features/Desktop/RunWaits.swift apps/macos/Runnir/Features/Desktop/RunGraphViews.swift \
  apps/macos/RunnirTests/RunWaitTests.swift apps/macos/RunnirTests/RunGraphTests.swift
git commit -S -m "App: the run graph says why a run or a job waits"
```

---

### Task 7: Docs and the whole check

**Files:**
- Modify: `docs/product/mvp-implementation-checklist.md` (progress table: a B36 row after B35's)
- Modify: `docs/product/implementation-status.md` (Implemented: a bullet after the Touch ID one)
- Modify: `docs/legal/security-privacy-policy.md:11` (a line after Updates)
- Modify: `docs/superpowers/specs/2026-12-19-why-a-run-is-queued-design.md` (Status line)

- [ ] **Step 1: The checklist**

After the `| B35 | Why a job was skipped, in the run graph ...` row of the progress table, add:

```markdown
| B36 | Why a run is queued, in the run graph ([spec](../superpowers/specs/2026-12-19-why-a-run-is-queued-design.md)): `GetRunWorkflow` says why a run that goes on, or a job of it, has not started: a concurrency group (workflow or job level) evaluated from the file at the run's commit and compared with the other active saved runs, each with its own file, naming the holder, or the names it reads that Runnir does not know, or that no run read holds it; environments waiting for approval from `pending_deployments` with who may approve and Approve… when the user may; runs-on labels that name no GitHub-hosted runner; a GitHub-hosted job queued over five minutes as not known; and, with the check turned on in Settings › Runs and only for github.com, an incident from githubstatus.com read at most every five minutes; a line above the graph for the run, a word and a panel on each waiting node; covered by Core and app tests | Real waiting runs on GitHub: a held group, an environment with required reviewers, a self-hosted runner, a GitHub incident |
```

- [ ] **Step 2: Implementation status**

After the line `- Settings › Runs can require Touch ID (or the Mac's password) before Run Workflow sends a run to GitHub. Off by default.` add:

```markdown
- The run graph says why a run or a job of it has not started (B36): the run holding its concurrency group, an environment waiting for approval (with Approve… when you may), a runner GitHub does not host, or that GitHub does not say. Settings › Runs can also ask githubstatus.com about GitHub Actions while a run waits, off by default and never for Enterprise servers. Covered by Core and app tests; not yet tried with real waiting runs on GitHub.
```

- [ ] **Step 3: The privacy policy**

After the `- Updates (B50): ...` line in `docs/legal/security-privacy-policy.md` add:

```markdown
- GitHub status (B36): only when turned on in Settings › Runs, and only while a run of a github.com repository waits, the Core asks `www.githubstatus.com` for its public summary at most every five minutes, without a token or any identifier (the site sees the IP address and the `Runnir` user agent). Never for Enterprise servers.
```

- [ ] **Step 4: The spec's status**

Replace the spec's first status sentence `Status: design approved on 2026-12-19.` with `Status: built on 2026-12-19 ([plan](../plans/2026-12-19-why-a-run-is-queued.md)).`

- [ ] **Step 5: The whole check**

Run:

```bash
cd core && go test ./... && go vet ./... && go build ./... && cd ..
xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash build
xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests
```

Expected: every Go package `ok`; `** BUILD SUCCEEDED **`; `** TEST SUCCEEDED **`.

- [ ] **Step 6: Look at it live**

Sign the dev build (`RUNNIR_BUILD=dev scripts/sign-dev-build.sh build/crash/Build/Products/Debug/Runnir\ Dev.app`), open it, select a run that waits in a repository that has one (or an active run with a job queued), and check the line, the node word and the panel; turn on Settings › Runs › Check GitHub's status page. Take a screenshot for the hand-off. Quit the dev build you launched; leave the user's other windows alone. When no waiting run is at hand, say so in the hand-off rather than claiming a live check.

- [ ] **Step 7: Commit**

```bash
git add docs/product/mvp-implementation-checklist.md docs/product/implementation-status.md docs/legal/security-privacy-policy.md \
  docs/superpowers/specs/2026-12-19-why-a-run-is-queued-design.md
git commit -S -m "Docs: B36, why a run is queued"
```

## Not In This Plan

- The runner list and whether a runner is busy or offline (needs "Administration: read").
- The account's limit of jobs at a time (GitHub does not report it).
- Waits of local runs, and the MCP tools and CLI showing waits.
- A usage count for the waiting panel: the skip panel's `overlayRunsSkippedJob` is counted only for skips.
- A larger runner with a name of its own reads as "self-hosted runner": its name is not a GitHub-hosted image and only an admin can list larger runners. The panel says "a self-hosted or larger runner".
