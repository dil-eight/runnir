# Runnir CLI, Part 2: Local Runs Started By The Core — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `runnir local start|get|list|stop` run a scenario's workflows with act in a Git working tree without Runnir.app, with values given from files and the environment, and the app starts an MCP client's local run through the same Go code.

**Architecture:** What `McpLocalRunStarter` does in Swift (choosing workflows and jobs by name, the macOS rules, missing values, the question about the sandbox) moves to a new Go package, `localstart`, that the `runnir_start_local_run` tool calls in the Core's own process. The tool no longer asks the app to start a run. It asks the app three small things: the saved values of the names the run reads, a yes before macOS jobs run without the sandbox, and to show the run that started. Without the app the same three questions are answered by `headless.App`: no saved values yet, the terminal or `--yes`, nothing to show. A detached standalone run lives in a background Core (`runnir serve --headless`) that the `local` commands reach on `cli.sock`.

**Tech Stack:** Go (the version in `core/go.mod`), `CGO_ENABLED=0`, standard library only, gRPC and protobuf through `buf`, Swift 6 for the app's handler.

**Spec:** [2026-12-08-standalone-cli-design.md](../specs/2026-12-08-standalone-cli-design.md), pull request 2 of its four. Part 1 is merged ([plan](2026-12-08-standalone-cli-1-commands.md)).

## Decisions This Plan Adds To The Spec

Task 10 writes them into the spec and ADR 0009.

| Question | Decision |
| --- | --- |
| The spec's "call that starts a local run from the review's choices" | Not needed. The tools run inside the Core, so `localstart` calls `PrepareLocalRun` and `ConfirmLocalRun` in process. The bridge to the app gets three smaller questions instead of one start |
| `LocalRunReviewModel` (the window's Run Locally sheet) | Stays as it is. It is the state of a sheet a person edits, and it already starts runs through the Core's `PrepareLocalRun` and `ConfirmLocalRun`. Only the rule "one run per workspace" moves under it, into `ConfirmLocalRun` |
| Values given for one run | Two new arguments of `runnir_start_local_run`: `secrets` and `variables`. They win over saved values, are never stored and never logged. The CLI fills them from `--secret-file`, `--var-file`, `--secret NAME` (read from the environment) and `--var NAME=VALUE`. Names the run does not read are left out and listed in the answer |
| Saved values without the app | None until part 3 (the Keychain helper). `runnir values` stays refused, with a sentence that names the file flags |
| The installed act | The app answers its Settings choice with the opened workspace. Without the app the installed act is used when no bundled act lies next to `runnir` |
| The background Core | `runnir serve --headless` on `<data-dir>/cli.sock`. Only the four local run tools go to it. It holds no GitHub token (AGENTS.md: a token is read for the length of one command). It exits 10 minutes after its last run ended, or after 60 seconds without any run |
| Detached and without the sandbox | Refused without the app: nobody can be asked. Run attached, or through the app |
| Ctrl-C while following | Stops the run and waits until its containers are removed; a second Ctrl-C exits at once. `--detach` leaves the run going |
| Enterprise servers standalone | Not in this part: they come with the other token sources in part 3 |

## Global Constraints

- Pure Go, no new modules. `CGO_ENABLED=0 go build ./...` must pass for `darwin`, `linux` and `windows` (`GOOS=windows go vet ./...` before pushing; tests that need a Unix socket or the server's Unix-only helpers carry `//go:build !windows`).
- No Node.js, npm, Rust or other tools AGENTS.md excludes.
- A value of a secret is never written to a log, a diagnostics line, an error message or a file. Tool log lines name values only by name.
- The CLI never stores a GitHub token and never prints one. The background Core gets none.
- A standalone Core counts and sends no analytics (`NoAnalytics`, part 1).
- Exit codes: 0 success, 1 a refusal, a failure or a local run that did not succeed, 2 wrong arguments, 130 after a second Ctrl-C.
- No backward compatibility: the proto, the bridge and the tool's schema change in place.
- In the app: Runnir's own dialogs and dropdowns only (`DropdownTests`); this plan adds no new UI.
- From `core/`: `go test ./...`, `go vet ./...`, `go build ./...` before every commit that touches Go. For app tasks, from the repository root: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/cli2 build` and the same with `test -only-testing:RunnirTests`. Never build into the folder of a running Runnir Dev. Sign a build with `scripts/sign-dev-build.sh` before launching it.
- Generated code: add `~/.cache/runnir-swift-plugins/swift-protobuf/.build/release` and `~/.cache/runnir-swift-plugins/grpc-swift-protobuf/.build/release` to `PATH`, then `scripts/generate-contracts.sh`. Commit the generated Go and Swift with the proto.
- Commits: signed, subject prefixes `Core:`, `App:`, `Contracts:`, `Docs:`, no AI attribution lines anywhere.
- Branch `dilbarov/cli-local-runs`. One pull request for this plan; review fixes go into it.

## File Structure

| File | Responsibility |
| --- | --- |
| `contracts/grpc/runnir/core/v1/runnir_core.proto` | The three questions to the app replace the start request |
| `core/internal/server/localruns.go` | `ConfirmLocalRun` refuses a second run of a workspace |
| `core/internal/localstart/start.go` (new) | Starting a run from names: plan, macOS rules, values, the sandbox question |
| `core/internal/localstart/select.go` (new) | Workflows and jobs by name into ticks |
| `core/internal/values/given.go` (new) | Values for one run from dotenv files, the environment and `NAME=VALUE` |
| `core/internal/mcptools/tools.go`, `local.go`, `catalog.go` | The `App` interface, the start tool on `localstart`, `secrets` and `variables` |
| `core/internal/mcpbridge/broker.go` | The three questions over the bridge |
| `core/internal/headless/app.go` | The three questions without the app; any working tree for the background Core |
| `core/internal/cli/commands.go`, `local.go` (new), `run.go` | `runnir local`, its own flags, following a run, `--yes` |
| `core/internal/cli/background.go` (new), `detach_unix.go`, `detach_windows.go` (new) | Starting and reaching the background Core |
| `core/internal/server/mcp.go`, `standalone.go`, `headless.go` (new) | The bridge on a named socket; the background Core's life |
| `core/cmd/runnir/main.go` | `serve --headless`, `mcp --allow-unsandboxed-macos`, Ctrl-C |
| `apps/macos/Runnir/Features/Desktop/McpRequests.swift`, `McpLocalRuns.swift` | The handler answers the three questions; `McpLocalRunStarter` is removed |
| `apps/macos/Runnir/IPC/CoreMcpModels.swift`, `GRPCCoreService.swift`, `CoreHub.swift` | The models of the questions; adopting a run the Core started |
| `docs/…` | Spec, ADR 0009, `mcp.md`, `grpc-api.md`, implementation status |

---

### Task 1: Contracts, Added Beside The Old Ones

The old start request stays until Task 7, so every commit builds in both runtimes.

**Files:**
- Modify: `contracts/grpc/runnir/core/v1/runnir_core.proto`
- Regenerate: `core/internal/gen/…`, `apps/macos/Runnir/IPC/Generated/…`

**Interfaces:**
- Produces: `corev1.McpTool_MCP_TOOL_READ_RUN_VALUES`, `_CONFIRM_UNSANDBOXED`, `_SHOW_LOCAL_RUN`; `corev1.McpValueKey{Name, Secret, Environment}`, `corev1.McpStoredValue{Key, Value}`, `corev1.McpRunValues{Values, Refused}`; `McpRequest.Keys`, `.Jobs`, `.ExecutionId`; `AnswerMcpRequestRequest_RunValues`, `_Done`; `McpOpenedWorkspace.UseInstalledAct`.

- [ ] **Step 1: Add to the proto**

In `enum McpTool`, after `MCP_TOOL_START_LOCAL_RUN = 5;`:

```proto
  // The saved values of the keys asked, for a local run the Core starts.
  MCP_TOOL_READ_RUN_VALUES = 6;
  // A yes from the user before macOS jobs run without the macOS sandbox.
  MCP_TOOL_CONFIRM_UNSANDBOXED = 7;
  // A local run the Core started: the workspace's window shows it.
  MCP_TOOL_SHOW_LOCAL_RUN = 8;
```

In `message McpRequest`, after `bool withdrawn = 11;`:

```proto
  // For READ_RUN_VALUES: the keys to read.
  repeated McpValueKey keys = 12;
  // For CONFIRM_UNSANDBOXED: the macOS jobs, as the plan names them
  // ("CI › build-ios").
  repeated string jobs = 13;
  // For SHOW_LOCAL_RUN.
  string execution_id = 14;
```

New messages after `message McpValue`:

```proto
// A saved value's place: its name, upper-cased, its kind, and the
// environment whose value it is (empty: the Repository's).
message McpValueKey {
  string name = 1;
  bool secret = 2;
  string environment = 3;
}

message McpStoredValue {
  McpValueKey key = 1;
  string value = 2;
}

// The answer to READ_RUN_VALUES. A key asked that is in neither list has
// no saved value.
message McpRunValues {
  repeated McpStoredValue values = 1;
  // Saved, but the store would not give the value.
  repeated McpValueKey refused = 2;
}
```

In `message McpOpenedWorkspace`, after `string branch = 3;`:

```proto
  // The user's choice in Settings: local runs use the act installed on
  // this computer instead of the bundled one.
  bool use_installed_act = 4;
```

In `message AnswerMcpRequestRequest`, inside `oneof answer`, after `McpLocalRunStarted started = 7;`:

```proto
    McpRunValues run_values = 8;
    // Yes: the user confirmed, or the run is shown.
    bool done = 9;
```

- [ ] **Step 2: Regenerate and build both runtimes**

Run: `scripts/generate-contracts.sh` (with the plugin folders on `PATH`), then from `core/`: `go build ./... && go test ./...`; from the root the `xcodebuild … build` of Global Constraints.
Expected: both build; `buf lint` in the script passes.

- [ ] **Step 3: Commit**

```bash
git add contracts core/internal/gen apps/macos/Runnir/IPC/Generated
git commit -S -m "Contracts: the Core asks the app for a run's values, a yes without the sandbox, and to show a run"
```

---

### Task 2: One Local Run Per Workspace, In The Core

**Files:**
- Modify: `core/internal/server/localruns.go`, `core/internal/server/service.go`
- Test: `core/internal/server/localruns_test.go` (the existing file of `ConfirmLocalRun` tests; find it with `grep -l ConfirmLocalRun core/internal/server/*_test.go`)

**Interfaces:**
- Produces: `func (s *service) goingLocalRun(repositoryID string) (executionID string, going bool)`; `ConfirmLocalRun` answers `codes.FailedPrecondition` with `a local run of this workspace is still going (<id>); stop it before starting another`.

- [ ] **Step 1: Write the failing test**

Use the helpers the neighbouring `ConfirmLocalRun` tests use to build a service with a repository and a prepared confirmation (read the file first; do not invent a new rig). The test:

```go
func TestConfirmLocalRunRefusesASecondRunOfTheWorkspace(t *testing.T) {
	// rig: a service whose runner blocks until released, one repository,
	// two prepared confirmations of the same plan.
	first, err := svc.ConfirmLocalRun(ctx, &corev1.ConfirmLocalRunRequest{ConfirmationId: one})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.ConfirmLocalRun(ctx, &corev1.ConfirmLocalRunRequest{ConfirmationId: two})
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(status.Convert(err).Message(), first.GetExecution().GetExecutionId()) {
		t.Fatalf("a second run started: %v", err)
	}
	// The refusal left the second confirmation unused: after the first
	// run ends it starts.
	release()
	waitFinished(t, svc, first.GetExecution().GetExecutionId())
	if _, err := svc.ConfirmLocalRun(ctx, &corev1.ConfirmLocalRunRequest{ConfirmationId: two}); err != nil {
		t.Fatalf("after the first run ended: %v", err)
	}
}
```

- [ ] **Step 2: Run it**

Run: `go test ./internal/server -run TestConfirmLocalRunRefusesASecondRunOfTheWorkspace`
Expected: FAIL, the second run starts.

- [ ] **Step 3: Implement**

In `service` (service.go) add `localStart sync.Mutex // one ConfirmLocalRun at a time: the check and the start are one step`.

In localruns.go:

```go
// goingLocalRun is a local run of the repository that has not finished.
func (s *service) goingLocalRun(repositoryID string) (string, bool) {
	for _, snap := range s.localOutputs.Recent(repositoryID) {
		if snap.Phase != localrun.PhaseFinished {
			return snap.ExecutionID, true
		}
	}
	return "", false
}
```

`ConfirmLocalRun` so far reads the repository only after `s.localRuns.Confirm` used the confirmation up. Add a read that does not use it: `func (s *Store[T]) Peek(id string) (T, bool)` in `core/internal/approval/approval.go` (same lock and expiry check as `Confirm`, no removal; the store has only `Prepare` and `Confirm` today), with a test beside the store's tests: a peeked approval still confirms, an expired one is not peeked. Then at the top of `ConfirmLocalRun`, after `valuesSupported`:

```go
	s.localStart.Lock()
	defer s.localStart.Unlock()
	if pending, ok := s.localRuns.Peek(request.GetConfirmationId()); ok {
		if id, going := s.goingLocalRun(pending.RepositoryID); going {
			return nil, status.Error(codes.FailedPrecondition, "a local run of this workspace is still going ("+id+"); stop it before starting another")
		}
	}
```

- [ ] **Step 4: Run the package's tests**

Run: `go test ./internal/server ./internal/approval`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add core/internal/server core/internal/approval
git commit -S -m "Core: ConfirmLocalRun refuses a second local run of a workspace"
```

---

### Task 3: `localstart`, The Start Moved From Swift

The source is `apps/macos/Runnir/Features/Desktop/McpLocalRuns.swift` (`McpLocalRunStarter.start`, `.selection`) and `LocalRun.swift` (`LocalRunTicks.tick`, `tickable`). Keep every refusal sentence as it is there, except where this plan gives another.

**Files:**
- Create: `core/internal/localstart/select.go`, `core/internal/localstart/start.go`
- Test: `core/internal/localstart/select_test.go`, `core/internal/localstart/start_test.go`

**Interfaces:**
- Consumes: `corev1.PrepareLocalRunRequest/Response`, `corev1.ConfirmLocalRunRequest/Response`, `corev1.McpValueKey`, `corev1.McpRunValues`, `mcpbridge.Refusal`.
- Produces:

```go
type Workflow struct {
	Workflow string
	Jobs     []string
}

type Request struct {
	Client       string // who starts it ("claude-code", "runnir CLI")
	RepositoryID string
	Workspace    string // the workspace's name, for sentences
	Scenario     *corev1.Scenario
	Workflows    []Workflow
	Environment  string
	AllowMissingValues  bool
	MacosWithoutSandbox bool
	UseInstalledAct     bool
	// Values for this run only, by name in any case; they win over saved ones.
	Secrets, Variables map[string]string
}

type Started struct {
	ExecutionID string
	Environment string
	// "secrets.API_KEY", "vars.REGION".
	Passed, Empty []string
	// Given names the run does not read.
	Unused []string
}

type Core interface {
	PrepareLocalRun(context.Context, *corev1.PrepareLocalRunRequest) (*corev1.PrepareLocalRunResponse, error)
	ConfirmLocalRun(context.Context, *corev1.ConfirmLocalRunRequest) (*corev1.ConfirmLocalRunResponse, error)
	// GoingLocalRun is a local run of the repository that has not finished.
	GoingLocalRun(repositoryID string) (executionID string, going bool)
}

type Asker interface {
	RunValues(ctx context.Context, keys []*corev1.McpValueKey) (*corev1.McpRunValues, error)
	// ConfirmUnsandboxed is nil for a yes, and why not otherwise.
	ConfirmUnsandboxed(ctx context.Context, jobs []string) error
}

func Start(ctx context.Context, core Core, asker Asker, r Request) (Started, error)
```

- [ ] **Step 1: Write the failing tests of the selection**

`select_test.go`, the cases of `workflowsAndJobsAreChosenByName` and `aMacOSJobRunsOnlyWhenNamed` in `apps/macos/RunnirTests/McpLocalRunTests.swift`, with the same lanes:

```go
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
```

Add one case each for a lane with `ParseError` ("<path> does not parse: <error>"), for two lanes that match one name ("Several workflows match <name>; give the path.") and for a lane whose only jobs are macOS jobs without names ("No job of <path> can run here without being named; macOS jobs, and the jobs that need one, run only when named.").

- [ ] **Step 2: Run them**

Run: `go test ./internal/localstart`
Expected: FAIL, the package does not build.

- [ ] **Step 3: Implement `select.go`**

```go
// Package localstart starts a local run from names: the workflows and jobs
// a caller names, the values it gives and those saved, and the rules for
// macOS jobs. The MCP tool and the CLI start runs through it, with the app
// or without (docs/superpowers/specs/2026-12-08-standalone-cli-design.md).
package localstart

import (
	"path"
	"slices"
	"sort"
	"strings"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/mcpbridge"
)

func refuse(text string) error { return mcpbridge.Refusal(text) }

// key names a job across workflows.
func key(workflowID, jobID string) string { return workflowID + "\x1f" + jobID }

func tickable(job *corev1.LocalRunJob) bool {
	return job.GetSupport() != corev1.LocalJobSupport_LOCAL_JOB_SUPPORT_UNSUPPORTED
}

func isHost(job *corev1.LocalRunJob) bool {
	return job.GetSupport() == corev1.LocalJobSupport_LOCAL_JOB_SUPPORT_HOST
}

func jobOf(lane *corev1.LocalRunLane, id string) *corev1.LocalRunJob {
	for _, job := range lane.GetJobs() {
		if job.GetId() == id {
			return job
		}
	}
	return nil
}

// tick adds a job and every job it needs, all the way down.
func tick(id string, lane *corev1.LocalRunLane, ticks map[string]bool) {
	queue := []string{id}
	for len(queue) > 0 {
		next := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		job := jobOf(lane, next)
		if ticks[next] || job == nil {
			continue
		}
		ticks[next] = true
		queue = append(queue, job.GetNeeds()...)
	}
}

func ids(lane *corev1.LocalRunLane) string {
	var out []string
	for _, job := range lane.GetJobs() {
		out = append(out, job.GetId())
	}
	return strings.Join(out, ", ")
}

// selection turns the workflows a caller names into ticks: each workflow
// by path, file name or name; its jobs by id, or every job that can run
// here except macOS jobs and the jobs that need one. A named job that
// needs a macOS job the caller did not name is refused. macOS holds the
// macOS jobs it named (key). Every lane has an entry, so lanes not named
// are unticked.
func selection(asked []Workflow, lanes []*corev1.LocalRunLane) (ticks map[string][]string, macOS map[string]bool, err error) {
	chosen := map[string]map[string]bool{}
	macOS = map[string]bool{}
	for _, lane := range lanes {
		chosen[lane.GetWorkflowId()] = map[string]bool{}
	}
	for _, entry := range asked {
		wanted := strings.TrimSpace(entry.Workflow)
		var matches []*corev1.LocalRunLane
		for _, lane := range lanes {
			id := lane.GetWorkflowId()
			if id == wanted || id == ".github/workflows/"+wanted || path.Base(id) == wanted || strings.EqualFold(lane.GetWorkflowName(), wanted) {
				matches = append(matches, lane)
			}
		}
		if len(matches) != 1 {
			if len(matches) > 1 {
				return nil, nil, refuse("Several workflows match " + wanted + "; give the path.")
			}
			var all []string
			for _, lane := range lanes {
				all = append(all, lane.GetWorkflowId())
			}
			return nil, nil, refuse("No workflow matches " + wanted + ". The workspace's workflows: " + strings.Join(all, ", ") + ".")
		}
		lane := matches[0]
		if lane.GetParseError() != "" {
			return nil, nil, refuse(lane.GetWorkflowId() + " does not parse: " + lane.GetParseError())
		}
		ticked := map[string]bool{}
		if len(entry.Jobs) == 0 {
			for _, job := range lane.GetJobs() {
				if !tickable(job) || isHost(job) {
					continue
				}
				brought := map[string]bool{}
				tick(job.GetId(), lane, brought)
				needsHost := false
				for id := range brought {
					needsHost = needsHost || isHost(jobOf(lane, id))
				}
				if !needsHost {
					for id := range brought {
						ticked[id] = true
					}
				}
			}
			if len(ticked) == 0 {
				return nil, nil, refuse("No job of " + lane.GetWorkflowId() + " can run here without being named; macOS jobs, and the jobs that need one, run only when named.")
			}
		}
		for _, id := range entry.Jobs {
			job := jobOf(lane, id)
			if job == nil {
				return nil, nil, refuse(lane.GetWorkflowId() + " has no job " + id + ". Its jobs: " + ids(lane) + ".")
			}
			if !tickable(job) {
				reason := job.GetReason()
				if reason == "" {
					reason = "act does not support it"
				}
				return nil, nil, refuse("The job " + id + " cannot run here: " + reason)
			}
			tick(id, lane, ticked)
		}
		var unnamed []string
		for id := range ticked {
			if isHost(jobOf(lane, id)) {
				if slices.Contains(entry.Jobs, id) {
					macOS[key(lane.GetWorkflowId(), id)] = true
				} else {
					unnamed = append(unnamed, id)
				}
			}
		}
		if len(unnamed) > 0 {
			sort.Strings(unnamed)
			runs, it := "run", "them"
			if len(unnamed) == 1 {
				runs, it = "runs", "it"
			}
			return nil, nil, refuse("The jobs named need " + strings.Join(unnamed, ", ") + ", which " + runs + " on this Mac. macOS jobs run only when named: name " + it + " too.")
		}
		for id := range ticked {
			chosen[lane.GetWorkflowId()][id] = true
		}
	}
	ticks = map[string][]string{}
	for workflow, set := range chosen {
		list := make([]string, 0, len(set))
		for id := range set {
			list = append(list, id)
		}
		sort.Strings(list)
		ticks[workflow] = list
	}
	return ticks, macOS, nil
}

// ticksOf are a plan's ticks, as selection gives them.
func ticksOf(lanes []*corev1.LocalRunLane) map[string][]string {
	out := map[string][]string{}
	for _, lane := range lanes {
		list := []string{}
		for _, job := range lane.GetJobs() {
			if job.GetSelected() {
				list = append(list, job.GetId())
			}
		}
		sort.Strings(list)
		out[lane.GetWorkflowId()] = list
	}
	return out
}
```

- [ ] **Step 4: Run the selection tests**

Run: `go test ./internal/localstart -run 'Selection|ChosenByName'`
Expected: PASS.

- [ ] **Step 5: Write the failing tests of `Start`**

`start_test.go`: a `fakeCore` that records every `PrepareLocalRunRequest`, answers from a queue of plans (the last one repeats) with confirmation id `"c1"`, records the `ConfirmLocalRunRequest`, and has `going string`; a `fakeAsker` with `values *corev1.McpRunValues`, `asked [][]*corev1.McpValueKey`, `confirm error`, `confirmed [][]string`. One plan helper:

```go
func plan(change func(*corev1.LocalRunPlan)) *corev1.LocalRunPlan {
	p := &corev1.LocalRunPlan{
		Secrets: []string{"API_KEY"}, Variables: []string{"REGION"},
		Lanes: []*corev1.LocalRunLane{{WorkflowId: ci, WorkflowName: "CI", Selected: true, Jobs: []*corev1.LocalRunJob{
			{Id: "test", Support: contained, Selected: true}, {Id: "mac", Support: host}}}},
	}
	if change != nil {
		change(p)
	}
	return p
}
```

The tests, each one behaviour of `McpLocalRunTests.swift` or of this plan:

| Test | Given | Expect |
| --- | --- | --- |
| `TestMissingValuesAreRefusedUnlessAllowed` | no saved values | refusal `These values of the run are empty: secrets.API_KEY, vars.REGION. Save them into the Repository with runnir_set_values, pass them for this run (secrets, variables), or pass allow_missing_values to run without them.`; nothing confirmed. With `AllowMissingValues`: started, `Empty` both names, `Passed` empty, confirm carries no values and `StartedBy` the client |
| `TestSavedValuesArePassedTheEnvironmentsFirst` | plan `Environment: "production"`; saved `API_KEY` in Repository (`"repo"`) and in production (`"prod"`), `REGION` in Repository | asked keys are each name in production and in the Repository; confirm gets `API_KEY=prod`, `REGION=<repo value>`; `Started.Environment == "production"` |
| `TestGivenValuesWinAndUnusedAreNamed` | `Secrets: {"api_key": "given", "OTHER": "x"}`, saved `API_KEY` | confirm gets `API_KEY=given`; the asker is asked only for `REGION`'s keys; `Unused == ["secrets.OTHER"]` |
| `TestARefusedValueCountsAsMissing` | `Refused` holds `API_KEY` | `Empty` holds `secrets.API_KEY` |
| `TestARunStillGoingIsRefused` | `going: "exec_9"` | `A local run of shop is still going (exec_9). Wait for it with runnir_get_local_run, or stop it with runnir_stop_local_run.`; no prepare |
| `TestBlockersRefuse` | plan `Blockers: ["Docker is not running."]` | `Runnir can't start this run: Docker is not running.` |
| `TestAnUnnamedMacOSJobDoesNotStart` | plan with `mac` selected, no workflows named | `This run would also run mac on this Mac. macOS jobs run only when named: name them in workflows.` |
| `TestNothingToRun` | no job selected | `Nothing in this scenario can run here. runnir_plan_scenario shows what it starts.` |
| `TestWithoutAMacOSJobThereIsNothingToUnsandbox` | `MacosWithoutSandbox`, plan `HostJobs` empty | `No macOS job is in this run, so there is nothing to run without the sandbox. Name the macOS jobs in workflows.` |
| `TestWithoutTheSandboxTheUserDecides` | workflows name `test` and `mac`; plans with `HostJobs: ["CI › mac"]`, `HostUnsandboxed: true` | the asker is asked once with `["CI › mac"]`; the third prepare has `HostUnsandboxed`; after the yes one more prepare, then confirm with that prepare's confirmation id. With `confirm: mcpbridge.Refusal("Cancelled in Runnir; nothing ran.")`: that refusal, nothing confirmed |
| `TestARunThatChangedWhileAskingDoesNotStart` | the plan after the yes has other `HostJobs` | `The run changed while Runnir asked about it, so nothing ran. Ask again.` |
| `TestAnUnknownEnvironmentIsRefused` | plan `Environments: ["staging", "production"]`, `Environment: "qa"` asked | `This run can take the values of staging, production or the Repository's, not qa.`; `"Production"` asked matches `production` |
| `TestACallThatStoppedWaitingStartsNothing` | the context is cancelled by the asker's `RunValues` | `context.Canceled`; nothing confirmed |

Write each as its own function with the full arrange and assert; `TestMissingValuesAreRefusedUnlessAllowed` in full as the pattern:

```go
func TestMissingValuesAreRefusedUnlessAllowed(t *testing.T) {
	core, asker := &fakeCore{plans: []*corev1.LocalRunPlan{plan(nil)}}, &fakeAsker{values: &corev1.McpRunValues{}}
	request := Request{Client: "claude-code", RepositoryID: "repo_1", Workspace: "shop"}
	_, err := Start(context.Background(), core, asker, request)
	want := "These values of the run are empty: secrets.API_KEY, vars.REGION. Save them into the Repository with runnir_set_values, " +
		"pass them for this run (secrets, variables), or pass allow_missing_values to run without them."
	if err == nil || err.Error() != want || core.confirmed != nil {
		t.Fatalf("%v, confirmed %v", err, core.confirmed)
	}
	request.AllowMissingValues = true
	started, err := Start(context.Background(), core, asker, request)
	if err != nil {
		t.Fatal(err)
	}
	if started.ExecutionID != "exec_1" || len(started.Passed) != 0 || strings.Join(started.Empty, ",") != "secrets.API_KEY,vars.REGION" {
		t.Fatalf("%+v", started)
	}
	if c := core.confirmed; c.GetConfirmationId() != "c1" || c.GetStartedBy() != "claude-code" || len(c.GetSecrets())+len(c.GetVariables()) != 0 {
		t.Fatalf("%v", c)
	}
}
```

- [ ] **Step 6: Run them**

Run: `go test ./internal/localstart`
Expected: FAIL, `Start` is undefined.

- [ ] **Step 7: Implement `start.go`**

```go
package localstart

import (
	"context"
	"maps"
	"slices"
	"sort"
	"strings"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
)

// (the types of the Interfaces block above, with their comments)

const notPlanned = "Runnir Core did not plan the run."

type starter struct {
	ctx     context.Context
	core    Core
	request Request
	ticks   map[string][]string // nil: the scenario's
	unsandboxed bool
}

func (s *starter) prepare() (*corev1.PrepareLocalRunResponse, error) {
	asked := &corev1.PrepareLocalRunRequest{RepositoryId: s.request.RepositoryID, Scenario: s.request.Scenario,
		UseInstalledAct: s.request.UseInstalledAct, HostUnsandboxed: s.unsandboxed}
	workflows := slices.Sorted(maps.Keys(s.ticks))
	for _, workflow := range workflows {
		asked.Selection = append(asked.Selection, &corev1.LocalRunSelection{WorkflowId: workflow, JobIds: s.ticks[workflow]})
	}
	prepared, err := s.core.PrepareLocalRun(s.ctx, asked)
	if err != nil {
		return nil, err
	}
	if prepared.GetPlan() == nil {
		return nil, refuse(notPlanned)
	}
	return prepared, nil
}

func name(key *corev1.McpValueKey) string {
	if key.GetSecret() {
		return "secrets." + key.GetName()
	}
	return "vars." + key.GetName()
}

func upper(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for name, value := range values {
		out[strings.ToUpper(name)] = value
	}
	return out
}

// Start plans the run as asked, checks what Run Locally's review shows a
// person, and starts it. Every refusal says what to do next.
func Start(ctx context.Context, core Core, asker Asker, r Request) (Started, error) {
	if id, going := core.GoingLocalRun(r.RepositoryID); going {
		return Started{}, refuse("A local run of " + r.Workspace + " is still going (" + id + "). " +
			"Wait for it with runnir_get_local_run, or stop it with runnir_stop_local_run.")
	}
	s := &starter{ctx: ctx, core: core, request: r}
	prepared, err := s.prepare()
	if err != nil {
		return Started{}, err
	}
	named := map[string]bool{}
	if len(r.Workflows) > 0 {
		if s.ticks, named, err = selection(r.Workflows, prepared.GetPlan().GetLanes()); err != nil {
			return Started{}, err
		}
		if prepared, err = s.prepare(); err != nil {
			return Started{}, err
		}
	}
	if r.MacosWithoutSandbox {
		if len(prepared.GetPlan().GetHostJobs()) == 0 {
			return Started{}, refuse("No macOS job is in this run, so there is nothing to run without the sandbox. Name the macOS jobs in workflows.")
		}
		s.unsandboxed = true
		if prepared, err = s.prepare(); err != nil {
			return Started{}, err
		}
	}
	plan := prepared.GetPlan()
	if len(plan.GetBlockers()) > 0 {
		return Started{}, refuse("Runnir can't start this run: " + strings.Join(plan.GetBlockers(), " "))
	}
	var unnamed []string
	selected := false
	for _, lane := range plan.GetLanes() {
		for _, job := range lane.GetJobs() {
			if !job.GetSelected() {
				continue
			}
			selected = true
			if isHost(job) && !named[key(lane.GetWorkflowId(), job.GetId())] {
				unnamed = append(unnamed, job.GetId())
			}
		}
	}
	if len(unnamed) > 0 {
		return Started{}, refuse("This run would also run " + strings.Join(unnamed, ", ") + " on this Mac. macOS jobs run only when named: name them in workflows.")
	}
	if !selected {
		return Started{}, refuse("Nothing in this scenario can run here. runnir_plan_scenario shows what it starts.")
	}
	environment := plan.GetEnvironment()
	if len(plan.GetEnvironments()) > 0 && r.Environment != "" {
		index := slices.IndexFunc(plan.GetEnvironments(), func(known string) bool { return strings.EqualFold(known, r.Environment) })
		if index < 0 {
			return Started{}, refuse("This run can take the values of " + strings.Join(plan.GetEnvironments(), ", ") + " or the Repository's, not " + r.Environment + ".")
		}
		environment = plan.GetEnvironments()[index]
	}

	secrets, variables, started, err := values(ctx, asker, plan, environment, r)
	if err != nil {
		return Started{}, err
	}
	started.Environment = environment
	if len(started.Empty) > 0 && !r.AllowMissingValues {
		set := "the Repository"
		if environment != "" {
			set = environment + " (or the Repository)"
		}
		return Started{}, refuse("These values of the run are empty: " + strings.Join(started.Empty, ", ") + ". Save them into " + set +
			" with runnir_set_values, pass them for this run (secrets, variables), or pass allow_missing_values to run without them.")
	}
	if plan.GetHostUnsandboxed() {
		if err := asker.ConfirmUnsandboxed(ctx, plan.GetHostJobs()); err != nil {
			return Started{}, err
		}
		// The Core keeps a confirmation two minutes and the question may
		// wait five: plan again for a fresh one, and run only the jobs the
		// user said yes to.
		fresh, err := s.prepare()
		if err != nil {
			return Started{}, err
		}
		if p := fresh.GetPlan(); len(p.GetBlockers()) > 0 || !p.GetHostUnsandboxed() || !slices.Equal(p.GetHostJobs(), plan.GetHostJobs()) ||
			!maps.EqualFunc(ticksOf(p.GetLanes()), ticksOf(plan.GetLanes()), slices.Equal[[]string]) {
			return Started{}, refuse("The run changed while Runnir asked about it, so nothing ran. Ask again.")
		}
		prepared = fresh
	}
	// A caller that stopped waiting was told nothing ran.
	if err := ctx.Err(); err != nil {
		return Started{}, err
	}
	confirmed, err := core.ConfirmLocalRun(ctx, &corev1.ConfirmLocalRunRequest{ConfirmationId: prepared.GetConfirmationId(),
		Secrets: secrets, Variables: variables, StartedBy: r.Client})
	if err != nil {
		return Started{}, err
	}
	started.ExecutionID = confirmed.GetExecution().GetExecutionId()
	return started, nil
}

// values gathers a value for each name the plan reads: the one given for
// this run, else the saved one of the run's environment, else the
// Repository's. Only names without a given value are read from the store.
func values(ctx context.Context, asker Asker, plan *corev1.LocalRunPlan, environment string, r Request) (secrets, variables map[string]string, out Started, err error) {
	given := map[bool]map[string]string{true: upper(r.Secrets), false: upper(r.Variables)}
	found := map[bool]map[string]string{true: {}, false: {}}
	var keys, ask []*corev1.McpValueKey
	for _, secret := range plan.GetSecrets() {
		keys = append(keys, &corev1.McpValueKey{Name: secret, Secret: true})
	}
	for _, variable := range plan.GetVariables() {
		keys = append(keys, &corev1.McpValueKey{Name: variable})
	}
	read := map[string]bool{}
	for _, k := range keys {
		read[name(k)] = true
		if value, ok := given[k.GetSecret()][k.GetName()]; ok {
			found[k.GetSecret()][k.GetName()] = value
			continue
		}
		if environment != "" {
			ask = append(ask, &corev1.McpValueKey{Name: k.GetName(), Secret: k.GetSecret(), Environment: environment})
		}
		ask = append(ask, k)
	}
	if len(ask) > 0 {
		stored, err := asker.RunValues(ctx, ask)
		if err != nil {
			return nil, nil, Started{}, err
		}
		// The environment's value wins: the Repository's is set first and
		// the environment's over it.
		for _, own := range []bool{false, true} {
			for _, v := range stored.GetValues() {
				if k := v.GetKey(); (k.GetEnvironment() != "") == own && (!own || k.GetEnvironment() == environment) {
					found[k.GetSecret()][k.GetName()] = v.GetValue()
				}
			}
		}
	}
	for _, k := range keys {
		if _, ok := found[k.GetSecret()][k.GetName()]; ok {
			out.Passed = append(out.Passed, name(k))
		} else {
			out.Empty = append(out.Empty, name(k))
		}
	}
	for secret, kind := range map[bool]string{true: "secrets.", false: "vars."} {
		for givenName := range given[secret] {
			if !read[kind+givenName] {
				out.Unused = append(out.Unused, kind+givenName)
			}
		}
	}
	sort.Strings(out.Unused)
	return found[true], found[false], out, nil
}
```

A saved value the store refused is in neither list of `found`, so it counts as empty; the test `TestARefusedValueCountsAsMissing` holds that.

- [ ] **Step 8: Run the package's tests**

Run: `go test ./internal/localstart && go vet ./internal/localstart`
Expected: PASS.

- [ ] **Step 9: Commit**

```bash
git add core/internal/localstart
git commit -S -m "Core: localstart starts a local run from names, as the app's MCP starter did"
```

---

### Task 4: Values Given For One Run

**Files:**
- Create: `core/internal/values/given.go`
- Test: `core/internal/values/given_test.go`

**Interfaces:**
- Consumes: `dotenv.Parse`, `dotenv.MaxSize`.
- Produces:

```go
// Sources are a command line's values for one run.
type Sources struct {
	SecretFiles, VarFiles []string
	// SecretNames are read from the environment.
	SecretNames []string
	// Vars are NAME=VALUE.
	Vars []string
}

// Given reads them. Later sources win: files in order, then names and
// pairs. An error is a sentence for the user and never holds a value.
func (s Sources) Given(env func(string) string, readFile func(string) ([]byte, error)) (secrets, variables map[string]string, err error)
```

- [ ] **Step 1: Write the failing tests**

```go
package values

import (
	"os"
	"strings"
	"testing"
)

func files(content map[string]string) func(string) ([]byte, error) {
	return func(path string) ([]byte, error) {
		if text, ok := content[path]; ok {
			return []byte(text), nil
		}
		return nil, os.ErrNotExist
	}
}

func TestGivenReadsFilesTheEnvironmentAndPairs(t *testing.T) {
	sources := Sources{SecretFiles: []string{".secrets", "more"}, VarFiles: []string{".vars"}, SecretNames: []string{"token"}, Vars: []string{"region=eu", "EMPTY="}}
	env := func(name string) string { return map[string]string{"token": "from-env"}[name] }
	secrets, variables, err := sources.Given(env, files(map[string]string{
		".secrets": "API_KEY=one\nTOKEN=file\n", "more": "api_key='two'\n", ".vars": "REGION=us\nSTAGE=dev\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if secrets["API_KEY"] != "two" || secrets["TOKEN"] != "from-env" || len(secrets) != 2 {
		t.Fatalf("secrets %v", len(secrets))
	}
	if variables["REGION"] != "eu" || variables["STAGE"] != "dev" || len(variables) != 2 {
		t.Fatalf("variables %v", variables)
	}
}

func TestGivenRefusals(t *testing.T) {
	read := files(map[string]string{"bad": "API_KEY=one\nnot a line\n", "sealed": "API_KEY=\"encrypted:BD0abc\"\n"})
	for _, c := range []struct {
		sources Sources
		want    string
	}{
		{Sources{SecretFiles: []string{"gone"}}, "The file gone could not be read."},
		{Sources{SecretFiles: []string{"bad"}}, "bad, line 2: Not a NAME=value line."},
		{Sources{SecretFiles: []string{"sealed"}}, "API_KEY in sealed is encrypted by dotenvx. Run the command under `dotenvx run --` and pass --secret API_KEY."},
		{Sources{SecretNames: []string{"MISSING"}}, "--secret MISSING: the environment has no MISSING."},
		{Sources{SecretNames: []string{"A=b"}}, "--secret takes a name; its value is read from the environment."},
		{Sources{Vars: []string{"REGION"}}, "--var takes NAME=VALUE."},
		{Sources{Vars: []string{"1x=y"}}, "1x is not a name of a variable."},
	} {
		_, _, err := c.sources.Given(func(string) string { return "" }, read)
		if err == nil || err.Error() != c.want {
			t.Errorf("%+v: %v, want %q", c.sources, err, c.want)
		}
	}
}

func TestAFileOverTheLimitIsRefused(t *testing.T) {
	big := strings.Repeat("A", 1<<20+1)
	_, _, err := Sources{VarFiles: []string{"big"}}.Given(nil, files(map[string]string{"big": big}))
	if err == nil || err.Error() != "The file big is larger than 1 MiB." {
		t.Fatal(err)
	}
}
```

- [ ] **Step 2: Run them**

Run: `go test ./internal/values`
Expected: FAIL, the package does not exist.

- [ ] **Step 3: Implement**

```go
// Package values reads the values a command line gives one local run:
// dotenv files, names taken from the environment and NAME=VALUE pairs.
// Nothing here stores a value.
package values

import (
	"fmt"
	"regexp"
	"strings"

	"runnir/core/internal/dotenv"
)

// (Sources and its comment, as in the Interfaces block)

// Problem is a sentence for the user about a value source.
type Problem string

func (p Problem) Error() string { return string(p) }

func problemf(format string, args ...any) error { return Problem(fmt.Sprintf(format, args...)) }

var namePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func readFiles(paths []string, readFile func(string) ([]byte, error), into map[string]string) error {
	for _, path := range paths {
		data, err := readFile(path)
		if err != nil {
			return problemf("The file %s could not be read.", path)
		}
		if len(data) > dotenv.MaxSize {
			return problemf("The file %s is larger than 1 MiB.", path)
		}
		entries, problems := dotenv.Parse(data)
		if len(problems) > 0 {
			return problemf("%s, line %d: %s", path, problems[0].Line, problems[0].Message)
		}
		for _, entry := range entries {
			if entry.Encrypted {
				return problemf("%s in %s is encrypted by dotenvx. Run the command under `dotenvx run --` and pass --secret %s.", entry.Name, path, entry.Name)
			}
			into[entry.Name] = entry.Value
		}
	}
	return nil
}

func (s Sources) Given(env func(string) string, readFile func(string) ([]byte, error)) (secrets, variables map[string]string, err error) {
	secrets, variables = map[string]string{}, map[string]string{}
	if err := readFiles(s.SecretFiles, readFile, secrets); err != nil {
		return nil, nil, err
	}
	if err := readFiles(s.VarFiles, readFile, variables); err != nil {
		return nil, nil, err
	}
	for _, name := range s.SecretNames {
		if strings.Contains(name, "=") {
			return nil, nil, problemf("--secret takes a name; its value is read from the environment.")
		}
		if !namePattern.MatchString(name) {
			return nil, nil, problemf("%s is not a name of a secret.", name)
		}
		value := env(name)
		if value == "" {
			return nil, nil, problemf("--secret %s: the environment has no %s.", name, name)
		}
		secrets[strings.ToUpper(name)] = value
	}
	for _, pair := range s.Vars {
		name, value, ok := strings.Cut(pair, "=")
		if !ok {
			return nil, nil, problemf("--var takes NAME=VALUE.")
		}
		if !namePattern.MatchString(name) {
			return nil, nil, problemf("%s is not a name of a variable.", name)
		}
		if value == "" {
			continue
		}
		variables[strings.ToUpper(name)] = value
	}
	return secrets, variables, nil
}
```

`dotenv.Parse` upper-cases names, so a later file replaces an earlier one's value whatever the case.

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/values && go vet ./internal/values`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add core/internal/values
git commit -S -m "Core: values for one local run from dotenv files, the environment and pairs"
```

---

### Task 5: The Start Tool Runs In The Core

**Files:**
- Modify: `core/internal/mcptools/tools.go`, `local.go`, `catalog.go`, `tools_test.go`
- Modify: `core/internal/mcpbridge/broker.go`, `broker_test.go`
- Modify: `core/internal/headless/app.go`, `app_test.go`
- Modify: `core/internal/server/mcp.go`

**Interfaces:**
- Consumes: `localstart.Start`, the messages of Task 1, `service.goingLocalRun`.
- Produces in `mcptools.App`, in place of `Start`:

```go
	// RunValues reads the saved values of keys for a local run.
	RunValues(ctx context.Context, client, repository string, keys []*corev1.McpValueKey) (*corev1.McpRunValues, error)
	// ConfirmUnsandboxed asks the user before macOS jobs run without the
	// macOS sandbox: nil for a yes, why not otherwise.
	ConfirmUnsandboxed(ctx context.Context, client, repository string, jobs []string) error
	// RunStarted says a local run started, so a window can show it.
	RunStarted(ctx context.Context, client, repository, executionID string) error
```

- Produces in `mcptools.Core`: `GoingLocalRun(repositoryID string) (string, bool)` (so `mcptools.Core` satisfies `localstart.Core`; `PrepareLocalRun` and `ConfirmLocalRun` join the interface too).
- Produces: tool arguments `secrets` and `variables` of `runnir_start_local_run`; its answer gains `values_unused`.

- [ ] **Step 1: Write the failing tool tests**

In `tools_test.go` replace `fakeApp.Start` and the test that reads `app.start` with fakes of the three methods (`runValues *corev1.McpRunValues`, `askedKeys`, `confirmErr error`, `shown []string`) and give the fake Core `PrepareLocalRun` (one plan that reads `API_KEY` and `REGION`, confirmation `c1`), `ConfirmLocalRun` (records the request, answers `exec_1`) and `GoingLocalRun`. Tests:

```go
func TestStartLocalRunPlansAndStartsInTheCore(t *testing.T) {
	core, app := newFakeCore(), &fakeApp{runValues: &corev1.McpRunValues{Values: []*corev1.McpStoredValue{
		{Key: &corev1.McpValueKey{Name: "API_KEY", Secret: true}, Value: "saved"}}}}
	var log bytes.Buffer
	tools := New(core, app, &log)
	result := tools.Call(context.Background(), "claude-code", StartLocalRun,
		json.RawMessage(`{"repository":"/Users/me/shop","variables":{"region":"eu","OTHER":"x"}}`))
	if result.IsError {
		t.Fatal(result.Text)
	}
	if c := core.confirmed; c.GetSecrets()["API_KEY"] != "saved" || c.GetVariables()["REGION"] != "eu" || c.GetStartedBy() != "claude-code" {
		t.Fatalf("%v", c)
	}
	data, _ := json.Marshal(result.Structured)
	for _, want := range []string{`"execution_id":"exec_1"`, `"values_passed":["secrets.API_KEY","vars.REGION"]`, `"values_empty":[]`, `"values_unused":["vars.OTHER"]`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("%s lacks %s", data, want)
		}
	}
	if len(app.shown) != 1 || app.shown[0] != "exec_1" {
		t.Fatalf("shown %v", app.shown)
	}
	// The log names what was given, never a value.
	if strings.Contains(log.String(), "saved") || strings.Contains(log.String(), `"eu"`) || !strings.Contains(log.String(), "given variables=[OTHER REGION]") {
		t.Fatalf("log %q", log.String())
	}
}
```

Also: `TestStartLocalRunIsAnAction` (the fake app refuses `Open` with `action`: the tool answers that refusal and prepares nothing) and `TestStartLocalRunRefusesGitHubNames` (a `secrets` key `GITHUB_SHA` is refused by the schema's own check in the handler: "GITHUB_SHA is a name GitHub keeps for itself." — the check `mcpbridge.CheckSet` applies to names: export `checkName` in `core/internal/mcpbridge/checks.go` as `CheckName`).

- [ ] **Step 2: Run them**

Run: `go test ./internal/mcptools`
Expected: FAIL to build.

- [ ] **Step 3: Change the interfaces and the handler**

In `tools.go`: the `App` methods above in place of `Start`; in `Core` add `PrepareLocalRun`, `ConfirmLocalRun` (same signatures as the service's) and `GoingLocalRun`.

In `local.go` replace `startLocalRun` from `start := &corev1.McpLocalRunStart{…}` to the call of `t.app.Start`:

```go
	w, err := t.open(c, a.Repository, true)
	if err != nil {
		return Result{}, err
	}
	request := localstart.Request{Client: c.client, RepositoryID: w.id, Workspace: w.name, Scenario: asked,
		UseInstalledAct: w.installedAct, Secrets: map[string]string{}, Variables: map[string]string{}}
	for _, wf := range a.Workflows {
		if wf.Workflow == nil || strings.TrimSpace(*wf.Workflow) == "" {
			return Result{}, refuse("Each entry of workflows names a workflow.")
		}
		request.Workflows = append(request.Workflows, localstart.Workflow{Workflow: *wf.Workflow, Jobs: wf.Jobs})
	}
	if a.Environment != nil {
		request.Environment = *a.Environment
	}
	request.AllowMissingValues = a.AllowMissingValues != nil && *a.AllowMissingValues
	request.MacosWithoutSandbox = a.MacosWithoutSandbox != nil && *a.MacosWithoutSandbox
	if request.Secrets, err = givenValues(a.Secrets, "secret"); err != nil {
		return Result{}, err
	}
	if request.Variables, err = givenValues(a.Variables, "variable"); err != nil {
		return Result{}, err
	}
	if len(request.Secrets)+len(request.Variables) > 0 {
		c.note("given secrets=[%s] variables=[%s]", sortedNames(request.Secrets), sortedNames(request.Variables))
	}
	if request.MacosWithoutSandbox {
		c.note("without the macOS sandbox")
	}
	started, err := localstart.Start(c.ctx, t.core, appAsker{t.app, c.client, w.path}, request)
	if err != nil {
		return Result{}, err
	}
	c.note("started %q", started.ExecutionID)
	// The run goes on whether or not a window shows it.
	if err := t.app.RunStarted(c.ctx, c.client, w.path, started.ExecutionID); err != nil {
		c.note("not shown")
	}
```

with, in the same file:

```go
// appAsker answers localstart's questions through the app, for one call.
type appAsker struct {
	app                App
	client, repository string
}

func (a appAsker) RunValues(ctx context.Context, keys []*corev1.McpValueKey) (*corev1.McpRunValues, error) {
	return a.app.RunValues(ctx, a.client, a.repository, keys)
}

func (a appAsker) ConfirmUnsandboxed(ctx context.Context, jobs []string) error {
	return a.app.ConfirmUnsandboxed(ctx, a.client, a.repository, jobs)
}
```

`givenValues(values map[string]*string, kind string) (map[string]string, error)` refuses a null value ("The secret X has no value."), a name `mcpbridge` refuses for a set, and two names that differ only in case ("X is given more than once (names are not case-sensitive)."); it returns the names upper-cased. `sortedNames` joins a map's keys sorted with spaces.

The argument struct gains `Secrets, Variables map[string]*string` with tags `secrets`, `variables`. The answer struct takes `Workspace: w.name`, `ExecutionID`, `Environment`, `Passed`, `Empty` from `started` (never nil slices) and gains ``Unused []string `json:"values_unused,omitempty"` ``. The rest of the function (reading the plan back for `Scenario`, `Workflows`, `HostJobs`, `Notes`) stays.

`workspace` gains `installedAct bool`, set in `open` from `opened.GetUseInstalledAct()`.

- [ ] **Step 4: The schema**

In `catalog.go`, in `StartLocalRun`'s schema after `macos_without_sandbox`:

```go
			`,"secrets":`+givenSchema("Secrets for this run only, by name. They win over saved values and are never stored")+
			`,"variables":`+givenSchema("Variables for this run only, by name. They win over saved values and are never stored")
```

where `givenSchema(description string) string` is `valuesSchema` with a `"description"` added (build it by trimming the closing brace of `valuesSchema`). In the description replace "with the values saved for the workspace" by "with the values saved for the workspace and those given for this run (secrets, variables)". In `Instructions` replace the last sentence by: "Runnir asks the user before saving values and before running macOS jobs without the sandbox, so those calls wait for an answer."

- [ ] **Step 5: The broker**

In `broker.go` replace `Start` with:

```go
// RunValues asks the app for the saved values of keys.
func (b *Broker) RunValues(ctx context.Context, client, repository string, keys []*corev1.McpValueKey) (*corev1.McpRunValues, error) {
	answer, err := b.ask(ctx, &corev1.McpRequest{Client: client, Tool: corev1.McpTool_MCP_TOOL_READ_RUN_VALUES, Repository: repository, Action: true, Keys: keys})
	if err != nil {
		return nil, err
	}
	return answered(answer.GetRunValues(), answer, "Runnir gave no values.")
}

// ConfirmUnsandboxed asks the user, in the workspace's window, before
// macOS jobs run without the macOS sandbox.
func (b *Broker) ConfirmUnsandboxed(ctx context.Context, client, repository string, jobs []string) error {
	answer, err := b.ask(ctx, &corev1.McpRequest{Client: client, Tool: corev1.McpTool_MCP_TOOL_CONFIRM_UNSANDBOXED, Repository: repository, Action: true, Jobs: jobs})
	if err != nil {
		return err
	}
	_, err = answered(answer.GetDone(), answer, "Not run.")
	return err
}

// RunStarted tells the app to show a local run the Core started.
func (b *Broker) RunStarted(ctx context.Context, client, repository, executionID string) error {
	answer, err := b.ask(ctx, &corev1.McpRequest{Client: client, Tool: corev1.McpTool_MCP_TOOL_SHOW_LOCAL_RUN, Repository: repository, Action: true, ExecutionId: executionID})
	if err != nil {
		return err
	}
	_, err = answered(answer.GetDone(), answer, "Runnir did not show the run.")
	return err
}
```

Move the broker's `Start` tests to these three (a subscriber that answers `RunValues`, `Done`, and a refusal). Keep `ErrTimeout` for the question: its sentence "Runnir did not answer within 5 minutes." reaches the client as it is.

- [ ] **Step 6: The headless app and the service**

In `headless/app.go` replace `Start` by:

```go
// RunValues: nothing is saved without the app until the Keychain helper
// (part 3); values come with the command (--secret-file and the like).
func (a *App) RunValues(context.Context, string, string, []*corev1.McpValueKey) (*corev1.McpRunValues, error) {
	return &corev1.McpRunValues{}, nil
}

func (a *App) ConfirmUnsandboxed(context.Context, string, string, []string) error {
	return mcpbridge.Refusal(noUnsandboxed)
}

func (a *App) RunStarted(context.Context, string, string, string) error { return nil }
```

with `noUnsandboxed = "Running macOS jobs without the sandbox needs a yes that this command cannot ask for yet."` (Task 8 replaces the sentence with the terminal's question). Replace `noLocalRuns` usages; change `noValues` to: `"Saved values without the Runnir app come in a later version of this command. Pass values for one run with --secret-file, --var-file, --secret or --var."`. Update `app_test.go` and the `main_test.go` assertion that reads the old sentence.

In `server/mcp.go` add to `mcpCore`:

```go
func (c mcpCore) GoingLocalRun(repositoryID string) (string, bool) { return c.goingLocalRun(repositoryID) }
```

- [ ] **Step 7: Run everything in the Core**

Run from `core/`: `go build ./... && go test ./... && go vet ./... && GOOS=windows go vet ./...`
Expected: PASS. The app still builds (the old proto messages exist) but its handler no longer gets `START_LOCAL_RUN`; Task 6 follows in the same pull request before anything is launched.

- [ ] **Step 8: Commit**

```bash
git add core
git commit -S -m "Core: runnir_start_local_run plans and starts in the Core; the app answers values, the sandbox question and shows the run"
```

---

### Task 6: The App Answers The Three Questions

**Files:**
- Modify: `apps/macos/Runnir/IPC/CoreMcpModels.swift`, `GRPCCoreService.swift`, `CoreHub.swift`
- Modify: `apps/macos/Runnir/Features/Desktop/McpRequests.swift`, `McpLocalRuns.swift`
- Modify: `apps/macos/Runnir/App/Desktop/DesktopCoordinator.swift` (only if `McpDesktop` changes)
- Test: `apps/macos/RunnirTests/McpLocalRunTests.swift`, `McpRequestTests.swift`, `LocalRunTests.swift`

**Interfaces:**
- Consumes: the generated Swift of Task 1.
- Produces: `CoreMcpTool.readRunValues`, `.confirmUnsandboxed`, `.showLocalRun`; `CoreMcpRequest.keys: [LocalRunValueKey]`, `.jobs: [String]`, `.executionID: String`; `CoreMcpAnswer.runValues(CoreMcpRunValues)`, `.done`; `CoreMcpOpenedWorkspace.useInstalledAct`; `CoreHub.adoptLocalRun(workspaceID:executionID:) async -> Bool`.

- [ ] **Step 1: Write the failing tests**

Rewrite `McpLocalRunTests.swift` around the three requests (keep its `rig`, `FakeMcpDesktop` and `waitForRunPrompt`). The selection tests (`workflowsAndJobsAreChosenByName`, `aMacOSJobRunsOnlyWhenNamed`) and the tests of the start's refusals are deleted: Go holds them now (Task 3). New tests:

```swift
@Test func savedValuesOfTheKeysAskedAreAnswered() async throws {
    let store = InMemoryLocalRunValueStore()
    try await store.save(workspaceID: Self.workspace.id, key: LocalRunValueKey(kind: .secret, name: "API_KEY"), value: "repo")
    try await store.save(workspaceID: Self.workspace.id, key: LocalRunValueKey(kind: .secret, name: "API_KEY", environment: "production"), value: "prod")
    let (desktop, _) = rig(Self.plan(), store: store)
    let asked = [LocalRunValueKey(kind: .secret, name: "API_KEY", environment: "production"),
                 LocalRunValueKey(kind: .secret, name: "API_KEY"), LocalRunValueKey(kind: .variable, name: "REGION")]
    let answer = await McpRequestHandler(desktop: desktop).answer(
        CoreMcpRequest(id: "r1", client: "claude-code", tool: .readRunValues, repository: Self.workspace.path, action: true, keys: asked))
    guard case .runValues(let values) = answer else {
        Issue.record("\(answer)")
        return
    }
    #expect(values.values == [asked[0]: "prod", asked[1]: "repo"])
    #expect(values.refused.isEmpty)
}
```

and, in the same style:

| Test | Expect |
| --- | --- |
| `aValueKeychainRefusesIsNamed` | a store whose `value(…)` throws for one key: that key is in `refused`, not in `values` |
| `valuesAreNotReadWhileActionsAreOff` | `desktop.mcpActionsAllowed = false`: `.refusal(McpRequestHandler.actionsOff)` for all three tools |
| `withoutTheSandboxTheUserDecides` | `.confirmUnsandboxed` with `jobs: ["CI › mac"]`: `desktop.mcpRunPrompt` shows those jobs and the client's display name; `prompt.run()` answers `.done`; `prompt.cancel()` answers `.refusal("Cancelled in Runnir; nothing ran.")` |
| `aSecondSandboxQuestionWaitsItsTurn` | while one prompt shows, a second request is refused with "Runnir is already asking about another run; answer that first, then try again." |
| `aWithdrawnSandboxQuestionComesDown` | `handler.withdraw(id)` while the prompt shows: the answer is `.refusal(McpUnsandboxedPrompt.gone)` and `desktop.mcpRunPrompt == nil` |
| `aRunTheCoreStartedIsShown` | `.showLocalRun` with `executionID: "exec_1"`, the fake service answering that run's output: `.done`, `hub.session(for:)?.localRun?.executionID == "exec_1"`, its `startedBy == "claude-code"`, and `desktop.shownLocalRunWindows == [windowID]` |
| `aRunTheCoreForgotIsNotShown` | the fake service throws `.notFound`: `.refusal("Runnir Core holds no local run exec_1.")` |

In `McpRequestTests.swift` replace the request built with `start: CoreMcpLocalRunStart()` by one of the new tools. In `LocalRunTests.swift` the test of the hub's own "still going" refusal now expects the Core's sentence, passed on from a `failedPrecondition` of the fake service.

- [ ] **Step 2: Run them**

Run: `xcodebuild … -derivedDataPath build/cli2 test -only-testing:RunnirTests/McpLocalRunTests`
Expected: FAIL to build.

- [ ] **Step 3: Models and mapping**

`CoreMcpModels.swift`: the three tool cases; in `CoreMcpRequest` the fields `keys`, `jobs`, `executionID` with defaults `[]`, `[]`, `""`; `struct CoreMcpRunValues: Equatable, Sendable { var values: [LocalRunValueKey: String]; var refused: Set<LocalRunValueKey> }`; answers `.runValues` and `.done`; `useInstalledAct` on `CoreMcpOpenedWorkspace` (default `false`). `GRPCCoreService.swift`: map them where `.startLocalRun` and `.started` are mapped today (`McpValueKey` ⇄ `LocalRunValueKey`: `secret` ⇄ `kind`, empty `environment` ⇄ `nil`). The old `start` field and `.started` stay until Task 7.

- [ ] **Step 4: The handler**

In `McpRequestHandler.answer`:

- the actions check covers the three tools: `request.action || request.tool == .setValues` already does, because the Core sends them with `action`;
- `front` is `request.tool == .setValues || request.tool == .confirmUnsandboxed`;
- `.openWorkspace` answers `useInstalledAct: LocalRunSettings.useInstalledAct`;
- in place of `case .startLocalRun:`

```swift
        case .readRunValues:
            var values: [LocalRunValueKey: String] = [:]
            var refused: Set<LocalRunValueKey> = []
            let saved: Set<LocalRunValueKey>
            do { saved = try await desktop.localRunValues.keys(workspaceID: workspace.id) } catch {
                return .refusal("Keychain did not list the saved values.")
            }
            for key in request.keys where saved.contains(key) {
                if let value = try? await desktop.localRunValues.value(workspaceID: workspace.id, key: key) {
                    values[key] = value
                } else {
                    refused.insert(key)
                }
            }
            return .runValues(CoreMcpRunValues(values: values, refused: refused))
        case .confirmUnsandboxed:
            let prompt = McpUnsandboxedPrompt(requestID: request.id, client: request.client, workspace: workspace,
                                              windowID: context.windowID, jobs: request.jobs)
            // Checked and shown with no wait between, so two calls never
            // take the same place.
            guard desktop.mcpRunPrompt == nil else {
                return .refusal("Runnir is already asking about another run; answer that first, then try again.")
            }
            guard !withdrawn.contains(request.id) else { return .refusal(McpUnsandboxedPrompt.gone) }
            desktop.mcpRunPrompt = prompt
            let expiry = Task { [lifetime = lifetime(of: request)] in
                try? await Task.sleep(for: lifetime)
                if !Task.isCancelled { prompt.expire() }
            }
            let confirmed = await prompt.decision()
            expiry.cancel()
            if desktop.mcpRunPrompt === prompt { desktop.mcpRunPrompt = nil }
            return confirmed ? .done : .refusal(prompt.outcome ?? "Not run.")
        case .showLocalRun:
            guard let hub = desktop.mcpHub else { return .refusal("Runnir Core is not running.") }
            guard await hub.adoptLocalRun(workspaceID: workspace.id, executionID: request.executionID) else {
                return .refusal("Runnir Core holds no local run \(request.executionID).")
            }
            desktop.mcpShowLocalRun(windowID: context.windowID)
            return .done
```

`McpLocalRuns.swift`: delete `McpLocalRunStarter`; `McpUnsandboxedPrompt` stays and gets `static let gone = "The call stopped waiting before the run could start; nothing ran."` (its `withdraw()` uses it). Fix the file's header comment to say what is left in it. Remove `claim` plumbing only where nothing else uses it (`McpValuesPrompt` still claims).

- [ ] **Step 5: The hub adopts the run**

In `CoreHub.swift`, beside `startLocalRun`:

```swift
    /// Makes a run the Core started (an MCP client's) the workspace's
    /// local run, as after Run Locally; false when the Core no longer
    /// holds it or the workspace is closed.
    func adoptLocalRun(workspaceID: UUID, executionID: String) async -> Bool {
        guard let session = sessions[workspaceID],
              let output = try? await localRunOutput(executionID: executionID, after: .max) else { return false }
        guard session.localRun?.executionID != executionID else { return true }
        let model = LocalRunModel(executionID: executionID, workspaceID: workspaceID, plan: output.plan, startedBy: output.startedBy)
        let name = (session.path as NSString).lastPathComponent
        model.onFinish = { [weak self] run in self?.onLocalRunFinished?(run, name) }
        session.localRun?.stopFollowing()
        session.localRun = model
        model.follow(hub: self)
        return true
    }
```

In `startLocalRun` remove the guard "A local run of this workspace is still going…": the Core refuses now (Task 2), and its `failedPrecondition` message already goes through `Self.sentence`.

- [ ] **Step 6: Build and run the unit tests**

Run: the `build` and `test -only-testing:RunnirTests` commands of Global Constraints.
Expected: PASS, `DropdownTests` included.

- [ ] **Step 7: Commit**

```bash
git add apps/macos
git commit -S -m "App: answers the Core's questions for a local run it starts; the MCP starter in Swift is gone"
```

---

### Task 7: Contracts, The Old Start Removed

**Files:**
- Modify: `contracts/grpc/runnir/core/v1/runnir_core.proto`; regenerate
- Modify: what still names the removed messages in `apps/macos` and `core`

- [ ] **Step 1: Remove from the proto**

`MCP_TOOL_START_LOCAL_RUN = 5;` (leave a comment-free gap: no `reserved`, nothing was released), `McpRequest.start = 9`, `message McpLocalRunStart`, `message McpLocalRunWorkflow`, `message McpLocalRunStarted`, `AnswerMcpRequestRequest.started = 7`. Renumber nothing else.

- [ ] **Step 2: Regenerate, then remove what no longer compiles**

`CoreMcpLocalRunStart`, `CoreMcpLocalRunStarted`, `.startLocalRun`, `.started` and their mapping in `GRPCCoreService.swift`; `grep -rn "McpLocalRunStart\|StartLocalRun\b" apps/macos core --include=*.swift --include=*.go | grep -v Generated | grep -v "/gen/"` must list only the tool's name constant `mcptools.StartLocalRun`.

- [ ] **Step 3: Build and test both runtimes**

Run: from `core/` `go build ./... && go test ./... && go vet ./...`; from the root the `build` and `test` commands.
Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add contracts core apps/macos
git commit -S -m "Contracts: the start request to the app is removed"
```

---

### Task 8: `runnir local`

**Files:**
- Modify: `core/internal/cli/commands.go`, `commands_test.go`, `run.go`, `run_test.go`, `connect.go`
- Create: `core/internal/cli/local.go`, `core/internal/cli/local_test.go`
- Modify: `core/internal/headless/app.go`, `app_test.go`
- Modify: `core/cmd/runnir/main.go`, `main_test.go`

**Interfaces:**
- Consumes: `values.Sources`, the start tool's arguments of Task 5.
- Produces:

```go
// in commands.go
type Command struct {
	Words      []string
	Tool       string
	Positional []string
	Rename     map[string]string
	// Own are flags of the command line that are not arguments of the
	// tool: the name, and whether it takes a value.
	Own     map[string]bool
	Summary string
}

// Parsed is a command line read against its tool's schema.
type Parsed struct {
	Arguments map[string]any
	// Own flags given, in order; a flag without a value gives "".
	Own map[string][]string
}

func (c Command) Parse(args []string, repository string) (Parsed, error)

// in headless
type Options struct {
	Folder string
	// UseInstalledAct: no bundled act lies next to the command.
	UseInstalledAct bool
	// Unsandboxed answers the question before macOS jobs run without the
	// sandbox; nil refuses with NoUnsandboxed.
	Unsandboxed   func(ctx context.Context, jobs []string) error
	NoUnsandboxed string
}
func New(core Core, options Options) *App

// in connect.go
type Settings struct { … ; Yes bool; Terminal *Terminal; Interrupt <-chan struct{} }
type Terminal struct { In io.Reader; Out io.Writer } // nil: no terminal
```

- [ ] **Step 1: Write the failing tests of the commands**

In `commands_test.go`:

```go
func TestLocalStartReadsItsOwnFlags(t *testing.T) {
	command, rest, ok := Find([]string{"local", "start", "pull_request", "--target", "main", "--workflow", "ci.yml:build,test", "--workflow", "Release",
		"--secret-file", ".secrets", "--var", "REGION=eu", "--detach", "--allow-missing-values"})
	if !ok || command.Tool != mcptools.StartLocalRun {
		t.Fatal("local start is not a command")
	}
	parsed, err := command.Parse(rest, "/repo")
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Arguments["scenario"] != "pull_request" || parsed.Arguments["target"] != "main" || parsed.Arguments["allow_missing_values"] != true {
		t.Fatalf("%v", parsed.Arguments)
	}
	if got := parsed.Own["workflow"]; len(got) != 2 || got[0] != "ci.yml:build,test" || got[1] != "Release" {
		t.Fatalf("%v", parsed.Own)
	}
	if _, detach := parsed.Own["detach"]; !detach || parsed.Own["secret-file"][0] != ".secrets" || parsed.Own["var"][0] != "REGION=eu" {
		t.Fatalf("%v", parsed.Own)
	}
	// The tool's own way to pass values is not a flag: a secret on a
	// command line lands in the shell's history.
	if _, err := command.Parse([]string{"--secrets", "A=b"}, "/repo"); err == nil {
		t.Fatal("--secrets is a flag")
	}
}
```

Extend the existing test that keeps commands equal to the catalog: every tool has a command now except `runnir_list_value_sets` and `runnir_set_values` (part 3; the test names these two as the only exceptions), every own flag is in `ownFlags` (below) and none shadows a schema property of its tool.

- [ ] **Step 2: Implement the table and `Parse`**

Add to `Commands`, in sorted place:

```go
	{Words: []string{"local", "get"}, Tool: mcptools.GetLocalRun, Positional: []string{"execution_id"}, Summary: "A local run: its jobs and output"},
	{Words: []string{"local", "list"}, Tool: mcptools.ListLocalRuns, Summary: "The workspace's local runs, newest first"},
	{Words: []string{"local", "start"}, Tool: mcptools.StartLocalRun, Positional: []string{"scenario"}, Own: localStartFlags,
		Summary: "Run a scenario's workflows here with act and follow them"},
	{Words: []string{"local", "stop"}, Tool: mcptools.StopLocalRun, Positional: []string{"execution_id"}, Summary: "Stop a local run"},
```

```go
// localStartFlags are `runnir local start`'s own flags.
var localStartFlags = map[string]bool{
	"workflow": true, "secret-file": true, "var-file": true, "secret": true, "var": true, "detach": false,
}

// hidden are arguments of a tool its command does not take as flags.
var hidden = map[string][]string{mcptools.StartLocalRun: {"workflows", "secrets", "variables"}}
```

`Parse` is today's `Arguments` body with two changes: a flag found in `c.Own` is appended to `Parsed.Own[flag]` (with its value when `c.Own[flag]`, else `""`; `--detach=false` is a usage error: "--detach takes no value.") before the schema lookup, and a property listed in `hidden[c.Tool]` is refused like an unknown flag. `Arguments` becomes `Parse` plus `json.Marshal(parsed.Arguments)` and refuses nothing else.

- [ ] **Step 3: Run the command tests**

Run: `go test ./internal/cli -run 'Command|LocalStartReads|Catalog'`
Expected: PASS.

- [ ] **Step 4: Write the failing tests of `local start`**

`local_test.go`, with a `fakeBridge` that records every `CallTool` and answers from a function. Tests:

| Test | Given | Expect |
| --- | --- | --- |
| `TestLocalStartSendsWorkflowsAndValues` | `local start --workflow ci.yml:build,test --workflow Release --secret-file s --var REGION=eu --secret TOKEN --detach`, file `s` holds `API_KEY=one`, env `TOKEN=t` | one call of `runnir_start_local_run` whose arguments have `workflows: [{workflow: "ci.yml", jobs: ["build","test"]}, {workflow: "Release"}]`, `secrets: {API_KEY: "one", TOKEN: "t"}`, `variables: {REGION: "eu"}`; exit 0; no `runnir_get_local_run` call |
| `TestLocalStartFollowsToTheEnd` | the start answers `execution_id: "exec_1"`; `runnir_get_local_run` answers two lines, then `finished: true, state: "succeeded"` | calls carry `wait: "output"`, `lines: 2000` and the `next_after` of the answer before; stdout is the start's sentence, the lines as `[test] text`, then `Local run exec_1: succeeded.`; exit 0 |
| `TestAFailedRunExitsOne` | final `state: "failed"`, `message: "Job test failed."` | `Local run exec_1: failed. Job test failed.` and exit 1 |
| `TestMoreLinesAreAskedAtOnce` | an answer with `more: true` | the next call follows without the bridge being asked to wait (`wait: "none"` for that call) |
| `TestJSONPrintsOneObject` | `--json` | nothing but the last `runnir_get_local_run` structured JSON on stdout |
| `TestCtrlCStopsTheRun` | `Settings.Interrupt` fires after the first poll | one `runnir_stop_local_run` call, polling goes on until `finished`, stderr has `Stopping exec_1; its containers are removed. Ctrl-C again leaves at once.`; a second interrupt returns 130 |
| `TestAValueProblemIsAUsageError` | `--var REGION` | exit 2, stderr `--var takes NAME=VALUE.`, no bridge call |
| `TestWorkflowFlagNeedsAName` | `--workflow :build` | exit 2, `--workflow takes NAME or NAME:JOB,JOB.` |

- [ ] **Step 5: Implement `local.go`**

```go
package cli

// startArguments turns `local start`'s own flags into the tool's
// arguments. An error is a usage error.
func startArguments(parsed Parsed, env func(string) string, readFile func(string) ([]byte, error)) (map[string]any, error) {
	out := parsed.Arguments
	var workflows []any
	for _, text := range parsed.Own["workflow"] {
		name, jobs, _ := strings.Cut(text, ":")
		if strings.TrimSpace(name) == "" {
			return nil, UsageError("--workflow takes NAME or NAME:JOB,JOB.")
		}
		entry := map[string]any{"workflow": name}
		if jobs != "" {
			entry["jobs"] = strings.Split(jobs, ",")
		}
		workflows = append(workflows, entry)
	}
	if workflows != nil {
		out["workflows"] = workflows
	}
	sources := values.Sources{SecretFiles: parsed.Own["secret-file"], VarFiles: parsed.Own["var-file"],
		SecretNames: parsed.Own["secret"], Vars: parsed.Own["var"]}
	secrets, variables, err := sources.Given(env, readFile)
	var problem values.Problem
	if errors.As(err, &problem) {
		return nil, UsageError(problem)
	}
	if err != nil {
		return nil, err
	}
	if len(secrets) > 0 {
		out["secrets"] = secrets
	}
	if len(variables) > 0 {
		out["variables"] = variables
	}
	return out, nil
}
```

and `follow(ctx context.Context, bridge mcp.Bridge, repository, executionID string, asJSON bool, out, diagnostics io.Writer, interrupt <-chan struct{}) int`: a loop of `runnir_get_local_run` calls with `{"repository", "execution_id", "after_sequence": next, "wait": "output", "wait_seconds": 60, "lines": 2000}`; it decodes `structured_json` into `struct{ State string; Finished bool; Message string; Lines []struct{ Job, Text string }; NextAfter uint64 \`json:"next_after"\`; More bool }`; prints each line as `[job] text` (text alone when the job is empty) unless `asJSON`; sets `wait` to `"none"` for the call after an answer with `more`; ends when `finished` and not `more`. A tool error ends it with the text on diagnostics and 1. Each call runs in a goroutine so `interrupt` is seen while a call waits: on the first interrupt it calls `runnir_stop_local_run` once and writes the sentence of the table; on the second it returns 130. At the end: `Local run <id>: <state>.` plus the message when there is one; 0 only for `succeeded`.

In `run.go`: after `Find`, `command.Parse`; for `mcptools.StartLocalRun` pass the result through `startArguments` (with `settings.Env` or `os.Getenv`, `os.ReadFile`); after a start that succeeded and without `detach` in `Parsed.Own`, read `execution_id` from the answer's structured JSON and `return follow(…)`. `globals` takes `--yes` too (`settings.Yes = true`); `Usage()` gains the line for it: `--yes answers yes to what the command would ask`.

- [ ] **Step 6: Run the tests**

Run: `go test ./internal/cli`
Expected: PASS.

- [ ] **Step 7: The terminal's question**

`headless.New(core, Options)` replaces `New(core, folder)`; `Open` answers `UseInstalledAct: a.options.UseInstalledAct`; `ConfirmUnsandboxed` calls `a.options.Unsandboxed` or refuses with `a.options.NoUnsandboxed`.

In `connect.go`, where the headless app is built:

```go
// unsandboxed is the standalone command's answer before macOS jobs run
// without the sandbox: --yes, else a question in the terminal.
func unsandboxed(settings Settings) (func(context.Context, []string) error, string) {
	if settings.Yes {
		return func(context.Context, []string) error { return nil }, ""
	}
	terminal := settings.Terminal
	if terminal == nil {
		return nil, "Running macOS jobs without the sandbox needs a yes: run the command in a terminal, or pass --yes."
	}
	return func(_ context.Context, jobs []string) error {
		fmt.Fprintf(terminal.Out, "Run %s on this Mac without the macOS sandbox? Their steps reach everything you can. [y/N] ", strings.Join(jobs, ", "))
		line, _ := bufio.NewReader(terminal.In).ReadString('\n')
		if answer := strings.ToLower(strings.TrimSpace(line)); answer == "y" || answer == "yes" {
			return nil
		}
		return mcpbridge.Refusal("Not confirmed; nothing ran.")
	}, ""
}
```

`UseInstalledAct: settings.BundledAct == ""`. Tests in `connect_test.go`: `--yes` confirms; without a terminal the refusal is the sentence above; with a terminal `y\n` confirms and `\n` refuses, and the question names the jobs.

In `main.go`: `userCommand` sets `Terminal` to `{os.Stdin, os.Stderr}` when both `os.Stdin.Stat()` and `os.Stderr.Stat()` report `os.ModeCharDevice`, and `Interrupt` to a channel fed by `signal.Notify(…, os.Interrupt)`. `serveMcp` takes `--allow-unsandboxed-macos`: it sets `Yes` for the standalone server's headless app; without it the refusal is `"Running macOS jobs without the sandbox is off for this MCP server. Start it with runnir mcp --allow-unsandboxed-macos, or use the Runnir app, which asks in its window."` (give `Settings` a field `NoUnsandboxed string` that `unsandboxed` returns when set). Tests in `main_test.go`: the standalone MCP server refuses `macos_without_sandbox` with that sentence; the old "Local runs without the Runnir app…" assertion becomes a `runnir_start_local_run` call that reaches the planner (in a folder with one workflow it is refused by a blocker or by "Nothing in this scenario can run here", never by the old sentence).

- [ ] **Step 8: Run everything in the Core**

Run from `core/`: `go build ./... && go test ./... && go vet ./... && GOOS=windows go vet ./...`
Expected: PASS.

- [ ] **Step 9: Commit**

```bash
git add core
git commit -S -m "Core: runnir local start, get, list and stop; values from files and the environment; the terminal confirms"
```

---

### Task 9: A Detached Run Without The App

**Files:**
- Create: `core/internal/server/headless.go`, `core/internal/server/headless_test.go` (`//go:build !windows`)
- Modify: `core/internal/server/mcp.go`, `standalone.go`
- Create: `core/internal/cli/background.go`, `background_test.go` (`//go:build !windows`), `detach_unix.go` (`//go:build !windows`), `detach_windows.go`
- Modify: `core/internal/cli/connect.go`, `run.go`, `core/internal/headless/app.go`, `core/cmd/runnir/main.go`

**Interfaces:**
- Produces:

```go
// server
const CLISocketName = "cli.sock"
// ServeHeadless runs a standalone Core that answers the local run tools
// on DataDir/cli.sock until ctx ends, its last run has been over for
// linger, or no run started within idle.
func ServeHeadless(ctx context.Context, options Options, app func(*Standalone) mcptools.App, idle, linger time.Duration, log io.Writer) error
func (s *Standalone) LocalRunGoing() bool

// cli
type Settings struct { … ; Spawn func(dataDir string) error } // nil: the real one
func backgroundListens(dataDir string) bool
func startBackground(ctx context.Context, settings Settings) error
```

- [ ] **Step 1: The bridge on a named socket**

In `mcp.go` give `startMcp` a socket name: `startBridge(dataDir, name string, tools *mcptools.Tools, log io.Writer) (stop func(), ok bool)`; `startMcp` calls it with `McpSocketName` and drops `ok`. The lock file is `<socket>.lock` as today, so the app's Core and the background Core never fight over one socket.

- [ ] **Step 2: Write the failing test of the background Core's life**

```go
func TestServeHeadlessEndsWhenIdle(t *testing.T) {
	dataDir, err := os.MkdirTemp("", "rn")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dataDir)
	if len(filepath.Join(dataDir, CLISocketName)) > MaxSocketPathBytes {
		t.Skip("the temporary folder's path is too long for a socket")
	}
	done := make(chan error, 1)
	go func() {
		done <- ServeHeadless(context.Background(), Options{DataDir: dataDir}, func(*Standalone) mcptools.App { return nil }, 200*time.Millisecond, time.Second, io.Discard)
	}()
	waitForSocket(t, filepath.Join(dataDir, CLISocketName))
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a Core without a run did not exit")
	}
	if _, err := os.Stat(filepath.Join(dataDir, CLISocketName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the socket was left behind")
	}
}
```

and `TestASecondHeadlessCoreIsRefused` (while one serves, a second `ServeHeadless` returns `ErrAlreadyRunning` at once).

- [ ] **Step 3: Implement `headless.go`**

```go
package server

// CLISocketName is the socket the `runnir local` commands reach a
// background Core on, in the data folder.
const CLISocketName = "cli.sock"

// LocalRunGoing reports a local run that is queued or running.
func (s *Standalone) LocalRunGoing() bool {
	return s.parts.executions.Running()+s.parts.executions.Queued() > 0
}

func ServeHeadless(ctx context.Context, options Options, app func(*Standalone) mcptools.App, idle, linger time.Duration, log io.Writer) error {
	core, err := NewStandalone(options)
	if err != nil {
		return err
	}
	defer core.Close()
	stop, ok := startBridge(options.DataDir, CLISocketName, core.Tools(app(core), log), log)
	if !ok {
		return ErrAlreadyRunning
	}
	defer stop()
	tick := time.NewTicker(min(idle, linger, time.Second) / 2)
	defer tick.Stop()
	deadline := time.Now().Add(idle)
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-tick.C:
			switch {
			case core.LocalRunGoing():
				deadline = now.Add(linger)
			case now.After(deadline):
				// idle since the start, or linger since the last run
				return nil
			}
		}
	}
}
```

A call that arrives while the Core lingers does not extend its life; a `local get --wait end` in flight is answered because `core.Close` waits for the bridge's `stop`, which ends calls. Check in the test of Step 2's sibling `TestACallInFlightIsAnsweredBeforeTheCoreExits` that `server.Stop()` in `startBridge` does not cut a call short: if it does, use `GracefulStop` with the 5-second fallback the main server uses.

- [ ] **Step 3a: `serve --headless`**

In `main.go`'s `serve`: a flag `--headless`; with it, `--socket` is not required and the function returns `finishServe(server.ServeHeadless(ctx, server.Options{BundledAct: bundledAct(), DataDir: dataDir, ActCache: actCache(*cacheDir)}, app, time.Minute, 10*time.Minute, diagnostics), diagnostics)` where `app` builds `headless.New(core, headless.Options{UseInstalledAct: bundledAct() == "", NoUnsandboxed: "macOS jobs without the sandbox cannot start detached without the Runnir app. Run the command without --detach."})` and `dataDir` defaults as `mcpDataDir` does. `headless.App` with an empty `Folder` opens any working tree an absolute `repository` names (`WorkingTree(repository)`), answers no workspaces, and refuses a name: "Give the repository's folder." Add those three cases to `app_test.go`.

- [ ] **Step 4: Write the failing tests of the choice of Core**

`background_test.go`:

| Test | Given | Expect |
| --- | --- | --- |
| `TestLocalCommandsReachTheBackgroundCore` | a fake bridge server on `cli.sock`, no `mcp.sock` | `Connect` for `runnir_get_local_run` dials it (`Connection.Background`); for `runnir_list_runs` it builds a Core in process |
| `TestTheAppComesFirst` | both sockets answer | the app's bridge, for every tool |
| `TestDetachStartsTheBackgroundCore` | no socket; `Settings.Spawn` starts the fake server in a goroutine | `local start --detach` calls `Spawn` once, then sends the start to `cli.sock`; exit 0 |
| `TestDetachSaysWhenTheCoreDoesNotComeUp` | `Spawn` does nothing | exit 1, stderr `runnir: the background Core did not start; its log is <data-dir>/cli-core.log` |
| `TestAttachedStartStaysInProcess` | no socket, no `--detach` | `Spawn` is never called |

- [ ] **Step 5: Implement**

`Settings` gains `Tool string` (set by `Run` from the command) and `Detach bool`. In `Connect`, after the app's socket and before the in-process Core:

```go
	if localTools[settings.Tool] {
		if settings.Detach && !backgroundListens(settings.DataDir) {
			if err := startBackground(ctx, settings); err != nil {
				return nil, err
			}
		}
		if backgroundListens(settings.DataDir) {
			return &Connection{Bridge: mcp.DialBridge(filepath.Join(settings.DataDir, server.CLISocketName)), Standalone: true, Background: true, Close: func() {}}, nil
		}
	}
```

with `localTools` the four local run tools. `background.go`:

```go
// startBackground starts `runnir serve --headless` as a process of its
// own, which outlives this command, and waits for its socket.
func startBackground(ctx context.Context, settings Settings) error {
	spawn := settings.Spawn
	if spawn == nil {
		spawn = spawnServe
	}
	if err := spawn(settings.DataDir); err != nil {
		return fmt.Errorf("the background Core could not start: %w", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if backgroundListens(settings.DataDir) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return fmt.Errorf("the background Core did not start; its log is %s", filepath.Join(settings.DataDir, "cli-core.log"))
}

func spawnServe(dataDir string) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(dataDir, "cli-core.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(executable, "serve", "--headless", "--data-dir", dataDir)
	cmd.Stdout, cmd.Stderr = log, log
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
```

`detach_unix.go`: `func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }`. `detach_windows.go`: `cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000008 | 0x00000200}` (`DETACHED_PROCESS`, `CREATE_NEW_PROCESS_GROUP`). The log holds only the tools' lines, which never hold a value.

`Run` prints the error of `connect` as today ("runnir: the Core could not start: …"); make the test of the table expect the sentence that results, or have `startBackground`'s error printed as `runnir: <error>` when it is the background's (a typed error `backgroundError`).

In `follow`'s caller: a run started through the background Core is followed like any other (the calls go to `cli.sock`).

- [ ] **Step 6: Run everything in the Core**

Run from `core/`: `go build ./... && go test ./... && go vet ./... && GOOS=windows go vet ./... && GOOS=linux go vet ./...`
Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add core
git commit -S -m "Core: a detached local run without the app lives in a background Core on cli.sock"
```

---

### Task 10: `doctor` And The Documents

**Files:**
- Modify: `core/internal/cli/doctor.go`, `run_test.go` (doctor's tests), `core/internal/server/standalone.go`
- Modify: `docs/superpowers/specs/2026-12-08-standalone-cli-design.md`, `docs/decisions/0009-standalone-cli.md`, `docs/architecture/mcp.md`, `docs/architecture/grpc-api.md`, `docs/product/implementation-status.md`

- [ ] **Step 1: `doctor` says what local runs need**

`func (s *Standalone) ToolReadiness(ctx context.Context) *corev1.ToolReadiness` (calls the service's `GetToolReadiness` with `Refresh: true`). Standalone `doctor` adds three lines, tested with a fake readiness:

```
act: bundled 0.2.84 (/opt/homebrew/Cellar/…/act)        | act: installed 0.2.84 (/usr/local/bin/act) | act: not found
Container engine: Docker Desktop, running                | Container engine: not running (<detail>)
Background Core: running (a detached local run)          | Background Core: none
```

Through the app `doctor` keeps its lines and adds none: the app's Tools settings show the same.

- [ ] **Step 2: The documents**

- Spec: status line "parts 1 and 2 of four built"; the table of "Decisions This Plan Adds To The Spec" above goes into its Decisions (reworded as decisions, not as changes); in Code, `localstart` and `values` as built, and the sentence about the contract call that starts a run from the review's choices is replaced by the three questions; Order item 2 says what part 2 delivered and that Enterprise servers moved to part 3.
- ADR 0009: a section "Local Runs" (the start lives in `localstart`; the app answers three questions; one run per workspace is the Core's rule; the background Core, its socket, its life and that it holds no token; values given for one run), and the "Not yet verified" list updated.
- `mcp.md`: the start tool's new arguments and answer field; "Without The App" gains local runs, `--allow-unsandboxed-macos` and what is still refused (saved values).
- `grpc-api.md`: the `McpTool` values and `McpRequest` fields of Task 1, `McpOpenedWorkspace.use_installed_act`, `ConfirmLocalRun`'s new refusal.
- `implementation-status.md`: the CLI line says `runnir local` is built, with what was tried by hand in Task 11 and what was not (Linux and Windows runtime, macOS jobs on the host from the CLI).

Use the words of AGENTS.md: nothing is called complete that Task 11 did not try.

- [ ] **Step 3: Run the Core's tests and commit**

```bash
git add core docs
git commit -S -m "Core, Docs: doctor names act and the engine; the spec, ADR 0009 and the MCP pages follow part 2"
```

---

### Task 11: By Hand, Then The Pull Request

- [ ] **Step 1: The whole suite**

Run from `core/`: `go test ./... && go vet ./... && go build ./... && CGO_ENABLED=0 GOOS=linux go build ./... && CGO_ENABLED=0 GOOS=windows go build ./...`; from the root the app's `build` and `test -only-testing:RunnirTests`.
Expected: PASS.

- [ ] **Step 2: Without the app, on this Mac**

Quit Runnir and Runnir Dev. Build `core/cmd/runnir` into `build/cli2/runnir` and, in a repository with a small workflow that runs in a container and reads one secret and one variable, with Docker running:

1. `runnir doctor`: standalone, act and the engine named.
2. `runnir local start pull_request --workflow <file>`: refused for the empty values, naming them.
3. The same with `--secret-file` and `--var NAME=VALUE`: the run's lines stream, the last line says `succeeded`, exit 0. The log shows the variable's effect; the secret is masked by act.
4. A failing step: exit 1.
5. Ctrl-C during a run: it stops, `docker ps` shows no container of it.
6. `runnir local start … --detach`, then `runnir local list`, `runnir local get <id> --wait end`, and a second `--detach` start while it goes (refused: still going), `runnir local stop <id>`.
7. Ten minutes after the last run: `runnir doctor` says `Background Core: none`.
8. `grep -c <secret value> <data-dir>/cli-core.log` is 0.

- [ ] **Step 3: Through the app**

Build the app with `-derivedDataPath build/cli2`, sign it with `scripts/sign-dev-build.sh`, launch it, open the same repository, save the secret and the variable in Secrets and Variables. Then with `build/cli2/runnir`:

1. `runnir doctor`: through the app.
2. `runnir local start pull_request --workflow <file>`: the run shows in the workspace's window (Local Runs), the terminal follows it, the saved values are passed.
3. `--var NAME=other`: the given value wins for that run; Secrets and Variables still shows the saved one.
4. A second start while one goes: refused with the run's id, in the terminal and for Run Locally in the window.
5. From Claude Code with the Runnir plugin: `runnir_start_local_run` and `runnir_get_local_run` work as before.
6. A workflow with a macOS job, named, with `--macos-without-sandbox`: the window asks; Cancel refuses, Run starts it.

Write into `implementation-status.md` exactly which of these were done and which were not.

- [ ] **Step 4: Push and open the pull request**

`git push -u origin dilbarov/cli-local-runs`, then `gh pr create` with a body that lists what changed for users, what was tried by hand and what was not. Then `@codex review`, and the review loop until it passes.

## Self-Review Notes

- Spec coverage of part 2: the start in the Core (Tasks 2, 3, 5), the app switched to it (6, 7), `runnir local` (8), `--detach` (9), file and environment values (4, 8), confirmations in the terminal and for the standalone MCP server (8), `doctor`'s act and engine (10). `--allow-values`, `runnir values`, the Keychain helper, the sign-in and Enterprise token sources are part 3; archives with act for Linux and Windows, the formula and the skill are part 4.
- The app's review sheet keeps its Swift model on purpose; the decision table says why.
