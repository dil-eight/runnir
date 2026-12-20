# Permissions Preflight Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Each job node of the Overview pipeline says which `GITHUB_TOKEN` permissions the job gets, from where, and, for a job calling a reusable workflow of the repository, which permissions that workflow asks for beyond them (B38).

**Architecture:** A new pure Go package `core/internal/permissions` reads `permissions:` blocks and applies GitHub's rules. `flow` reads the blocks at the workflow and the job level; `GetFlow` fills a new `FlowJob.permissions` from `flow.JobPermissions`. The app maps the message, writes the lines in the job's hover panel and marks a node whose called workflow asks for too much.

**Tech Stack:** Go 1.27 (`go.yaml.in/yaml/v3`), protobuf/gRPC, Swift 6 / SwiftUI, Swift Testing.

## Global Constraints

- No network: the repository's default token setting is never read; a job without a block says "the repository's default on GitHub (not known to Runnir)".
- A job's own block replaces the workflow's; it is never merged.
- A scope missing from a mapping is `none`; `{}` is "No permissions"; `read-all` and `write-all` are shown as written; an expression or a block that does not parse is unknown, never guessed.
- Reusable workflows: only `./.github/workflows/<file>` of the same repository is read, one level deep; `owner/repo/...@ref` is not read.
- No backward compatibility before v1.0.0: change the contract in place.
- Signed commits (`git commit -S`), no AI attribution anywhere.
- App builds and tests use `-derivedDataPath build/crash`.

---

### Task 1: The permissions package

**Files:**
- Create: `core/internal/permissions/permissions.go`
- Test: `core/internal/permissions/permissions_test.go`

**Interfaces:**
- Consumes: `yamlnode.Resolve(*yaml.Node) *yaml.Node` from `runnir/core/internal/yamlnode`.
- Produces:
  - `type Level int` with `None`, `Read`, `Write` and `func (Level) String() string`
  - `var Scopes []string`
  - `type Block struct { Set, Unknown bool; All string; Scopes map[string]Level }`, `func Parse(node *yaml.Node) Block`
  - `type Source int` with `SourceDefault`, `SourceJob`, `SourceWorkflow`, `SourceUnknown`
  - `type Effective struct { Source Source; All string; Scopes map[string]Level }`, `func Resolve(workflow, job Block) Effective`, `func (Effective) Level(scope string) (Level, bool)`, `func (Effective) Known() bool`
  - `type CalledState int` with `CalledRead`, `CalledRemote`, `CalledUnreadable`, `CalledCallerUnknown`
  - `type Missing struct { Scope string; Asked, Given Level }`
  - `type Called struct { State CalledState; Asked map[string]Level; Missing []Missing }`
  - `func LocalPath(uses string) string`, `func Check(caller Effective, uses string, callee []Effective, readable bool) Called`
  - `func SortedScopes(scopes map[string]Level) []string`

- [ ] **Step 1: Write the failing tests**

Create `core/internal/permissions/permissions_test.go`:

```go
package permissions

import (
	"reflect"
	"testing"

	"go.yaml.in/yaml/v3"
)

// block parses `permissions: <text>` and returns its block.
func block(t *testing.T, text string) Block {
	t.Helper()
	var document yaml.Node
	if err := yaml.Unmarshal([]byte("permissions: "+text), &document); err != nil {
		t.Fatal(err)
	}
	return Parse(document.Content[0].Content[1])
}

func TestABlockIsReadAsWritten(t *testing.T) {
	mapping := block(t, "{contents: read, issues: write, packages: none}")
	if !mapping.Set || mapping.Unknown || mapping.All != "" ||
		!reflect.DeepEqual(mapping.Scopes, map[string]Level{"contents": Read, "issues": Write, "packages": None}) {
		t.Fatalf("mapping = %+v", mapping)
	}
	for text, all := range map[string]string{"read-all": "read-all", "write-all": "write-all", "{}": "none"} {
		if got := block(t, text); !got.Set || got.Unknown || got.All != all || len(got.Scopes) != 0 {
			t.Fatalf("%s = %+v", text, got)
		}
	}
	for _, text := range []string{"${{ inputs.permissions }}", "{contents: admin}", "{contents: [read]}", "[read]"} {
		if got := block(t, text); !got.Set || !got.Unknown {
			t.Fatalf("%s = %+v", text, got)
		}
	}
	if got := Parse(nil); got.Set {
		t.Fatalf("nil = %+v", got)
	}
}

func TestAJobsBlockReplacesTheWorkflows(t *testing.T) {
	workflow := block(t, "{contents: read, issues: write}")
	job := block(t, "{contents: write}")
	got := Resolve(workflow, job)
	if got.Source != SourceJob || !reflect.DeepEqual(got.Scopes, map[string]Level{"contents": Write}) {
		t.Fatalf("job = %+v", got)
	}
	if level, known := got.Level("issues"); level != None || !known {
		t.Fatalf("issues = %v, %v: a scope missing from the job's block is none", level, known)
	}
	if got := Resolve(workflow, Block{}); got.Source != SourceWorkflow || got.Scopes["issues"] != Write {
		t.Fatalf("workflow = %+v", got)
	}
}

func TestWithoutABlockTheDefaultIsUnknown(t *testing.T) {
	got := Resolve(Block{}, Block{})
	if got.Source != SourceDefault || got.Known() {
		t.Fatalf("default = %+v", got)
	}
	if _, known := got.Level("contents"); known {
		t.Fatal("the default's levels are not known")
	}
	if unknown := Resolve(block(t, "${{ x }}"), Block{}); unknown.Source != SourceUnknown || unknown.Known() {
		t.Fatalf("unknown = %+v", unknown)
	}
}

func TestAllBlocksGiveEveryScope(t *testing.T) {
	read := Resolve(block(t, "read-all"), Block{})
	if level, _ := read.Level("pull-requests"); level != Read {
		t.Fatalf("read-all pull-requests = %v", level)
	}
	if level, _ := read.Level("id-token"); level != None {
		t.Fatalf("read-all id-token = %v: id-token is write or none", level)
	}
	if level, _ := Resolve(Block{}, block(t, "write-all")).Level("contents"); level != Write {
		t.Fatalf("write-all = %v", level)
	}
	if level, known := Resolve(block(t, "{}"), Block{}).Level("contents"); level != None || !known {
		t.Fatalf("{} = %v, %v", level, known)
	}
}

func TestACalledWorkflowThatAsksForMore(t *testing.T) {
	caller := Resolve(Block{}, block(t, "{contents: read}"))
	callee := []Effective{
		Resolve(Block{}, block(t, "{contents: write}")),
		Resolve(Block{}, block(t, "{pull-requests: write, contents: read}")),
		// A called job without a block gets the caller's permissions.
		Resolve(Block{}, Block{}),
	}
	got := Check(caller, "./.github/workflows/release.yml", callee, true)
	if got.State != CalledRead || !reflect.DeepEqual(got.Asked, map[string]Level{"contents": Write, "pull-requests": Write}) {
		t.Fatalf("called = %+v", got)
	}
	want := []Missing{{Scope: "contents", Asked: Write, Given: Read}, {Scope: "pull-requests", Asked: Write, Given: None}}
	if !reflect.DeepEqual(got.Missing, want) {
		t.Fatalf("missing = %+v", got.Missing)
	}
}

func TestACalledWorkflowThatGetsEnough(t *testing.T) {
	caller := Resolve(block(t, "write-all"), Block{})
	got := Check(caller, "./.github/workflows/release.yml", []Effective{Resolve(Block{}, block(t, "{contents: write}"))}, true)
	if got.State != CalledRead || len(got.Missing) != 0 || got.Asked["contents"] != Write {
		t.Fatalf("called = %+v", got)
	}
}

func TestACallerWithTheDefaultCannotBeChecked(t *testing.T) {
	got := Check(Resolve(Block{}, Block{}), "./.github/workflows/release.yml", []Effective{Resolve(Block{}, block(t, "{contents: write}"))}, true)
	if got.State != CalledCallerUnknown || got.Asked["contents"] != Write || len(got.Missing) != 0 {
		t.Fatalf("called = %+v", got)
	}
}

func TestOnlyALocalCalledFileIsRead(t *testing.T) {
	caller := Resolve(Block{}, block(t, "{contents: read}"))
	if got := Check(caller, "octo/shared/.github/workflows/deploy.yml@v1", nil, false); got.State != CalledRemote {
		t.Fatalf("remote = %+v", got)
	}
	if got := Check(caller, "./.github/workflows/gone.yml", nil, false); got.State != CalledUnreadable || len(got.Missing) != 0 {
		t.Fatalf("unreadable = %+v", got)
	}
	cases := map[string]string{
		"./.github/workflows/release.yml":              ".github/workflows/release.yml",
		" ./.github/workflows/release.yaml ":           ".github/workflows/release.yaml",
		"octo/shared/.github/workflows/deploy.yml@v1": "",
		"./.github/workflows/release.yml@main":         "",
	}
	for uses, want := range cases {
		if got := LocalPath(uses); got != want {
			t.Fatalf("LocalPath(%q) = %q", uses, got)
		}
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `cd core && go test ./internal/permissions`
Expected: FAIL to build: `undefined: Parse`, `undefined: Resolve`, `undefined: Check`.

- [ ] **Step 3: Write the package**

Create `core/internal/permissions/permissions.go`:

```go
// Package permissions works out the GITHUB_TOKEN permissions a job gets
// from its workflow file, and what a called reusable workflow of the same
// repository asks for beyond them. It reads YAML nodes only; it never
// reads GitHub, so the repository's default setting stays unknown.
package permissions

import (
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"runnir/core/internal/yamlnode"
)

// Level is a scope's access; write covers read.
type Level int

const (
	None Level = iota
	Read
	Write
)

func (l Level) String() string {
	switch l {
	case Read:
		return "read"
	case Write:
		return "write"
	default:
		return "none"
	}
}

// Scopes are the scopes GitHub knows, for read-all and write-all.
var Scopes = []string{
	"actions", "attestations", "checks", "contents", "deployments", "discussions", "id-token", "issues", "models",
	"packages", "pages", "pull-requests", "repository-projects", "security-events", "statuses",
}

// Block is one permissions: block as written.
type Block struct {
	// Set: the block is there.
	Set bool
	// Unknown: an expression, or a value that is not a block.
	Unknown bool
	// All is "read-all", "write-all" or "none" for {}; Scopes is then empty.
	All string
	// Scopes as written, by name; a scope it leaves out is none.
	Scopes map[string]Level
}

// Parse reads a permissions: value; nil is no block.
func Parse(node *yaml.Node) Block {
	if node == nil {
		return Block{}
	}
	node = yamlnode.Resolve(node)
	unknown := Block{Set: true, Unknown: true}
	switch node.Kind {
	case yaml.ScalarNode:
		switch strings.TrimSpace(node.Value) {
		case "read-all", "write-all":
			return Block{Set: true, All: strings.TrimSpace(node.Value)}
		}
		return unknown
	case yaml.MappingNode:
		if len(node.Content) == 0 {
			return Block{Set: true, All: "none"}
		}
		out := Block{Set: true, Scopes: map[string]Level{}}
		for i := 0; i+1 < len(node.Content); i += 2 {
			value := yamlnode.Resolve(node.Content[i+1])
			if value.Kind != yaml.ScalarNode {
				return unknown
			}
			switch strings.TrimSpace(value.Value) {
			case "read":
				out.Scopes[node.Content[i].Value] = Read
			case "write":
				out.Scopes[node.Content[i].Value] = Write
			case "none":
				out.Scopes[node.Content[i].Value] = None
			default:
				return unknown
			}
		}
		return out
	}
	return unknown
}

// Source says where a job's permissions come from.
type Source int

const (
	// SourceDefault: neither the job nor the workflow has a block, so the
	// repository's default on GitHub applies, which is not known here.
	SourceDefault Source = iota
	SourceJob
	SourceWorkflow
	// SourceUnknown: the block that applies is an expression or unreadable.
	SourceUnknown
)

// Effective is what a job gets.
type Effective struct {
	Source Source
	All    string
	Scopes map[string]Level
}

// Resolve applies GitHub's rule: the job's block when it has one, whole and
// not merged; otherwise the workflow's; otherwise the repository's default.
func Resolve(workflow, job Block) Effective {
	block, source := job, SourceJob
	if !job.Set {
		block, source = workflow, SourceWorkflow
	}
	switch {
	case !block.Set:
		return Effective{Source: SourceDefault}
	case block.Unknown:
		return Effective{Source: SourceUnknown}
	}
	return Effective{Source: source, All: block.All, Scopes: block.Scopes}
}

// Known: the permissions are written in the file.
func (e Effective) Known() bool { return e.Source == SourceJob || e.Source == SourceWorkflow }

// Level is the scope's access; known is false for the default and an
// unknown block. read-all gives id-token nothing: it is write or none.
func (e Effective) Level(scope string) (Level, bool) {
	if !e.Known() {
		return None, false
	}
	switch e.All {
	case "read-all":
		if scope == "id-token" {
			return None, true
		}
		return Read, true
	case "write-all":
		return Write, true
	case "none":
		return None, true
	}
	return e.Scopes[scope], true
}

// CalledState says how much is known of a called workflow.
type CalledState int

const (
	// CalledRead: its file was read.
	CalledRead CalledState = iota + 1
	// CalledRemote: it is in another repository, not read without the network.
	CalledRemote
	// CalledUnreadable: its file is missing or does not parse.
	CalledUnreadable
	// CalledCallerUnknown: its file was read, but the calling job's own
	// permissions are the default or unknown, so nothing can be compared.
	CalledCallerUnknown
)

// Missing is a scope a called workflow asks for above what the caller gives.
type Missing struct {
	Scope        string
	Asked, Given Level
}

// Called is what a called workflow asks for and what the caller lacks.
type Called struct {
	State CalledState
	// Asked: for each scope, the highest level a job of it asks for.
	Asked   map[string]Level
	Missing []Missing
}

// LocalPath is the file of a reusable workflow of the same repository,
// ".github/workflows/x.yml"; "" for one in another repository.
func LocalPath(uses string) string {
	uses = strings.TrimSpace(uses)
	if !strings.HasPrefix(uses, "./") || strings.Contains(uses, "@") {
		return ""
	}
	return strings.TrimPrefix(uses, "./")
}

// Check compares what a called workflow asks for with what the calling job
// gets. callee holds the permissions of each of the called workflow's jobs;
// readable is false when its file is missing or does not parse. A called
// job with the default or an unknown block gets the caller's permissions
// and asks for nothing beyond them. One level: callee's own calls are not
// followed.
func Check(caller Effective, uses string, callee []Effective, readable bool) Called {
	if LocalPath(uses) == "" {
		return Called{State: CalledRemote}
	}
	if !readable {
		return Called{State: CalledUnreadable}
	}
	asked := map[string]Level{}
	for _, job := range callee {
		if !job.Known() {
			continue
		}
		scopes := Scopes
		if job.All == "" {
			scopes = SortedScopes(job.Scopes)
		}
		for _, scope := range scopes {
			if level, _ := job.Level(scope); level > asked[scope] {
				asked[scope] = level
			}
		}
	}
	out := Called{State: CalledRead, Asked: asked}
	if !caller.Known() {
		out.State = CalledCallerUnknown
		return out
	}
	for _, scope := range SortedScopes(asked) {
		if given, _ := caller.Level(scope); asked[scope] > given {
			out.Missing = append(out.Missing, Missing{Scope: scope, Asked: asked[scope], Given: given})
		}
	}
	return out
}

// SortedScopes lists the scopes by name.
func SortedScopes(scopes map[string]Level) []string {
	out := make([]string, 0, len(scopes))
	for scope := range scopes {
		out = append(out, scope)
	}
	sort.Strings(out)
	return out
}
```

- [ ] **Step 4: Run the tests**

Run: `cd core && go test ./internal/permissions && go vet ./internal/permissions && gofmt -l internal/permissions`
Expected: `ok`, no vet output, no gofmt output.

- [ ] **Step 5: Commit**

```bash
git add core/internal/permissions
git commit -S -m "Core: read a job's token permissions and a called workflow's from the files"
```

---

### Task 2: The pipeline carries each job's permissions

**Files:**
- Modify: `core/internal/flow/workflow.go` (`Job`, `Workflow`, `Parse`, `jobExtras`)
- Create: `core/internal/flow/permissions.go`
- Test: `core/internal/flow/permissions_test.go`
- Modify: `contracts/grpc/runnir/core/v1/runnir_core.proto` (`message FlowJob` at line 1309, new messages after it)
- Regenerate: `core/internal/gen/runnir/core/v1/*`, `apps/macos/Runnir/IPC/Generated/runnir/core/v1/*`
- Create: `core/internal/server/permissions.go`
- Modify: `core/internal/server/flow.go` (the `FlowJob` literal at line 143)
- Test: `core/internal/server/permissions_test.go`

**Interfaces:**
- Consumes: Task 1 (`permissions.Parse`, `Resolve`, `Check`, `LocalPath`, `SortedScopes`, the types).
- Produces:
  - `flow.Job.Permissions permissions.Block`, `flow.Workflow.Permissions permissions.Block`
  - `func flow.JobPermissions(w Workflow, j Job, byPath map[string]Workflow) (permissions.Effective, *permissions.Called)`
  - Proto: `FlowJob.permissions` (`JobPermissions`), `JobPermissions{source, scopes, all, called}`, `PermissionScope{scope, level}`, `MissingPermission{scope, asked, given}`, `CalledPermissions{state, asked, missing}`, enums `PermissionsSource`, `PermissionLevel`, `CalledPermissionsState`.
  - Swift (generated): `Runnir_Core_V1_JobPermissions`, `Runnir_Core_V1_PermissionScope`, `Runnir_Core_V1_MissingPermission`, `Runnir_Core_V1_CalledPermissions`, `Runnir_Core_V1_PermissionsSource` (`.job`, `.workflow`, `.repositoryDefault`, `.unknown`), `Runnir_Core_V1_PermissionLevel` (`.read`, `.write`, and the none case), `Runnir_Core_V1_CalledPermissionsState` (`.read`, `.remote`, `.unreadable`, `.callerUnknown`); `Runnir_Core_V1_FlowJob.permissions` / `.hasPermissions`.

- [ ] **Step 1: Write the failing flow test**

Create `core/internal/flow/permissions_test.go`:

```go
package flow

import (
	"testing"

	"runnir/core/internal/permissions"
)

func TestJobPermissionsFollowOneCalledWorkflow(t *testing.T) {
	caller := Parse(".github/workflows/ci.yml", []byte(`name: CI
on: push
permissions:
  contents: read
jobs:
  build:
    runs-on: ubuntu-latest
    permissions:
      contents: write
    steps: [{run: echo}]
  lint:
    runs-on: ubuntu-latest
    steps: [{run: echo}]
  release:
    uses: ./.github/workflows/release.yml
  shared:
    uses: octo/shared/.github/workflows/deploy.yml@v1
`))
	called := Parse(".github/workflows/release.yml", []byte(`name: Release
on: workflow_call
jobs:
  publish:
    runs-on: ubuntu-latest
    permissions:
      contents: write
      id-token: write
    steps: [{run: echo}]
  nested:
    uses: ./.github/workflows/deep.yml
`))
	deep := Parse(".github/workflows/deep.yml", []byte(`on: workflow_call
permissions: write-all
jobs:
  all:
    runs-on: ubuntu-latest
    steps: [{run: echo}]
`))
	byPath := map[string]Workflow{caller.Path: caller, called.Path: called, deep.Path: deep}
	jobs := map[string]Job{}
	for _, j := range caller.Jobs {
		jobs[j.ID] = j
	}

	build, none := JobPermissions(caller, jobs["build"], byPath)
	if build.Source != permissions.SourceJob || build.Scopes["contents"] != permissions.Write || none != nil {
		t.Fatalf("build = %+v, %+v", build, none)
	}
	lint, _ := JobPermissions(caller, jobs["lint"], byPath)
	if lint.Source != permissions.SourceWorkflow || lint.Scopes["contents"] != permissions.Read {
		t.Fatalf("lint = %+v", lint)
	}
	_, release := JobPermissions(caller, jobs["release"], byPath)
	// deep.yml's write-all is not followed: one level only.
	want := []permissions.Missing{
		{Scope: "contents", Asked: permissions.Write, Given: permissions.Read},
		{Scope: "id-token", Asked: permissions.Write, Given: permissions.None},
	}
	if release == nil || release.State != permissions.CalledRead || len(release.Missing) != 2 ||
		release.Missing[0] != want[0] || release.Missing[1] != want[1] {
		t.Fatalf("release = %+v", release)
	}
	_, shared := JobPermissions(caller, jobs["shared"], byPath)
	if shared == nil || shared.State != permissions.CalledRemote {
		t.Fatalf("shared = %+v", shared)
	}
	delete(byPath, called.Path)
	if _, gone := JobPermissions(caller, jobs["release"], byPath); gone == nil || gone.State != permissions.CalledUnreadable {
		t.Fatalf("gone = %+v", gone)
	}
}
```

- [ ] **Step 2: Run it to see it fail**

Run: `cd core && go test ./internal/flow -run TestJobPermissionsFollowOneCalledWorkflow`
Expected: FAIL to build: `undefined: JobPermissions`, `build.Scopes undefined`.

- [ ] **Step 3: Read the blocks in `flow`**

In `core/internal/flow/workflow.go`:

Add the import `"runnir/core/internal/permissions"`.

In `type Job struct`, after `RunsOn      []string`:

```go
	// Permissions is the job's own permissions: block; unset without one.
	Permissions permissions.Block
```

In `type Workflow struct`, after `Concurrency string`:

```go
	// Permissions is the workflow's top-level permissions: block.
	Permissions permissions.Block
```

In `Parse`, in the `switch top.Content[i].Value`, after the `case "concurrency":` branch:

```go
				case "permissions":
					workflow.Permissions = permissions.Parse(top.Content[i+1])
```

In the loop that builds `workflow.Jobs`, the `Job{...}` literal gains `Permissions: extra.Permissions,` after `RunsOn: extra.RunsOn,`.

In `jobExtras`, in the `switch body.Content[j].Value`, after the `case "uses":` branch:

```go
			case "permissions":
				job.Permissions = permissions.Parse(value)
```

Create `core/internal/flow/permissions.go`:

```go
package flow

import "runnir/core/internal/permissions"

// JobPermissions is what a job of w gets and, when it calls a reusable
// workflow, what that workflow asks for beyond it (nil for a job that calls
// none). byPath holds the repository's workflows by path; the called
// workflow's own calls are not followed.
func JobPermissions(w Workflow, j Job, byPath map[string]Workflow) (permissions.Effective, *permissions.Called) {
	own := permissions.Resolve(w.Permissions, j.Permissions)
	if j.Uses == "" {
		return own, nil
	}
	called, readable := byPath[permissions.LocalPath(j.Uses)]
	readable = readable && called.ParseError == ""
	jobs := make([]permissions.Effective, 0, len(called.Jobs))
	for _, cj := range called.Jobs {
		jobs = append(jobs, permissions.Resolve(called.Permissions, cj.Permissions))
	}
	check := permissions.Check(own, j.Uses, jobs, readable)
	return own, &check
}
```

- [ ] **Step 4: Run the flow tests**

Run: `cd core && go test ./internal/flow`
Expected: `ok` (the new test and the existing ones).

- [ ] **Step 5: The contract**

In `contracts/grpc/runnir/core/v1/runnir_core.proto`, `message FlowJob` gains after `string uses = 11;`:

```proto
  // The job's GITHUB_TOKEN permissions from the workflow files.
  JobPermissions permissions = 12;
```

After `message FlowJob { ... }` add:

```proto
// Where a job's GITHUB_TOKEN permissions come from.
enum PermissionsSource {
  PERMISSIONS_SOURCE_UNSPECIFIED = 0;
  PERMISSIONS_SOURCE_JOB = 1;
  PERMISSIONS_SOURCE_WORKFLOW = 2;
  // Neither the job nor the workflow has a block: the repository's default
  // on GitHub applies, which Runnir does not read.
  PERMISSIONS_SOURCE_REPOSITORY_DEFAULT = 3;
  // The block that applies is an expression or does not parse.
  PERMISSIONS_SOURCE_UNKNOWN = 4;
}

enum PermissionLevel {
  PERMISSION_LEVEL_UNSPECIFIED = 0;
  PERMISSION_LEVEL_NONE = 1;
  PERMISSION_LEVEL_READ = 2;
  PERMISSION_LEVEL_WRITE = 3;
}

message PermissionScope {
  string scope = 1;
  PermissionLevel level = 2;
}

// A scope a called workflow asks for above what the calling job gives.
message MissingPermission {
  string scope = 1;
  PermissionLevel asked = 2;
  PermissionLevel given = 3;
}

enum CalledPermissionsState {
  CALLED_PERMISSIONS_STATE_UNSPECIFIED = 0;
  // The called workflow's file was read.
  CALLED_PERMISSIONS_STATE_READ = 1;
  // It is in another repository: not read without the network.
  CALLED_PERMISSIONS_STATE_REMOTE = 2;
  // Its file is missing or does not parse.
  CALLED_PERMISSIONS_STATE_UNREADABLE = 3;
  // Read, but the calling job's permissions are the default or unknown.
  CALLED_PERMISSIONS_STATE_CALLER_UNKNOWN = 4;
}

message CalledPermissions {
  CalledPermissionsState state = 1;
  // For each scope, the highest level a job of the called workflow asks for.
  repeated PermissionScope asked = 2;
  repeated MissingPermission missing = 3;
}

message JobPermissions {
  PermissionsSource source = 1;
  // Sorted by scope; empty when all is set or the source is not known.
  repeated PermissionScope scopes = 2;
  // "read-all", "write-all" or "none" for {}.
  string all = 3;
  // Unset for a job that calls no workflow.
  CalledPermissions called = 4;
}
```

Run:

```bash
PATH="$HOME/.cache/runnir-swift-plugins/swift-protobuf/.build/out/Products/Release:$HOME/.cache/runnir-swift-plugins/grpc-swift-protobuf/.build/out/Products/Release:$PATH" scripts/generate-contracts.sh
```

Expected: no errors; the generated Go and Swift files change. Check the Swift names the later task uses: `grep -n "case repositoryDefault\|case callerUnknown\|var hasPermissions\|var hasCalled" apps/macos/Runnir/IPC/Generated/runnir/core/v1/runnir_core.pb.swift` lists each.

- [ ] **Step 6: Write the failing server test**

Create `core/internal/server/permissions_test.go`:

```go
//go:build !windows

package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
)

func TestTheFlowSaysEachJobsPermissions(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) }))
	t.Cleanup(fake.Close)
	client, stop, ctx := workspaceRig(t, t.TempDir(), fake.URL)
	defer stop()
	root := linkedRepository(t, "git@github.com:o/r.git")
	write := func(name, content string) {
		path := filepath.Join(root, name)
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".git/HEAD", "ref: refs/heads/main\n")
	write(".github/workflows/ci.yml", "name: CI\non:\n  push:\n    branches: [main]\npermissions:\n  contents: read\njobs:\n"+
		"  lint: {runs-on: ubuntu-latest, steps: [{run: x}]}\n"+
		"  release:\n    uses: ./.github/workflows/release.yml\n")
	write(".github/workflows/release.yml", "name: Release\non: workflow_call\njobs:\n"+
		"  publish:\n    runs-on: ubuntu-latest\n    permissions: {contents: write}\n    steps: [{run: x}]\n")
	opened, err := client.OpenRepository(ctx, &corev1.OpenRepositoryRequest{Path: root, WorkspaceId: testWorkspace})
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.GetFlow(ctx, &corev1.GetFlowRequest{RepositoryId: opened.Repository.Id,
		Scenario: &corev1.Scenario{Kind: corev1.ScenarioKind_SCENARIO_KIND_PUSH, Target: "main"}})
	if err != nil || len(got.Lanes) != 1 || len(got.Lanes[0].Jobs) != 2 {
		t.Fatalf("flow = %v, %v", got, err)
	}
	lint, release := got.Lanes[0].Jobs[0].Permissions, got.Lanes[0].Jobs[1].Permissions
	if lint.GetSource() != corev1.PermissionsSource_PERMISSIONS_SOURCE_WORKFLOW || len(lint.GetScopes()) != 1 ||
		lint.Scopes[0].GetScope() != "contents" || lint.Scopes[0].GetLevel() != corev1.PermissionLevel_PERMISSION_LEVEL_READ || lint.Called != nil {
		t.Fatalf("lint = %v", lint)
	}
	called := release.GetCalled()
	if called.GetState() != corev1.CalledPermissionsState_CALLED_PERMISSIONS_STATE_READ || len(called.GetMissing()) != 1 ||
		called.Missing[0].GetScope() != "contents" || called.Missing[0].GetAsked() != corev1.PermissionLevel_PERMISSION_LEVEL_WRITE ||
		called.Missing[0].GetGiven() != corev1.PermissionLevel_PERMISSION_LEVEL_READ {
		t.Fatalf("release = %v", release)
	}
}
```

Run: `cd core && go test ./internal/server -run TestTheFlowSaysEachJobsPermissions`
Expected: FAIL: `lint = <nil>` (the server does not fill the field yet). If the scenario does not plan (no lanes), check `scenarioKind` in `server/flow.go` for the push scenario's target and use the target it expects.

- [ ] **Step 7: Fill the field**

Create `core/internal/server/permissions.go`:

```go
package server

import (
	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/permissions"
)

// jobPermissionsMessage is a job's permissions and, when it calls a
// workflow, what that workflow asks for beyond them.
func jobPermissionsMessage(own permissions.Effective, called *permissions.Called) *corev1.JobPermissions {
	out := &corev1.JobPermissions{Source: permissionsSource(own.Source), All: own.All, Scopes: scopeMessages(own.Scopes)}
	if called == nil {
		return out
	}
	out.Called = &corev1.CalledPermissions{State: calledState(called.State), Asked: scopeMessages(called.Asked)}
	for _, m := range called.Missing {
		out.Called.Missing = append(out.Called.Missing, &corev1.MissingPermission{Scope: m.Scope, Asked: levelMessage(m.Asked), Given: levelMessage(m.Given)})
	}
	return out
}

func scopeMessages(scopes map[string]permissions.Level) []*corev1.PermissionScope {
	var out []*corev1.PermissionScope
	for _, scope := range permissions.SortedScopes(scopes) {
		out = append(out, &corev1.PermissionScope{Scope: scope, Level: levelMessage(scopes[scope])})
	}
	return out
}

func levelMessage(level permissions.Level) corev1.PermissionLevel {
	switch level {
	case permissions.Read:
		return corev1.PermissionLevel_PERMISSION_LEVEL_READ
	case permissions.Write:
		return corev1.PermissionLevel_PERMISSION_LEVEL_WRITE
	default:
		return corev1.PermissionLevel_PERMISSION_LEVEL_NONE
	}
}

func permissionsSource(source permissions.Source) corev1.PermissionsSource {
	switch source {
	case permissions.SourceJob:
		return corev1.PermissionsSource_PERMISSIONS_SOURCE_JOB
	case permissions.SourceWorkflow:
		return corev1.PermissionsSource_PERMISSIONS_SOURCE_WORKFLOW
	case permissions.SourceUnknown:
		return corev1.PermissionsSource_PERMISSIONS_SOURCE_UNKNOWN
	default:
		return corev1.PermissionsSource_PERMISSIONS_SOURCE_REPOSITORY_DEFAULT
	}
}

func calledState(state permissions.CalledState) corev1.CalledPermissionsState {
	switch state {
	case permissions.CalledRead:
		return corev1.CalledPermissionsState_CALLED_PERMISSIONS_STATE_READ
	case permissions.CalledRemote:
		return corev1.CalledPermissionsState_CALLED_PERMISSIONS_STATE_REMOTE
	case permissions.CalledUnreadable:
		return corev1.CalledPermissionsState_CALLED_PERMISSIONS_STATE_UNREADABLE
	default:
		return corev1.CalledPermissionsState_CALLED_PERMISSIONS_STATE_CALLER_UNKNOWN
	}
}
```

In `core/internal/server/flow.go`, `GetFlow`, replace the job loop:

```go
		for _, j := range lane.Jobs {
			message.Jobs = append(message.Jobs, &corev1.FlowJob{
				Id: j.ID, Name: j.Name, Needs: j.Needs, Column: int32(j.Column), Matrix: int32(j.Matrix), Environment: j.Environment,
				Condition: j.Condition, Skipped: j.Skipped, Manual: j.Manual, ManualInputs: j.ManualInputs, Uses: j.Uses,
			})
		}
```

with:

```go
		for _, j := range lane.Jobs {
			own, called := flow.JobPermissions(byPath[lane.Path], j.Job, byPath)
			message.Jobs = append(message.Jobs, &corev1.FlowJob{
				Id: j.ID, Name: j.Name, Needs: j.Needs, Column: int32(j.Column), Matrix: int32(j.Matrix), Environment: j.Environment,
				Condition: j.Condition, Skipped: j.Skipped, Manual: j.Manual, ManualInputs: j.ManualInputs, Uses: j.Uses,
				Permissions: jobPermissionsMessage(own, called),
			})
		}
```

(`byPath` is already built a few lines above in `GetFlow`.)

- [ ] **Step 8: The whole Core**

Run: `cd core && gofmt -l internal && go test ./... && go vet ./... && go build ./... && GOOS=windows go vet ./internal/server ./internal/flow ./internal/permissions`
Expected: no gofmt output, all `ok`, no vet output.

- [ ] **Step 9: Commit**

```bash
git add core/internal/flow core/internal/server/permissions.go core/internal/server/permissions_test.go core/internal/server/flow.go contracts/grpc/runnir/core/v1/runnir_core.proto core/internal/gen apps/macos/Runnir/IPC/Generated
git commit -S -m "Core: the pipeline says each job's token permissions and what a called workflow lacks"
```

---

### Task 3: The job node shows them

**Files:**
- Modify: `apps/macos/Runnir/IPC/CoreWorkspaceModels.swift` (`struct CoreFlowJob` at line 208)
- Modify: `apps/macos/Runnir/IPC/GRPCCoreService.swift` (the `CoreFlowJob(` mapping at line 868)
- Create: `apps/macos/Runnir/Features/Desktop/JobPermissionsText.swift`
- Modify: `apps/macos/Runnir/Features/Desktop/ScenarioFlowViews.swift` (`node(_:lane:)` and `hint(_:matched:read:start:)`)
- Modify: `apps/macos/Runnir.xcodeproj/project.pbxproj`
- Test: `apps/macos/RunnirTests/ScenarioFlowTests.swift`

**Interfaces:**
- Consumes: Task 2's generated Swift messages.
- Produces:
  - `struct CoreJobPermissions: Equatable, Sendable` with nested `Source { job, workflow, repositoryDefault, unknown }`, `Level { none, read, write }`, `CalledState { read, remote, unreadable, callerUnknown }`, `Scope { scope, level }`, `Missing { scope, asked, given }`, `Called { state, asked, missing }`, and `source`, `scopes`, `all`, `called`
  - `CoreFlowJob.permissions: CoreJobPermissions?` (a `var` with default `nil`, last, so existing initialisers keep compiling)
  - `static func GRPCCoreService.permissions(_ message: Runnir_Core_V1_JobPermissions) -> CoreJobPermissions`
  - `enum JobPermissionsText { static func lines(_:) -> [String]; static func lacks(_:) -> Bool }`

- [ ] **Step 1: Write the failing tests**

Append to `apps/macos/RunnirTests/ScenarioFlowTests.swift`, after the closing brace of `struct ScenarioFlowTests`:

```swift
@Suite struct JobPermissionsTextTests {
    private typealias P = CoreJobPermissions

    @Test func whereThePermissionsComeFrom() {
        let job = P(source: .job, scopes: [.init(scope: "contents", level: .write), .init(scope: "issues", level: .read)], all: "", called: nil)
        #expect(JobPermissionsText.lines(job) == ["Permissions, set on the job: contents: write, issues: read"])
        let workflow = P(source: .workflow, scopes: [], all: "read-all", called: nil)
        #expect(JobPermissionsText.lines(workflow) == ["Permissions, set on the workflow: read-all"])
        let none = P(source: .workflow, scopes: [], all: "none", called: nil)
        #expect(JobPermissionsText.lines(none) == ["Permissions, set on the workflow: No permissions"])
        let unset = P(source: .repositoryDefault, scopes: [], all: "", called: nil)
        #expect(JobPermissionsText.lines(unset) == ["Permissions: the repository's default on GitHub (not known to Runnir)"])
        let unknown = P(source: .unknown, scopes: [], all: "", called: nil)
        #expect(JobPermissionsText.lines(unknown) == ["Permissions: set by an expression or a block Runnir cannot read"])
    }

    @Test func aCalledWorkflowThatAsksForMore() {
        let called = P.Called(state: .read, asked: [.init(scope: "contents", level: .write), .init(scope: "id-token", level: .write)],
                              missing: [.init(scope: "contents", asked: .write, given: .read), .init(scope: "id-token", asked: .write, given: .none)])
        let job = P(source: .workflow, scopes: [.init(scope: "contents", level: .read)], all: "", called: called)
        #expect(JobPermissionsText.lacks(job))
        #expect(JobPermissionsText.lines(job) == [
            "Permissions, set on the workflow: contents: read",
            "The called workflow asks for more than this job gives: contents: write (given read), id-token: write (given none). Add them to this job's permissions: block, or GitHub fails the run when it starts",
        ])
    }

    @Test func whatACalledWorkflowSaysOtherwise() {
        let base = P(source: .job, scopes: [.init(scope: "contents", level: .write)], all: "", called: nil)
        func with(_ called: P.Called) -> P { P(source: base.source, scopes: base.scopes, all: base.all, called: called) }
        let enough = with(.init(state: .read, asked: [.init(scope: "contents", level: .write)], missing: []))
        #expect(!JobPermissionsText.lacks(enough))
        #expect(JobPermissionsText.lines(enough).last == "The called workflow asks for contents: write")
        #expect(JobPermissionsText.lines(with(.init(state: .remote, asked: [], missing: []))).last
            == "The called workflow is in another repository: its permissions are not known without the network")
        #expect(JobPermissionsText.lines(with(.init(state: .unreadable, asked: [], missing: []))).last
            == "The called workflow's file is missing or does not parse")
        #expect(JobPermissionsText.lines(with(.init(state: .callerUnknown, asked: [.init(scope: "contents", level: .write)], missing: []))).last
            == "The called workflow asks for contents: write; give this job a permissions: block to check it")
        #expect(!JobPermissionsText.lacks(nil))
    }

    @Test func theCoreMessageIsMapped() {
        let message = Runnir_Core_V1_JobPermissions.with {
            $0.source = .workflow
            $0.scopes = [.with { $0.scope = "contents"; $0.level = .read }]
            $0.called = .with {
                $0.state = .read
                $0.asked = [.with { $0.scope = "contents"; $0.level = .write }]
                $0.missing = [.with { $0.scope = "contents"; $0.asked = .write; $0.given = .read }]
            }
        }
        #expect(GRPCCoreService.permissions(message) == CoreJobPermissions(
            source: .workflow, scopes: [.init(scope: "contents", level: .read)], all: "",
            called: .init(state: .read, asked: [.init(scope: "contents", level: .write)],
                          missing: [.init(scope: "contents", asked: .write, given: .read)])))
    }
}
```

- [ ] **Step 2: Add the new file to the project and see the tests fail**

Create `apps/macos/Runnir/Features/Desktop/JobPermissionsText.swift` with only `import Foundation`.

In `apps/macos/Runnir.xcodeproj/project.pbxproj`:
- In the `PBXBuildFile` section, after the line `BB3700000000000000001004 = {isa = PBXBuildFile; fileRef = BB3700000000000000000004; };`:

```
		BB3800000000000000001001 = {isa = PBXBuildFile; fileRef = BB3800000000000000000001; };
```

- In the `PBXFileReference` section, after the line that starts `BB3700000000000000000004 = {isa = PBXFileReference;`:

```
		BB3800000000000000000001 = {isa = PBXFileReference; lastKnownFileType = sourcecode.swift; path = Runnir/Features/Desktop/JobPermissionsText.swift; sourceTree = SOURCE_ROOT; };
```

- Group `B00000000000000000000021`: put `BB3800000000000000000001, ` at the start of `children = (`.
- App sources phase `A00000000000000000070001 /* Sources */`: put `BB3800000000000000001001, ` at the start of `files = (`.

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests/JobPermissionsTextTests 2>&1 | grep -E "error:" | head`
Expected: build errors: `cannot find 'CoreJobPermissions' in scope`, `cannot find 'JobPermissionsText' in scope`.

- [ ] **Step 3: The model and its mapping**

In `apps/macos/Runnir/IPC/CoreWorkspaceModels.swift`, before `struct CoreFlowJob`:

```swift
/// A job's GITHUB_TOKEN permissions, worked out from the workflow files.
struct CoreJobPermissions: Equatable, Sendable {
    enum Source: Equatable, Sendable {
        case job, workflow
        /// Neither has a block: the repository's default on GitHub, not known.
        case repositoryDefault
        /// An expression or a block that does not parse.
        case unknown
    }
    enum Level: Equatable, Sendable { case none, read, write }
    enum CalledState: Equatable, Sendable { case read, remote, unreadable, callerUnknown }
    struct Scope: Equatable, Sendable {
        let scope: String
        let level: Level
    }
    struct Missing: Equatable, Sendable {
        let scope: String
        let asked: Level
        let given: Level
    }
    /// What a called reusable workflow asks for, and what the job lacks.
    struct Called: Equatable, Sendable {
        let state: CalledState
        let asked: [Scope]
        let missing: [Missing]
    }

    let source: Source
    /// Sorted by scope; empty when `all` is set.
    let scopes: [Scope]
    /// "read-all", "write-all" or "none" for {}.
    let all: String
    let called: Called?
}
```

In `struct CoreFlowJob`, after `let uses: String`:

```swift
    /// Its token permissions; nil when the Core sent none.
    var permissions: CoreJobPermissions? = nil
```

In `apps/macos/Runnir/IPC/GRPCCoreService.swift`, the `CoreFlowJob(` mapping becomes:

```swift
                        CoreFlowJob(id: $0.id, name: $0.name, needs: $0.needs, column: Int($0.column), matrix: Int($0.matrix),
                                    environment: $0.environment, condition: $0.condition, skipped: $0.skipped, manual: $0.manual,
                                    manualInputs: $0.manualInputs, uses: $0.uses,
                                    permissions: $0.hasPermissions ? Self.permissions($0.permissions) : nil)
```

and, next to the other `static func` mappings of `GRPCCoreService`:

```swift
    static func permissions(_ message: Runnir_Core_V1_JobPermissions) -> CoreJobPermissions {
        func level(_ level: Runnir_Core_V1_PermissionLevel) -> CoreJobPermissions.Level {
            switch level {
            case .read: .read
            case .write: .write
            default: .none
            }
        }
        let source: CoreJobPermissions.Source = switch message.source {
        case .job: .job
        case .workflow: .workflow
        case .unknown: .unknown
        default: .repositoryDefault
        }
        let scopes = message.scopes.map { CoreJobPermissions.Scope(scope: $0.scope, level: level($0.level)) }
        guard message.hasCalled else { return CoreJobPermissions(source: source, scopes: scopes, all: message.all, called: nil) }
        let state: CoreJobPermissions.CalledState = switch message.called.state {
        case .read: .read
        case .remote: .remote
        case .unreadable: .unreadable
        default: .callerUnknown
        }
        let called = CoreJobPermissions.Called(
            state: state,
            asked: message.called.asked.map { CoreJobPermissions.Scope(scope: $0.scope, level: level($0.level)) },
            missing: message.called.missing.map { CoreJobPermissions.Missing(scope: $0.scope, asked: level($0.asked), given: level($0.given)) })
        return CoreJobPermissions(source: source, scopes: scopes, all: message.all, called: called)
    }
```

- [ ] **Step 4: The words**

Replace `apps/macos/Runnir/Features/Desktop/JobPermissionsText.swift` with:

```swift
import Foundation

/// The lines a job's node says about its token permissions.
enum JobPermissionsText {
    /// The called workflow asks for more than the job gives: GitHub fails
    /// the run when it starts.
    static func lacks(_ permissions: CoreJobPermissions?) -> Bool {
        !(permissions?.called?.missing.isEmpty ?? true)
    }

    static func lines(_ permissions: CoreJobPermissions) -> [String] {
        var out: [String]
        switch permissions.source {
        case .job: out = ["Permissions, set on the job: \(granted(permissions))"]
        case .workflow: out = ["Permissions, set on the workflow: \(granted(permissions))"]
        case .repositoryDefault: out = ["Permissions: the repository's default on GitHub (not known to Runnir)"]
        case .unknown: out = ["Permissions: set by an expression or a block Runnir cannot read"]
        }
        guard let called = permissions.called else { return out }
        switch called.state {
        case .remote:
            out.append("The called workflow is in another repository: its permissions are not known without the network")
        case .unreadable:
            out.append("The called workflow's file is missing or does not parse")
        case .callerUnknown:
            if !called.asked.isEmpty {
                out.append("The called workflow asks for \(list(called.asked)); give this job a permissions: block to check it")
            }
        case .read:
            if !called.missing.isEmpty {
                let missing = called.missing.map { "\($0.scope): \(word($0.asked)) (given \(word($0.given)))" }.joined(separator: ", ")
                out.append("The called workflow asks for more than this job gives: \(missing). "
                    + "Add them to this job's permissions: block, or GitHub fails the run when it starts")
            } else if !called.asked.isEmpty {
                out.append("The called workflow asks for \(list(called.asked))")
            }
        }
        return out
    }

    private static func granted(_ permissions: CoreJobPermissions) -> String {
        switch permissions.all {
        case "read-all", "write-all": permissions.all
        case "none": "No permissions"
        default: permissions.scopes.isEmpty ? "No permissions" : list(permissions.scopes)
        }
    }

    private static func list(_ scopes: [CoreJobPermissions.Scope]) -> String {
        scopes.map { "\($0.scope): \(word($0.level))" }.joined(separator: ", ")
    }

    private static func word(_ level: CoreJobPermissions.Level) -> String {
        switch level {
        case .none: "none"
        case .read: "read"
        case .write: "write"
        }
    }
}
```

- [ ] **Step 5: The node**

In `apps/macos/Runnir/Features/Desktop/ScenarioFlowViews.swift`, `node(_:lane:)`, after the `if job.manual || waiting { ... }` block:

```swift
            if JobPermissionsText.lacks(job.permissions) {
                Image(systemName: "exclamationmark.triangle.fill").font(.system(size: 10)).foregroundStyle(RunnirTheme.warning)
                    .help("The called workflow asks for more permissions than this job gives")
                    .accessibilityLabel("The called workflow asks for more permissions than this job gives")
            }
```

In `hint(_:matched:read:start:)`, the first line:

```swift
        if !job.skipped.isEmpty { return "Does not run in this scenario: \(job.skipped)" }
```

becomes:

```swift
        let permissions = job.permissions.map(JobPermissionsText.lines) ?? []
        // A skipped job still fails the run at startup when its called
        // workflow asks for too much, so its permissions are said too.
        if !job.skipped.isEmpty { return (["Does not run in this scenario: \(job.skipped)"] + permissions).joined(separator: "\n") }
```

and, before `lines.append(PipelineLayout.hint(for: job.job, ...))`:

```swift
        lines.append(contentsOf: permissions)
```

- [ ] **Step 6: Run the tests**

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests/JobPermissionsTextTests -only-testing:RunnirTests/ScenarioFlowTests 2>&1 | grep -E "error:|✘|Test run|\*\* TEST"`
Expected: `** TEST SUCCEEDED **`.

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests 2>&1 | grep -E "✘|Test run with|\*\* TEST"`
Expected: `** TEST SUCCEEDED **` (`DropdownTests` and `PointerCoverageTests` included).

- [ ] **Step 7: Commit**

```bash
git add apps/macos/Runnir/IPC/CoreWorkspaceModels.swift apps/macos/Runnir/IPC/GRPCCoreService.swift apps/macos/Runnir/Features/Desktop/JobPermissionsText.swift apps/macos/Runnir/Features/Desktop/ScenarioFlowViews.swift apps/macos/Runnir.xcodeproj/project.pbxproj apps/macos/RunnirTests/ScenarioFlowTests.swift
git commit -S -m "App: a job's node says its token permissions and marks a called workflow that asks for more"
```

---

### Task 4: Docs and the final check

**Files:**
- Modify: `docs/product/mvp-implementation-checklist.md` (a B38 row in the Progress table after the B37 row)
- Modify: `docs/product/implementation-status.md` (after the B37 line)

**Interfaces:**
- Consumes: everything above.
- Produces: docs only.

- [ ] **Step 1: The checklist row**

In `docs/product/mvp-implementation-checklist.md`, after the row that starts `| B37 | What is deployed, in a Deployments section`:

```markdown
| B38 | Permissions preflight, in the Overview pipeline ([spec](../superpowers/specs/2026-12-20-permissions-preflight-design.md)): `GetFlow` gives each job the `GITHUB_TOKEN` permissions its workflow file sets (the job's block, else the workflow's, else the repository's default, stated as unknown), and for a job calling a reusable workflow of the repository what that workflow asks for and which scopes the job lacks; a node lacking scopes carries a warning mark; no network; covered by Core and app tests | Real runs on GitHub: a reusable workflow that fails at startup for lack of a permission, and one that gets enough |
```

- [ ] **Step 2: Implementation status**

In `docs/product/implementation-status.md`, after the line that starts `- A Deployments section shows each environment`:

```markdown
- Each job of the Overview pipeline says its token permissions and where they come from: set on the job, on the workflow, or the repository's default on GitHub, which Runnir does not read (B38). A job calling a reusable workflow of the repository also says what that workflow asks for, and a node lacking scopes carries a warning mark naming them; a workflow in another repository is said to be unknown without the network. Read from the workflow files only. Covered by Core and app tests; not yet tried against a run GitHub fails at startup.
```

- [ ] **Step 3: The whole check**

Run: `cd core && go test ./... && go vet ./... && go build ./...`
Expected: PASS, no vet output.

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash build 2>&1 | grep -E "\*\* BUILD"`
Expected: `** BUILD SUCCEEDED **`

Then sign and launch the dev build (`RUNNIR_BUILD=dev scripts/sign-dev-build.sh build/crash/Build/Products/Debug/Runnir.app`, `open` it), open the Overview of a workspace whose workflow calls a local reusable workflow, hover a job node and check the Permissions lines; quit the dev build afterwards.

- [ ] **Step 4: Commit**

```bash
git add docs/product/mvp-implementation-checklist.md docs/product/implementation-status.md
git commit -S -m "Docs: B38 is built"
```

---

## Not in this plan

- Reading the repository's or the organization's default token setting on GitHub.
- Following reusable workflows in other repositories or more than one level deep.
- The read-only token of a pull request from a fork, and `pull_request_target`.
- Suggesting or writing a `permissions:` block.
