# Global search: files, jobs, settings items and one local run (B43) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The global search finds jobs and lines of workflow files, opens a setting at its item, and opens one particular local run, which the Local run tab can now choose from a list.

**Architecture:** A pure Go package `workflowsearch` reads a folder's `.github/workflows` files and matches jobs and lines; `SearchWorkspaces` runs it per workspace with the folder from the folder index. A new RPC `ListLocalRuns` shares the merge of history and held runs with the MCP tool. The app maps the new hits to results with new destinations, anchors settings rows for `ScrollViewReader`, and keeps a viewed past local run apart from the workspace's current run.

**Tech Stack:** Go 1.27 (Core, gRPC), proto3 with `scripts/generate-contracts.sh`, Swift 6 / SwiftUI / Observation, Swift Testing.

Spec: [2026-12-20-global-search-rest-design.md](../specs/2026-12-20-global-search-rest-design.md).

## Global Constraints

- Files searched: `.github/workflows/*.yml` and `*.yaml`; a file over 512 KB is skipped.
- Only plain words of the query apply to files; a qualifier-only query gives no file hits.
- Line text is cut to 200 characters around the first word.
- Per-kind limit as now: 8 by default, 50 at most, counted for jobs and lines separately.
- `files_problem` text: "Its workflow files could not be read; names are searched only."
- `ListLocalRuns`: default limit 50, at most 200.
- Gone-output note: "Runnir keeps the output of the last 20 local runs until Runnir Core restarts."
- A setting's mark lasts about 1.5 seconds.
- Runnir's own dropdowns only (`DropdownPicker`); no SwiftUI `Menu`, `.popover` or menu `Picker`.
- No backward compatibility before v1.0.0: change contracts in place.
- Signed commits (`git commit -S`), no AI attribution in commits, code or docs.
- App builds and tests use `-derivedDataPath build/crash`.
- Core checks from `core/`: `go test ./...`, `go vet ./...`, `go build ./...`, gofmt clean.
- Contracts regenerate with: `PATH="$HOME/.cache/runnir-swift-plugins/swift-protobuf/.build/out/Products/Release:$HOME/.cache/runnir-swift-plugins/grpc-swift-protobuf/.build/out/Products/Release:$PATH" scripts/generate-contracts.sh` (from the repo root).

---

### Task 1: `workflowsearch` package

**Files:**
- Create: `core/internal/workflowsearch/workflowsearch.go`
- Test: `core/internal/workflowsearch/workflowsearch_test.go`

**Interfaces:**
- Consumes: `scanner.ReadWorkflowFiles(ctx, root) ([]scanner.WorkflowFile, error)`, `flow.Parse(path, data) flow.Workflow`, `runsearch.Query` (`Words`, `MatchFields`).
- Produces: `workflowsearch.Search(ctx context.Context, root string, q runsearch.Query, perKind int) (Hits, error)`; `Hits{Jobs []Job; JobsMatched int; Lines []Line; LinesMatched int}`; `Job{Path, WorkflowName, JobID, JobName string; Line int}`; `Line{Path string; Line int; Text string}`; `MaxFileBytes = 512 << 10`.

- [ ] **Step 1: Write the failing tests**

```go
package workflowsearch

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"runnir/core/internal/runsearch"
)

const ci = `name: CI
on: push
jobs:
  build:
    name: Build app
    runs-on: ubuntu-latest
    steps:
      - run: make build
  test:
    runs-on: ubuntu-latest
    with:
      build: yes
    steps:
      - run: go test ./...
`

func folder(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, ".github", "workflows")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestJobsByIDAndName(t *testing.T) {
	root := folder(t, map[string]string{"ci.yml": ci})
	hits, err := Search(context.Background(), root, runsearch.Parse("build"), 8)
	if err != nil {
		t.Fatal(err)
	}
	if hits.JobsMatched != 1 || hits.Jobs[0] != (Job{Path: ".github/workflows/ci.yml", WorkflowName: "CI", JobID: "build", JobName: "Build app", Line: 4}) {
		t.Fatalf("jobs = %+v", hits)
	}
	hits, _ = Search(context.Background(), root, runsearch.Parse("test"), 8)
	if hits.JobsMatched != 1 || hits.Jobs[0].JobID != "test" || hits.Jobs[0].Line != 9 {
		t.Fatalf("by id = %+v", hits.Jobs)
	}
}

func TestLinesWithNumbers(t *testing.T) {
	root := folder(t, map[string]string{"ci.yml": ci})
	hits, _ := Search(context.Background(), root, runsearch.Parse("go test"), 8)
	if hits.LinesMatched != 1 || hits.Lines[0] != (Line{Path: ".github/workflows/ci.yml", Line: 14, Text: "- run: go test ./..."}) {
		t.Fatalf("lines = %+v", hits.Lines)
	}
}

func TestQualifiersOnlyFindNothing(t *testing.T) {
	root := folder(t, map[string]string{"ci.yml": ci})
	hits, err := Search(context.Background(), root, runsearch.Parse("branch:main"), 8)
	if err != nil || hits.JobsMatched+hits.LinesMatched != 0 {
		t.Fatalf("hits = %+v, %v", hits, err)
	}
}

func TestLargeFileSkippedAndBrokenFileGivesLines(t *testing.T) {
	big := "name: Big\n" + strings.Repeat("# needle\n", MaxFileBytes/9+1)
	root := folder(t, map[string]string{"big.yml": big, "broken.yaml": "jobs: [needle\n"})
	hits, err := Search(context.Background(), root, runsearch.Parse("needle"), 8)
	if err != nil {
		t.Fatal(err)
	}
	if hits.JobsMatched != 0 || hits.LinesMatched != 1 || hits.Lines[0].Path != ".github/workflows/broken.yaml" {
		t.Fatalf("hits = %+v", hits)
	}
}

func TestLimitsCountEveryMatch(t *testing.T) {
	root := folder(t, map[string]string{"ci.yml": ci})
	hits, _ := Search(context.Background(), root, runsearch.Parse("runs-on"), 1)
	if len(hits.Lines) != 1 || hits.LinesMatched != 2 {
		t.Fatalf("lines = %+v", hits)
	}
}

func TestLongLineIsCutAroundTheWord(t *testing.T) {
	line := "      - run: echo " + strings.Repeat("a", 300) + " needle " + strings.Repeat("b", 300)
	root := folder(t, map[string]string{"ci.yml": "name: CI\n" + line + "\n"})
	hits, _ := Search(context.Background(), root, runsearch.Parse("needle"), 8)
	text := hits.Lines[0].Text
	if !strings.Contains(text, "needle") || len([]rune(text)) > 202 || !strings.HasPrefix(text, "…") || !strings.HasSuffix(text, "…") {
		t.Fatalf("text = %q", text)
	}
}

func TestMissingFolderIsAnError(t *testing.T) {
	if _, err := Search(context.Background(), filepath.Join(t.TempDir(), "gone"), runsearch.Parse("x"), 8); err == nil {
		t.Fatal("a missing folder must be an error")
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `cd core && go test ./internal/workflowsearch/`
Expected: FAIL, `undefined: Search`.

- [ ] **Step 3: Write the package**

```go
// Package workflowsearch finds jobs and lines of a folder's workflow files
// for the global search (B43). It reads the files as they are on disk now,
// not from Git, and only by the plain words of a query.
package workflowsearch

import (
	"context"
	"errors"
	"os"
	"strings"
	"unicode/utf8"

	"runnir/core/internal/flow"
	"runnir/core/internal/runsearch"
	"runnir/core/internal/scanner"
)

// MaxFileBytes: a larger workflow file is not searched.
const MaxFileBytes = 512 << 10

// maxText bounds the text of a line hit, in characters.
const maxText = 200

type Job struct {
	Path, WorkflowName, JobID, JobName string
	// Line is where the job's key is, from 1; 0 when it was not found.
	Line int
}

type Line struct {
	Path string
	Line int
	Text string
}

type Hits struct {
	Jobs         []Job
	JobsMatched  int
	Lines        []Line
	LinesMatched int
}

// Search matches every plain word of q against the jobs (id and name) and
// the lines of the workflow files under root. A folder that is missing or
// cannot be read is an error.
func Search(ctx context.Context, root string, q runsearch.Query, perKind int) (Hits, error) {
	var hits Hits
	if info, err := os.Stat(root); err != nil {
		return hits, err
	} else if !info.IsDir() {
		return hits, errors.New("not a folder")
	}
	if len(q.Words) == 0 {
		return hits, nil
	}
	files, err := scanner.ReadWorkflowFiles(ctx, root)
	if err != nil {
		return hits, err
	}
	for _, file := range files {
		if file.Problem != "" || len(file.Data) > MaxFileBytes {
			continue
		}
		lines := strings.Split(string(file.Data), "\n")
		if workflow := flow.Parse(file.ID, file.Data); workflow.ParseError == "" {
			for _, job := range workflow.Jobs {
				if !q.MatchFields(0, job.ID, job.Name) {
					continue
				}
				hits.JobsMatched++
				if len(hits.Jobs) < perKind {
					hits.Jobs = append(hits.Jobs, Job{Path: file.ID, WorkflowName: workflow.Name, JobID: job.ID, JobName: job.Name,
						Line: jobLine(lines, job.ID)})
				}
			}
		}
		for i, text := range lines {
			text = strings.TrimRight(text, "\r")
			if !q.MatchFields(0, text) {
				continue
			}
			hits.LinesMatched++
			if len(hits.Lines) < perKind {
				hits.Lines = append(hits.Lines, Line{Path: file.ID, Line: i + 1, Text: excerpt(text, q.Words[0])})
			}
		}
	}
	return hits, nil
}

// jobLine finds a job's key: the first key at the indent of the first key
// under the top-level jobs:.
func jobLine(lines []string, id string) int {
	inJobs, jobIndent := false, -1
	for i, raw := range lines {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		key, _, _ := strings.Cut(trimmed, ":")
		if indent == 0 {
			inJobs, jobIndent = key == "jobs", -1
			continue
		}
		if !inJobs {
			continue
		}
		if jobIndent < 0 {
			jobIndent = indent
		}
		if indent == jobIndent && strings.Trim(key, `"'`) == id {
			return i + 1
		}
	}
	return 0
}

// excerpt is the line without its indent, cut to maxText characters around
// the first place word is in it.
func excerpt(text, word string) string {
	text = strings.TrimSpace(text)
	runes := []rune(text)
	if len(runes) <= maxText {
		return text
	}
	lowered := strings.ToLower(text)
	start := 0
	if at := strings.Index(lowered, word); at > 0 {
		start = max(0, utf8.RuneCountInString(lowered[:at])-maxText/4)
	}
	end := min(len(runes), start+maxText)
	start = max(0, end-maxText)
	out := string(runes[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(runes) {
		out += "…"
	}
	return out
}
```

- [ ] **Step 4: Run the tests**

Run: `cd core && go test ./internal/workflowsearch/ && gofmt -l internal/workflowsearch`
Expected: PASS, no files listed. If the line numbers in the fixtures are off by one, count the fixture's lines again and fix the test, not the code.

- [ ] **Step 5: Commit**

```bash
git add core/internal/workflowsearch
git commit -S -m "Core: find jobs and lines of a folder's workflow files"
```

---

### Task 2: File hits in `SearchWorkspaces`

**Files:**
- Modify: `contracts/grpc/runnir/core/v1/runnir_core.proto` (`WorkspaceSearchHits`, new `SearchedJob`, `SearchedFileLine`)
- Regenerate: `core/internal/gen/...`, `apps/macos/Runnir/IPC/Generated/...`
- Modify: `core/internal/workspace/index.go` (add `FolderOf`)
- Modify: `core/internal/server/search.go`
- Test: `core/internal/workspace/index_test.go` (or the file that tests `Index`), `core/internal/server/search_test.go`

**Interfaces:**
- Consumes: Task 1's `workflowsearch.Search`.
- Produces: `(*workspace.Index).FolderOf(id string) (string, bool, error)`; proto fields `WorkspaceSearchHits.jobs = 14`, `jobs_matched = 15`, `file_lines = 16`, `file_lines_matched = 17`, `files_problem = 18`; `SearchedJob{workflow_path = 1, workflow_name = 2, job_id = 3, job_name = 4, line = 5}`; `SearchedFileLine{workflow_path = 1, line = 2, text = 3}`.

- [ ] **Step 1: Proto**

In `WorkspaceSearchHits`, after `local_runs_matched = 13`:

```proto
  // Jobs of the workflow files in the workspace's folder, by id or name.
  repeated SearchedJob jobs = 14;
  uint32 jobs_matched = 15;
  // Lines of those files.
  repeated SearchedFileLine file_lines = 16;
  uint32 file_lines_matched = 17;
  // Why the folder's files could not be searched; the other hits stay.
  string files_problem = 18;
```

After `SearchedLocalRun`:

```proto
// A job of a workflow file the global search found.
message SearchedJob {
  string workflow_path = 1;
  string workflow_name = 2;
  string job_id = 3;
  string job_name = 4;
  // Where the job's key is in the file, from 1; 0 when unknown.
  uint32 line = 5;
}

// A line of a workflow file the global search found.
message SearchedFileLine {
  string workflow_path = 1;
  uint32 line = 2;
  // The line without its indent, cut to 200 characters around the match.
  string text = 3;
}
```

Run the generate command from Global Constraints. Expected: Go and Swift generated files change, nothing else.

- [ ] **Step 2: Failing test for `FolderOf`**

Add to the `Index` tests in `core/internal/workspace` (find them with `grep -ln "OpenIndex" core/internal/workspace/*_test.go`):

```go
func TestFolderOfFindsTheRecordedFolder(t *testing.T) {
	index := OpenIndex(t.TempDir())
	folder := t.TempDir()
	id := "7ce88ff0-5c16-43b3-8f20-8e33e852b019"
	if err := index.Record(folder, id); err != nil {
		t.Fatal(err)
	}
	got, ok, err := index.FolderOf(id)
	resolved, _ := filepath.EvalSymlinks(folder)
	if err != nil || !ok || got != resolved {
		t.Fatalf("FolderOf = %q, %v, %v", got, ok, err)
	}
	if _, ok, _ := index.FolderOf("8ce88ff0-5c16-43b3-8f20-8e33e852b019"); ok {
		t.Fatal("an id without a folder has none")
	}
	if _, ok, _ := OpenIndex("").FolderOf(id); ok {
		t.Fatal("an index in memory keeps nothing")
	}
}
```

Run: `cd core && go test ./internal/workspace/ -run FolderOf`. Expected: FAIL, `index.FolderOf undefined`.

- [ ] **Step 3: `FolderOf`**

In `core/internal/workspace/index.go` after `Lookup`:

```go
// FolderOf is a folder the index gives the id, for the global search to read
// a closed workspace's files. When several do (a folder that moved), the
// first that still exists, in name order.
func (i *Index) FolderOf(id string) (string, bool, error) {
	if i.dataDir == "" {
		return "", false, nil
	}
	normalized, ok := store.NormalizeWorkspaceID(id)
	if !ok {
		return "", false, nil
	}
	file, err := i.read()
	if err != nil {
		return "", false, err
	}
	var folders []string
	for folder, owner := range file.Folders {
		if owner == normalized {
			folders = append(folders, folder)
		}
	}
	sort.Strings(folders)
	for _, folder := range folders {
		if info, err := os.Stat(folder); err == nil && info.IsDir() {
			return folder, true, nil
		}
	}
	if len(folders) > 0 {
		return folders[0], true, nil
	}
	return "", false, nil
}
```

Add `"sort"` to the imports. Run the test again: PASS.

- [ ] **Step 4: Failing server test**

In `core/internal/server/search_test.go`:

```go
func TestSearchWorkspacesFindsJobsAndLinesOfTheFolder(t *testing.T) {
	data := t.TempDir()
	path := socketPath(t)
	stop := startWith(t, path, Options{DataDir: data})
	t.Cleanup(func() { _ = stop() })
	client := connect(t, path)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".github", "workflows"), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "name: CI\non: push\njobs:\n  lint:\n    runs-on: ubuntu-latest\n    steps:\n      - run: golangci-lint run\n"
	if err := os.WriteFile(filepath.Join(root, ".github", "workflows", "ci.yml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	const open, gone = "5ce88ff0-5c16-43b3-8f20-8e33e852b019", "6ce88ff0-5c16-43b3-8f20-8e33e852b019"
	if _, err := client.OpenRepository(ctx, &corev1.OpenRepositoryRequest{Path: root, WorkspaceId: open}); err != nil {
		t.Fatal(err)
	}
	found, err := client.SearchWorkspaces(ctx, &corev1.SearchWorkspacesRequest{Query: "lint", WorkspaceIds: []string{open, gone}})
	if err != nil || len(found.Workspaces) != 2 {
		t.Fatalf("found = %v, %v", found, err)
	}
	hits := found.Workspaces[0]
	if hits.JobsMatched != 1 || hits.Jobs[0].JobId != "lint" || hits.Jobs[0].WorkflowName != "CI" || hits.Jobs[0].Line != 4 {
		t.Fatalf("jobs = %v", hits.Jobs)
	}
	if hits.FileLinesMatched != 2 || hits.FileLines[1].Line != 7 || hits.FileLines[1].Text != "- run: golangci-lint run" {
		t.Fatalf("lines = %v", hits.FileLines)
	}
	if hits.FilesProblem != "" {
		t.Fatalf("problem = %q", hits.FilesProblem)
	}
	if found.Workspaces[1].FilesProblem == "" {
		t.Fatal("a workspace without a folder says its files could not be read")
	}
	none, _ := client.SearchWorkspaces(ctx, &corev1.SearchWorkspacesRequest{Query: "branch:main", WorkspaceIds: []string{open}})
	if len(none.Workspaces[0].Jobs)+len(none.Workspaces[0].FileLines) != 0 || none.Workspaces[0].FilesProblem != "" {
		t.Fatalf("a qualifier-only query = %v", none.Workspaces[0])
	}
}
```

Add `context`, `os`, `path/filepath` to the test imports if missing. Run: `cd core && go test ./internal/server/ -run FindsJobsAndLines`. Expected: FAIL (fields empty).

- [ ] **Step 5: Server**

In `core/internal/server/search.go`, in `SearchWorkspaces`, after `out` is built and before the `for _, w := range found` loop, read the files in parallel:

```go
	files := make([]workflowsearch.Hits, len(found))
	problems := make([]string, len(found))
	if len(q.Words) > 0 {
		perKind := int(request.GetLimitPerKind())
		if perKind <= 0 {
			perKind = workspace.DefaultKindLimit
		}
		perKind = min(perKind, workspace.MaxKindLimit)
		parallel.Each(len(found), 4, func(i int) {
			folder, ok, err := s.folders.FolderOf(found[i].WorkspaceID)
			if err == nil && ok {
				files[i], err = workflowsearch.Search(ctx, folder, q, perKind)
			}
			if err != nil || !ok {
				problems[i] = "Its workflow files could not be read; names are searched only."
			}
		})
	}
```

Change the loop to `for i, w := range found {` and, after `hits` is built:

```go
		hits.FilesProblem = problems[i]
		hits.JobsMatched, hits.FileLinesMatched = uint32(files[i].JobsMatched), uint32(files[i].LinesMatched)
		for _, job := range files[i].Jobs {
			hits.Jobs = append(hits.Jobs, &corev1.SearchedJob{WorkflowPath: job.Path, WorkflowName: job.WorkflowName,
				JobId: job.JobID, JobName: job.JobName, Line: uint32(job.Line)})
		}
		for _, line := range files[i].Lines {
			hits.FileLines = append(hits.FileLines, &corev1.SearchedFileLine{WorkflowPath: line.Path, Line: uint32(line.Line), Text: line.Text})
		}
```

Imports: `runnir/core/internal/parallel`, `runnir/core/internal/workflowsearch`. Leave `problems[i]` empty for a workspace whose database `Problem` is set too: the app already lists it as unreadable.

- [ ] **Step 6: Run the Core checks**

Run: `cd core && go test ./... && go vet ./... && go build ./... && gofmt -l .`
Expected: all pass, gofmt lists nothing.

- [ ] **Step 7: Commit**

```bash
git add contracts core apps/macos/Runnir/IPC/Generated
git commit -S -m "Core: the global search finds jobs and lines of each workspace's workflow files"
```

---

### Task 3: `ListLocalRuns`

**Files:**
- Modify: `contracts/grpc/runnir/core/v1/runnir_core.proto` (rpc and messages); regenerate
- Modify: `core/internal/mcptools/tools.go` (`LocalRunSummary.OutputKept`)
- Modify: `core/internal/server/mcp.go` (move the merge to a `service` method)
- Modify: `core/internal/server/localruns.go` (the RPC)
- Test: `core/internal/server/locallist_test.go` (new)

**Interfaces:**
- Produces: `rpc ListLocalRuns(ListLocalRunsRequest) returns (ListLocalRunsResponse)`; `ListLocalRunsRequest{repository_id = 1, limit = 2}`; `ListLocalRunsResponse{repeated ListedLocalRun runs = 1}`; `ListedLocalRun{execution_id = 1, scenario = 2, workflow_paths = 3, state = 4, message = 5, started_at = 6, finished_at = 7, output_kept = 8}`; Go `(*service).localRunSummaries(ctx, repositoryID string, limit int) ([]mcptools.LocalRunSummary, error)`.

- [ ] **Step 1: Proto**

After the `GetLocalRunOutput` rpc:

```proto
  // A workspace's local runs, newest first: the saved history and the runs
  // the Core holds, with whether it still holds each one's output.
  rpc ListLocalRuns(ListLocalRunsRequest) returns (ListLocalRunsResponse);
```

Messages, next to `GetLocalRunOutputRequest`:

```proto
message ListLocalRunsRequest {
  string repository_id = 1;
  // 0: 50; at most 200.
  uint32 limit = 2;
}

message ListLocalRunsResponse {
  repeated ListedLocalRun runs = 1;
}

message ListedLocalRun {
  string execution_id = 1;
  // The scenario's title: "Pull request → main".
  string scenario = 2;
  repeated string workflow_paths = 3;
  // "queued", "running", "succeeded", "failed", "cancelled" or "interrupted".
  string state = 4;
  string message = 5;
  google.protobuf.Timestamp started_at = 6;
  google.protobuf.Timestamp finished_at = 7;
  // GetLocalRunOutput still answers for it: the Core keeps the output of
  // the last 20 runs until it restarts.
  bool output_kept = 8;
}
```

Regenerate. The Go build now fails until the RPC exists: that is the failing state.

- [ ] **Step 2: Failing test**

Create `core/internal/server/locallist_test.go`; the merge is tested on the `service` directly, as `events_test.go` builds one:

```go
//go:build !windows

package server

import (
	"context"
	"testing"
	"time"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/localrun"
	"runnir/core/internal/store"
	"runnir/core/internal/workspace"
)

func TestListLocalRunsMergesHistoryAndHeldRuns(t *testing.T) {
	workspaces := workspace.New(workspace.Options{})
	t.Cleanup(workspaces.Shutdown)
	noRemote := func() (workspace.Target, corev1.GithubAccess) {
		return workspace.Target{}, corev1.GithubAccess_GITHUB_ACCESS_NO_REMOTE
	}
	rt, err := workspaces.Attach("5ce88ff0-5c16-43b3-8f20-8e33e852b019", "repo_1", noRemote)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	for i, id := range []string{"old", "new"} {
		if err := rt.Store().RecordLocalRun(context.Background(), store.LocalRun{
			ExecutionID: id, Scenario: "Push to main", State: store.LocalFailed, StartedAt: at.Add(time.Duration(i) * time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
	}
	outputs := localrun.NewOutputs()
	outputs.Create("new", "repo_1", localrun.Plan{}, "", "")
	svc := &service{workspaces: workspaces, localOutputs: outputs}

	runs, err := svc.localRunSummaries(context.Background(), "repo_1", 50)
	if err != nil || len(runs) != 2 || runs[0].ExecutionID != "new" || !runs[0].OutputKept || runs[1].OutputKept {
		t.Fatalf("runs = %+v, %v", runs, err)
	}
	one, _ := svc.localRunSummaries(context.Background(), "repo_1", 1)
	if len(one) != 1 || one[0].ExecutionID != "new" {
		t.Fatalf("limit = %+v", one)
	}
}
```

Check the names before running: the service's fields are `workspaces` and `localOutputs` (`internal/server/server.go` near line 180); `store.LocalFailed` is the state the workspace search test uses; `localrun.Plan{}` is the zero plan (`Create`'s third argument). Fix a name that differs, not the test's meaning.

Run: `cd core && go test ./internal/server/ -run ListLocalRuns`. Expected: FAIL to compile (`localRunSummaries` undefined).

- [ ] **Step 3: Share the merge**

In `core/internal/mcptools/tools.go`, add to `LocalRunSummary`:

```go
	// OutputKept: the Core still holds the run's output.
	OutputKept bool
```

In `core/internal/server/mcp.go`, rename the body of `mcpCore.LocalRuns` into a method on `*service`, set `OutputKept: true` for every run found in `held`, and make `mcpCore.LocalRuns` call it:

```go
func (c mcpCore) LocalRuns(ctx context.Context, repositoryID string, limit int) ([]mcptools.LocalRunSummary, error) {
	return c.localRunSummaries(ctx, repositoryID, limit)
}

// localRunSummaries merges the workspace's history with the runs the Core
// holds: the history knows every run, the Core who started the recent ones
// and their output.
func (s *service) localRunSummaries(ctx context.Context, repositoryID string, limit int) ([]mcptools.LocalRunSummary, error) {
	// the former body of mcpCore.LocalRuns, with c replaced by s, and:
	//   in the history loop, when held has the run: summary.OutputKept = true
	//   for each run left in held: OutputKept: true
}
```

- [ ] **Step 4: The RPC**

In `core/internal/server/localruns.go`:

```go
const defaultListedLocalRuns, maxListedLocalRuns = 50, 200

func (s *service) ListLocalRuns(ctx context.Context, request *corev1.ListLocalRunsRequest) (*corev1.ListLocalRunsResponse, error) {
	if _, err := s.repositories.Get(request.GetRepositoryId()); err != nil {
		return nil, rpcError(err)
	}
	limit := int(request.GetLimit())
	if limit <= 0 {
		limit = defaultListedLocalRuns
	}
	runs, err := s.localRunSummaries(ctx, request.GetRepositoryId(), min(limit, maxListedLocalRuns))
	if err != nil {
		return nil, err
	}
	out := &corev1.ListLocalRunsResponse{}
	for _, r := range runs {
		out.Runs = append(out.Runs, &corev1.ListedLocalRun{
			ExecutionId: r.ExecutionID, Scenario: r.Scenario, WorkflowPaths: r.Workflows, State: r.State, Message: r.Message,
			StartedAt: timestamp(r.StartedAt), FinishedAt: timestamp(r.FinishedAt), OutputKept: r.OutputKept,
		})
	}
	return out, nil
}
```

- [ ] **Step 5: Run the Core checks**

Run: `cd core && go test ./... && go vet ./... && go build ./... && gofmt -l .`
Expected: pass; the MCP tests still pass (the tool's text does not print `OutputKept`).

- [ ] **Step 6: Commit**

```bash
git add contracts core apps/macos/Runnir/IPC/Generated
git commit -S -m "Core: list a workspace's local runs and whether their output is kept"
```

---

### Task 4: App IPC for file hits and the local run list

**Files:**
- Modify: `apps/macos/Runnir/IPC/CoreWorkspaceModels.swift`
- Modify: `apps/macos/Runnir/IPC/CoreService.swift`
- Modify: `apps/macos/Runnir/IPC/GRPCCoreService.swift`
- Modify: `apps/macos/Runnir/IPC/CoreHub.swift`
- Modify: `apps/macos/RunnirTests/CoreHubTests.swift` (fake)
- Test: `apps/macos/RunnirTests/RunLinkMappingTests.swift` (mapping tests live there)

**Interfaces:**
- Consumes: the proto of Tasks 2 and 3.
- Produces: `CoreSearchedJob{workflowPath, workflowName, jobID, jobName: String; line: Int}`, `CoreSearchedFileLine{workflowPath: String; line: Int; text: String}`; `CoreWorkspaceHits.jobs`, `.jobsMatched`, `.fileLines`, `.fileLinesMatched`, `.filesProblem: String?`; `CoreListedLocalRun{executionID, scenario: String; workflowPaths: [String]; state, message: String; startedAt, finishedAt: Date?; outputKept: Bool}`; `CoreServicing.listLocalRuns(repositoryID: String, limit: Int) async throws -> [CoreListedLocalRun]` (default implementation throws `.unavailable`); `CoreHub.listLocalRuns(workspaceID: UUID) async -> [CoreListedLocalRun]?`; `FakeCore.listedLocalRuns: [CoreListedLocalRun]`.

- [ ] **Step 1: Failing mapping test**

In `RunLinkMappingTests.swift`:

```swift
    @Test func workspaceHitsMapJobsLinesAndTheFilesProblem() throws {
        let id = UUID()
        let hits = Runnir_Core_V1_WorkspaceSearchHits.with {
            $0.workspaceID = id.uuidString.lowercased()
            $0.jobs = [.with { $0.workflowPath = ".github/workflows/ci.yml"; $0.workflowName = "CI"; $0.jobID = "lint"; $0.jobName = "Lint"; $0.line = 4 }]
            $0.jobsMatched = 3
            $0.fileLines = [.with { $0.workflowPath = ".github/workflows/ci.yml"; $0.line = 7; $0.text = "- run: make lint" }]
            $0.fileLinesMatched = 1
            $0.filesProblem = "Its workflow files could not be read; names are searched only."
        }
        let mapped = try #require(GRPCCoreService.map(hits))
        #expect(mapped.jobs == [CoreSearchedJob(workflowPath: ".github/workflows/ci.yml", workflowName: "CI", jobID: "lint", jobName: "Lint", line: 4)])
        #expect(mapped.jobsMatched == 3 && mapped.fileLinesMatched == 1)
        #expect(mapped.fileLines == [CoreSearchedFileLine(workflowPath: ".github/workflows/ci.yml", line: 7, text: "- run: make lint")])
        #expect(mapped.filesProblem == "Its workflow files could not be read; names are searched only.")
    }

    @Test func listedLocalRunsMap() {
        let run = GRPCCoreService.map(Runnir_Core_V1_ListedLocalRun.with {
            $0.executionID = "exec_1"; $0.scenario = "Push to main"; $0.workflowPaths = [".github/workflows/ci.yml"]
            $0.state = "failed"; $0.message = "Docker is not running"; $0.outputKept = true
            $0.startedAt = .init(date: Date(timeIntervalSince1970: 100))
        })
        #expect(run == CoreListedLocalRun(executionID: "exec_1", scenario: "Push to main", workflowPaths: [".github/workflows/ci.yml"],
                                          state: "failed", message: "Docker is not running", startedAt: Date(timeIntervalSince1970: 100),
                                          finishedAt: nil, outputKept: true))
    }
```

- [ ] **Step 2: Models**

In `CoreWorkspaceModels.swift`, add to `CoreWorkspaceHits` after `localRunsMatched`:

```swift
    var jobs: [CoreSearchedJob] = []
    var jobsMatched = 0
    var fileLines: [CoreSearchedFileLine] = []
    var fileLinesMatched = 0
    /// Why the folder's workflow files could not be searched; nil when they were.
    var filesProblem: String?
```

and after `CoreSearchedLocalRun`:

```swift
/// A job of a workflow file the global search found.
struct CoreSearchedJob: Equatable, Sendable {
    let workflowPath: String
    let workflowName: String
    let jobID: String
    let jobName: String
    /// Where its key is in the file, from 1; 0 when unknown.
    let line: Int
}

/// A line of a workflow file the global search found.
struct CoreSearchedFileLine: Equatable, Sendable {
    let workflowPath: String
    let line: Int
    let text: String
}

/// One of a workspace's local runs, for the Local run tab's list.
struct CoreListedLocalRun: Equatable, Identifiable, Sendable {
    let executionID: String
    var id: String { executionID }
    let scenario: String
    let workflowPaths: [String]
    /// "queued", "running", "succeeded", "failed", "cancelled" or "interrupted".
    let state: String
    let message: String
    let startedAt: Date?
    let finishedAt: Date?
    /// Runnir Core still holds its output.
    let outputKept: Bool
}
```

- [ ] **Step 3: Service, mapping, hub, fake**

`CoreService.swift`, in the protocol next to `localRunOutput`:

```swift
    /// A workspace's local runs, newest first, at most `limit`.
    func listLocalRuns(repositoryID: String, limit: Int) async throws -> [CoreListedLocalRun]
```

and in `extension CoreServicing`:

```swift
    func listLocalRuns(repositoryID: String, limit: Int) async throws -> [CoreListedLocalRun] {
        throw CoreServiceError.unavailable
    }
```

`GRPCCoreService.swift`: in `map(_ hits:)` add the arguments after `localRunsMatched:`:

```swift
            localRunsMatched: Int(hits.localRunsMatched),
            jobs: hits.jobs.map {
                CoreSearchedJob(workflowPath: $0.workflowPath, workflowName: $0.workflowName, jobID: $0.jobID, jobName: $0.jobName, line: Int($0.line))
            },
            jobsMatched: Int(hits.jobsMatched),
            fileLines: hits.fileLines.map { CoreSearchedFileLine(workflowPath: $0.workflowPath, line: Int($0.line), text: $0.text) },
            fileLinesMatched: Int(hits.fileLinesMatched),
            filesProblem: hits.filesProblem.isEmpty ? nil : hits.filesProblem)
```

and next to `localRunOutput`:

```swift
    func listLocalRuns(repositoryID: String, limit: Int) async throws -> [CoreListedLocalRun] {
        let response = try await call {
            try await client.listLocalRuns(.with {
                $0.repositoryID = repositoryID
                $0.limit = UInt32(clamping: max(0, limit))
            }, options: Self.options(Self.callTimeout))
        }
        return response.runs.map(Self.map)
    }

    static func map(_ run: Runnir_Core_V1_ListedLocalRun) -> CoreListedLocalRun {
        CoreListedLocalRun(executionID: run.executionID, scenario: run.scenario, workflowPaths: run.workflowPaths, state: run.state,
                           message: run.message, startedAt: run.hasStartedAt ? run.startedAt.date : nil,
                           finishedAt: run.hasFinishedAt ? run.finishedAt.date : nil, outputKept: run.outputKept)
    }
```

`CoreHub.swift`, next to `localRunOutput`:

```swift
    /// The workspace's local runs, newest first; nil when the Core cannot answer.
    func listLocalRuns(workspaceID: UUID) async -> [CoreListedLocalRun]? {
        guard let (service, coreID) = await serviceAndCoreID(workspaceID) else { return nil }
        return try? await service.listLocalRuns(repositoryID: coreID, limit: 50)
    }
```

`CoreHubTests.swift`, in `FakeCore`, next to `localRunOutput`:

```swift
    var listedLocalRuns: [CoreListedLocalRun] = []
    func listLocalRuns(repositoryID: String, limit: Int) async throws -> [CoreListedLocalRun] {
        lock.withLock { Array(listedLocalRuns.prefix(limit)) }
    }
```

(If `listedLocalRuns` must be set across threads, follow the file's `_name` plus `lock.withLock` pattern used by the other fake properties.)

- [ ] **Step 4: Build and run the tests**

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests/RunLinkMappingTests`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add apps/macos/Runnir/IPC apps/macos/RunnirTests
git commit -S -m "App: read job and line hits and the list of local runs from the Core"
```

---

### Task 5: Job and line results, and where they lead

**Files:**
- Modify: `apps/macos/Runnir/Features/Desktop/GlobalSearch.swift`
- Modify: `apps/macos/Runnir/Features/Desktop/GlobalSearchViews.swift` (place line, if it switches over kinds)
- Modify: `apps/macos/Runnir/App/AppState.swift`
- Modify: `apps/macos/Runnir/App/Desktop/DesktopCoordinator.swift` (`open` switch)
- Modify: `apps/macos/Runnir/Features/Desktop/DesktopViews.swift` (take the editor request)
- Test: `apps/macos/RunnirTests/GlobalSearchTests.swift`

**Interfaces:**
- Consumes: Task 4's `CoreWorkspaceHits.jobs`, `.fileLines`, `.filesProblem`.
- Produces: `SearchResult.Kind.job`, `.fileLine`; `SearchDestination.fileLine(path: String, line: Int)`, `SearchDestination.localRun(executionID: String)`; `AppState.editorLineRequest: EditorLineRequest?` with `struct EditorLineRequest: Equatable { let id = UUID(); let path: String; let line: Int }`; `AppState.localRunToShow: String?`.

- [ ] **Step 1: Failing tests**

In `GlobalSearchTests.swift`:

```swift
    @Test func jobsAndLinesAreWorkflowResults() {
        let hits = CoreWorkspaceHits(workspaceID: current, isOpen: true,
                                     jobs: [CoreSearchedJob(workflowPath: ".github/workflows/ci.yml", workflowName: "CI", jobID: "lint", jobName: "Lint", line: 4)],
                                     jobsMatched: 1,
                                     fileLines: [CoreSearchedFileLine(workflowPath: ".github/workflows/ci.yml", line: 7, text: "- run: make lint")],
                                     fileLinesMatched: 1)
        let rows = GlobalSearchModel.results(from: hits, workspaceName: "mobile-app", query: "lint", now: Date())
        let job = rows.first { $0.kind == .job }
        let line = rows.first { $0.kind == .fileLine }
        #expect(job?.title == "Lint" && job?.detail == "CI · ci.yml" && job?.destination == .workflow(path: ".github/workflows/ci.yml"))
        #expect(line?.title == "- run: make lint" && line?.detail == ".github/workflows/ci.yml:7"
                && line?.destination == .fileLine(path: ".github/workflows/ci.yml", line: 7))
        #expect(GlobalSearchModel.Tab.workflows.includes(.job) && GlobalSearchModel.Tab.workflows.includes(.fileLine))
    }

    @Test func aLocalRunResultLeadsToThatRun() {
        let hits = CoreWorkspaceHits(workspaceID: current, isOpen: true,
                                     localRuns: [CoreSearchedLocalRun(executionID: "exec_9", scenario: "Push to main", workflowPaths: [], state: "failed",
                                                                      message: "", startedAt: nil)], localRunsMatched: 1)
        let rows = GlobalSearchModel.results(from: hits, workspaceName: "mobile-app", query: "push", now: Date())
        #expect(rows.first?.destination == .localRun(executionID: "exec_9"))
    }

    @Test func aFileLineAndALocalRunTakeTheWindowThere() {
        let state = AppState()
        state.go(to: .fileLine(path: ".github/workflows/ci.yml", line: 7))
        #expect(state.selectedSection == .workspace && state.workspaceTab == .editor)
        #expect(state.editorLineRequest?.path == ".github/workflows/ci.yml" && state.editorLineRequest?.line == 7)
        state.go(to: .localRun(executionID: "exec_9"))
        #expect(state.workspaceTab == .localRun && state.localRunToShow == "exec_9")
    }

    @Test func aWorkspaceWhoseFilesCannotBeReadSaysSo() async {
        let (model, provider) = await rig()
        provider.core.workspaceSearchResult = CoreWorkspaceSearch(workspaces: [
            CoreWorkspaceHits(workspaceID: current, isOpen: true, filesProblem: "Its workflow files could not be read; names are searched only."),
        ])
        model.update(query: "lint")
        _ = await eventually { model.status == .done }
        #expect(model.unreadable.contains { $0.name == "mobile-app" && $0.reason.contains("workflow files") })
    }
```

Run: `xcodebuild ... test -only-testing:RunnirTests/GlobalSearchTests` (full command as in Global Constraints). Expected: compile failure.

- [ ] **Step 2: Kinds, destinations, results**

`GlobalSearch.swift`:

- `SearchDestination`: keep `case localRuns` (the MCP shows the current run with it) and add:

```swift
    /// A workflow file in the Workspace editor, at a line.
    case fileLine(path: String, line: Int)
    /// One local run in the Workspace section's Local run tab.
    case localRun(executionID: String)
```

- `SearchResult.Kind`: `case run, pullRequest, workflow, job, fileLine, localRun, setting`; titles `"Jobs"`, `"In files"`; symbols `"square.stack.3d.up"` and `"text.magnifyingglass"`.
- `Tab.includes`: `.workflows` is `[.workflow, .job, .fileLine, .localRun].contains(kind)`.
- In `results(from:)`, after the workflows loop:

```swift
        for job in hits.jobs {
            let file = job.workflowPath.split(separator: "/").last.map(String.init) ?? job.workflowPath
            rows.append(SearchResult(id: "job-\(id)-\(job.workflowPath)-\(job.jobID)", kind: .job,
                                     title: job.jobName.isEmpty ? job.jobID : job.jobName,
                                     detail: [job.workflowName.isEmpty ? nil : job.workflowName, file].compactMap { $0 }.joined(separator: " · "),
                                     workspaceID: id, workspaceName: workspaceName, age: nil, outcome: nil,
                                     destination: .workflow(path: job.workflowPath)))
        }
        for line in hits.fileLines {
            rows.append(SearchResult(id: "line-\(id)-\(line.workflowPath)-\(line.line)", kind: .fileLine, title: line.text,
                                     detail: "\(line.workflowPath):\(line.line)",
                                     workspaceID: id, workspaceName: workspaceName, age: nil, outcome: nil,
                                     destination: .fileLine(path: line.workflowPath, line: line.line)))
        }
```

- The local runs loop's destination becomes `.localRun(executionID: run.executionID)`.
- In `apply`, a workspace with `filesProblem` and no `problem` keeps its rows and also adds `unreadable.append((name, filesProblem))`:

```swift
            if let filesProblem = hits.filesProblem { unreadable.append((name, filesProblem)) }
            rows += Self.results(from: hits, workspaceName: name, query: query, now: now())
```

- In `GlobalSearchViews.swift`, if any `switch` over `SearchResult.Kind` or `SearchDestination` stops compiling, give the new cases the same treatment as `.workflow` (kinds) and as `.localRuns` (destinations).

- [ ] **Step 3: AppState and the coordinator**

`AppState.swift`, before `final class AppState`:

```swift
/// A line of a workflow file the global search asks the editor to show.
struct EditorLineRequest: Equatable, Sendable {
    let id = UUID()
    let path: String
    let line: Int
}
```

Fields:

```swift
    /// Set by the global search, taken by the Workspace editor.
    var editorLineRequest: EditorLineRequest?
    /// Set by the global search, taken by the Local run tab.
    var localRunToShow: String?
```

`go(to:)` cases:

```swift
        case .fileLine(let path, let line):
            selectedSection = .workspace
            workspaceTab = .editor
            editorLineRequest = EditorLineRequest(path: path, line: line)
        case .localRun(let executionID):
            selectedSection = .workspace
            workspaceTab = .localRun
            localRunToShow = executionID
```

`DesktopCoordinator.open`: `case .run, .runsList, .workflow, .localRuns, .fileLine, .localRun:`.

- [ ] **Step 4: The editor takes the request**

In `DesktopViews.swift`, on the view that owns `open(_:)`/`openAndLoad(_:)` (the workspace window content), add next to the other `.onChange`/`.task` modifiers of `content`:

```swift
        .task(id: state.editorLineRequest?.id) {
            guard let request = state.editorLineRequest else { return }
            state.editorLineRequest = nil
            let file = LocalWorkflowFile(relativePath: request.path)
            if files.selected?.relativePath != request.path {
                guard await openAndLoad(file) else { return }
            }
            files.reveal(line: request.line)
        }
```

`openAndLoad` asks before leaving a file with unsaved edits; when the line is in the open file, nothing is reloaded, so unsaved edits stay. Check `LocalWorkflowFile(relativePath:)` is the initializer `addConcurrency` uses (it is, at `DesktopViews.swift` near line 900).

- [ ] **Step 5: Run the tests and build**

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests`
Expected: PASS, including `aSearchResultTakesTheWindowToIt` (it still uses `.localRuns`) and the `DesktopStateTests` that open `.localRuns`.

- [ ] **Step 6: Commit**

```bash
git add apps/macos/Runnir apps/macos/RunnirTests
git commit -S -m "App: the global search lists jobs and lines and opens a line in the editor"
```

---

### Task 6: A setting opens at its item

**Files:**
- Modify: `apps/macos/Runnir/Features/Desktop/GlobalSearch.swift` (`.setting` carries the item)
- Modify: `apps/macos/Runnir/Features/Desktop/GlobalSearchViews.swift` (the place line of a setting)
- Modify: `apps/macos/Runnir/Features/Settings/SettingsOverlay.swift` (presentation item, `ScrollViewReader`, `settingsAnchor`)
- Modify: `apps/macos/Runnir/App/Desktop/DesktopCoordinator.swift` (`showSettings(in:section:item:)`)
- Modify the section views that hold an item's row (listed in Step 3)
- Test: `apps/macos/RunnirTests/GlobalSearchTests.swift`, `apps/macos/RunnirTests/DesktopStateTests.swift`

**Interfaces:**
- Produces: `SearchDestination.setting(SettingsSection, item: String?)`; `SettingsPresentation.item: String?`; `DesktopCoordinator.showSettings(in: UUID, section: SettingsSection? = nil, item: String? = nil)`; `View.settingsAnchor(_ id: String) -> some View`; `EnvironmentValues.settingsFocus: String?`.

- [ ] **Step 1: Failing tests**

`GlobalSearchTests.swift`:

```swift
    @Test func aSettingResultNamesItsItem() async {
        let (model, _) = await rig()
        model.update(query: "touch id")
        #expect(model.results.contains { $0.destination == .setting(.runs, item: "touch-id") })
    }

    @Test func everySettingHasAnAnchor() throws {
        let sources = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Runnir")
        let files = try #require(FileManager.default.enumerator(at: sources, includingPropertiesForKeys: nil))
            .compactMap { $0 as? URL }
            .filter { $0.pathExtension == "swift" && !$0.path.contains("/Generated/") }
        let text = try files.map { try String(contentsOf: $0, encoding: .utf8) }.joined()
        let missing = SettingsIndex.items.map(\.id).filter { !text.contains(".settingsAnchor(\"\($0)\")") }
        #expect(missing.isEmpty, "Settings items without .settingsAnchor in their section: \(missing.joined(separator: ", "))")
    }
```

Change line 107's expectation to `.setting(.notifications, item: "notify-checks")` if that test's query finds that item first; otherwise to `if case .setting(.notifications, _) = $0.destination`.

`DesktopStateTests.swift` line ~719: `coordinator.open(.setting(.storage, item: "clear-cache"), ...)` and expect `coordinator.settings?.item == "clear-cache"`.

Run the two suites. Expected: compile failure.

- [ ] **Step 2: Destination and presentation**

- `SearchDestination`: `case setting(SettingsSection, item: String?)` with the doc "Settings, at a section and, when known, an item of it."
- `GlobalSearchModel.result(_ item:)`: `destination: .setting(item.section, item: item.id)`.
- `GlobalSearchViews.swift:219`: `if case .setting(let section, _) = result.destination`.
- `SettingsPresentation`: add `var item: String?`.
- `DesktopCoordinator.open`: `case .setting(let section, let item): showSettings(in: windowID, section: section, item: item)`.
- `DesktopCoordinator.showSettings(in:section:item:)`: add `item: String? = nil` and build `SettingsPresentation(windowID: windowID, section: section, item: item)`. `showSettingsSection` passes no item, so choosing a section in the sidebar clears it.

- [ ] **Step 3: Anchors**

In `SettingsOverlay.swift`, at file scope:

```swift
extension EnvironmentValues {
    /// The settings item to show marked, while it is.
    @Entry var settingsFocus: String? = nil
}

extension View {
    /// Where the global search scrolls Settings for an item (B43); marked
    /// while it is the item asked for.
    func settingsAnchor(_ id: String) -> some View {
        modifier(SettingsAnchor(id: id))
    }
}

private struct SettingsAnchor: ViewModifier {
    let id: String
    @Environment(\.settingsFocus) private var focus

    func body(content: Content) -> some View {
        content
            .id(id)
            .listRowBackground(focus == id ? RunnirTheme.selected : nil)
            .animation(.easeOut(duration: 0.4), value: focus == id)
    }
}
```

Wrap the `Form` in `content` with a reader and drive the mark:

```swift
    @State private var focus: String?

    @ViewBuilder private var content: some View {
        ScrollViewReader { proxy in
            Form { /* the existing switch, unchanged */ }
                .formStyle(.grouped)
                .scrollContentBackground(.hidden)
                .padding(.horizontal, 12)
                .environment(\.settingsFocus, focus)
                .task(id: desktop.settings.map { "\($0.section.rawValue)/\($0.item ?? "")" }) {
                    guard let item = desktop.settings?.item else { focus = nil; return }
                    try? await Task.sleep(for: .milliseconds(50))
                    withAnimation { proxy.scrollTo(item, anchor: .top) }
                    focus = item
                    try? await Task.sleep(for: .milliseconds(1500))
                    focus = nil
                }
        }
        .id(section)
    }
```

Add `.settingsAnchor("<id>")` to the row or section that shows each item:

| Item id | Where |
| --- | --- |
| `account` | `GitHubAccountSettings(...)` in `SettingsOverlay.content` (on the `Section("GitHub.com")`) |
| `enterprise` | `EnterpriseServersSection(...)` in `SettingsOverlay.content` |
| `launch-at-login` | `LaunchAtLoginSettingsSection(...)` in `SettingsOverlay.content` |
| `touch-id` | `ManualRunSettingsSection()` in `SettingsOverlay.content` |
| `notify-checks` | the "Pull request checks" toggle, `RunNotifications.swift` ~207 |
| `notify-local` | the "Local runs" toggle, `RunNotifications.swift` ~213 |
| `notify-failures` | the picker with "Failures only", `RunNotifications.swift` ~219 |
| `notify-system` | the row that opens System Settings for notifications in `NotificationSettingsSection` (`grep -n "openSettings\|System Settings" Runnir/Features/Desktop/RunNotifications.swift`); when it shows only while macOS refuses, put the anchor on the whole `NotificationSettingsSection()` instead |
| `pr-shortcut` | `PullRequestShortcutSettingsSection(...)` in `SettingsOverlay.content` |
| `tools` | `ToolsSettingsSection(...)` in `SettingsOverlay.content` |
| `job-logs` | the "Keep job logs on this Mac" toggle, `StorageSettings.swift` ~124 |
| `mcp` | `McpSettingsSection(...)` in `SettingsOverlay.content` |
| `clear-cache` | the workspace rows' container (the `Section`/`ForEach` holding "Clear Cache…"), `StorageSettings.swift` ~151 |
| `search-index` | the row with "Clear Search Index…", `StorageSettings.swift` ~173 |
| `analytics` | `Section("Analytics")`, `PrivacySettings.swift` ~75 |
| `about` | the first section of `AboutSettingsSection` (versions) |
| `updates` | the updates section or row in `AboutSettingsSection` |
| `licenses` | the third-party licenses section in `AboutSettingsSection` |

A modifier on a type that holds several `Section`s anchors its first section: put the anchor inside the type, on its first `Section`, when the overlay's call site would not compile or would anchor nothing.

- [ ] **Step 4: Run the tests and build**

Run the full unit tests (command in Task 5 Step 5). Expected: PASS, `everySettingHasAnAnchor` included.

- [ ] **Step 5: Commit**

```bash
git add apps/macos/Runnir apps/macos/RunnirTests
git commit -S -m "App: a setting found by the global search opens at its item"
```

---

### Task 7: Choosing a local run in the Local run tab

**Files:**
- Create: `apps/macos/Runnir/Features/Desktop/LocalRunHistory.swift`
- Modify: `apps/macos/Runnir.xcodeproj/project.pbxproj` (register the new file with `BB43…` ids)
- Modify: `apps/macos/Runnir/App/AppState.swift` (`let localRunHistory = LocalRunHistoryModel()`)
- Modify: `apps/macos/Runnir/Features/Desktop/DesktopViews.swift` (`workspaceTabs`, the `.workspace` content)
- Test: `apps/macos/RunnirTests/GlobalSearchTests.swift` (history model tests, so no new test file)

**Interfaces:**
- Consumes: `CoreHub.listLocalRuns(workspaceID:)`, `CoreHub.localRunOutput(executionID:after:)`, `LocalRunModel(executionID:workspaceID:plan:startedBy:)`, `LocalRunModel.apply(_:)`, `.follow(hub:)`, `.stopFollowing()`, `AppState.localRunToShow`.
- Produces: `LocalRunHistoryModel` with `runs: [CoreListedLocalRun]`, `chosenID: String?`, `viewed: LocalRunModel?`, `summary: CoreListedLocalRun?`, `isLoading: Bool`, `load(hub:workspaceID:) async`, `choose(_ id: String?, current: LocalRunModel?, hub: CoreHub?, workspaceID: UUID) async`, `static let goneNote: String`, `static func title(_ run: CoreListedLocalRun, now: Date) -> String`; `LocalRunSummaryView(run: CoreListedLocalRun)`.

- [ ] **Step 1: Failing tests**

```swift
    @Test func theLocalRunListChoosesARunAndSaysWhenItsOutputIsGone() async {
        let (_, provider, hub) = await rig()
        provider.core.listedLocalRuns = [
            CoreListedLocalRun(executionID: "new", scenario: "Push to main", workflowPaths: [".github/workflows/ci.yml"], state: "succeeded",
                               message: "", startedAt: Date(), finishedAt: Date(), outputKept: false),
            CoreListedLocalRun(executionID: "old", scenario: "Pull request → main", workflowPaths: [], state: "failed",
                               message: "Docker is not running", startedAt: Date(timeIntervalSinceNow: -7200), finishedAt: nil, outputKept: false),
        ]
        let history = LocalRunHistoryModel()
        await history.load(hub: hub, workspaceID: current)
        #expect(history.runs.map(\.executionID) == ["new", "old"])
        await history.choose("old", current: nil, hub: hub, workspaceID: current)
        #expect(history.chosenID == "old" && history.viewed == nil && history.summary?.executionID == "old")
        await history.choose(nil, current: nil, hub: hub, workspaceID: current)
        #expect(history.chosenID == nil && history.summary == nil)
        #expect(LocalRunHistoryModel.goneNote == "Runnir keeps the output of the last 20 local runs until Runnir Core restarts.")
    }

    @Test func aKeptRunIsReadFromTheCoreWithoutANotification() async {
        let (_, provider, hub) = await rig()
        provider.core.listedLocalRuns = [CoreListedLocalRun(executionID: "exec_1", scenario: "Push to main", workflowPaths: [], state: "failed",
                                                            message: "", startedAt: Date(), finishedAt: Date(), outputKept: true)]
        let plan = CoreLocalRunPlan.oneLane(".github/workflows/probe.yml", jobs: [CoreLocalRunJob(id: "probe", support: .supported, selected: true)])
        provider.core.localOutputs = [CoreLocalRunOutput(
            executionID: "exec_1", repositoryID: "repo", state: .failed, phase: .finished, lines: [], discarded: false,
            lastSequence: 0, jobs: [], plan: plan, startedAt: Date(), finishedAt: Date(), exitCode: 1, message: nil, cleanupProblem: nil)]
        let history = LocalRunHistoryModel()
        await history.load(hub: hub, workspaceID: current)
        await history.choose("exec_1", current: nil, hub: hub, workspaceID: current)
        #expect(history.viewed?.executionID == "exec_1" && history.viewed?.isFinished == true)
        #expect(history.viewed?.onFinish == nil, "a past run does not notify again")
    }
```

Change `rig()` in `GlobalSearchTests.swift` to return `(GlobalSearchModel, FakeProvider, CoreHub)` (the hub it already builds) and update its callers to `let (model, provider, _) = await rig()`. If `CoreExecutionState` has no `.failed` case, use the finished state `LocalRunTests.swift` uses.

Run: `xcodebuild ... test -only-testing:RunnirTests/GlobalSearchTests`. Expected: compile failure.

- [ ] **Step 2: The model and the summary view**

`LocalRunHistory.swift`:

```swift
import SwiftUI

/// The Local run tab's list of a workspace's local runs (B43), and the past
/// run chosen in it. The workspace's current run stays the hub's: a past
/// run is read apart, never replaces it and never notifies.
@MainActor
@Observable
final class LocalRunHistoryModel {
    static let goneNote = "Runnir keeps the output of the last 20 local runs until Runnir Core restarts."

    private(set) var runs: [CoreListedLocalRun] = []
    /// The past run chosen; nil shows the workspace's current run.
    private(set) var chosenID: String?
    /// The chosen run, read from the Core while it holds its output.
    private(set) var viewed: LocalRunModel?
    private(set) var isLoading = false
    @ObservationIgnored private var generation = 0

    /// The chosen run when its output is gone: shown as a summary.
    var summary: CoreListedLocalRun? {
        guard let chosenID, viewed == nil, !isLoading else { return nil }
        return runs.first { $0.executionID == chosenID }
    }

    func load(hub: CoreHub?, workspaceID: UUID) async {
        guard let listed = await hub?.listLocalRuns(workspaceID: workspaceID) else { return }
        runs = listed
    }

    /// Shows a run: the current run's id, or nil, goes back to it.
    func choose(_ id: String?, current: LocalRunModel?, hub: CoreHub?, workspaceID: UUID) async {
        generation += 1
        let mine = generation
        viewed?.stopFollowing()
        viewed = nil
        guard let id, id != current?.executionID else {
            chosenID = nil
            return
        }
        chosenID = id
        isLoading = true
        defer { if mine == generation { isLoading = false } }
        if !runs.contains(where: { $0.executionID == id }) { await load(hub: hub, workspaceID: workspaceID) }
        guard mine == generation, let hub, runs.first(where: { $0.executionID == id })?.outputKept == true,
              let output = try? await hub.localRunOutput(executionID: id, after: 0), mine == generation else { return }
        let model = LocalRunModel(executionID: id, workspaceID: workspaceID, plan: output.plan, startedBy: output.startedBy)
        model.apply(output)
        model.follow(hub: hub)
        viewed = model
    }

    /// "Push to main · failed · 2 hours ago", for the picker.
    static func title(_ run: CoreListedLocalRun, now: Date = Date()) -> String {
        let name = run.scenario.isEmpty ? "Local run" : run.scenario
        let when = run.startedAt.map { $0.formatted(.relative(presentation: .named, unitsStyle: .wide)) }
        return [name, run.state.capitalized, when].compactMap { $0 }.joined(separator: " · ")
    }
}

/// A past local run whose output Runnir Core no longer holds.
struct LocalRunSummaryView: View {
    let run: CoreListedLocalRun

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(run.scenario.isEmpty ? "Local run" : run.scenario).font(.system(size: 15, weight: .semibold))
            if !run.workflowPaths.isEmpty {
                Text(run.workflowPaths.joined(separator: ", ")).font(.system(size: 12, design: .monospaced))
            }
            Text(run.state.capitalized)
            if let started = run.startedAt {
                Text("Started \(started.formatted(date: .abbreviated, time: .shortened))")
            }
            if let finished = run.finishedAt {
                Text("Finished \(finished.formatted(date: .abbreviated, time: .shortened))")
            }
            if !run.message.isEmpty { Text(run.message).foregroundStyle(RunnirTheme.secondaryForeground) }
            Text(LocalRunHistoryModel.goneNote).foregroundStyle(RunnirTheme.secondaryForeground).padding(.top, 6)
            Spacer(minLength: 0)
        }
        .font(.system(size: 13))
        .padding(24)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}
```

`AppState`: `let localRunHistory = LocalRunHistoryModel()` with the doc "The Local run tab's list and the past run chosen in it."

- [ ] **Step 3: Register the file**

In `project.pbxproj`, mirroring the `BB38…` entries:

- PBXBuildFile: `BB4300000000000000001001 = {isa = PBXBuildFile; fileRef = BB4300000000000000000001; };`
- PBXFileReference: `BB4300000000000000000001 = {isa = PBXFileReference; lastKnownFileType = sourcecode.swift; path = Runnir/Features/Desktop/LocalRunHistory.swift; sourceTree = SOURCE_ROOT; };`
- The group that lists `BB3800000000000000000001`: add `BB4300000000000000000001` first in `children`.
- The app target's Sources phase that lists `BB3800000000000000001001` (`A00000000000000000070001`): add `BB4300000000000000001001` first in `files`.

- [ ] **Step 4: The tab**

In `DesktopViews.swift`:

- `workspaceTabs` shows when `localRun != nil || !state.localRunHistory.runs.isEmpty`. The tab's icon uses `localRun`'s state when there is one, else the newest listed run's (`"succeeded"` → `.succeeded`, `"cancelled"` → `.cancelled`, `"running"`/`"queued"` → `.running`, otherwise `.failed`).
- In the header `HStack`, before `Spacer()`, when `state.workspaceTab == .localRun` and there are runs:

```swift
                if state.workspaceTab == .localRun, !state.localRunHistory.runs.isEmpty {
                    DropdownPicker("Local run",
                                   selection: Binding(get: { state.localRunHistory.chosenID ?? localRun?.executionID ?? state.localRunHistory.runs[0].executionID },
                                                      set: { id in Task { await state.localRunHistory.choose(id, current: localRun, hub: desktop.core, workspaceID: workspace.id) } }),
                                   options: state.localRunHistory.runs.map { .init(value: $0.executionID, title: LocalRunHistoryModel.title($0)) })
                        .frame(maxWidth: 360)
                }
```

  With no current run, the newest listed run is chosen by default: on load, if `localRun == nil` and `chosenID == nil`, call `choose(runs.first?.executionID, ...)`.
- The `.workspace` content:

```swift
                if state.workspaceTab == .localRun, let viewed = state.localRunHistory.viewed {
                    LocalRunView(run: viewed)
                } else if state.workspaceTab == .localRun, let summary = state.localRunHistory.summary {
                    LocalRunSummaryView(run: summary)
                } else if state.workspaceTab == .localRun, state.localRunHistory.isLoading {
                    ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if state.workspaceTab == .localRun, let run = localRun {
                    LocalRunView(run: run)
                } else {
                    /* LocalWorkflowBrowser as now */
                }
```

- Loading and requests, on the `.workspace` branch's `VStack`:

```swift
            .task(id: "\(workspace.id)/\(localRun?.executionID ?? "")") {
                await state.localRunHistory.load(hub: desktop.core, workspaceID: workspace.id)
                if localRun == nil, state.localRunHistory.chosenID == nil, let newest = state.localRunHistory.runs.first {
                    await state.localRunHistory.choose(newest.executionID, current: nil, hub: desktop.core, workspaceID: workspace.id)
                }
            }
            .task(id: state.localRunToShow) {
                guard let id = state.localRunToShow else { return }
                state.localRunToShow = nil
                await state.localRunHistory.choose(id, current: localRun, hub: desktop.core, workspaceID: workspace.id)
            }
```

  A new run started here (its id changes `localRun`) reloads the list and, as the current run, is shown: `choose(nil, …)` when `localRun` changes to a new id. Add that to the first task: `if let run = localRun, state.localRunHistory.chosenID != nil, run.executionID != state.localRunHistory.chosenID, !run.isFinished { await state.localRunHistory.choose(nil, current: run, hub: desktop.core, workspaceID: workspace.id) }`.

Local run buttons (`localRunButtons`) keep acting on `localRun`, the current run.

- [ ] **Step 5: Run the tests and build**

Run the full unit tests and the build:

```bash
xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests
```

```bash
xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash build
```

Expected: tests pass (`DropdownTests` included), build succeeds.

- [ ] **Step 6: Commit**

```bash
git add apps/macos/Runnir apps/macos/Runnir.xcodeproj apps/macos/RunnirTests
git commit -S -m "App: choose any of a workspace's local runs in the Local run tab"
```

---

### Task 8: Try it in a dev build, and the docs

**Files:**
- Modify: `docs/product/mvp-implementation-checklist.md` (B43 row)
- Modify: `docs/product/implementation-status.md` (the global search line)
- Modify: `docs/superpowers/specs/2026-10-26-global-search-and-notification-bell-design.md` ("Built, and not built")

- [ ] **Step 1: Dev build**

Build with `-derivedDataPath build/crash`, sign with `RUNNIR_BUILD=dev scripts/sign-dev-build.sh <the built app>`, launch it, open this repository's workspace and check:

1. ⌘K, "golangci" (or another word in this repository's workflows): Jobs and In files groups appear in the Workflows tab; a line opens the editor at that line, marked.
2. "touch id": the result opens Settings › Runs scrolled to the Touch ID row, marked briefly. If `scrollTo` does not move a grouped `Form`, replace `.listRowBackground` with a `.background` on the anchored row and retry; if it still does not scroll, report it rather than replace the `Form`.
3. With at least two local runs in history: the Local run tab's picker lists them; an old one shows the summary and the note.

Quit the dev build afterwards. Record what was and was not tried for Step 2.

- [ ] **Step 2: Docs**

- Checklist B43 row: move "workflow file contents and jobs", "opening a setting at its item" and "opening one particular local run" from "Not built" to "built", naming `workflowsearch`, `ListLocalRuns` and the Local run picker; keep "a Workspace Manager state for a folder that needs access" under "Not built"; link this design.
- `implementation-status.md`: say what was tried in Step 1 and what was not.
- The 2026-10-26 spec: update "Built, and not built" the same way, and note that files come from the folder index rather than a folder grant.

- [ ] **Step 3: Commit**

```bash
git add docs
git commit -S -m "Docs: B43 finds files and jobs, opens settings at their item and any local run"
```
