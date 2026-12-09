# Runnir CLI, Part 1: Commands, The Choice Of Core, Headless Reading — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `runnir` answers `workflows`, `plan`, `runs`, `logs`, `prs`, `dispatch`, `workspaces`, `doctor` and `mcp` in a Git working tree without Runnir.app, and through the app's Core when the app runs.

**Architecture:** Every command becomes one call of a tool of `mcptools.Catalog` through the existing `mcp.Bridge` interface. A bridge is either the app's Core on `mcp.sock` (as today) or a Core built in the CLI's own process, whose `mcptools.App` is a new headless implementation: the workspace is the current folder's Git working tree, its id comes from a folder index in the data folder, and the GitHub token is read from the environment or `gh`. Flags are derived from each tool's JSON schema, so the commands cannot drift from the catalog.

**Tech Stack:** Go (the version in `core/go.mod`), `CGO_ENABLED=0`, standard library `flag`-free parsing written here, `github.com/google/uuid` (already a dependency), gRPC and protobuf through `buf`, Swift 6 for one call site in the app.

**Spec:** [2026-12-08-standalone-cli-design.md](../specs/2026-12-08-standalone-cli-design.md). This plan is pull request 1 of the spec's four. Parts 2 to 4 (local runs in the Core, the Keychain helper, release and skill) get their own plans once this one is merged, because their code builds on what this one leaves.

## Global Constraints

- Pure Go, no new modules. `CGO_ENABLED=0 go build ./...` must pass for `darwin`, `linux` and `windows`.
- No Node.js, npm, Rust or other tools AGENTS.md excludes.
- The CLI never stores a GitHub token and never prints one; diagnostics name only the token's source.
- Exit codes: 0 success, 1 a refusal or failure, 2 wrong arguments.
- No backward compatibility: contracts change in place, no version fields or fallbacks.
- Refusal for what later parts bring, verbatim: "Local runs without the Runnir app come in a later version of this command. Open Runnir, or run the workflow with act." and "Values without the Runnir app come in a later version of this command. Open Runnir to save values."
- Not in this part: Enterprise servers in standalone mode (github.com only; the refusal is "This repository's origin is not github.com. Open Runnir to work with a GitHub Enterprise server."), `runnir local`, `runnir values`, `--detach`, the Keychain helper, release archives, the formula and the skill.
- From `core/`: `go test ./...`, `go vet ./...`, `go build ./...` before every commit that touches Go. For the app task: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/cli1 build` and the same with `test -only-testing:RunnirTests`, from the repository root. Never build into the folder of a running Runnir Dev.
- Commits: signed, subject prefixes `Core:`, `App:`, `Contracts:`, `Docs:`, no AI attribution lines anywhere.
- Branch `dilbarov/standalone-cli`. One pull request for this plan.

## File Structure

| File | Responsibility |
| --- | --- |
| `core/internal/github/clitoken.go` (new) | Where the CLI reads a GitHub token: environment, then `gh` |
| `core/internal/workspace/index.go` (new) | Folder to workspace id, kept in `<data-dir>/folders.json` |
| `core/internal/server/standalone.go` (new) | A Core in the caller's process, without a socket |
| `core/internal/server/server.go` | `RunWithOptions` builds its parts through the function `standalone.go` shares |
| `core/internal/headless/app.go` (new) | `mcptools.App` without the app |
| `core/internal/cli/commands.go` (new) | The command table and flags from tool schemas |
| `core/internal/cli/run.go` (new) | Parsing a command line, calling the bridge, output, exit codes |
| `core/internal/cli/connect.go` (new) | The app's Core or a standalone one |
| `core/internal/cli/doctor.go` (new) | `runnir doctor` |
| `core/cmd/runnir/main.go` | Hands unknown first words to `cli.Run`; `mcp` uses `cli.Connect` |
| `contracts/grpc/runnir/core/v1/runnir_core.proto` | `GetFolderWorkspaceId` |
| `apps/macos/Runnir/App/Desktop/DesktopCoordinator.swift`, `IPC/GRPCCoreService.swift`, `IPC/CoreHub.swift` | Import adopts the Core's id for a folder |

---

### Task 1: Token Sources

**Files:**
- Create: `core/internal/github/clitoken.go`
- Test: `core/internal/github/clitoken_test.go`

**Interfaces:**
- Produces: `func CLIToken(ctx context.Context, env func(string) string, gh func(ctx context.Context, args ...string) (string, error)) (token, source string)`; `source` is `"GH_TOKEN"`, `"GITHUB_TOKEN"`, `"gh"` or `""` when none. `func RunGh(ctx context.Context, args ...string) (string, error)` runs the `gh` on `PATH`.

- [ ] **Step 1: Write the failing test**

```go
package github

import (
	"context"
	"errors"
	"testing"
)

func TestCLITokenOrder(t *testing.T) {
	gh := func(context.Context, ...string) (string, error) { return "from-gh\n", nil }
	noGh := func(context.Context, ...string) (string, error) { return "", errors.New("gh: not found") }
	env := func(values map[string]string) func(string) string {
		return func(name string) string { return values[name] }
	}
	cases := []struct {
		name          string
		env           map[string]string
		gh            func(context.Context, ...string) (string, error)
		token, source string
	}{
		{"GH_TOKEN wins", map[string]string{"GH_TOKEN": "a", "GITHUB_TOKEN": "b"}, gh, "a", "GH_TOKEN"},
		{"GITHUB_TOKEN next", map[string]string{"GITHUB_TOKEN": "b"}, gh, "b", "GITHUB_TOKEN"},
		{"gh last, trimmed", nil, gh, "from-gh", "gh"},
		{"blank is not a token", map[string]string{"GH_TOKEN": "  "}, noGh, "", ""},
		{"none", nil, noGh, "", ""},
	}
	for _, c := range cases {
		token, source := CLIToken(context.Background(), env(c.env), c.gh)
		if token != c.token || source != c.source {
			t.Errorf("%s: got %q from %q, want %q from %q", c.name, token, source, c.token, c.source)
		}
	}
}

func TestCLITokenAsksGhForDotcom(t *testing.T) {
	var asked []string
	gh := func(_ context.Context, args ...string) (string, error) { asked = args; return "t", nil }
	CLIToken(context.Background(), func(string) string { return "" }, gh)
	want := []string{"auth", "token", "--hostname", "github.com"}
	if len(asked) != len(want) {
		t.Fatalf("gh asked with %v", asked)
	}
	for i := range want {
		if asked[i] != want[i] {
			t.Fatalf("gh asked with %v", asked)
		}
	}
}
```

- [ ] **Step 2: Run it and see it fail**

Run from `core/`: `go test ./internal/github -run CLIToken`
Expected: FAIL, `undefined: CLIToken`.

- [ ] **Step 3: Implement**

```go
package github

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// CLIToken finds a github.com token for the CLI, which never stores one:
// GH_TOKEN, then GITHUB_TOKEN, then what gh holds. source names where it
// came from and is empty when there is none; it is safe to print.
func CLIToken(ctx context.Context, env func(string) string, gh func(ctx context.Context, args ...string) (string, error)) (token, source string) {
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if value := strings.TrimSpace(env(name)); value != "" {
			return value, name
		}
	}
	if out, err := gh(ctx, "auth", "token", "--hostname", "github.com"); err == nil {
		if value := strings.TrimSpace(out); value != "" {
			return value, "gh"
		}
	}
	return "", ""
}

// RunGh runs the gh on PATH for at most five seconds and returns its
// standard output. Its diagnostics are dropped: they may quote a host.
func RunGh(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "gh", args...).Output()
	return string(out), err
}
```

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/github -run CLIToken`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add core/internal/github/clitoken.go core/internal/github/clitoken_test.go
git commit -m "Core: where the CLI reads a GitHub token"
```

---

### Task 2: The Folder Index

**Files:**
- Create: `core/internal/workspace/index.go`
- Test: `core/internal/workspace/index_test.go`

**Interfaces:**
- Produces: `type Index struct{ ... }`; `func OpenIndex(dataDir string) *Index`; `func (i *Index) Lookup(folder string) (id string, ok bool, err error)`; `func (i *Index) Assign(folder string) (id string, err error)` (the folder's id, a new lowercase UUID when it has none); `func (i *Index) Record(folder, id string) error` (the app's id replaces any other). `folder` is an absolute path; the index resolves symlinks. With an empty `dataDir` nothing is written: `Lookup` finds nothing, `Assign` answers a new id each time, `Record` does nothing.

- [ ] **Step 1: Write the failing test**

```go
package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIndexAssignsOnceAndRemembers(t *testing.T) {
	data, folder := t.TempDir(), t.TempDir()
	first, err := OpenIndex(data).Assign(folder)
	if err != nil || len(first) != 36 {
		t.Fatalf("assign: %q, %v", first, err)
	}
	again, err := OpenIndex(data).Assign(folder)
	if err != nil || again != first {
		t.Fatalf("a second process got %q, want %q (%v)", again, first, err)
	}
	found, ok, err := OpenIndex(data).Lookup(folder)
	if err != nil || !ok || found != first {
		t.Fatalf("lookup: %q %v %v", found, ok, err)
	}
}

func TestIndexResolvesSymlinks(t *testing.T) {
	data, folder := t.TempDir(), t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(folder, link); err != nil {
		t.Skip("no symlinks here")
	}
	index := OpenIndex(data)
	id, _ := index.Assign(folder)
	if found, ok, _ := index.Lookup(link); !ok || found != id {
		t.Fatalf("through the link: %q %v", found, ok)
	}
}

func TestIndexRecordReplaces(t *testing.T) {
	data, folder := t.TempDir(), t.TempDir()
	index := OpenIndex(data)
	_, _ = index.Assign(folder)
	const app = "0b6f1f0e-6f0a-4a57-9a39-0d2f6f3c1a11"
	if err := index.Record(folder, app); err != nil {
		t.Fatal(err)
	}
	if found, _, _ := index.Lookup(folder); found != app {
		t.Fatalf("got %q", found)
	}
	if err := index.Record(folder, "not-a-uuid"); err == nil {
		t.Fatal("a malformed id was recorded")
	}
}

func TestIndexWithoutDataDirWritesNothing(t *testing.T) {
	folder := t.TempDir()
	index := OpenIndex("")
	if _, ok, _ := index.Lookup(folder); ok {
		t.Fatal("found an id without a data folder")
	}
	if id, err := index.Assign(folder); err != nil || len(id) != 36 {
		t.Fatalf("assign: %q %v", id, err)
	}
}

func TestIndexUnreadableFileIsAnError(t *testing.T) {
	data := t.TempDir()
	if err := os.WriteFile(filepath.Join(data, "folders.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenIndex(data).Assign(t.TempDir()); err == nil {
		t.Fatal("a damaged index was overwritten")
	}
}
```

- [ ] **Step 2: Run it and see it fail**

Run: `go test ./internal/workspace -run Index`
Expected: FAIL, `undefined: OpenIndex`.

- [ ] **Step 3: Implement**

```go
package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"

	"runnir/core/internal/store"
)

// Index remembers which workspace id a folder has, in folders.json of the
// data folder, so the CLI and the app give one folder one database
// (docs/superpowers/specs/2026-12-08-standalone-cli-design.md). Several
// processes may use it: a change holds folders.json.lock.
type Index struct{ dataDir string }

// OpenIndex is the index of a data folder; empty keeps nothing.
func OpenIndex(dataDir string) *Index { return &Index{dataDir: dataDir} }

type indexFile struct {
	Folders map[string]string `json:"folders"`
}

func (i *Index) path() string { return filepath.Join(i.dataDir, "folders.json") }

func canonical(folder string) (string, error) {
	if !filepath.IsAbs(folder) {
		return "", errors.New("the folder must be an absolute path")
	}
	resolved, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return "", err
	}
	return filepath.Clean(resolved), nil
}

func (i *Index) read() (indexFile, error) {
	file := indexFile{Folders: map[string]string{}}
	data, err := os.ReadFile(i.path())
	if errors.Is(err, os.ErrNotExist) {
		return file, nil
	}
	if err != nil {
		return file, err
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return file, errors.New("folders.json is damaged")
	}
	if file.Folders == nil {
		file.Folders = map[string]string{}
	}
	return file, nil
}

// change reads the index under the lock, lets edit change it and writes it
// back through a temporary file.
func (i *Index) change(edit func(*indexFile)) error {
	if err := os.MkdirAll(i.dataDir, 0o700); err != nil {
		return err
	}
	lock := i.path() + ".lock"
	deadline := time.Now().Add(2 * time.Second)
	for {
		handle, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = handle.Close()
			break
		}
		// A lock older than ten seconds was left by a process that died.
		if info, statErr := os.Stat(lock); statErr == nil && time.Since(info.ModTime()) > 10*time.Second {
			_ = os.Remove(lock)
			continue
		}
		if time.Now().After(deadline) {
			return errors.New("the folder index is busy")
		}
		time.Sleep(20 * time.Millisecond)
	}
	defer os.Remove(lock)
	file, err := i.read()
	if err != nil {
		return err
	}
	edit(&file)
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	temporary := i.path() + ".tmp"
	if err := os.WriteFile(temporary, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temporary, i.path())
}

// Lookup is the id a folder has.
func (i *Index) Lookup(folder string) (string, bool, error) {
	if i.dataDir == "" {
		return "", false, nil
	}
	resolved, err := canonical(folder)
	if err != nil {
		return "", false, err
	}
	file, err := i.read()
	if err != nil {
		return "", false, err
	}
	id, ok := file.Folders[resolved]
	return id, ok, nil
}

// Assign is the folder's id; a folder without one gets a new UUID.
func (i *Index) Assign(folder string) (string, error) {
	if i.dataDir == "" {
		return uuid.NewString(), nil
	}
	resolved, err := canonical(folder)
	if err != nil {
		return "", err
	}
	var id string
	err = i.change(func(file *indexFile) {
		if id = file.Folders[resolved]; id == "" {
			id = uuid.NewString()
			file.Folders[resolved] = id
		}
	})
	return id, err
}

// Record gives a folder the id the app chose for it.
func (i *Index) Record(folder, id string) error {
	normalized, ok := store.NormalizeWorkspaceID(id)
	if !ok {
		return errors.New("the workspace id must be a UUID")
	}
	if i.dataDir == "" {
		return nil
	}
	resolved, err := canonical(folder)
	if err != nil {
		return err
	}
	return i.change(func(file *indexFile) { file.Folders[resolved] = normalized })
}
```

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/workspace -run Index`
Expected: PASS. If `workspace` already imports `store` in a way that makes a cycle the compiler says so; `store` does not import `workspace`, so it should not.

- [ ] **Step 5: Commit**

```bash
git add core/internal/workspace/index.go core/internal/workspace/index_test.go
git commit -m "Core: an index of folder to workspace id in the data folder"
```

---

### Task 3: The App Adopts The Index's Id

**Files:**
- Modify: `contracts/grpc/runnir/core/v1/runnir_core.proto` (next to `OpenRepository`, line 18, and its messages near line 440)
- Modify: `core/internal/server/service.go` (`OpenRepository`, line 133), `core/internal/server/server.go` (the `service` literal)
- Modify: `apps/macos/Runnir/IPC/GRPCCoreService.swift`, `apps/macos/Runnir/IPC/CoreHub.swift`, `apps/macos/Runnir/App/Desktop/DesktopCoordinator.swift:444`
- Generated: `core/internal/gen/…`, `apps/macos/Runnir/IPC/Generated/…` through `scripts/generate-contracts.sh`
- Test: `core/internal/server/folders_test.go` (new)

**Interfaces:**
- Consumes: `workspace.OpenIndex`, `(*Index).Lookup`, `(*Index).Record` from Task 2.
- Produces: RPC `GetFolderWorkspaceId(GetFolderWorkspaceIdRequest{path}) returns (GetFolderWorkspaceIdResponse{workspace_id})`, empty when the folder has none; `service.folders *workspace.Index`; `OpenRepository` with a `workspace_id` records the folder's id.

- [ ] **Step 1: Add the contract**

In the service, after `rpc OpenRepository`:

```proto
  // The workspace id the data folder's index has for a folder, so a folder
  // first used by the CLI keeps its database when the app imports it.
  // Empty when it has none.
  rpc GetFolderWorkspaceId(GetFolderWorkspaceIdRequest) returns (GetFolderWorkspaceIdResponse);
```

After `message OpenRepositoryRequest`:

```proto
message GetFolderWorkspaceIdRequest {
  // Absolute path of a working tree's root.
  string path = 1;
}

message GetFolderWorkspaceIdResponse {
  string workspace_id = 1;
}
```

Run from the repository root: `scripts/generate-contracts.sh`
Expected: `buf lint` passes and the generated Go and Swift files change.

- [ ] **Step 2: Write the failing test**

`core/internal/server/folders_test.go`. Read `core/internal/server/service_test.go` first for the helper that starts a test server with a data folder and returns a `corev1.RunnirCoreClient` (it is the one the workspace tests use; pass `Options{DataDir: data}`) and for the helper that makes a Git working tree in a temporary folder; use them under their real names in place of `startCore` and `gitTree` below.

```go
package server

import (
	"context"
	"testing"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/workspace"
)

func TestFolderWorkspaceIdFollowsTheIndex(t *testing.T) {
	data := t.TempDir()
	tree := gitTree(t)
	client := startCore(t, Options{DataDir: data})
	ctx := context.Background()

	none, err := client.GetFolderWorkspaceId(ctx, &corev1.GetFolderWorkspaceIdRequest{Path: tree})
	if err != nil || none.GetWorkspaceId() != "" {
		t.Fatalf("an unknown folder: %q, %v", none.GetWorkspaceId(), err)
	}

	assigned, err := workspace.OpenIndex(data).Assign(tree)
	if err != nil {
		t.Fatal(err)
	}
	found, err := client.GetFolderWorkspaceId(ctx, &corev1.GetFolderWorkspaceIdRequest{Path: tree})
	if err != nil || found.GetWorkspaceId() != assigned {
		t.Fatalf("got %q, want %q (%v)", found.GetWorkspaceId(), assigned, err)
	}
}

func TestOpenRepositoryRecordsTheAppsId(t *testing.T) {
	data := t.TempDir()
	tree := gitTree(t)
	client := startCore(t, Options{DataDir: data})
	const id = "0b6f1f0e-6f0a-4a57-9a39-0d2f6f3c1a11"
	if _, err := client.OpenRepository(context.Background(), &corev1.OpenRepositoryRequest{Path: tree, WorkspaceId: id}); err != nil {
		t.Fatal(err)
	}
	if found, ok, _ := workspace.OpenIndex(data).Lookup(tree); !ok || found != id {
		t.Fatalf("the index has %q", found)
	}
}

func TestFolderWorkspaceIdRefusesARelativePath(t *testing.T) {
	client := startCore(t, Options{DataDir: t.TempDir()})
	if _, err := client.GetFolderWorkspaceId(context.Background(), &corev1.GetFolderWorkspaceIdRequest{Path: "relative"}); err == nil {
		t.Fatal("a relative path was answered")
	}
}
```

Run: `go test ./internal/server -run 'Folder|RecordsTheApps'`
Expected: FAIL, the RPC is unimplemented and the index stays empty.

- [ ] **Step 3: Implement in the Core**

Add the field `folders *workspace.Index` to the `service` struct (in the file that declares it; `grep -n "type service struct" core/internal/server/*.go`) and set `folders: workspace.OpenIndex(options.DataDir),` in the literal in `server.go`.

In `service.go`, at the end of `OpenRepository`, before the `return`:

```go
	if workspaceID != "" {
		// Best effort: an index that cannot be written costs only the
		// CLI's reuse of this database.
		_ = s.folders.Record(info.Path, workspaceID)
	}
```

And the new call, below `OpenRepository`:

```go
func (s *service) GetFolderWorkspaceId(_ context.Context, request *corev1.GetFolderWorkspaceIdRequest) (*corev1.GetFolderWorkspaceIdResponse, error) {
	if !filepath.IsAbs(request.GetPath()) {
		return nil, status.Error(codes.InvalidArgument, "path must be absolute")
	}
	id, _, err := s.folders.Lookup(request.GetPath())
	if err != nil {
		return nil, status.Error(codes.Internal, "the folder index could not be read")
	}
	return &corev1.GetFolderWorkspaceIdResponse{WorkspaceId: id}, nil
}
```

Add `"path/filepath"` to the imports of `service.go` if it is not there.

Run: `go test ./internal/server -run 'Folder|RecordsTheApps'` — Expected: PASS. Then `go test ./... && go vet ./...` — Expected: PASS.

- [ ] **Step 4: The app asks before making an id**

In `GRPCCoreService.swift` add, next to the method that calls `openRepository`, in the same style as its neighbours (same client property, same error mapping):

```swift
    /// The workspace id the Core's folder index has for a folder, or nil.
    func folderWorkspaceID(path: String) async throws -> UUID? {
        var request = Runnir_Core_V1_GetFolderWorkspaceIdRequest()
        request.path = path
        let response = try await client.getFolderWorkspaceId(request)
        return UUID(uuidString: response.workspaceID)
    }
```

Expose it through `CoreHub` the way `CoreHub` exposes `openRepository` (a method of the same name that forwards to the service; if `CoreHub` works against a protocol, add the method to the protocol and give test doubles a `nil` answer).

In `DesktopCoordinator.swift:444` the identity becomes:

```swift
            let existing = candidate.workspaces.first(where: { $0.path == root.path })?.id
            let indexed: UUID? = if relinkID == nil && existing == nil { try? await core.folderWorkspaceID(path: root.path) } else { nil }
            let identity = relinkID ?? existing ?? indexed ?? UUID()
```

using the name the coordinator already has for its Core (read the lines around 444; if the enclosing function is not `async`, make the call where the function first awaits the Core, before this line, and pass the result in).

Add a unit test next to the coordinator's import tests (`grep -rn "func test.*mport" apps/macos/RunnirTests | head`): a Core double that answers a fixed UUID for the folder, an import of that folder, and the registered workspace has that UUID; and a second test where the double answers `nil` and the workspace gets some other UUID.

- [ ] **Step 5: Build and test the app**

Run from the repository root:

```bash
xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/cli1 build
xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/cli1 test -only-testing:RunnirTests
```

Expected: `BUILD SUCCEEDED`, then `TEST SUCCEEDED`.

- [ ] **Step 6: Commit**

```bash
git add contracts core apps/macos
git commit -m "Contracts, Core, App: a folder's workspace id comes from the data folder's index"
```

---

### Task 4: A Core In The Caller's Process

**Files:**
- Create: `core/internal/server/standalone.go`
- Modify: `core/internal/server/server.go` (`RunWithOptions`)
- Test: `core/internal/server/standalone_test.go`

**Interfaces:**
- Consumes: `mcptools.New`, `mcptools.App`, `mcpCore` (in `mcp.go`), `service.folders` from Task 3.
- Produces:

```go
// Standalone is a Core without a socket, for the CLI's own process.
type Standalone struct{ /* unexported */ }
func NewStandalone(options Options) (*Standalone, error)
func (s *Standalone) Tools(app mcptools.App, log io.Writer) *mcptools.Tools
func (s *Standalone) OpenRepository(ctx context.Context, path, workspaceID string) (*corev1.Repository, error)
func (s *Standalone) SetGitHubToken(token string) error
func (s *Standalone) HasGitHubToken() bool
func (s *Standalone) Folders() *workspace.Index
func (s *Standalone) Close()
```

- [ ] **Step 1: Write the failing test**

```go
package server

import (
	"context"
	"testing"
)

func TestStandaloneOpensARepositoryWithItsDatabase(t *testing.T) {
	data := t.TempDir()
	tree := gitTree(t) // the helper Task 3's test uses
	core, err := NewStandalone(Options{DataDir: data})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	id, err := core.Folders().Assign(tree)
	if err != nil {
		t.Fatal(err)
	}
	repository, err := core.OpenRepository(context.Background(), tree, id)
	if err != nil || repository.GetId() == "" || repository.GetPath() == "" {
		t.Fatalf("open: %v, %v", repository, err)
	}
	if core.HasGitHubToken() {
		t.Fatal("a token before one was set")
	}
}

func TestStandaloneCloseTwice(t *testing.T) {
	core, err := NewStandalone(Options{})
	if err != nil {
		t.Fatal(err)
	}
	core.Close()
	core.Close()
}
```

Run: `go test ./internal/server -run Standalone`
Expected: FAIL, `undefined: NewStandalone`.

- [ ] **Step 2: Split `RunWithOptions`**

In `server.go`, move everything from `ledger, err := analytics.Open(...)` through the `core := &service{...}` literal out of `RunWithOptions` into:

```go
// parts is a Core's services without a transport.
type parts struct {
	core        *service
	bus         *events.Bus // the type events.New returns
	executions  *execution.Manager // the type execution.New returns
	mcpRequests *mcpbridge.Broker
	// close releases what build opened, in reverse order.
	close func()
}

// build makes a Core's services. clientSecret is not its concern.
func build(options Options) (*parts, error)
```

Rules for the move, so behaviour does not change:

- Every `defer X()` in the moved lines becomes an entry of a `closers []func()` slice appended in the same order; `parts.close` runs them last to first. That keeps `workspaces.Shutdown` after `repositories.Shutdown`, and `ledger.Close` last.
- The early `_ = listener.Close()` on the analytics error stays in `RunWithOptions`: `build` only returns the error.
- `grpc.NewServer(...)`, `corev1.RegisterRunnirCoreServer`, `startMcp`, the serve loop and the shutdown sequence stay in `RunWithOptions`, which now starts with the lock and listener as before, then `p, err := build(options)`, `defer p.close()`, and uses `p.core`, `p.bus`, `p.executions`, `p.mcpRequests` where it used the locals.
- Use the real type names for `bus` and `executions` (what `events.New` and `execution.New` return).

Run: `go test ./internal/server` — Expected: PASS, nothing but the move changed.

- [ ] **Step 3: Implement `standalone.go`**

```go
package server

import (
	"context"
	"io"
	"sync"
	"time"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/mcptools"
	"runnir/core/internal/workspace"
)

// Standalone is a Core without a socket, for the CLI's own process
// (docs/superpowers/specs/2026-12-08-standalone-cli-design.md). It writes
// to the same data folder as the app's Core; each workspace's lock keeps
// two writers apart (ADR 0007).
type Standalone struct {
	parts *parts
	once  sync.Once
}

// NewStandalone builds the Core's services. Close it.
func NewStandalone(options Options) (*Standalone, error) {
	p, err := build(options)
	if err != nil {
		return nil, err
	}
	return &Standalone{parts: p}, nil
}

// Tools runs the catalog's tools with this Core and the given app.
func (s *Standalone) Tools(app mcptools.App, log io.Writer) *mcptools.Tools {
	return mcptools.New(mcpCore{s.parts.core}, app, log)
}

// OpenRepository opens a working tree as the workspace with this id.
func (s *Standalone) OpenRepository(ctx context.Context, path, workspaceID string) (*corev1.Repository, error) {
	response, err := s.parts.core.OpenRepository(ctx, &corev1.OpenRepositoryRequest{Path: path, WorkspaceId: workspaceID})
	if err != nil {
		return nil, err
	}
	return response.GetRepository(), nil
}

// SetGitHubToken gives the Core github.com's token for this process.
func (s *Standalone) SetGitHubToken(token string) error {
	_, err := s.parts.core.SetGitHubCredential(context.Background(), &corev1.SetGitHubCredentialRequest{Token: token})
	return err
}

// HasGitHubToken reports github.com's token.
func (s *Standalone) HasGitHubToken() bool { return s.parts.core.hasCredential() }

// Folders is the data folder's index of workspace ids.
func (s *Standalone) Folders() *workspace.Index { return s.parts.core.folders }

// Close stops what runs and closes every workspace. Safe to call twice.
func (s *Standalone) Close() {
	s.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), executionShutdownGrace)
		s.parts.executions.Shutdown(ctx)
		cancel()
		s.parts.bus.Close()
		s.parts.mcpRequests.Close()
		s.parts.close()
	})
}

var _ = time.Second // keep the import if the grace constants move
```

Delete the last line if `time` is otherwise unused; `hasCredential` is the method at `service.go:98` (use its real name and receiver).

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/server && go vet ./internal/server`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add core/internal/server
git commit -m "Core: a Core in the caller's process, without a socket"
```

---

### Task 5: The App's Answers Without The App

**Files:**
- Create: `core/internal/headless/app.go`
- Test: `core/internal/headless/app_test.go`

**Interfaces:**
- Consumes: `mcptools.App`; `mcpbridge.Refusal` (a string type whose text reaches the client as it is).
- Produces:

```go
// Core is what the headless app needs of a standalone Core.
type Core interface {
	OpenRepository(ctx context.Context, path, workspaceID string) (*corev1.Repository, error)
	Folders() *workspace.Index
}
func New(core Core, folder string) *App          // folder: the working directory or --repo
func WorkingTree(folder string) (string, error) // the root that holds .git
```

`*App` implements `mcptools.App`.

- [ ] **Step 1: Write the failing test**

```go
package headless

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/mcpbridge"
	"runnir/core/internal/workspace"
)

type fakeCore struct {
	index         *workspace.Index
	path, id      string
	originHost    string
	opened        int
}

func (f *fakeCore) OpenRepository(_ context.Context, path, id string) (*corev1.Repository, error) {
	f.path, f.id = path, id
	f.opened++
	return &corev1.Repository{Id: "repo-1", Path: path, Branch: "main"}, nil
}
func (f *fakeCore) Folders() *workspace.Index { return f.index }

func tree(t *testing.T) string {
	t.Helper()
	root, _ := filepath.EvalSymlinks(t.TempDir())
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "a", "b"), 0o700); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestWorkingTreeFromInside(t *testing.T) {
	root := tree(t)
	found, err := WorkingTree(filepath.Join(root, "a", "b"))
	if err != nil || found != root {
		t.Fatalf("got %q, %v", found, err)
	}
	if _, err := WorkingTree(t.TempDir()); err == nil {
		t.Fatal("a folder outside Git was a working tree")
	}
}

func TestOpenUsesTheIndexedId(t *testing.T) {
	root := tree(t)
	core := &fakeCore{index: workspace.OpenIndex(t.TempDir())}
	app := New(core, filepath.Join(root, "a"))
	opened, err := app.Open(context.Background(), "test", root, true)
	if err != nil {
		t.Fatal(err)
	}
	want, _, _ := core.index.Lookup(root)
	if core.path != root || core.id != want || want == "" {
		t.Fatalf("opened %q as %q, index has %q", core.path, core.id, want)
	}
	if opened.GetRepositoryId() != "repo-1" || opened.GetBranch() != "main" || opened.GetWorkspace().GetName() != filepath.Base(root) {
		t.Fatalf("answer: %v", opened)
	}
	if _, err := app.Open(context.Background(), "test", filepath.Join(root, "a", "b"), false); err != nil || core.opened != 2 {
		t.Fatalf("a folder inside the tree: %v", err)
	}
}

func TestOpenRefusesAnotherRepository(t *testing.T) {
	root, other := tree(t), tree(t)
	app := New(&fakeCore{index: workspace.OpenIndex("")}, root)
	_, err := app.Open(context.Background(), "test", other, false)
	var refusal mcpbridge.Refusal
	if !errors.As(err, &refusal) {
		t.Fatalf("got %v", err)
	}
}

func TestWorkspacesIsTheCurrentOne(t *testing.T) {
	root := tree(t)
	app := New(&fakeCore{index: workspace.OpenIndex("")}, root)
	list, err := app.Workspaces(context.Background(), "test")
	if err != nil || len(list.GetWorkspaces()) != 1 || list.GetWorkspaces()[0].GetPath() != root {
		t.Fatalf("got %v, %v", list, err)
	}
	outside := New(&fakeCore{index: workspace.OpenIndex("")}, t.TempDir())
	if list, _ := outside.Workspaces(context.Background(), "test"); len(list.GetWorkspaces()) != 0 {
		t.Fatal("a workspace outside Git")
	}
}

func TestLocalRunsAndValuesAreRefused(t *testing.T) {
	app := New(&fakeCore{index: workspace.OpenIndex("")}, tree(t))
	var refusal mcpbridge.Refusal
	if _, err := app.Start(context.Background(), "test", "x", nil); !errors.As(err, &refusal) {
		t.Fatalf("start: %v", err)
	}
	if _, err := app.List(context.Background(), "test", "x"); !errors.As(err, &refusal) {
		t.Fatalf("list: %v", err)
	}
	if _, err := app.Set(context.Background(), nil); !errors.As(err, &refusal) {
		t.Fatalf("set: %v", err)
	}
}
```

Run: `go test ./internal/headless`
Expected: FAIL, the package does not exist.

- [ ] **Step 2: Implement**

```go
// Package headless answers what the tools ask the app when there is no
// app: the workspace is the Git working tree the command runs in
// (docs/superpowers/specs/2026-12-08-standalone-cli-design.md).
package headless

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/mcpbridge"
	"runnir/core/internal/workspace"
)

const (
	noLocalRuns = "Local runs without the Runnir app come in a later version of this command. Open Runnir, or run the workflow with act."
	noValues    = "Values without the Runnir app come in a later version of this command. Open Runnir to save values."
)

// Core is what the headless app needs of a standalone Core.
type Core interface {
	OpenRepository(ctx context.Context, path, workspaceID string) (*corev1.Repository, error)
	Folders() *workspace.Index
}

// App implements mcptools.App for one working tree.
type App struct {
	core   Core
	folder string
}

// New answers for the working tree that holds folder.
func New(core Core, folder string) *App { return &App{core: core, folder: folder} }

// WorkingTree is the nearest folder at or above folder that holds .git (a
// directory, or a file in a linked working tree).
func WorkingTree(folder string) (string, error) {
	current, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Lstat(filepath.Join(current, ".git")); err == nil {
			return current, nil
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", errors.New("not inside a Git working tree")
		}
		current = parent
	}
}

func (a *App) own() (*corev1.McpWorkspace, error) {
	root, err := WorkingTree(a.folder)
	if err != nil {
		return nil, mcpbridge.Refusal("This folder is not inside a Git working tree. Run the command in a repository, or pass --repo.")
	}
	return &corev1.McpWorkspace{Name: filepath.Base(root), Path: root}, nil
}

// Workspaces is the current working tree, or none outside Git.
func (a *App) Workspaces(context.Context, string) (*corev1.McpWorkspaces, error) {
	own, err := a.own()
	if err != nil {
		return &corev1.McpWorkspaces{}, nil
	}
	if id, ok, _ := a.core.Folders().Lookup(own.GetPath()); ok {
		own.WorkspaceId = id
	}
	return &corev1.McpWorkspaces{Workspaces: []*corev1.McpWorkspace{own}}, nil
}

// Open opens the current working tree when repository names it: its
// folder, a folder inside it, or its name. The user ran the command, so
// actions are allowed.
func (a *App) Open(ctx context.Context, _ string, repository string, _ bool) (*corev1.McpOpenedWorkspace, error) {
	own, err := a.own()
	if err != nil {
		return nil, err
	}
	if repository != own.GetName() {
		named, err := WorkingTree(repository)
		if err != nil || named != own.GetPath() {
			return nil, mcpbridge.Refusal("Without the Runnir app this command works in one repository: " + own.GetPath() + ". Run it there, or pass --repo.")
		}
	}
	id, err := a.core.Folders().Assign(own.GetPath())
	if err != nil {
		return nil, mcpbridge.Refusal("Runnir's data folder could not be written: " + strings.TrimSpace(err.Error()) + ".")
	}
	opened, err := a.core.OpenRepository(ctx, own.GetPath(), id)
	if err != nil {
		return nil, err
	}
	own.WorkspaceId = id
	return &corev1.McpOpenedWorkspace{Workspace: own, RepositoryId: opened.GetId(), Branch: opened.GetBranch()}, nil
}

func (a *App) Start(context.Context, string, string, *corev1.McpLocalRunStart) (*corev1.McpLocalRunStarted, error) {
	return nil, mcpbridge.Refusal(noLocalRuns)
}

func (a *App) List(context.Context, string, string) (*corev1.McpValueSets, error) {
	return nil, mcpbridge.Refusal(noValues)
}

func (a *App) Set(context.Context, *corev1.McpRequest) (*corev1.McpSavedValues, error) {
	return nil, mcpbridge.Refusal(noValues)
}
```

Check `mcpbridge.Refusal` in `core/internal/mcpbridge/broker.go` first: `mcptools.message` matches it with `errors.As(err, &app)` on a value, so it must be an error type whose value is the text. If it is declared differently (a struct, or a pointer receiver), build the refusals the way `broker.go` does.

- [ ] **Step 3: Run the tests**

Run: `go test ./internal/headless && go vet ./internal/headless`
Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add core/internal/headless
git commit -m "Core: the app's answers without the app, for one working tree"
```

---

### Task 6: Commands From The Catalog

**Files:**
- Create: `core/internal/cli/commands.go`
- Test: `core/internal/cli/commands_test.go`

**Interfaces:**
- Consumes: `mcptools.Catalog`, the tool name constants.
- Produces:

```go
// Command is one command line form of a tool.
type Command struct {
	Words      []string          // "runs", "list"
	Tool       string
	Positional []string          // arguments filled by position, in order
	Rename     map[string]string // flag name -> argument name, where they differ
	Summary    string
}
var Commands []Command
// Arguments turns a command's words after its name into the tool's
// arguments as JSON. repository is set when the tool takes one.
func (c Command) Arguments(args []string, repository string) (json.RawMessage, error)
func Find(args []string) (Command, []string, bool) // the longest match of leading words
```

Flags are the tool's arguments with `_` written as `-`: `--run-id 5`, `--refresh`, `--input NAME=VALUE` (objects, repeatable), `--label a --label b` (arrays of strings, repeatable). `--name=value` is accepted too. A usage error is a `UsageError`.

- [ ] **Step 1: Write the failing test**

```go
package cli

import (
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"

	"runnir/core/internal/mcptools"
)

func properties(t *testing.T, tool string) map[string]map[string]any {
	t.Helper()
	for _, entry := range mcptools.Catalog {
		if entry.Name == tool {
			var schema struct {
				Properties map[string]map[string]any `json:"properties"`
			}
			if err := json.Unmarshal(entry.InputSchema, &schema); err != nil {
				t.Fatal(err)
			}
			return schema.Properties
		}
	}
	t.Fatalf("no tool %s", tool)
	return nil
}

// later lists the tools whose commands come with parts 2 and 3.
var later = map[string]bool{
	mcptools.ListLocalRuns: true, mcptools.GetLocalRun: true, mcptools.StartLocalRun: true,
	mcptools.StopLocalRun: true, mcptools.ListValueSets: true, mcptools.SetValues: true,
}

func TestEveryToolHasACommand(t *testing.T) {
	have := map[string]bool{}
	for _, command := range Commands {
		have[command.Tool] = true
	}
	for _, tool := range mcptools.Catalog {
		if !have[tool.Name] && !later[tool.Name] {
			t.Errorf("%s has no command", tool.Name)
		}
		if have[tool.Name] && later[tool.Name] {
			t.Errorf("%s has a command: take it out of later", tool.Name)
		}
	}
}

func TestCommandsNameOnlyRealArguments(t *testing.T) {
	seen := map[string]bool{}
	for _, command := range Commands {
		words := strings.Join(command.Words, " ")
		if seen[words] {
			t.Errorf("%q twice", words)
		}
		seen[words] = true
		props := properties(t, command.Tool)
		for _, name := range command.Positional {
			if _, ok := props[name]; !ok {
				t.Errorf("%q: positional %q is not an argument of %s", words, name, command.Tool)
			}
		}
		for flag, name := range command.Rename {
			if _, ok := props[name]; !ok {
				t.Errorf("%q: --%s names %q, not an argument of %s", words, flag, name, command.Tool)
			}
		}
	}
}

func arguments(t *testing.T, line string) map[string]any {
	t.Helper()
	command, rest, ok := Find(strings.Fields(line))
	if !ok {
		t.Fatalf("no command for %q", line)
	}
	raw, err := command.Arguments(rest, "/repo")
	if err != nil {
		t.Fatalf("%q: %v", line, err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestArguments(t *testing.T) {
	cases := []struct {
		line string
		want map[string]any
	}{
		{"workflows list", map[string]any{"repository": "/repo"}},
		{"workflows get ci.yml", map[string]any{"repository": "/repo", "workflow": "ci.yml"}},
		{"plan pull_request --target main", map[string]any{"repository": "/repo", "scenario": "pull_request", "target": "main"}},
		{"runs list --status failure --limit 5 --refresh", map[string]any{"repository": "/repo", "status": "failure", "limit": float64(5), "refresh": true}},
		{"runs get 42", map[string]any{"repository": "/repo", "run_id": float64(42)}},
		{"runs rerun 42 --mode job --job-id=7", map[string]any{"repository": "/repo", "run_id": float64(42), "mode": "job", "job_id": float64(7)}},
		{"logs 7 --search error --lines 50", map[string]any{"repository": "/repo", "job_id": float64(7), "search": "error", "lines": float64(50)}},
		{"dispatch ci.yml --ref main --input env=prod --input dry=true", map[string]any{"repository": "/repo", "workflow": "ci.yml", "ref": "main", "inputs": map[string]any{"env": "prod", "dry": "true"}}},
		{"prs", map[string]any{}},
		{"workspaces", map[string]any{}},
	}
	for _, c := range cases {
		if got := arguments(t, c.line); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: got %v, want %v", c.line, got, c.want)
		}
	}
}

func TestUsageErrors(t *testing.T) {
	for _, line := range []string{
		"runs get", "runs get 42 43", "runs get abc", "runs list --nope 1", "runs list --limit", "runs list --limit x",
		"dispatch ci.yml --input novalue",
	} {
		command, rest, ok := Find(strings.Fields(line))
		if !ok {
			t.Fatalf("no command for %q", line)
		}
		_, err := command.Arguments(rest, "/repo")
		var usage UsageError
		if !errors.As(err, &usage) {
			t.Errorf("%q: got %v, want a usage error", line, err)
		}
	}
}

func TestFindTakesTheLongestMatch(t *testing.T) {
	command, rest, ok := Find([]string{"runs", "get", "5"})
	if !ok || command.Tool != mcptools.GetRun || len(rest) != 1 {
		t.Fatalf("got %v %v %v", command.Words, rest, ok)
	}
	if _, _, ok := Find([]string{"nope"}); ok {
		t.Fatal("found a command for nope")
	}
	var words []string
	for _, c := range Commands {
		words = append(words, strings.Join(c.Words, " "))
	}
	if !sort.StringsAreSorted(words) {
		t.Errorf("keep Commands sorted by words: %v", words)
	}
}
```

Before running, check two things in `core/internal/mcptools/catalog.go` and correct the table in Step 3 and the cases above to the real argument names and types: the arguments of `runnir_get_run`, `runnir_cancel_run`, `runnir_rerun_run` (`run_id`, `mode`, `job_id`), `runnir_get_job_log` (`job_id`, `step`, `search`, `lines`), `runnir_dispatch_workflow` (`workflow`, `ref`, `inputs`) and `runnir_list_pull_requests` (`github_repository`, no `repository`); and whether ids are JSON integers or strings (a string id makes the expected values `"42"`, not `float64(42)`).

Run: `go test ./internal/cli`
Expected: FAIL, the package does not exist.

- [ ] **Step 2: Implement the table and the parser**

```go
// Package cli is Runnir's command line: one command per tool of
// mcptools.Catalog, with the tool's arguments as flags
// (docs/superpowers/specs/2026-12-08-standalone-cli-design.md).
package cli

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"runnir/core/internal/mcptools"
)

// Command is one command line form of a tool.
type Command struct {
	Words      []string
	Tool       string
	Positional []string
	Rename     map[string]string
	Summary    string
}

// Commands, sorted by their words.
var Commands = []Command{
	{Words: []string{"dispatch"}, Tool: mcptools.DispatchWorkflow, Positional: []string{"workflow"}, Rename: map[string]string{"input": "inputs"}, Summary: "Start a workflow on GitHub"},
	{Words: []string{"logs"}, Tool: mcptools.GetJobLog, Positional: []string{"job_id"}, Summary: "Read a job's log"},
	{Words: []string{"plan"}, Tool: mcptools.PlanScenario, Positional: []string{"scenario"}, Summary: "What a pull request, push, merge or tag starts"},
	{Words: []string{"prs"}, Tool: mcptools.ListPullRequests, Summary: "Your pull requests with their CI"},
	{Words: []string{"runs", "cancel"}, Tool: mcptools.CancelRun, Positional: []string{"run_id"}, Summary: "Cancel a run on GitHub"},
	{Words: []string{"runs", "get"}, Tool: mcptools.GetRun, Positional: []string{"run_id"}, Summary: "A run and its jobs"},
	{Words: []string{"runs", "list"}, Tool: mcptools.ListRuns, Summary: "Runs on GitHub, newest first"},
	{Words: []string{"runs", "rerun"}, Tool: mcptools.RerunRun, Positional: []string{"run_id"}, Summary: "Re-run on GitHub"},
	{Words: []string{"workflows", "get"}, Tool: mcptools.GetWorkflow, Positional: []string{"workflow"}, Summary: "One workflow with actionlint's problems"},
	{Words: []string{"workflows", "list"}, Tool: mcptools.ListWorkflows, Summary: "The repository's workflows"},
	{Words: []string{"workspaces"}, Tool: mcptools.ListWorkspaces, Summary: "The workspaces Runnir knows"},
}

// UsageError is a wrong command line; the CLI exits 2 for it.
type UsageError string

func (e UsageError) Error() string { return string(e) }

func usagef(format string, args ...any) error { return UsageError(fmt.Sprintf(format, args...)) }

// Find is the command whose words start args, the longest first, and what
// follows them.
func Find(args []string) (Command, []string, bool) {
	best := -1
	for i, command := range Commands {
		if len(command.Words) > len(args) {
			continue
		}
		match := true
		for j, word := range command.Words {
			if args[j] != word {
				match = false
				break
			}
		}
		if match && (best < 0 || len(command.Words) > len(Commands[best].Words)) {
			best = i
		}
	}
	if best < 0 {
		return Command{}, nil, false
	}
	return Commands[best], args[len(Commands[best].Words):], true
}

type property struct {
	Type any `json:"type"`
}

func (p property) kind() string {
	if s, ok := p.Type.(string); ok {
		return s
	}
	return "string"
}

// schema reads the argument names and kinds of the command's tool.
func (c Command) schema() map[string]property {
	for _, tool := range mcptools.Catalog {
		if tool.Name == c.Tool {
			var parsed struct {
				Properties map[string]property `json:"properties"`
			}
			_ = json.Unmarshal(tool.InputSchema, &parsed)
			return parsed.Properties
		}
	}
	return nil
}

// scalar reads text as the JSON kind an argument has.
func scalar(name, kind, text string) (any, error) {
	switch kind {
	case "integer":
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return nil, usagef("%s must be a whole number.", name)
		}
		return n, nil
	case "number":
		n, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, usagef("%s must be a number.", name)
		}
		return n, nil
	case "boolean":
		b, err := strconv.ParseBool(text)
		if err != nil {
			return nil, usagef("%s must be true or false.", name)
		}
		return b, nil
	default:
		return text, nil
	}
}

// Arguments turns what follows a command's words into its tool's
// arguments. Unknown flags and missing values are usage errors; whether a
// value is allowed is the tool's own check.
func (c Command) Arguments(args []string, repository string) (json.RawMessage, error) {
	props := c.schema()
	out := map[string]any{}
	if _, takes := props["repository"]; takes {
		out["repository"] = repository
	}
	position := 0
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			if position >= len(c.Positional) {
				return nil, usagef("Unexpected argument %q.", arg)
			}
			name := c.Positional[position]
			value, err := scalar(name, props[name].kind(), arg)
			if err != nil {
				return nil, err
			}
			out[name] = value
			position++
			continue
		}
		flag, inline, hasInline := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		name := strings.ReplaceAll(flag, "-", "_")
		if renamed, ok := c.Rename[flag]; ok {
			name = renamed
		}
		prop, known := props[name]
		if !known || name == "repository" {
			return nil, usagef("--%s is not a flag of this command.", flag)
		}
		kind := prop.kind()
		if kind == "boolean" && !hasInline {
			out[name] = true
			continue
		}
		text := inline
		if !hasInline {
			if i+1 >= len(args) {
				return nil, usagef("--%s needs a value.", flag)
			}
			i++
			text = args[i]
		}
		switch kind {
		case "object":
			key, value, ok := strings.Cut(text, "=")
			if !ok || key == "" {
				return nil, usagef("--%s takes NAME=VALUE.", flag)
			}
			object, _ := out[name].(map[string]any)
			if object == nil {
				object = map[string]any{}
			}
			object[key] = value
			out[name] = object
		case "array":
			list, _ := out[name].([]any)
			out[name] = append(list, text)
		default:
			value, err := scalar("--"+flag, kind, text)
			if err != nil {
				return nil, err
			}
			out[name] = value
		}
	}
	return json.Marshal(out)
}
```

A positional argument that is left out is not an error here when the tool marks it optional (`plan` without a scenario); for a required one the tool's own refusal would name the argument in snake case, so add to `Arguments`, before the `return`, a check against the schema's `required` list (parse `required []string` next to `properties`): for a missing required positional return `usagef("Give the %s.", strings.ReplaceAll(name, "_", " "))`. `TestUsageErrors`' `runs get` covers it.

- [ ] **Step 3: Run the tests**

Run: `go test ./internal/cli && go vet ./internal/cli`
Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add core/internal/cli
git commit -m "Core: command lines for the catalog's tools, flags from their schemas"
```

---

### Task 7: The App's Core Or A Standalone One

**Files:**
- Create: `core/internal/cli/connect.go`
- Test: `core/internal/cli/connect_test.go`

**Interfaces:**
- Consumes: `mcp.Bridge`, `mcp.DialBridge`, `server.NewStandalone`, `server.McpSocketName`, `headless.New`, `github.CLIToken`, `github.RunGh`.
- Produces:

```go
// Connection is where tool calls go.
type Connection struct {
	Bridge      mcp.Bridge
	Standalone  bool
	TokenSource string // standalone only; "" when no token was found
	Close       func()
}
// Settings are what Connect needs to know; the zero Env and Gh use the
// process environment and the gh on PATH.
type Settings struct {
	DataDir    string // the app's support folder
	Folder     string // the working directory or --repo
	Standalone bool   // --standalone: never ask the app
	BundledAct string
	Env        func(string) string
	Gh         func(ctx context.Context, args ...string) (string, error)
	Log        io.Writer // tool call lines; nil drops them
}
func Connect(ctx context.Context, settings Settings) (*Connection, error)
```

- [ ] **Step 1: Write the failing test**

```go
package cli

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"

	"runnir/core/internal/server"
)

func noGh(context.Context, ...string) (string, error) { return "", os.ErrNotExist }

func TestConnectStandaloneWithoutASocket(t *testing.T) {
	connection, err := Connect(context.Background(), Settings{DataDir: t.TempDir(), Folder: t.TempDir(),
		Env: func(string) string { return "" }, Gh: noGh})
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if !connection.Standalone || connection.TokenSource != "" {
		t.Fatalf("got %+v", connection)
	}
}

func TestConnectNamesTheTokenSource(t *testing.T) {
	env := func(name string) string {
		if name == "GITHUB_TOKEN" {
			return "ghp_0123456789abcdefghijklmnopqrstuvwxyzAB"
		}
		return ""
	}
	connection, err := Connect(context.Background(), Settings{DataDir: t.TempDir(), Folder: t.TempDir(), Env: env, Gh: noGh})
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if connection.TokenSource != "GITHUB_TOKEN" {
		t.Fatalf("source %q", connection.TokenSource)
	}
}

func TestConnectPrefersTheAppsSocket(t *testing.T) {
	// A short path: a socket's path is limited to about 100 bytes.
	data, err := os.MkdirTemp("/tmp", "rn")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(data)
	listener, err := net.Listen("unix", filepath.Join(data, server.McpSocketName))
	if err != nil {
		t.Skip("no Unix sockets here")
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	connection, err := Connect(context.Background(), Settings{DataDir: data, Folder: t.TempDir(), Env: func(string) string { return "" }, Gh: noGh})
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if connection.Standalone {
		t.Fatal("went standalone with the app's socket there")
	}
	forced, err := Connect(context.Background(), Settings{DataDir: data, Folder: t.TempDir(), Standalone: true, Env: func(string) string { return "" }, Gh: noGh})
	if err != nil {
		t.Fatal(err)
	}
	defer forced.Close()
	if !forced.Standalone {
		t.Fatal("--standalone asked the app")
	}
}
```

If `github.NewAccounts`' `Set` refuses the made-up token of the second test (read `core/internal/github/token.go` for the shapes it accepts), use a token of a shape it accepts; the test must not reach the network, and `Set` only classifies the token's text.

Run: `go test ./internal/cli -run Connect`
Expected: FAIL, `undefined: Connect`.

- [ ] **Step 2: Implement**

```go
package cli

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/github"
	"runnir/core/internal/headless"
	"runnir/core/internal/mcp"
	"runnir/core/internal/mcptools"
	"runnir/core/internal/server"
)

// Connection is where tool calls go.
type Connection struct {
	Bridge      mcp.Bridge
	Standalone  bool
	TokenSource string
	Close       func()
}

// Settings are what Connect needs to know.
type Settings struct {
	DataDir    string
	Folder     string
	Standalone bool
	BundledAct string
	Env        func(string) string
	Gh         func(ctx context.Context, args ...string) (string, error)
	Log        io.Writer
}

// appListens reports a Core of the app accepting connections on mcp.sock.
// A leftover socket file of an app that quit refuses the connection.
func appListens(dataDir string) bool {
	conn, err := net.DialTimeout("unix", filepath.Join(dataDir, server.McpSocketName), 300*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// Connect reaches the app's Core when the app runs, and otherwise builds a
// Core in this process for the working tree of settings.Folder.
func Connect(ctx context.Context, settings Settings) (*Connection, error) {
	if !settings.Standalone && appListens(settings.DataDir) {
		return &Connection{Bridge: mcp.DialBridge(filepath.Join(settings.DataDir, server.McpSocketName)), Close: func() {}}, nil
	}
	env, gh := settings.Env, settings.Gh
	if env == nil {
		env = os.Getenv
	}
	if gh == nil {
		gh = github.RunGh
	}
	core, err := server.NewStandalone(server.Options{DataDir: settings.DataDir, BundledAct: settings.BundledAct})
	if err != nil {
		return nil, err
	}
	connection := &Connection{Standalone: true, Close: core.Close}
	if token, source := github.CLIToken(ctx, env, gh); token != "" {
		// A token of a shape GitHub does not issue is left out, and the
		// commands say that no token was found.
		if core.SetGitHubToken(token) == nil {
			connection.TokenSource = source
		}
	}
	connection.Bridge = inProcess{tools: core.Tools(headless.New(core, settings.Folder), settings.Log)}
	return connection, nil
}

// inProcess runs tools in this process behind the bridge's interface.
type inProcess struct{ tools *mcptools.Tools }

func (b inProcess) CallTool(ctx context.Context, request *corev1.McpBridgeCallToolRequest) (*corev1.McpBridgeCallToolResponse, error) {
	result := b.tools.Call(ctx, request.GetClient(), request.GetTool(), json.RawMessage(request.GetArgumentsJson()))
	out := &corev1.McpBridgeCallToolResponse{Text: result.Text, IsError: result.IsError}
	if result.Structured != nil {
		data, err := json.Marshal(result.Structured)
		if err != nil {
			return nil, err
		}
		out.StructuredJson = string(data)
	}
	return out, nil
}
```

`*server.Standalone` satisfies `headless.Core` through `OpenRepository` and `Folders` of Task 4.

- [ ] **Step 3: Run the tests**

Run: `go test ./internal/cli && go vet ./internal/cli`
Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add core/internal/cli
git commit -m "Core: the CLI reaches the app's Core when it runs, its own otherwise"
```

---

### Task 8: Running A Command

**Files:**
- Create: `core/internal/cli/run.go`, `core/internal/cli/doctor.go`
- Modify: `core/cmd/runnir/main.go`
- Test: `core/internal/cli/run_test.go`, `core/cmd/runnir/main_test.go`

**Interfaces:**
- Consumes: `Find`, `Command.Arguments`, `UsageError`, `Connect`, `Settings`, `Connection`, `headless.WorkingTree`.
- Produces: `func Run(ctx context.Context, args []string, out, diagnostics io.Writer, settings Settings) int`; `func Usage() string`. Global flags, anywhere on the line: `--json`, `--repo PATH`, `--standalone`, `--help`. `cli.Run` with `connect` replaced in tests through the unexported `var connect = Connect`.

- [ ] **Step 1: Write the failing test**

```go
package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
)

type fakeBridge struct {
	tool, arguments string
	answer          *corev1.McpBridgeCallToolResponse
}

func (f *fakeBridge) CallTool(_ context.Context, r *corev1.McpBridgeCallToolRequest) (*corev1.McpBridgeCallToolResponse, error) {
	f.tool, f.arguments = r.GetTool(), r.GetArgumentsJson()
	return f.answer, nil
}

func with(t *testing.T, bridge *fakeBridge, standalone bool, source string) *Settings {
	t.Helper()
	old := connect
	var got Settings
	connect = func(_ context.Context, settings Settings) (*Connection, error) {
		got = settings
		return &Connection{Bridge: bridge, Standalone: standalone, TokenSource: source, Close: func() {}}, nil
	}
	t.Cleanup(func() { connect = old })
	return &got
}

func TestRunPrintsTextAndJson(t *testing.T) {
	bridge := &fakeBridge{answer: &corev1.McpBridgeCallToolResponse{Text: "2 runs\n{\"runs\":[]}", StructuredJson: `{"runs":[]}`}}
	with(t, bridge, false, "")
	var out, diagnostics bytes.Buffer
	if code := Run(context.Background(), []string{"runs", "list", "--limit", "2"}, &out, &diagnostics, Settings{Folder: "/repo"}); code != 0 {
		t.Fatalf("exit %d: %s", code, &diagnostics)
	}
	if bridge.tool != "runnir_list_runs" || !strings.Contains(bridge.arguments, `"limit":2`) || !strings.Contains(bridge.arguments, `"repository":"/repo"`) {
		t.Fatalf("called %s with %s", bridge.tool, bridge.arguments)
	}
	if out.String() != "2 runs\n{\"runs\":[]}\n" {
		t.Fatalf("text: %q", &out)
	}
	out.Reset()
	Run(context.Background(), []string{"--json", "runs", "list"}, &out, &diagnostics, Settings{Folder: "/repo"})
	if out.String() != "{\"runs\":[]}\n" {
		t.Fatalf("json: %q", &out)
	}
}

func TestRunRepoAndStandaloneReachConnect(t *testing.T) {
	got := with(t, &fakeBridge{answer: &corev1.McpBridgeCallToolResponse{Text: "ok"}}, true, "gh")
	var out, diagnostics bytes.Buffer
	Run(context.Background(), []string{"workflows", "list", "--repo", "/other", "--standalone"}, &out, &diagnostics, Settings{Folder: "/repo"})
	if got.Folder != "/other" || !got.Standalone {
		t.Fatalf("settings: %+v", *got)
	}
}

func TestRunARefusalExitsOne(t *testing.T) {
	with(t, &fakeBridge{answer: &corev1.McpBridgeCallToolResponse{Text: "No such run.", IsError: true}}, false, "")
	var out, diagnostics bytes.Buffer
	if code := Run(context.Background(), []string{"runs", "get", "9"}, &out, &diagnostics, Settings{Folder: "/repo"}); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if out.Len() != 0 || !strings.Contains(diagnostics.String(), "No such run.") {
		t.Fatalf("out %q, diagnostics %q", &out, &diagnostics)
	}
}

func TestRunWithoutATokenSaysHowToGiveOne(t *testing.T) {
	with(t, &fakeBridge{answer: &corev1.McpBridgeCallToolResponse{Text: "Sign in to GitHub first.", IsError: true}}, true, "")
	var out, diagnostics bytes.Buffer
	Run(context.Background(), []string{"runs", "list"}, &out, &diagnostics, Settings{Folder: "/repo"})
	if !strings.Contains(diagnostics.String(), "GH_TOKEN") || !strings.Contains(diagnostics.String(), "gh auth login") {
		t.Fatalf("diagnostics: %q", &diagnostics)
	}
}

func TestRunUsage(t *testing.T) {
	with(t, &fakeBridge{}, false, "")
	for _, line := range [][]string{{}, {"nope"}, {"runs"}, {"runs", "get"}, {"runs", "list", "--repo"}} {
		var out, diagnostics bytes.Buffer
		if code := Run(context.Background(), line, &out, &diagnostics, Settings{Folder: "/repo"}); code != 2 {
			t.Errorf("%v: exit %d", line, code)
		}
		if diagnostics.Len() == 0 {
			t.Errorf("%v: nothing said", line)
		}
	}
	var out, diagnostics bytes.Buffer
	if code := Run(context.Background(), []string{"--help"}, &out, &diagnostics, Settings{}); code != 0 || !strings.Contains(out.String(), "runs list") {
		t.Fatalf("help: exit %d, %q", code, &out)
	}
}

func TestDoctorNeverPrintsAToken(t *testing.T) {
	with(t, &fakeBridge{}, true, "GH_TOKEN")
	var out, diagnostics bytes.Buffer
	if code := Run(context.Background(), []string{"doctor"}, &out, &diagnostics, Settings{Folder: "/repo", DataDir: "/data"}); code != 0 {
		t.Fatalf("exit %d: %s", code, &diagnostics)
	}
	for _, want := range []string{"Core: standalone", "GitHub token: from GH_TOKEN", "Data folder: /data"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("doctor lacks %q: %s", want, &out)
		}
	}
}
```

Run: `go test ./internal/cli -run 'Run|Doctor'`
Expected: FAIL, `undefined: Run`.

- [ ] **Step 2: Implement `run.go`**

```go
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
)

// connect is Connect, replaced in tests.
var connect = Connect

const client = "runnir CLI"

// Usage lists the commands.
func Usage() string {
	var b strings.Builder
	b.WriteString("usage: runnir COMMAND [ARGUMENTS] [--json] [--repo PATH] [--standalone]\n\n")
	for _, command := range Commands {
		words := strings.Join(command.Words, " ")
		for _, name := range command.Positional {
			words += " " + strings.ToUpper(name)
		}
		fmt.Fprintf(&b, "  %-28s %s\n", words, command.Summary)
	}
	fmt.Fprintf(&b, "  %-28s %s\n", "doctor", "What this command found: the Core, the token's source, the data folder")
	fmt.Fprintf(&b, "  %-28s %s\n", "mcp", "Serve the same tools to an MCP client over stdin and stdout")
	b.WriteString("\nWith the Runnir app running, commands go through it; otherwise they work on the repository of the current folder.\n")
	return b.String()
}

// globals takes --json, --repo, --standalone and --help out of args.
func globals(args []string) (rest []string, json, standalone, help bool, repo string, err error) {
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "--json":
			json = true
		case arg == "--standalone":
			standalone = true
		case arg == "--help" || arg == "-h":
			help = true
		case arg == "--repo":
			if i+1 >= len(args) {
				return nil, false, false, false, "", UsageError("--repo needs a folder.")
			}
			i++
			repo = args[i]
		case strings.HasPrefix(arg, "--repo="):
			repo = strings.TrimPrefix(arg, "--repo=")
		default:
			rest = append(rest, arg)
		}
	}
	return rest, json, standalone, help, repo, nil
}

// Run runs one command line and returns its exit code: 0, 1 for a refusal
// or failure, 2 for a wrong command line.
func Run(ctx context.Context, args []string, out, diagnostics io.Writer, settings Settings) int {
	rest, asJSON, standalone, help, repo, err := globals(args)
	if err != nil {
		fmt.Fprintln(diagnostics, err)
		return 2
	}
	if help {
		fmt.Fprint(out, Usage())
		return 0
	}
	if repo != "" {
		settings.Folder = repo
	}
	settings.Standalone = settings.Standalone || standalone
	if len(rest) == 1 && rest[0] == "doctor" {
		return doctor(ctx, out, diagnostics, settings)
	}
	command, after, ok := Find(rest)
	if !ok {
		fmt.Fprint(diagnostics, Usage())
		return 2
	}
	arguments, err := command.Arguments(after, settings.Folder)
	var usage UsageError
	if errors.As(err, &usage) {
		fmt.Fprintln(diagnostics, usage)
		return 2
	}
	if err != nil {
		fmt.Fprintln(diagnostics, "runnir: the arguments could not be read")
		return 2
	}
	connection, err := connect(ctx, settings)
	if err != nil {
		fmt.Fprintln(diagnostics, "runnir: the Core could not start:", err)
		return 1
	}
	defer connection.Close()
	answer, err := connection.Bridge.CallTool(ctx, &corev1.McpBridgeCallToolRequest{Client: client, Tool: command.Tool, ArgumentsJson: string(arguments)})
	if err != nil {
		fmt.Fprintln(diagnostics, "runnir: Runnir could not answer. If the app is starting, try again, or pass --standalone.")
		return 1
	}
	if answer.GetIsError() {
		fmt.Fprintln(diagnostics, answer.GetText())
		if connection.Standalone && connection.TokenSource == "" {
			fmt.Fprintln(diagnostics, "No GitHub token was found: set GH_TOKEN, or sign in with `gh auth login`.")
		}
		return 1
	}
	text := answer.GetText()
	if asJSON {
		if text = answer.GetStructuredJson(); text == "" {
			text = "{}"
		}
	}
	fmt.Fprintln(out, strings.TrimRight(text, "\n"))
	return 0
}
```

The hint about the token follows every standalone refusal made without a token, also one that is not about GitHub (a missing workflow file). That is deliberate: without a token most refusals are about it, and the line is true whenever it is printed.

- [ ] **Step 3: Implement `doctor.go`**

```go
package cli

import (
	"context"
	"fmt"
	"io"

	"runnir/core/internal/headless"
)

// doctor says what the CLI found. It never prints a token.
func doctor(ctx context.Context, out, diagnostics io.Writer, settings Settings) int {
	connection, err := connect(ctx, settings)
	if err != nil {
		fmt.Fprintln(diagnostics, "runnir: the Core could not start:", err)
		return 1
	}
	defer connection.Close()
	if connection.Standalone {
		fmt.Fprintln(out, "Core: standalone (the Runnir app is not running, or --standalone was given)")
		if connection.TokenSource == "" {
			fmt.Fprintln(out, "GitHub token: none found; set GH_TOKEN or sign in with `gh auth login`")
		} else {
			fmt.Fprintln(out, "GitHub token: from "+connection.TokenSource)
		}
	} else {
		fmt.Fprintln(out, "Core: the Runnir app's")
		fmt.Fprintln(out, "GitHub token: the app's sign-in")
	}
	fmt.Fprintln(out, "Data folder: "+settings.DataDir)
	if root, err := headless.WorkingTree(settings.Folder); err == nil {
		fmt.Fprintln(out, "Repository: "+root)
	} else {
		fmt.Fprintln(out, "Repository: this folder is not inside a Git working tree")
	}
	return 0
}
```

Run: `go test ./internal/cli` — Expected: PASS.

- [ ] **Step 4: Wire `main.go`**

In `run`, replace the `mcp` branch and the final usage fall-through so that the internal commands stay as they are and everything else goes to the CLI:

```go
	if len(args) > 0 && args[0] == "mcp" {
		return serveMcp(args[1:], input, output, diagnostics)
	}
	if len(args) == 1 {
		switch args[0] {
		case "version", "licenses", "rpc":
			return internal(args[0], input, output, diagnostics)
		}
	}
	return userCommand(args, output, diagnostics)
```

where `internal` is the existing `switch` moved into a function of that name (its `default` branch goes away), and:

```go
// userCommand runs a command of the CLI in the current folder.
func userCommand(args []string, output, diagnostics io.Writer) int {
	dataDir, err := mcpDataDir("")
	folder, folderErr := os.Getwd()
	if err != nil || folderErr != nil {
		fmt.Fprintln(diagnostics, "runnir: the data folder or the current folder could not be found")
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return cli.Run(ctx, args, output, diagnostics, cli.Settings{DataDir: dataDir, Folder: folder, BundledAct: bundledAct()})
}
```

`serveMcp` gains `--standalone` and uses the same choice. Replace its flag parsing and bridge:

```go
	given := flags.String("data-dir", "", "the Runnir app's support folder")
	standalone := flags.Bool("standalone", false, "never ask the Runnir app")
```

and, after the usage check (whose text becomes `usage: runnir mcp [--data-dir PATH] [--standalone]`):

```go
	folder, _ := os.Getwd()
	connection, err := cli.Connect(ctx, cli.Settings{DataDir: dataDir, Folder: folder, Standalone: *standalone, BundledAct: bundledAct(), Log: diagnostics})
	if err != nil {
		fmt.Fprintln(diagnostics, "runnir: the Core could not start")
		return 1
	}
	defer connection.Close()
	if err := mcp.Serve(ctx, input, output, connection.Bridge); err != nil {
```

(the `signal.NotifyContext` lines move above it). The choice is made once, when the MCP server starts: a server started while the app runs keeps asking the app, and says "Runnir is not running" as today if the app quits; a server started without the app stays standalone.

Update `usage` to `"usage: runnir COMMAND … (runnir --help) | version | licenses | rpc | serve --socket PATH [--data-dir PATH] [--cache-dir PATH] | mcp [--data-dir PATH] [--standalone]"`.

In `main_test.go`: the existing test of an unknown command expects exit 2 with the usage; it still holds through `cli.Run`. Add:

```go
func TestHelpListsTheCommands(t *testing.T) {
	var out, diagnostics bytes.Buffer
	if code := run([]string{"--help"}, strings.NewReader(""), &out, &diagnostics); code != 0 || !strings.Contains(out.String(), "workflows list") {
		t.Fatalf("exit %d: %s%s", code, &out, &diagnostics)
	}
}

func TestMcpStandaloneListsTheCatalog(t *testing.T) {
	var out, diagnostics bytes.Buffer
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n"
	code := run([]string{"mcp", "--standalone", "--data-dir", t.TempDir()}, strings.NewReader(input), &out, &diagnostics)
	if code != 0 || !strings.Contains(out.String(), "runnir_list_runs") {
		t.Fatalf("exit %d: %s%s", code, &out, &diagnostics)
	}
}
```

- [ ] **Step 5: Run everything**

Run from `core/`:

```bash
go test ./... && go vet ./... && CGO_ENABLED=0 go build ./...
GOOS=linux CGO_ENABLED=0 go build ./... && GOOS=windows CGO_ENABLED=0 go build ./...
```

Expected: all pass. A Windows failure in `connect.go` (Unix sockets) is fixed by leaving `appListens` as it is: `net.Dial("unix", …)` builds on Windows; if another file fails, follow the `_unix.go` / `_windows.go` split that `core/internal/server/lock_*.go` uses.

- [ ] **Step 6: Try it by hand**

```bash
cd /Users/dilbarov/projects/runnir/core && go build -o /private/tmp/runnir-cli-try/runnir ./cmd/runnir
cd /Users/dilbarov/projects/runnir && /private/tmp/runnir-cli-try/runnir doctor --standalone
/private/tmp/runnir-cli-try/runnir workflows list --standalone
/private/tmp/runnir-cli-try/runnir plan pull_request --standalone
/private/tmp/runnir-cli-try/runnir runs list --limit 3 --standalone
/private/tmp/runnir-cli-try/runnir runs list --limit 3
```

Expected: `doctor` names the token's source and the repository; the workflows and the plan print; the runs list prints three runs when a token is found; the last line goes through the app when Runnir runs, and standalone otherwise. A development build's data folder is `Runnir Dev`'s (`buildinfo.SupportFolder()`), so it reaches a running Runnir Dev, not the installed Runnir. Record what was tried in the pull request's description; anything not tried stays "not yet tried".

- [ ] **Step 7: Commit**

```bash
git add core/internal/cli core/cmd/runnir
git commit -m "Core: runnir runs the catalog's tools as commands, with or without the app"
```

---

### Task 9: Documents

**Files:**
- Create: `docs/decisions/0009-standalone-cli.md`
- Modify: `AGENTS.md`, `docs/architecture/mcp.md`, `docs/architecture/grpc-api.md`, `docs/product/implementation-status.md`, `docs/superpowers/specs/2026-12-08-standalone-cli-design.md`

- [ ] **Step 1: The decision record**

`docs/decisions/0009-standalone-cli.md`, in the form of `0007-workspace-sqlite.md` (Status, Context, Decision, Alternatives, Not Yet Verified):

- Status: accepted, 2026-12-08.
- Context: agents reach Runnir only through a running app; the domain logic and the tools are already in the Go Core; what only the app answered was the workspace, the token and the values.
- Decision: the spec's decision table, as built in this part: one binary; the app's Core when it runs, a Core in the CLI's process otherwise; the app's data folder shared, with the folder index for workspace ids; the token read from `GH_TOKEN`, `GITHUB_TOKEN`, `gh` and never stored; commands derived from the tool catalog. Local runs, values and the Keychain helper are decided in the spec and built in later parts.
- Alternatives: a CLI that always needs the app (not usable on Linux or without the app); a separate data folder for the CLI (an app installed later finds nothing); a daemon both the app and the CLI attach to (changes how the app owns its Core, ADR 0004, for no gain in this part).
- Not Yet Verified: Linux and Windows builds beyond compiling; the CLI against a tagged, signed app.

- [ ] **Step 2: AGENTS.md**

Replace the line "- Store credentials only in macOS Keychain." with:

```markdown
- Store credentials only in macOS Keychain. The CLI may read a GitHub token from `GH_TOKEN`, `GITHUB_TOKEN` or `gh auth token` for the length of one command ([ADR 0009](docs/decisions/0009-standalone-cli.md)); it never stores or prints one.
```

- [ ] **Step 3: The other pages**

- `docs/architecture/mcp.md`: `runnir mcp` chooses the app's Core or a standalone one when it starts; `--standalone`; what standalone refuses in this part (local runs, values, Enterprise servers), with the refusals' texts.
- `docs/architecture/grpc-api.md`: `GetFolderWorkspaceId`, and that `OpenRepository` with a `workspace_id` records the folder in the index.
- `docs/product/implementation-status.md`: a line for the CLI under what is built, saying exactly what Task 8's Step 6 tried and marking the rest "not yet tried".
- The spec: its status line becomes "design approved on 2026-12-08; part 1 built (commands, the choice of Core, headless reading and GitHub actions)"; in the commands table `runnir runs rerun RUN [--failed | --job JOB]` becomes `runnir runs rerun RUN [--mode failed | --mode job --job-id JOB]` (flags are the tool's arguments); in the decisions table the GitHub token row says Enterprise servers come with a later part.

- [ ] **Step 4: Commit**

```bash
git add AGENTS.md docs
git commit -m "Docs: ADR 0009 for the CLI without the app; the token rule, MCP and gRPC pages follow"
```

---

## After This Plan

Hand off with: the build and both test commands' results, what Task 8's Step 6 showed, and the pull request. Then the plan for part 2 (the start of local runs in the Core, `runnir local`, file and environment values) is written against the merged code.
