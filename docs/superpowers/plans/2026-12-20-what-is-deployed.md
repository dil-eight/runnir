# What Is Deployed (B37) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A Deployments section in the workspace window shows each GitHub environment of the repository with its latest deployment (commit, ref, time, status, the run that made it) and, on a click, that environment's history.

**Architecture:** The Core's GitHub client gains `Deployments`, `DeploymentStatuses` and `RunIDFromURL`. Two new RPCs, `ListDeployments` and `ListEnvironmentDeployments`, read them with at most four requests at a time and keep each answer in memory for a minute. "Deployments: read" joins the required permissions. The app maps the answers, adds `AppSection.deployments` and draws the section from a small `DeploymentsModel` that reads only while the section is open.

**Tech Stack:** Go (Core: `github`, `server`, `analytics`), protobuf with buf, Swift 6 / SwiftUI with Swift Testing.

**Spec:** [docs/superpowers/specs/2026-12-20-what-is-deployed-design.md](../specs/2026-12-20-what-is-deployed-design.md)

## Global Constraints

- REST only; the Core uses no GraphQL.
- At most 30 environments, in GitHub's order; at most 4 GitHub requests at a time; history 30 deployments a page.
- Read when the section is open; answers kept in memory for one minute; nothing on disk; no background reads and no notifications.
- "Deployments: read" is a required permission, reported like "Pull requests: read"; fine-grained tokens need Deployments: Read-only (probe `/deployments`).
- A run link is read from the latest status's `log_url`, else `target_url`, only when it is `/{owner}/{repo}/actions/runs/{id}` (optionally `/job/{id}`) on the repository's own server; anything else is no link.
- Open Run opens Runnir's inspector when the run is among the saved runs of the workspace, otherwise GitHub.
- Not in this change: deploy, approve or rollback actions; notifications; deployments to environments GitHub does not list; local runs.
- Contracts change in place (no release yet): no new versions, no aliases.
- No AI attribution anywhere: no `Co-Authored-By`, no "Generated with" in commits, code or docs. Commits are signed: `git commit -S`.
- App dropdowns and dialogs only through Runnir's own (`DropdownTests`); every `Button` gets `DesignButtonStyle()` or `.buttonStyle(.hit)` (`PointerCoverageTests`).
- Build and test the app with `-derivedDataPath build/crash`, never the default DerivedData.
- Do not stage `docs/research/pain-*`, `docs/research/pain-tracker.md` or `.telemetry/`.

## File Structure

| File | Change | Responsibility |
| --- | --- | --- |
| `core/internal/github/deployments.go` | Create | `Deployment`, `DeploymentStatus`, `Deployments`, `DeploymentStatuses`, `RunIDFromURL` |
| `core/internal/github/deployments_test.go` | Create | Their tests |
| `core/internal/github/account.go` | Modify | `RequiredPermissions` gains `deployments: read` |
| `core/internal/github/permissions.go` | Modify | `FineGrainedRequirements` gains Deployments |
| `core/internal/github/account_test.go`, `token_test.go`, `core/internal/server/github_test.go`, `dispatch_test.go` | Modify | Fixtures that list the whole permission set |
| `contracts/grpc/runnir/core/v1/runnir_core.proto` | Modify | Two RPCs, their messages, `DeploymentState`, `USAGE_EVENT_SCREEN_DEPLOYMENTS_LIST` |
| `core/internal/gen/...`, `apps/macos/Runnir/IPC/Generated/...` | Regenerate | Generated code |
| `core/internal/analytics/names.go` | Modify | Area `deployments` |
| `core/internal/server/deployments.go` | Create | The two RPCs and the one-minute cache |
| `core/internal/server/deployments_test.go` | Create | Fake-GitHub tests |
| `core/internal/server/service.go` | Modify | Two cache fields on `service` |
| `apps/macos/Runnir/IPC/CoreDeploymentModels.swift` | Create | App models of the answers |
| `apps/macos/Runnir/IPC/CoreService.swift` | Modify | Two `CoreServicing` methods |
| `apps/macos/Runnir/IPC/GRPCCoreService.swift` | Modify | Calls and mapping |
| `apps/macos/Runnir/IPC/CoreHub.swift` | Modify | `deployments(workspaceID:)`, `environmentDeployments(workspaceID:environment:page:)` |
| `apps/macos/Runnir/IPC/CoreWorkspaceModels.swift` | Modify | `UsageEvent.screenDeploymentsList` |
| `apps/macos/Runnir/Features/Desktop/Deployments.swift` | Create | `DeploymentText`, `DeploymentRunLink`, `DeploymentsModel` |
| `apps/macos/Runnir/Features/Desktop/DeploymentsView.swift` | Create | The section |
| `apps/macos/Runnir/App/Navigation/AppSection.swift` | Modify | `case deployments` |
| `apps/macos/Runnir/Features/Desktop/DesktopViews.swift` | Modify | Shows the section |
| `apps/macos/Runnir/Features/Desktop/GitHubAccessHelp.swift` | Modify | `Purpose.deployments`, `Purpose.writes` |
| `apps/macos/Runnir/Features/Settings/PrivacySettings.swift` | Modify | The section's usage event |
| `apps/macos/Runnir/Features/Authentication/GitHubTokenSetupView.swift` | Modify | Words for the `deployments` requirement |
| `apps/macos/RunnirTests/DeploymentTests.swift` | Create | App tests |
| `apps/macos/RunnirTests/CoreHubTests.swift`, `CoreProcessSupervisorTests.swift` | Modify | Fakes implement the two methods |
| `apps/macos/RunnirTests/DesktopStateTests.swift` | Modify | Sidebar order |
| `apps/macos/Runnir.xcodeproj/project.pbxproj` | Modify | Four new Swift files |
| `docs/security/github-authentication.md`, `docs/superpowers/specs/2026-10-25-anonymous-analytics-design.md`, `docs/product/mvp-implementation-checklist.md`, `docs/product/implementation-status.md` | Modify | Docs |

---

### Task 1: Read deployments from GitHub

**Files:**
- Create: `core/internal/github/deployments.go`
- Test: `core/internal/github/deployments_test.go`

**Interfaces:**
- Consumes: `(*Client).get(ctx, path string, query url.Values, out any) error`, `repoPath(owner, name, suffix string) string`, `Server.WebHost` (all existing).
- Produces:
  - `type Deployment struct { ID int64; SHA, Ref, Environment, Creator string; CreatedAt time.Time }`
  - `type DeploymentStatus struct { State, Description, EnvironmentURL, LogURL, TargetURL string; CreatedAt time.Time }`
  - `func (c *Client) Deployments(ctx context.Context, owner, name, environment string, page, perPage int) ([]Deployment, error)`
  - `func (c *Client) DeploymentStatuses(ctx context.Context, owner, name string, id int64, perPage int) ([]DeploymentStatus, error)`
  - `func RunIDFromURL(s Server, owner, name, raw string) int64`

- [ ] **Step 1: Write the failing tests**

Create `core/internal/github/deployments_test.go`:

```go
package github

import (
	"context"
	"net/http"
	"reflect"
	"testing"
	"time"
)

func TestDeploymentsAreReadForOneEnvironment(t *testing.T) {
	client, _ := fakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.URL.Path != "/repos/o/r/deployments" || query.Get("environment") != "prod west" || query.Get("page") != "2" || query.Get("per_page") != "30" {
			t.Errorf("request = %s", r.URL)
		}
		_, _ = w.Write([]byte(`[
			{"id":7,"sha":"abc1234567","ref":"main","environment":"prod west","created_at":"2026-12-01T10:00:00Z","creator":{"login":"octocat"}},
			{"id":6,"sha":"def4567890","ref":"v1.0","environment":"prod west","created_at":"2026-11-30T10:00:00Z","creator":null}]`))
	})
	got, err := client.Deployments(context.Background(), "o", "r", "prod west", 2, 30)
	want := []Deployment{
		{ID: 7, SHA: "abc1234567", Ref: "main", Environment: "prod west", Creator: "octocat", CreatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)},
		{ID: 6, SHA: "def4567890", Ref: "v1.0", Environment: "prod west", CreatedAt: time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("deployments = %+v, %v", got, err)
	}
}

func TestDeploymentStatusesAreReadNewestFirst(t *testing.T) {
	client, _ := fakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/deployments/7/statuses" || r.URL.Query().Get("per_page") != "1" {
			t.Errorf("request = %s", r.URL)
		}
		_, _ = w.Write([]byte(`[{"state":"success","description":"Deployed","environment_url":"https://app.example.com",
			"log_url":"https://github.com/o/r/actions/runs/42/job/9","target_url":"https://github.com/o/r/actions/runs/42",
			"created_at":"2026-12-01T10:05:00Z"}]`))
	})
	got, err := client.DeploymentStatuses(context.Background(), "o", "r", 7, 1)
	want := []DeploymentStatus{{State: "success", Description: "Deployed", EnvironmentURL: "https://app.example.com",
		LogURL: "https://github.com/o/r/actions/runs/42/job/9", TargetURL: "https://github.com/o/r/actions/runs/42",
		CreatedAt: time.Date(2026, 12, 1, 10, 5, 0, 0, time.UTC)}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("statuses = %+v, %v", got, err)
	}
}

func TestARunIsReadOnlyFromTheRepositorysOwnRunAddress(t *testing.T) {
	enterprise := Server{ID: "0f1e2d3c-0000-4000-8000-000000000001", APIURL: "https://git.company.com/api/v3", WebHost: "git.company.com"}
	cases := []struct {
		server Server
		raw    string
		want   int64
	}{
		{DotCom(""), "https://github.com/o/r/actions/runs/42", 42},
		{DotCom(""), "https://github.com/o/r/actions/runs/42/", 42},
		{DotCom(""), "https://github.com/o/r/actions/runs/42/job/9", 42},
		{DotCom(""), "https://GitHub.com/O/R/actions/runs/42", 42},
		{DotCom(""), "https://github.com/o/r/actions/runs/42/attempts/2", 0},
		{DotCom(""), "https://github.com/other/r/actions/runs/42", 0},
		{DotCom(""), "https://ci.example.com/o/r/actions/runs/42", 0},
		{DotCom(""), "http://github.com/o/r/actions/runs/42", 0},
		{DotCom(""), "https://github.com/o/r/actions/runs/abc", 0},
		{DotCom(""), "", 0},
		{enterprise, "https://git.company.com/o/r/actions/runs/7", 7},
		{enterprise, "https://github.com/o/r/actions/runs/7", 0},
	}
	for _, c := range cases {
		if got := RunIDFromURL(c.server, "o", "r", c.raw); got != c.want {
			t.Errorf("RunIDFromURL(%s, %q) = %d, want %d", c.server.WebHost, c.raw, got, c.want)
		}
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `cd core && go test ./internal/github -run 'Deployment|RunIsReadOnly'`
Expected: FAIL to build: `client.Deployments undefined`, `undefined: Deployment`, `undefined: RunIDFromURL`.

- [ ] **Step 3: Write the code**

Create `core/internal/github/deployments.go`:

```go
package github

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Deployment is one deployment of a repository to an environment.
type Deployment struct {
	ID          int64
	SHA         string
	Ref         string
	Environment string
	// Creator is the login of who created it; empty when GitHub has none.
	Creator   string
	CreatedAt time.Time
}

// DeploymentStatus is one status GitHub keeps for a deployment.
type DeploymentStatus struct {
	// State is GitHub's: error, failure, inactive, in_progress, queued,
	// pending or success.
	State          string
	Description    string
	EnvironmentURL string
	LogURL         string
	TargetURL      string
	CreatedAt      time.Time
}

// Deployments lists an environment's deployments, newest first: page
// (from 1) of perPage (at most 100).
func (c *Client) Deployments(ctx context.Context, owner, name, environment string, page, perPage int) ([]Deployment, error) {
	var body []struct {
		ID          int64     `json:"id"`
		SHA         string    `json:"sha"`
		Ref         string    `json:"ref"`
		Environment string    `json:"environment"`
		CreatedAt   time.Time `json:"created_at"`
		Creator     *struct {
			Login string `json:"login"`
		} `json:"creator"`
	}
	query := url.Values{"environment": {environment}, "per_page": {strconv.Itoa(perPage)}, "page": {strconv.Itoa(page)}}
	if err := c.get(ctx, repoPath(owner, name, "/deployments"), query, &body); err != nil {
		return nil, err
	}
	out := make([]Deployment, 0, len(body))
	for _, d := range body {
		deployment := Deployment{ID: d.ID, SHA: d.SHA, Ref: d.Ref, Environment: d.Environment, CreatedAt: d.CreatedAt}
		if d.Creator != nil {
			deployment.Creator = d.Creator.Login
		}
		out = append(out, deployment)
	}
	return out, nil
}

// DeploymentStatuses lists a deployment's statuses, newest first, at most
// perPage of them.
func (c *Client) DeploymentStatuses(ctx context.Context, owner, name string, id int64, perPage int) ([]DeploymentStatus, error) {
	var body []struct {
		State          string    `json:"state"`
		Description    string    `json:"description"`
		EnvironmentURL string    `json:"environment_url"`
		LogURL         string    `json:"log_url"`
		TargetURL      string    `json:"target_url"`
		CreatedAt      time.Time `json:"created_at"`
	}
	query := url.Values{"per_page": {strconv.Itoa(perPage)}}
	if err := c.get(ctx, repoPath(owner, name, fmt.Sprintf("/deployments/%d/statuses", id)), query, &body); err != nil {
		return nil, err
	}
	out := make([]DeploymentStatus, 0, len(body))
	for _, s := range body {
		out = append(out, DeploymentStatus{State: s.State, Description: s.Description, EnvironmentURL: s.EnvironmentURL,
			LogURL: s.LogURL, TargetURL: s.TargetURL, CreatedAt: s.CreatedAt})
	}
	return out, nil
}

var runAddress = regexp.MustCompile(`^/([^/]+)/([^/]+)/actions/runs/([0-9]+)(?:/job/[0-9]+)?/?$`)

// RunIDFromURL is the run a deployment status links to: raw on s's web host
// over https, at /{owner}/{name}/actions/runs/{id}, optionally followed by
// /job/{id}. Any other address, another repository's run included, is 0.
func RunIDFromURL(s Server, owner, name, raw string) int64 {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || strings.ToLower(u.Hostname()) != s.WebHost {
		return 0
	}
	match := runAddress.FindStringSubmatch(u.Path)
	if match == nil || !strings.EqualFold(match[1], owner) || !strings.EqualFold(match[2], name) {
		return 0
	}
	id, err := strconv.ParseInt(match[3], 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}
```

- [ ] **Step 4: Run them to see them pass**

Run: `cd core && go test ./internal/github -run 'Deployment|RunIsReadOnly'`
Expected: PASS (`ok runnir/core/internal/github`).

- [ ] **Step 5: Commit**

```bash
git add core/internal/github/deployments.go core/internal/github/deployments_test.go
git commit -S -m "Core: read an environment's deployments and their statuses from GitHub"
```

---

### Task 2: "Deployments: read" is a required permission

**Files:**
- Modify: `core/internal/github/account.go:32`
- Modify: `core/internal/github/permissions.go:64-67`
- Modify: `core/internal/github/account_test.go:127-146`, `core/internal/github/token_test.go:67-110`, `core/internal/server/github_test.go:218`, `core/internal/server/dispatch_test.go:412`
- Modify: `apps/macos/Runnir/Features/Authentication/GitHubTokenSetupView.swift:10-28`
- Modify: `docs/security/github-authentication.md:23`

**Interfaces:**
- Consumes: nothing from Task 1.
- Produces: an installation without `deployments: read` lists it in `MissingPermissions` (`"deployments: read"`); a token check reports a `Deployments` line, probed at `/repos/{o}/{r}/deployments`.

- [ ] **Step 1: Change the tests to expect the new permission**

In `core/internal/github/account_test.go`, `TestInstallationsSayWhichPermissionsWaitForAnOwner`:
- add `"deployments":"read",` to the `permissions` of installation 1 (`Current`) and installation 3 (`paused`), right after `"contents":...`;
- change the expectation for installation 2 to:

```go
	if strings.Join(installations[1].MissingPermissions, ",") != "actions: write,contents: read,deployments: read,pull_requests: read" {
```

In `core/internal/github/token_test.go`, `TestAFineGrainedTokenIsReadInItsFirstRepository`: add a case to the handler's switch and update the expectations:

```go
		case "/repos/o/r/deployments":
			_, _ = w.Write([]byte(`[]`))
```

```go
	want := "GitHub accepts the token=ok, Repository access=ok, Actions=unknown, Contents=missing, Pull requests=ok, Deployments=ok, Single sign-on=missing"
	if got := states(check); got != want {
		t.Fatalf("states = %s", got)
	}
	if !strings.Contains(check.Checks[6].Detail, "https://github.com/orgs/o/sso") {
		t.Fatalf("sso = %q", check.Checks[6].Detail)
	}
```

In `TestAFineGrainedTokenWithoutRepositoriesIsNotSuitable` the expected states become:

```go
	if err != nil || check.Suitable || states(check) != "GitHub accepts the token=ok, Repository access=missing, Actions=unknown, Contents=unknown, Pull requests=unknown, Deployments=unknown" {
```

- [ ] **Step 2: Run them to see them fail**

Run: `cd core && go test ./internal/github`
Expected: FAIL in `TestInstallationsSayWhichPermissionsWaitForAnOwner` (missing list without `deployments: read`) and in the two token tests (no `Deployments=` line).

- [ ] **Step 3: Add the permission**

`core/internal/github/account.go:32`:

```go
var RequiredPermissions = map[string]string{"actions": "write", "contents": "read", "deployments": "read", "metadata": "read", "pull_requests": "read"}
```

`core/internal/github/permissions.go`, after the `pull_requests` entry of `FineGrainedRequirements`:

```go
	{Key: "deployments", Title: "Deployments", Access: AccessRead, probe: "/deployments",
		Why:    "Show what is deployed in each environment.",
		Breaks: "What is deployed in each environment is not shown."},
```

- [ ] **Step 4: Run the whole Core and fix fixtures that list the full set**

Run: `cd core && go test ./...`

Installations in the server tests that are meant to have every permission must now include it. Add `"deployments":"read",` after `"contents":"read",` in:
- `core/internal/server/github_test.go:218` (installation `me`);
- `core/internal/server/dispatch_test.go:412` (installation `o`; its `actions` stays `read`, as the test is about that).

If another token test lists `states(check)`, insert `, Deployments=<state>` after the `Pull requests=` item with the state its handler gives `/repos/o/r/deployments` (`unknown` when the handler answers nothing for it, `ok` for `[]`), and shift `Checks[5]` to `Checks[6]` where it reads the sign-on line.

Run again: `cd core && go test ./...`
Expected: PASS.

- [ ] **Step 5: The app's words for the requirement**

In `apps/macos/Runnir/Features/Authentication/GitHubTokenSetupView.swift`, `GitHubRequirementText.why` gains, after `pull_requests`:

```swift
        case "deployments": String(localized: "Show what is deployed in each environment.")
```

and `breaks` gains:

```swift
        case "deployments": String(localized: "What is deployed in each environment is not shown.")
```

- [ ] **Step 6: Security doc**

In `docs/security/github-authentication.md` line 23, after the Pull requests item, the sentence reads:

```markdown
- Repository permissions: Actions read and write (runs, logs, dispatch, cancel, rerun, billable timing per run), Contents read-only (branches, tags, commits, workflow files at any ref), Metadata read-only, Pull requests read-only (link runs to pull requests, their merges and forks; the app on github.com asks for it since 2026-10-23, and each installation's owner accepts it), Deployments read-only (what is deployed in each environment and the history of each; each installation's owner accepts it once the app asks for it). No organization or account permissions.
```

Also search the same file for the fine-grained token's list (`grep -n "Read-only" docs/security/github-authentication.md`) and add "Deployments: Read-only" wherever Pull requests: Read-only is listed for fine-grained tokens.

- [ ] **Step 7: Build the app**

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash build 2>&1 | tail -3`
Expected: `** BUILD SUCCEEDED **`

- [ ] **Step 8: Commit**

```bash
git add core/internal/github/account.go core/internal/github/permissions.go core/internal/github/account_test.go core/internal/github/token_test.go core/internal/server/github_test.go core/internal/server/dispatch_test.go apps/macos/Runnir/Features/Authentication/GitHubTokenSetupView.swift docs/security/github-authentication.md
git commit -S -m "Core: Deployments: read is a required permission"
```

---

### Task 3: The contract

**Files:**
- Modify: `contracts/grpc/runnir/core/v1/runnir_core.proto` (after `rpc ListEnvironments` at line 236; messages after `ListEnvironmentsResponse` at line 2495; `UsageEvent` ends at `USAGE_EVENT_ASYNC_CI_DETECTED_TEAMCITY = 64;`)
- Regenerate: `core/internal/gen/runnir/core/v1/*`, `apps/macos/Runnir/IPC/Generated/runnir/core/v1/*`
- Modify: `core/internal/analytics/names.go:80-83`
- Modify: `apps/macos/Runnir/IPC/CoreWorkspaceModels.swift` (`UsageEvent`, after `asyncCiDetectedTeamcity = 64`)
- Modify: `docs/superpowers/specs/2026-10-25-anonymous-analytics-design.md` (area table)

**Interfaces:**
- Produces (Go, generated): `corev1.ListDeploymentsRequest{RepositoryId, GithubRepository, GithubServer}`, `corev1.ListDeploymentsResponse{Status, Environments []*EnvironmentDeployment, MoreEnvironments}`, `corev1.EnvironmentDeployment{Name, Latest *Deployment}`, `corev1.ListEnvironmentDeploymentsRequest{RepositoryId, GithubRepository, GithubServer, Environment, Page int32}`, `corev1.ListEnvironmentDeploymentsResponse{Status, Deployments []*Deployment, More}`, `corev1.Deployment{Id, Sha, Ref, Creator, CreatedAt, State, StateAt, Description, RunId, Url, RunUrl}`, `corev1.DeploymentState_DEPLOYMENT_STATE_*`, `corev1.UsageEvent_USAGE_EVENT_SCREEN_DEPLOYMENTS_LIST`.
- Produces (Swift, generated): `Runnir_Core_V1_ListDeploymentsRequest`, `Runnir_Core_V1_ListDeploymentsResponse`, `Runnir_Core_V1_EnvironmentDeployment`, `Runnir_Core_V1_ListEnvironmentDeploymentsRequest`, `Runnir_Core_V1_ListEnvironmentDeploymentsResponse`, `Runnir_Core_V1_Deployment`, `Runnir_Core_V1_DeploymentState`; `UsageEvent.screenDeploymentsList` (65).
- `run_url` is an addition to the spec's `Deployment`: the run's page on GitHub, built by the Core, so the app never builds GitHub addresses.

- [ ] **Step 1: The RPCs**

After `rpc ListEnvironments(ListEnvironmentsRequest) returns (ListEnvironmentsResponse);`:

```proto
  // Each environment of the repository on GitHub, in GitHub's order (at
  // most 30), with its latest deployment. Read when asked, kept in memory
  // for a minute.
  rpc ListDeployments(ListDeploymentsRequest) returns (ListDeploymentsResponse);
  // One environment's deployments, newest first, 30 a page.
  rpc ListEnvironmentDeployments(ListEnvironmentDeploymentsRequest) returns (ListEnvironmentDeploymentsResponse);
```

- [ ] **Step 2: The messages**

After `message ListEnvironmentsResponse { ... }`:

```proto
message ListDeploymentsRequest {
  string repository_id = 1;
  // "owner/name" on the server github_server names, used instead of
  // repository_id for a repository without a local clone.
  string github_repository = 2;
  // Server id for github_repository; empty is github.com.
  string github_server = 3;
}

message ListDeploymentsResponse {
  GitHubStatus status = 1;
  repeated EnvironmentDeployment environments = 2;
  // GitHub has more than the environments listed.
  bool more_environments = 3;
}

message EnvironmentDeployment {
  string name = 1;
  // Unset when nothing was deployed to it.
  Deployment latest = 2;
}

message ListEnvironmentDeploymentsRequest {
  string repository_id = 1;
  string github_repository = 2;
  string github_server = 3;
  string environment = 4;
  // From 1; 0 is 1.
  int32 page = 5;
}

message ListEnvironmentDeploymentsResponse {
  GitHubStatus status = 1;
  repeated Deployment deployments = 2;
  // The page was full: the next one may hold more.
  bool more = 3;
}

// The latest status of a deployment, as GitHub names it.
enum DeploymentState {
  // GitHub has no status for it.
  DEPLOYMENT_STATE_UNSPECIFIED = 0;
  DEPLOYMENT_STATE_SUCCESS = 1;
  DEPLOYMENT_STATE_FAILURE = 2;
  DEPLOYMENT_STATE_ERROR = 3;
  DEPLOYMENT_STATE_IN_PROGRESS = 4;
  DEPLOYMENT_STATE_QUEUED = 5;
  DEPLOYMENT_STATE_PENDING = 6;
  // A newer deployment to the environment replaced it.
  DEPLOYMENT_STATE_INACTIVE = 7;
}

message Deployment {
  int64 id = 1;
  string sha = 2;
  string ref = 3;
  // Login of who created it; empty when GitHub has none.
  string creator = 4;
  google.protobuf.Timestamp created_at = 5;
  DeploymentState state = 6;
  // When the latest status was set.
  google.protobuf.Timestamp state_at = 7;
  string description = 8;
  // The run the latest status links to on this repository's server; 0 when
  // it links to none.
  int64 run_id = 9;
  // The environment's address the latest status gives; may be empty.
  string url = 10;
  // The run's page on GitHub when run_id is set.
  string run_url = 11;
}
```

- [ ] **Step 3: The usage event**

After `USAGE_EVENT_ASYNC_CI_DETECTED_TEAMCITY = 64;` in `enum UsageEvent`:

```proto
  // B37: the Deployments section.
  USAGE_EVENT_SCREEN_DEPLOYMENTS_LIST = 65;
```

In `core/internal/analytics/names.go`, `areas` gains `"deployments"`:

```go
var areas = []string{
	"overview", "workflows", "runs", "deployments", "local_run", "editor", "secrets", "presets", "logs",
	"workspaces", "github", "settings", "search", "notifications", "pull_requests", "app", "ci",
}
```

In `apps/macos/Runnir/IPC/CoreWorkspaceModels.swift`, after `case asyncCiDetectedTeamcity = 64`:

```swift
    case screenDeploymentsList = 65
```

In `docs/superpowers/specs/2026-10-25-anonymous-analytics-design.md`, after the `runs` row of the area table:

```markdown
| `deployments` | `deployments.list` | | | |
```

- [ ] **Step 4: Regenerate**

Run:

```bash
PATH="$HOME/.cache/runnir-swift-plugins/swift-protobuf/.build/out/Products/Release:$HOME/.cache/runnir-swift-plugins/grpc-swift-protobuf/.build/out/Products/Release:$PATH" scripts/generate-contracts.sh
```

Expected: no errors; `git status` shows the proto and the generated Go and Swift files changed.

- [ ] **Step 5: Check the Core and the app**

Run: `cd core && go build ./... && go test ./internal/analytics`
Expected: PASS (`TestEveryUsageEventHasACategoryAndAnArea` finds the `deployments` area).

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests/AnalyticsTests 2>&1 | tail -3`
Expected: `** TEST SUCCEEDED **` (`usageEventsMatchTheContract` sees 65 on both sides).

- [ ] **Step 6: Commit**

```bash
git add contracts/grpc/runnir/core/v1/runnir_core.proto core/internal/gen apps/macos/Runnir/IPC/Generated core/internal/analytics/names.go apps/macos/Runnir/IPC/CoreWorkspaceModels.swift docs/superpowers/specs/2026-10-25-anonymous-analytics-design.md
git commit -S -m "Contracts: list deployments per environment and an environment's history"
```

---

### Task 4: The Core serves deployments

**Files:**
- Create: `core/internal/server/deployments.go`
- Modify: `core/internal/server/service.go` (the `service` struct, next to `gitHubEnvironments environmentCache` at line 86)
- Test: `core/internal/server/deployments_test.go`
- Maybe modify: `core/go.mod` (only if `golang.org/x/sync` is marked `// indirect`: drop that comment)

**Interfaces:**
- Consumes: Task 1 (`Client.Deployments`, `Client.DeploymentStatuses`, `RunIDFromURL`), Task 3 (generated messages), existing `s.githubTarget(repositoryID, serverID, githubRepository string) (githubRepo, *corev1.GitHubStatus, error)`, `s.githubStatus(account, err)`, `timestamp(time.Time)`, `Client.Environments`, `Server.WebURL()`; test helper `linkedRig(t, handler, workspaceID string) (corev1.RunnirCoreClient, string, context.Context)` in `dispatch_test.go`.
- Produces: `(*service).ListDeployments`, `(*service).ListEnvironmentDeployments` (gRPC).

- [ ] **Step 1: Write the failing tests**

Create `core/internal/server/deployments_test.go`:

```go
package server

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
)

// deploymentsGitHub answers /environments with environments, and
// /deployments by "environment#page" from deployments (an empty page for
// any other). Statuses are by deployment id, an empty list for any other.
// It counts the requests the Deployments RPCs make and records each
// environment whose deployments were read.
type deploymentsGitHub struct {
	environments []string
	deployments  map[string]string
	statuses     map[int64]string
	// refuse answers /deployments as GitHub does without the permission.
	refuse bool
	// down answers /environments with 503.
	down bool

	mu       sync.Mutex
	requests int
	read     []string
}

func (g *deploymentsGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Only what the Deployments RPCs read counts: the workspace's own sync
	// asks for runs in the background.
	if r.URL.Path == "/repos/o/r/environments" || strings.HasPrefix(r.URL.Path, "/repos/o/r/deployments") {
		g.mu.Lock()
		g.requests++
		g.mu.Unlock()
	}
	switch {
	case r.URL.Path == "/repos/o/r/environments":
		if g.down {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		items := make([]string, len(g.environments))
		for i, name := range g.environments {
			items[i] = fmt.Sprintf(`{"id":%d,"name":%q}`, i+1, name)
		}
		_, _ = fmt.Fprintf(w, `{"total_count":%d,"environments":[%s]}`, len(items), strings.Join(items, ","))
	case r.URL.Path == "/repos/o/r/deployments":
		if g.refuse {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"Resource not accessible by integration"}`))
			return
		}
		environment := r.URL.Query().Get("environment")
		g.mu.Lock()
		g.read = append(g.read, environment)
		g.mu.Unlock()
		body, ok := g.deployments[environment+"#"+r.URL.Query().Get("page")]
		if !ok {
			body = `[]`
		}
		_, _ = w.Write([]byte(body))
	case strings.HasPrefix(r.URL.Path, "/repos/o/r/deployments/") && strings.HasSuffix(r.URL.Path, "/statuses"):
		var id int64
		_, _ = fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/repos/o/r/deployments/"), "%d", &id)
		body, ok := g.statuses[id]
		if !ok {
			body = `[]`
		}
		_, _ = w.Write([]byte(body))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func deployment(id int64, sha, ref string) string {
	return fmt.Sprintf(`{"id":%d,"sha":%q,"ref":%q,"created_at":"2026-12-01T10:00:00Z","creator":{"login":"octocat"}}`, id, sha, ref)
}

func TestEachEnvironmentShowsItsLatestDeployment(t *testing.T) {
	github := &deploymentsGitHub{
		environments: []string{"staging", "production", "preview"},
		deployments: map[string]string{
			"staging#1":    `[` + deployment(11, "aaaaaaa111", "main") + `]`,
			"production#1": `[` + deployment(12, "bbbbbbb222", "v1.2.0") + `]`,
		},
		statuses: map[int64]string{
			11: `[{"state":"in_progress","log_url":"https://github.com/o/r/actions/runs/42/job/9","environment_url":"https://staging.example.com","created_at":"2026-12-01T10:01:00Z"}]`,
			12: `[{"state":"failure","description":"Smoke test failed","target_url":"https://github.com/o/r/actions/runs/41","created_at":"2026-12-01T10:02:00Z"}]`,
		},
	}
	client, id, ctx := linkedRig(t, github, "")
	got, err := client.ListDeployments(ctx, &corev1.ListDeploymentsRequest{RepositoryId: id})
	if err != nil || got.Status.GetAccess() != corev1.GithubAccess_GITHUB_ACCESS_OK || len(got.Environments) != 3 || got.MoreEnvironments {
		t.Fatalf("got = %v, %v", got, err)
	}
	names := []string{got.Environments[0].Name, got.Environments[1].Name, got.Environments[2].Name}
	if strings.Join(names, ",") != "staging,production,preview" {
		t.Fatalf("order = %v", names)
	}
	staging := got.Environments[0].Latest
	if staging.GetId() != 11 || staging.GetSha() != "aaaaaaa111" || staging.GetRef() != "main" || staging.GetCreator() != "octocat" ||
		staging.GetState() != corev1.DeploymentState_DEPLOYMENT_STATE_IN_PROGRESS || staging.GetRunId() != 42 ||
		staging.GetRunUrl() != "https://github.com/o/r/actions/runs/42" || staging.GetUrl() != "https://staging.example.com" ||
		staging.GetCreatedAt() == nil || staging.GetStateAt() == nil {
		t.Fatalf("staging = %v", staging)
	}
	production := got.Environments[1].Latest
	if production.GetState() != corev1.DeploymentState_DEPLOYMENT_STATE_FAILURE || production.GetRunId() != 41 ||
		production.GetDescription() != "Smoke test failed" {
		t.Fatalf("production = %v", production)
	}
	if got.Environments[2].Latest != nil {
		t.Fatalf("preview = %v", got.Environments[2].Latest)
	}
}

func TestADeploymentWithoutARunLinkOrStatus(t *testing.T) {
	github := &deploymentsGitHub{
		environments: []string{"old", "manual"},
		deployments: map[string]string{
			"old#1":    `[` + deployment(21, "ccccccc333", "main") + `]`,
			"manual#1": `[` + deployment(22, "ddddddd444", "main") + `]`,
		},
		statuses: map[int64]string{
			21: `[{"state":"inactive","log_url":"https://ci.example.com/build/9","target_url":"https://github.com/other/r/actions/runs/5","created_at":"2026-12-01T10:01:00Z"}]`,
		},
	}
	client, id, ctx := linkedRig(t, github, "")
	got, err := client.ListDeployments(ctx, &corev1.ListDeploymentsRequest{RepositoryId: id})
	if err != nil || len(got.Environments) != 2 {
		t.Fatalf("got = %v, %v", got, err)
	}
	old := got.Environments[0].Latest
	if old.GetState() != corev1.DeploymentState_DEPLOYMENT_STATE_INACTIVE || old.GetRunId() != 0 || old.GetRunUrl() != "" {
		t.Fatalf("old = %v", old)
	}
	manual := got.Environments[1].Latest
	if manual.GetState() != corev1.DeploymentState_DEPLOYMENT_STATE_UNSPECIFIED || manual.GetStateAt() != nil || manual.GetId() != 22 {
		t.Fatalf("manual = %v", manual)
	}
}

func TestARepositoryWithoutEnvironments(t *testing.T) {
	client, id, ctx := linkedRig(t, &deploymentsGitHub{}, "")
	got, err := client.ListDeployments(ctx, &corev1.ListDeploymentsRequest{RepositoryId: id})
	if err != nil || got.Status.GetAccess() != corev1.GithubAccess_GITHUB_ACCESS_OK || len(got.Environments) != 0 || got.MoreEnvironments {
		t.Fatalf("got = %v, %v", got, err)
	}
}

func TestOnlyTheFirstThirtyEnvironmentsAreRead(t *testing.T) {
	github := &deploymentsGitHub{}
	for i := 1; i <= 31; i++ {
		github.environments = append(github.environments, fmt.Sprintf("env-%02d", i))
	}
	client, id, ctx := linkedRig(t, github, "")
	got, err := client.ListDeployments(ctx, &corev1.ListDeploymentsRequest{RepositoryId: id})
	if err != nil || len(got.Environments) != 30 || !got.MoreEnvironments || got.Environments[29].Name != "env-30" {
		t.Fatalf("got = %v, %v", got, err)
	}
	github.mu.Lock()
	defer github.mu.Unlock()
	if len(github.read) != 30 || strings.Contains(strings.Join(github.read, ","), "env-31") {
		t.Fatalf("read = %v", github.read)
	}
}

func TestDeploymentsAreKeptForAMinute(t *testing.T) {
	github := &deploymentsGitHub{environments: []string{"production"},
		deployments: map[string]string{"production#1": `[` + deployment(12, "bbbbbbb222", "main") + `]`}}
	client, id, ctx := linkedRig(t, github, "")
	if _, err := client.ListDeployments(ctx, &corev1.ListDeploymentsRequest{RepositoryId: id}); err != nil {
		t.Fatal(err)
	}
	github.mu.Lock()
	first := github.requests
	github.mu.Unlock()
	again, err := client.ListDeployments(ctx, &corev1.ListDeploymentsRequest{RepositoryId: id})
	github.mu.Lock()
	second := github.requests
	github.mu.Unlock()
	if err != nil || len(again.Environments) != 1 || again.Environments[0].Latest.GetId() != 12 || second != first {
		t.Fatalf("again = %v, %v; requests %d then %d", again, err, first, second)
	}
}

func TestDeploymentsWithoutThePermission(t *testing.T) {
	client, id, ctx := linkedRig(t, &deploymentsGitHub{environments: []string{"production"}, refuse: true}, "")
	got, err := client.ListDeployments(ctx, &corev1.ListDeploymentsRequest{RepositoryId: id})
	if err != nil || got.Status.GetAccess() != corev1.GithubAccess_GITHUB_ACCESS_PERMISSION_MISSING || len(got.Environments) != 0 {
		t.Fatalf("got = %v, %v", got, err)
	}
	// A refused read is not kept: the next one asks GitHub again.
	page, err := client.ListEnvironmentDeployments(ctx, &corev1.ListEnvironmentDeploymentsRequest{RepositoryId: id, Environment: "production"})
	if err != nil || page.Status.GetAccess() != corev1.GithubAccess_GITHUB_ACCESS_PERMISSION_MISSING {
		t.Fatalf("page = %v, %v", page, err)
	}
}

func TestDeploymentsWhileGitHubIsDown(t *testing.T) {
	client, id, ctx := linkedRig(t, &deploymentsGitHub{down: true}, "")
	got, err := client.ListDeployments(ctx, &corev1.ListDeploymentsRequest{RepositoryId: id})
	if err != nil || got.Status.GetAccess() != corev1.GithubAccess_GITHUB_ACCESS_UNAVAILABLE || len(got.Environments) != 0 {
		t.Fatalf("got = %v, %v", got, err)
	}
}

func TestAnEnvironmentsHistoryComesInPages(t *testing.T) {
	var full []string
	for i := 0; i < 30; i++ {
		full = append(full, deployment(int64(100+i), fmt.Sprintf("%07d", i), "main"))
	}
	github := &deploymentsGitHub{
		environments: []string{"production"},
		deployments: map[string]string{
			"production#1": `[` + strings.Join(full, ",") + `]`,
			"production#2": `[` + deployment(200, "eeeeeee555", "v1.0.0") + `]`,
		},
		statuses: map[int64]string{100: `[{"state":"success","log_url":"https://github.com/o/r/actions/runs/77","created_at":"2026-12-01T10:01:00Z"}]`},
	}
	client, id, ctx := linkedRig(t, github, "")
	first, err := client.ListEnvironmentDeployments(ctx, &corev1.ListEnvironmentDeploymentsRequest{RepositoryId: id, Environment: "production"})
	if err != nil || len(first.Deployments) != 30 || !first.More || first.Deployments[0].GetId() != 100 ||
		first.Deployments[0].GetState() != corev1.DeploymentState_DEPLOYMENT_STATE_SUCCESS || first.Deployments[0].GetRunId() != 77 {
		t.Fatalf("first = %v, %v", first, err)
	}
	second, err := client.ListEnvironmentDeployments(ctx, &corev1.ListEnvironmentDeploymentsRequest{RepositoryId: id, Environment: "production", Page: 2})
	if err != nil || len(second.Deployments) != 1 || second.More || second.Deployments[0].GetRef() != "v1.0.0" {
		t.Fatalf("second = %v, %v", second, err)
	}
}

func TestAnEnvironmentsHistoryNeedsTheEnvironment(t *testing.T) {
	client, id, ctx := linkedRig(t, &deploymentsGitHub{}, "")
	_, err := client.ListEnvironmentDeployments(ctx, &corev1.ListEnvironmentDeploymentsRequest{RepositoryId: id})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("err = %v", err)
	}
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `cd core && go test ./internal/server -run 'Deployment|Environments|Environment'`
Expected: FAIL: each call returns `Unimplemented` (`method ListDeployments not implemented`).

- [ ] **Step 3: The cache fields**

In `core/internal/server/service.go`, after `gitHubEnvironments environmentCache`:

```go
	// deployments and deploymentPages keep GitHub's answers for the
	// Deployments section a minute, in memory only.
	deployments     answerCache[*corev1.ListDeploymentsResponse]
	deploymentPages answerCache[*corev1.ListEnvironmentDeploymentsResponse]
```

- [ ] **Step 4: The RPCs**

Create `core/internal/server/deployments.go`:

```go
package server

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/github"
)

const (
	// maxEnvironments is how many environments the section shows.
	maxEnvironments = 30
	// deploymentsPage is how many deployments a history page holds.
	deploymentsPage = 30
	// deploymentReads is how many GitHub requests run at a time.
	deploymentReads = 4
	// deploymentsKept is how long an answer is reused.
	deploymentsKept = time.Minute
)

// answerCache keeps answers by key for deploymentsKept. Safe for concurrent use.
type answerCache[T any] struct {
	mu      sync.Mutex
	entries map[string]cachedAnswer[T]
}

type cachedAnswer[T any] struct {
	answer T
	read   time.Time
}

func (c *answerCache[T]) get(key string, now time.Time) (T, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok || now.Sub(entry.read) > deploymentsKept {
		var zero T
		return zero, false
	}
	return entry.answer, true
}

func (c *answerCache[T]) put(key string, answer T, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]cachedAnswer[T]{}
	}
	for k, entry := range c.entries {
		if now.Sub(entry.read) > deploymentsKept {
			delete(c.entries, k)
		}
	}
	c.entries[key] = cachedAnswer[T]{answer: answer, read: now}
}

// deploymentKey names a repository on its server for the caches.
func deploymentKey(target githubRepo) string {
	return target.account.Server.ID + "|" + strings.ToLower(target.owner+"/"+target.name)
}

// ListDeployments lists the repository's environments with the latest
// deployment of each.
func (s *service) ListDeployments(ctx context.Context, request *corev1.ListDeploymentsRequest) (*corev1.ListDeploymentsResponse, error) {
	target, problem, err := s.githubTarget(request.GetRepositoryId(), request.GetGithubServer(), request.GetGithubRepository())
	if err != nil || problem != nil {
		return &corev1.ListDeploymentsResponse{Status: problem}, err
	}
	key, now := deploymentKey(target), time.Now()
	if cached, ok := s.deployments.get(key, now); ok {
		return cached, nil
	}
	environments, more, fetchErr := latestDeployments(ctx, target)
	result, err := s.githubStatus(target.account, fetchErr)
	if err != nil {
		return nil, err
	}
	out := &corev1.ListDeploymentsResponse{Status: result}
	if fetchErr != nil {
		return out, nil
	}
	out.Environments, out.MoreEnvironments = environments, more
	s.deployments.put(key, out, now)
	return out, nil
}

// ListEnvironmentDeployments lists one page of an environment's deployments.
func (s *service) ListEnvironmentDeployments(ctx context.Context, request *corev1.ListEnvironmentDeploymentsRequest) (*corev1.ListEnvironmentDeploymentsResponse, error) {
	environment := request.GetEnvironment()
	if environment == "" {
		return nil, status.Error(codes.InvalidArgument, "environment is required")
	}
	page := max(int(request.GetPage()), 1)
	target, problem, err := s.githubTarget(request.GetRepositoryId(), request.GetGithubServer(), request.GetGithubRepository())
	if err != nil || problem != nil {
		return &corev1.ListEnvironmentDeploymentsResponse{Status: problem}, err
	}
	key, now := deploymentKey(target)+"|"+environment+"|"+strconv.Itoa(page), time.Now()
	if cached, ok := s.deploymentPages.get(key, now); ok {
		return cached, nil
	}
	deployments, fetchErr := deploymentPageOf(ctx, target, environment, page)
	result, err := s.githubStatus(target.account, fetchErr)
	if err != nil {
		return nil, err
	}
	out := &corev1.ListEnvironmentDeploymentsResponse{Status: result}
	if fetchErr != nil {
		return out, nil
	}
	out.Deployments, out.More = deployments, len(deployments) == deploymentsPage
	s.deploymentPages.put(key, out, now)
	return out, nil
}

// latestDeployments reads the environments and the latest deployment of
// the first maxEnvironments, deploymentReads requests at a time; more says
// GitHub has others. The first error stops it.
func latestDeployments(ctx context.Context, target githubRepo) ([]*corev1.EnvironmentDeployment, bool, error) {
	client := target.account.Client
	names, err := client.Environments(ctx, target.owner, target.name)
	if err != nil {
		return nil, false, err
	}
	more := len(names) > maxEnvironments
	if more {
		names = names[:maxEnvironments]
	}
	out := make([]*corev1.EnvironmentDeployment, len(names))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(deploymentReads)
	for i, name := range names {
		out[i] = &corev1.EnvironmentDeployment{Name: name}
		group.Go(func() error {
			deployments, err := client.Deployments(groupCtx, target.owner, target.name, name, 1, 1)
			if err != nil || len(deployments) == 0 {
				return err
			}
			latest, err := deploymentMessage(groupCtx, target, deployments[0])
			out[i].Latest = latest
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return nil, false, err
	}
	return out, more, nil
}

// deploymentPageOf reads one page of an environment's deployments with the
// latest status of each.
func deploymentPageOf(ctx context.Context, target githubRepo, environment string, page int) ([]*corev1.Deployment, error) {
	deployments, err := target.account.Client.Deployments(ctx, target.owner, target.name, environment, page, deploymentsPage)
	if err != nil {
		return nil, err
	}
	out := make([]*corev1.Deployment, len(deployments))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(deploymentReads)
	for i, d := range deployments {
		group.Go(func() error {
			message, err := deploymentMessage(groupCtx, target, d)
			out[i] = message
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	return out, nil
}

// deploymentMessage is a deployment with its latest status and the run
// that status links to on the repository's own server: log_url first,
// then target_url.
func deploymentMessage(ctx context.Context, target githubRepo, d github.Deployment) (*corev1.Deployment, error) {
	statuses, err := target.account.Client.DeploymentStatuses(ctx, target.owner, target.name, d.ID, 1)
	if err != nil {
		return nil, err
	}
	out := &corev1.Deployment{Id: d.ID, Sha: d.SHA, Ref: d.Ref, Creator: d.Creator, CreatedAt: timestamp(d.CreatedAt)}
	if len(statuses) == 0 {
		return out, nil
	}
	latest := statuses[0]
	out.State = deploymentState(latest.State)
	out.StateAt = timestamp(latest.CreatedAt)
	out.Description = latest.Description
	out.Url = latest.EnvironmentURL
	server := target.account.Server
	for _, link := range []string{latest.LogURL, latest.TargetURL} {
		if id := github.RunIDFromURL(server, target.owner, target.name, link); id > 0 {
			out.RunId = id
			out.RunUrl = fmt.Sprintf("%s/%s/%s/actions/runs/%d", server.WebURL(), target.owner, target.name, id)
			break
		}
	}
	return out, nil
}

func deploymentState(state string) corev1.DeploymentState {
	switch state {
	case "success":
		return corev1.DeploymentState_DEPLOYMENT_STATE_SUCCESS
	case "failure":
		return corev1.DeploymentState_DEPLOYMENT_STATE_FAILURE
	case "error":
		return corev1.DeploymentState_DEPLOYMENT_STATE_ERROR
	case "in_progress":
		return corev1.DeploymentState_DEPLOYMENT_STATE_IN_PROGRESS
	case "queued":
		return corev1.DeploymentState_DEPLOYMENT_STATE_QUEUED
	case "pending":
		return corev1.DeploymentState_DEPLOYMENT_STATE_PENDING
	case "inactive":
		return corev1.DeploymentState_DEPLOYMENT_STATE_INACTIVE
	default:
		return corev1.DeploymentState_DEPLOYMENT_STATE_UNSPECIFIED
	}
}
```

- [ ] **Step 5: Run the tests**

Run: `cd core && go test ./internal/server -run 'Deployment|Environments|Environment' -race`
Expected: PASS. If `go vet` or the build says `golang.org/x/sync` is only indirect, remove `// indirect` after it in `core/go.mod` and run again.

- [ ] **Step 6: The whole Core**

Run: `cd core && go test ./... && go vet ./... && go build ./...`
Expected: all PASS, no vet output.

- [ ] **Step 7: Commit**

```bash
git add core/internal/server/deployments.go core/internal/server/deployments_test.go core/internal/server/service.go core/go.mod
git commit -S -m "Core: list each environment's latest deployment and its history"
```

---

### Task 5: The app reads deployments from the Core

**Files:**
- Create: `apps/macos/Runnir/IPC/CoreDeploymentModels.swift`
- Modify: `apps/macos/Runnir/IPC/CoreService.swift` (`protocol CoreServicing`, after `listGitHubRefs(target:)` at line 263)
- Modify: `apps/macos/Runnir/IPC/GRPCCoreService.swift` (after `listGitHubRefs(target:)` at line 989; `GitHubTargetRequest` conformances at line 1639)
- Modify: `apps/macos/Runnir/IPC/CoreHub.swift` (after `refs(target:)` at line 617)
- Modify: `apps/macos/RunnirTests/CoreHubTests.swift` (`FakeCore`), `apps/macos/RunnirTests/CoreProcessSupervisorTests.swift` (`FakeService`)
- Create: `apps/macos/RunnirTests/DeploymentTests.swift`
- Modify: `apps/macos/Runnir.xcodeproj/project.pbxproj`

**Interfaces:**
- Consumes: Task 3's generated Swift messages; existing `GRPCCoreService.map(_ status:) -> CoreGitHubAccess`, `GRPCCoreService.webURL(_:) -> URL?`, `CoreHub.ask(_ target: GitHubTarget, _:)`, `GitHubTarget.workspace(UUID)`, `protocol CoreGitHubAnswer { var access: CoreGitHubAccess { get } }`.
- Produces:
  - `enum CoreDeploymentState: Equatable, Sendable { case success, failure, error, inProgress, queued, pending, inactive, unknown }`
  - `struct CoreDeployment: Equatable, Identifiable, Sendable { id: Int64; sha, ref, creator: String; createdAt: Date?; state: CoreDeploymentState; stateAt: Date?; description: String; runID: Int64?; url: URL?; runURL: URL? }`
  - `struct CoreEnvironmentDeployment: Equatable, Identifiable, Sendable { name: String; latest: CoreDeployment?; id: String }`
  - `struct CoreDeployments: Equatable, Sendable, CoreGitHubAnswer { access; environments: [CoreEnvironmentDeployment]; moreEnvironments: Bool }`
  - `struct CoreDeploymentPage: Equatable, Sendable, CoreGitHubAnswer { access; deployments: [CoreDeployment]; more: Bool }`
  - `CoreServicing.listDeployments(target: CoreGitHubTarget) async throws -> CoreDeployments`
  - `CoreServicing.listEnvironmentDeployments(target: CoreGitHubTarget, environment: String, page: Int) async throws -> CoreDeploymentPage`
  - `GRPCCoreService.deployment(_ message: Runnir_Core_V1_Deployment) -> CoreDeployment` (static)
  - `CoreHub.deployments(workspaceID: UUID) async -> CoreDeployments`
  - `CoreHub.environmentDeployments(workspaceID: UUID, environment: String, page: Int) async -> CoreDeploymentPage`
  - `FakeCore.setDeployments(_:)`, `FakeCore.setDeploymentPage(_:page:)`, `FakeCore.deploymentPageCalls: [String]` (`"<environment>#<page>"`)

- [ ] **Step 1: Write the failing tests**

Create `apps/macos/RunnirTests/DeploymentTests.swift`:

```swift
import Foundation
import SwiftProtobuf
import Testing
@testable import Runnir

@Suite struct DeploymentMappingTests {
    @Test func aDeploymentIsMappedWithItsRun() {
        let message = Runnir_Core_V1_Deployment.with {
            $0.id = 12
            $0.sha = "bbbbbbb222"
            $0.ref = "v1.2.0"
            $0.creator = "octocat"
            $0.createdAt = Google_Protobuf_Timestamp(date: Date(timeIntervalSince1970: 1_000))
            $0.state = .failure
            $0.stateAt = Google_Protobuf_Timestamp(date: Date(timeIntervalSince1970: 2_000))
            $0.description_p = "Smoke test failed"
            $0.runID = 41
            $0.url = "https://app.example.com"
            $0.runURL = "https://github.com/o/r/actions/runs/41"
        }
        let deployment = GRPCCoreService.deployment(message)
        #expect(deployment == CoreDeployment(id: 12, sha: "bbbbbbb222", ref: "v1.2.0", creator: "octocat",
                                             createdAt: Date(timeIntervalSince1970: 1_000), state: .failure,
                                             stateAt: Date(timeIntervalSince1970: 2_000), description: "Smoke test failed",
                                             runID: 41, url: URL(string: "https://app.example.com"),
                                             runURL: URL(string: "https://github.com/o/r/actions/runs/41")))
    }

    @Test func aDeploymentWithoutStatusOrRun() {
        let deployment = GRPCCoreService.deployment(.with { $0.id = 22; $0.sha = "ddddddd444"; $0.ref = "main"; $0.url = "javascript:alert(1)" })
        #expect(deployment.state == .unknown)
        #expect(deployment.stateAt == nil && deployment.createdAt == nil)
        #expect(deployment.runID == nil && deployment.runURL == nil)
        #expect(deployment.url == nil)
    }

    @Test func everyStateIsMapped() {
        let pairs: [(Runnir_Core_V1_DeploymentState, CoreDeploymentState)] = [
            (.unspecified, .unknown), (.success, .success), (.failure, .failure), (.error, .error),
            (.inProgress, .inProgress), (.queued, .queued), (.pending, .pending), (.inactive, .inactive),
        ]
        for (wire, state) in pairs {
            #expect(GRPCCoreService.deployment(.with { $0.state = wire }).state == state)
        }
    }
}

@MainActor
@Suite struct DeploymentHubTests {
    @Test func theHubAsksForTheWorkspacesRepository() async {
        let provider = FakeProvider()
        let hub = CoreHub(provider: provider)
        hub.startMonitoring()
        provider.ready()
        _ = await eventually { hub.status == .ready(version: "fake") }
        let workspaceID = UUID()
        hub.attach(windowID: UUID(), workspaceID: workspaceID, path: "/repo/deployments")
        #expect(await eventually { hub.session(for: workspaceID)?.phase == .ready })
        let latest = CoreDeployment(id: 1, sha: "a", ref: "main", creator: "", createdAt: nil, state: .success, stateAt: nil,
                                    description: "", runID: nil, url: nil, runURL: nil)
        provider.core.setDeployments(CoreDeployments(access: .ok, environments: [CoreEnvironmentDeployment(name: "production", latest: latest)],
                                                     moreEnvironments: false))
        provider.core.setDeploymentPage(CoreDeploymentPage(access: .ok, deployments: [latest], more: true), page: 2)
        let answer = await hub.deployments(workspaceID: workspaceID)
        #expect(answer.environments.map(\.name) == ["production"])
        let page = await hub.environmentDeployments(workspaceID: workspaceID, environment: "production", page: 2)
        #expect(page.deployments == [latest] && page.more)
        #expect(provider.core.deploymentPageCalls == ["production#2"])
    }

    @Test func aWorkspaceTheCoreDoesNotHoldIsUnavailable() async {
        let hub = CoreHub(provider: FakeProvider())
        let answer = await hub.deployments(workspaceID: UUID())
        #expect(answer.access == .unavailable && answer.environments.isEmpty)
    }
}
```

`eventually` is in `RunnirTests/TestSupport.swift`; `attach(windowID:workspaceID:path:)` opens the workspace in the fake Core as `CoreHubTests.repositoryOpensWithTheFirstWindowAndClosesWithTheLast` does.

- [ ] **Step 2: Add the files to the Xcode project**

In `apps/macos/Runnir.xcodeproj/project.pbxproj`:

- In the `PBXBuildFile` section, next to `BB3600000000000000001001`:

```
		BB3700000000000000001001 = {isa = PBXBuildFile; fileRef = BB3700000000000000000001; };
		BB3700000000000000001002 = {isa = PBXBuildFile; fileRef = BB3700000000000000000002; };
		BB3700000000000000001003 = {isa = PBXBuildFile; fileRef = BB3700000000000000000003; };
		BB3700000000000000001004 = {isa = PBXBuildFile; fileRef = BB3700000000000000000004; };
```

- In the `PBXFileReference` section, next to `BB3600000000000000000001`:

```
		BB3700000000000000000001 = {isa = PBXFileReference; lastKnownFileType = sourcecode.swift; path = Runnir/IPC/CoreDeploymentModels.swift; sourceTree = SOURCE_ROOT; };
		BB3700000000000000000002 = {isa = PBXFileReference; lastKnownFileType = sourcecode.swift; path = RunnirTests/DeploymentTests.swift; sourceTree = SOURCE_ROOT; };
		BB3700000000000000000003 = {isa = PBXFileReference; lastKnownFileType = sourcecode.swift; path = Runnir/Features/Desktop/Deployments.swift; sourceTree = SOURCE_ROOT; };
		BB3700000000000000000004 = {isa = PBXFileReference; lastKnownFileType = sourcecode.swift; path = Runnir/Features/Desktop/DeploymentsView.swift; sourceTree = SOURCE_ROOT; };
```

- Group `B00000000000000000000021`: put `BB3700000000000000000001, BB3700000000000000000002, BB3700000000000000000003, BB3700000000000000000004, ` at the start of `children = (`.
- App sources phase `A00000000000000000070001`: put `BB3700000000000000001001, BB3700000000000000001003, BB3700000000000000001004, ` at the start of `files = (`.
- Test sources phase `A00000000000000000070002`: put `BB3700000000000000001002, ` at the start of `files = (`.

`Deployments.swift` and `DeploymentsView.swift` are created in Task 6; until then create both as empty files so the project builds:

```bash
printf 'import Foundation\n' > apps/macos/Runnir/Features/Desktop/Deployments.swift
printf 'import SwiftUI\n' > apps/macos/Runnir/Features/Desktop/DeploymentsView.swift
```

- [ ] **Step 3: Run the tests to see them fail**

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests/DeploymentMappingTests -only-testing:RunnirTests/DeploymentHubTests 2>&1 | grep -E "error:|TEST" | head`
Expected: build errors: `cannot find 'CoreDeployment' in scope`, `type 'GRPCCoreService' has no member 'deployment'`.

- [ ] **Step 4: The models**

Create `apps/macos/Runnir/IPC/CoreDeploymentModels.swift`:

```swift
import Foundation

/// A deployment's latest status, as GitHub names it; `unknown` when GitHub
/// has none.
enum CoreDeploymentState: Equatable, Sendable {
    case success, failure, error, inProgress, queued, pending, inactive, unknown
}

/// One deployment to an environment with its latest status.
struct CoreDeployment: Equatable, Identifiable, Sendable {
    let id: Int64
    let sha: String
    let ref: String
    /// Login of who created it; empty when GitHub has none.
    let creator: String
    let createdAt: Date?
    let state: CoreDeploymentState
    /// When the latest status was set.
    let stateAt: Date?
    let description: String
    /// The run the latest status links to on the repository's own server.
    let runID: Int64?
    /// The environment's address the latest status gives.
    let url: URL?
    /// The run's page on GitHub, when `runID` is set.
    let runURL: URL?
}

/// An environment with its latest deployment; nil when nothing was deployed.
struct CoreEnvironmentDeployment: Equatable, Identifiable, Sendable {
    let name: String
    let latest: CoreDeployment?
    var id: String { name }
}

/// The repository's environments (at most 30) with their latest deployments.
struct CoreDeployments: Equatable, Sendable, CoreGitHubAnswer {
    let access: CoreGitHubAccess
    let environments: [CoreEnvironmentDeployment]
    /// GitHub has more environments than those listed.
    let moreEnvironments: Bool
}

/// One page of an environment's deployments, newest first.
struct CoreDeploymentPage: Equatable, Sendable, CoreGitHubAnswer {
    let access: CoreGitHubAccess
    let deployments: [CoreDeployment]
    /// The page was full: the next one may hold more.
    let more: Bool
}
```

- [ ] **Step 5: The service protocol**

In `apps/macos/Runnir/IPC/CoreService.swift`, after `func listGitHubRefs(target: CoreGitHubTarget) async throws -> CoreGitHubRefs`:

```swift
    /// Each environment of the repository on GitHub with its latest deployment.
    func listDeployments(target: CoreGitHubTarget) async throws -> CoreDeployments
    /// One page (from 1) of an environment's deployments, newest first.
    func listEnvironmentDeployments(target: CoreGitHubTarget, environment: String, page: Int) async throws -> CoreDeploymentPage
```

- [ ] **Step 6: The gRPC calls and mapping**

In `apps/macos/Runnir/IPC/GRPCCoreService.swift`, after `listGitHubRefs(target:)`:

```swift
    func listDeployments(target: CoreGitHubTarget) async throws -> CoreDeployments {
        let response = try await call {
            try await client.listDeployments(.with { $0.target(target) }, options: Self.options(Self.callTimeout))
        }
        return CoreDeployments(access: Self.map(response.status),
                               environments: response.environments.map {
                                   CoreEnvironmentDeployment(name: $0.name, latest: $0.hasLatest ? Self.deployment($0.latest) : nil)
                               },
                               moreEnvironments: response.moreEnvironments)
    }

    func listEnvironmentDeployments(target: CoreGitHubTarget, environment: String, page: Int) async throws -> CoreDeploymentPage {
        let response = try await call {
            try await client.listEnvironmentDeployments(.with {
                $0.target(target)
                $0.environment = environment
                $0.page = Int32(clamping: page)
            }, options: Self.options(Self.callTimeout))
        }
        return CoreDeploymentPage(access: Self.map(response.status), deployments: response.deployments.map(Self.deployment),
                                  more: response.more)
    }

    static func deployment(_ message: Runnir_Core_V1_Deployment) -> CoreDeployment {
        let state: CoreDeploymentState = switch message.state {
        case .success: .success
        case .failure: .failure
        case .error: .error
        case .inProgress: .inProgress
        case .queued: .queued
        case .pending: .pending
        case .inactive: .inactive
        default: .unknown
        }
        return CoreDeployment(id: message.id, sha: message.sha, ref: message.ref, creator: message.creator,
                              createdAt: message.hasCreatedAt ? message.createdAt.date : nil, state: state,
                              stateAt: message.hasStateAt ? message.stateAt.date : nil, description: message.description_p,
                              runID: message.runID > 0 ? message.runID : nil, url: webURL(message.url),
                              runURL: message.runID > 0 ? webURL(message.runURL) : nil)
    }
```

After `extension Runnir_Core_V1_ListGitHubRefsRequest: GitHubTargetRequest {}`:

```swift
extension Runnir_Core_V1_ListDeploymentsRequest: GitHubTargetRequest {}
extension Runnir_Core_V1_ListEnvironmentDeploymentsRequest: GitHubTargetRequest {}
```

If the generated Swift names differ (check `grep -n "var runID\|var runURL\|var description_p" apps/macos/Runnir/IPC/Generated/runnir/core/v1/runnir_core.pb.swift`), use the generated ones.

- [ ] **Step 7: The hub**

In `apps/macos/Runnir/IPC/CoreHub.swift`, after `func refs(target: GitHubTarget) async -> CoreGitHubRefs { ... }`:

```swift
    /// The workspace repository's environments with their latest deployments.
    func deployments(workspaceID: UUID) async -> CoreDeployments {
        await ask(.workspace(workspaceID)) { try await $0.listDeployments(target: $1) }
            ?? CoreDeployments(access: .unavailable, environments: [], moreEnvironments: false)
    }

    /// One page (from 1) of an environment's deployments.
    func environmentDeployments(workspaceID: UUID, environment: String, page: Int) async -> CoreDeploymentPage {
        await ask(.workspace(workspaceID)) { try await $0.listEnvironmentDeployments(target: $1, environment: environment, page: page) }
            ?? CoreDeploymentPage(access: .unavailable, deployments: [], more: false)
    }
```

- [ ] **Step 8: The fakes**

In `apps/macos/RunnirTests/CoreHubTests.swift`, `FakeCore` gains, next to `runsResults`:

```swift
    private var deploymentsResult = CoreDeployments(access: .ok, environments: [], moreEnvironments: false)
    private var deploymentPages: [Int: CoreDeploymentPage] = [:]
    private var _deploymentPageCalls: [String] = []
    var deploymentPageCalls: [String] { lock.withLock { _deploymentPageCalls } }
    func setDeployments(_ result: CoreDeployments) { lock.withLock { deploymentsResult = result } }
    func setDeploymentPage(_ page: CoreDeploymentPage, page number: Int) { lock.withLock { deploymentPages[number] = page } }
```

and, next to `listGitHubRefs(target:)`:

```swift
    func listDeployments(target: CoreGitHubTarget) async throws -> CoreDeployments {
        lock.withLock { deploymentsResult }
    }

    func listEnvironmentDeployments(target: CoreGitHubTarget, environment: String, page: Int) async throws -> CoreDeploymentPage {
        lock.withLock {
            _deploymentPageCalls.append("\(environment)#\(page)")
            return deploymentPages[page] ?? CoreDeploymentPage(access: .ok, deployments: [], more: false)
        }
    }
```

In `apps/macos/RunnirTests/CoreProcessSupervisorTests.swift`, `FakeService` gains:

```swift
    func listDeployments(target: CoreGitHubTarget) async throws -> CoreDeployments { throw CoreServiceError.unavailable }
    func listEnvironmentDeployments(target: CoreGitHubTarget, environment: String, page: Int) async throws -> CoreDeploymentPage { throw CoreServiceError.unavailable }
```

- [ ] **Step 9: Run the tests**

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests/DeploymentMappingTests -only-testing:RunnirTests/DeploymentHubTests 2>&1 | tail -3`
Expected: `** TEST SUCCEEDED **`

- [ ] **Step 10: Commit**

```bash
git add apps/macos/Runnir/IPC/CoreDeploymentModels.swift apps/macos/Runnir/IPC/CoreService.swift apps/macos/Runnir/IPC/GRPCCoreService.swift apps/macos/Runnir/IPC/CoreHub.swift apps/macos/RunnirTests/CoreHubTests.swift apps/macos/RunnirTests/CoreProcessSupervisorTests.swift apps/macos/RunnirTests/DeploymentTests.swift apps/macos/Runnir/Features/Desktop/Deployments.swift apps/macos/Runnir/Features/Desktop/DeploymentsView.swift apps/macos/Runnir.xcodeproj/project.pbxproj
git commit -S -m "App: read deployments from the Core"
```

---

### Task 6: The Deployments section

**Files:**
- Modify (was a stub): `apps/macos/Runnir/Features/Desktop/Deployments.swift`
- Modify (was a stub): `apps/macos/Runnir/Features/Desktop/DeploymentsView.swift`
- Modify: `apps/macos/Runnir/App/Navigation/AppSection.swift`
- Modify: `apps/macos/Runnir/Features/Desktop/DesktopViews.swift:1351` (the `.runs` case of `content`)
- Modify: `apps/macos/Runnir/Features/Desktop/GitHubAccessHelp.swift:13-28` and the `purpose != .read` / `purpose == .read` checks at lines 107, 113, 116, 176, 196, 205, 222
- Modify: `apps/macos/Runnir/Features/Settings/PrivacySettings.swift:222-231`
- Modify: `apps/macos/RunnirTests/DeploymentTests.swift`, `apps/macos/RunnirTests/DesktopStateTests.swift:122`

**Interfaces:**
- Consumes: Task 5 (`CoreDeployment`, `CoreDeploymentState`, `CoreEnvironmentDeployment`, `CoreDeployments`, `CoreDeploymentPage`, `CoreHub.deployments(workspaceID:)`, `CoreHub.environmentDeployments(workspaceID:environment:page:)`); existing `RunOutcomeIcon(outcome:size:)`, `CoreRunOutcome`, `GitHubAccessNotice(help:style:github:retry:)`, `CoreHub.accessHelp(_:workspaceID:purpose:details:)`, `RepositorySession.runs`, `.githubDetails`, `.workspaceID`, `UnavailableFeature(title:detail:symbol:)`, `DesignButtonStyle()`, `.buttonStyle(.hit)`, `RunnirTheme`.
- Produces:
  - `enum DeploymentText { static func outcome(_:) -> CoreRunOutcome; static func label(_:) -> String; static func commit(_:) -> String }`
  - `enum DeploymentRunLink: Equatable { case inspector(Int64), github(URL); static func resolve(_ deployment: CoreDeployment, savedRunIDs: Set<Int64>) -> DeploymentRunLink? }`
  - `@MainActor @Observable final class DeploymentsModel` with `phase`, `environments`, `moreEnvironments`, `selected`, `history`, `historyPhase`, `moreHistory`, `load()`, `open(_:)`, `close()`, `loadMore()`
  - `struct DeploymentsView: View` (`init(session: RepositorySession, hub: CoreHub, github: GitHubSession?, showRun: @escaping (Int64) -> Void)`)
  - `AppSection.deployments`, `GitHubAccessHelp.Purpose.deployments`, `GitHubAccessHelp.Purpose.writes`

- [ ] **Step 1: Write the failing tests**

Append to `apps/macos/RunnirTests/DeploymentTests.swift`:

```swift
@Suite struct DeploymentTextTests {
    private func deployment(_ state: CoreDeploymentState = .success, sha: String = "abc1234567", ref: String = "main",
                            runID: Int64? = nil, runURL: URL? = nil) -> CoreDeployment {
        CoreDeployment(id: 1, sha: sha, ref: ref, creator: "octocat", createdAt: nil, state: state, stateAt: nil,
                       description: "", runID: runID, url: nil, runURL: runURL)
    }

    @Test func statesUseTheRunIcons() {
        #expect(DeploymentText.outcome(.success) == .succeeded)
        #expect(DeploymentText.outcome(.failure) == .failed)
        #expect(DeploymentText.outcome(.error) == .failed)
        #expect(DeploymentText.outcome(.inProgress) == .running)
        #expect(DeploymentText.outcome(.queued) == .queued)
        #expect(DeploymentText.outcome(.pending) == .queued)
        #expect(DeploymentText.outcome(.inactive) == .neutral)
        #expect(DeploymentText.outcome(.unknown) == .neutral)
    }

    @Test func statesHaveWords() {
        #expect(DeploymentText.label(.success) == "Deployed")
        #expect(DeploymentText.label(.inProgress) == "Deploying")
        #expect(DeploymentText.label(.inactive) == "Inactive")
        #expect(DeploymentText.label(.unknown) == "No status")
    }

    @Test func aCommitIsShortWithItsRef() {
        #expect(DeploymentText.commit(deployment()) == "abc1234 · main")
        #expect(DeploymentText.commit(deployment(ref: "")) == "abc1234")
    }

    @Test func aSavedRunOpensInRunnirAnotherOnGitHub() {
        let url = URL(string: "https://github.com/o/r/actions/runs/42")!
        #expect(DeploymentRunLink.resolve(deployment(runID: 42, runURL: url), savedRunIDs: [42]) == .inspector(42))
        #expect(DeploymentRunLink.resolve(deployment(runID: 42, runURL: url), savedRunIDs: [7]) == .github(url))
        #expect(DeploymentRunLink.resolve(deployment(), savedRunIDs: [42]) == nil)
    }
}

@MainActor
@Suite struct DeploymentsModelTests {
    private let latest = CoreDeployment(id: 1, sha: "a", ref: "main", creator: "", createdAt: nil, state: .success, stateAt: nil,
                                        description: "", runID: nil, url: nil, runURL: nil)

    private func page(_ ids: [Int64], more: Bool) -> CoreDeploymentPage {
        CoreDeploymentPage(access: .ok, deployments: ids.map {
            CoreDeployment(id: $0, sha: "s\($0)", ref: "main", creator: "", createdAt: nil, state: .success, stateAt: nil,
                           description: "", runID: nil, url: nil, runURL: nil)
        }, more: more)
    }

    @Test func environmentsLoad() async {
        let model = DeploymentsModel(read: {
            CoreDeployments(access: .ok, environments: [CoreEnvironmentDeployment(name: "production", latest: self.latest),
                                                        CoreEnvironmentDeployment(name: "preview", latest: nil)],
                            moreEnvironments: true)
        }, readPage: { _, _ in CoreDeploymentPage(access: .ok, deployments: [], more: false) })
        #expect(model.phase == .loading)
        await model.load()
        #expect(model.phase == .loaded)
        #expect(model.environments.map(\.name) == ["production", "preview"])
        #expect(model.moreEnvironments)
    }

    @Test func aRefusedReadSaysWhy() async {
        let model = DeploymentsModel(read: { CoreDeployments(access: .permissionMissing, environments: [], moreEnvironments: false) },
                                     readPage: { _, _ in CoreDeploymentPage(access: .ok, deployments: [], more: false) })
        await model.load()
        #expect(model.phase == .failed(.permissionMissing))
    }

    @Test func historyComesPageByPage() async {
        var asked: [String] = []
        let pages = [1: page([10, 9], more: true), 2: page([8], more: false)]
        let model = DeploymentsModel(read: { CoreDeployments(access: .ok, environments: [], moreEnvironments: false) },
                                     readPage: { environment, number in
                                         asked.append("\(environment)#\(number)")
                                         return pages[number]!
                                     })
        await model.open("production")
        #expect(model.selected == "production")
        #expect(model.history.map(\.id) == [10, 9] && model.moreHistory)
        await model.loadMore()
        #expect(model.history.map(\.id) == [10, 9, 8] && !model.moreHistory)
        #expect(asked == ["production#1", "production#2"])
        model.close()
        #expect(model.selected == nil && model.history.isEmpty)
    }

    @Test func aFailedHistoryPageKeepsWhatWasRead() async {
        var fail = false
        let model = DeploymentsModel(read: { CoreDeployments(access: .ok, environments: [], moreEnvironments: false) },
                                     readPage: { _, number in
                                         fail ? CoreDeploymentPage(access: .unavailable, deployments: [], more: false) : self.page([Int64(number)], more: true)
                                     })
        await model.open("production")
        fail = true
        await model.loadMore()
        #expect(model.history.map(\.id) == [1])
        #expect(model.historyPhase == .failed(.unavailable))
        fail = false
        await model.loadMore()
        #expect(model.history.map(\.id) == [1, 2] && model.historyPhase == .loaded)
    }
}

@Suite struct DeploymentsSectionTests {
    @Test func theSectionIsBetweenRunsAndSecrets() {
        #expect(AppSection.sidebarSections == [.dashboard, .workflows, .runs, .deployments, .secrets, .workspace])
        #expect(AppSection.deployments.title == "Deployments")
        #expect(AppSection.deployments.usageEvent(workspaceTab: .editor) == .screenDeploymentsList)
    }

    @Test func readingDeploymentsIsNotAWrite() {
        #expect(!GitHubAccessHelp.Purpose.deployments.writes)
        #expect(GitHubAccessHelp.Purpose.run.writes && GitHubAccessHelp.Purpose.change.writes)
        #expect(!GitHubAccessHelp.Purpose.read.writes)
        let help = GitHubAccessHelp.forAccess(.signedOut, repository: "o/r", purpose: .deployments)
        #expect(help?.message == "Connect GitHub to see what is deployed for o/r.")
    }
}
```

In `apps/macos/RunnirTests/DesktopStateTests.swift:122` the expectation becomes:

```swift
        #expect(AppSection.sidebarSections == [.dashboard, .workflows, .runs, .deployments, .secrets, .workspace])
```

- [ ] **Step 2: Run them to see them fail**

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests/DeploymentTextTests 2>&1 | grep -E "error:" | head`
Expected: build errors: `cannot find 'DeploymentText' in scope`, `type 'AppSection' has no member 'deployments'`.

- [ ] **Step 3: The section in the sidebar**

`apps/macos/Runnir/App/Navigation/AppSection.swift`:
- add `case deployments` after `case runs`;
- `static let sidebarSections: [AppSection] = [.dashboard, .workflows, .runs, .deployments, .secrets, .workspace]`;
- `title`: `case .deployments: "Deployments"`;
- `symbolName`: `case .deployments: "server.rack"`.

`apps/macos/Runnir/Features/Settings/PrivacySettings.swift`, `AppSection.usageEvent(workspaceTab:)`:

```swift
        case .deployments: .screenDeploymentsList
```

- [ ] **Step 4: The purpose of reading deployments**

In `apps/macos/Runnir/Features/Desktop/GitHubAccessHelp.swift`, `enum Purpose` becomes:

```swift
    enum Purpose: Equatable {
        /// See workflows, runs, jobs or logs.
        case read
        /// Start a workflow.
        case run
        /// Cancel or re-run a run.
        case change
        /// See what is deployed in each environment.
        case deployments

        var phrase: String {
            switch self {
            case .read: "see workflows and runs"
            case .run: "start workflows"
            case .change: "cancel or re-run runs"
            case .deployments: "see what is deployed"
            }
        }

        /// Whether it changes something on GitHub, which needs write access
        /// to the repository and Actions write.
        var writes: Bool { self == .run || self == .change }
    }
```

Then in the same file replace every `purpose != .read` with `purpose.writes` (lines 107, 176, 196, 205, 222) and every `purpose == .read ?` with `!purpose.writes ?` (lines 113, 116). Check none is left:

Run: `grep -n "purpose [!=]= \.read" apps/macos/Runnir/Features/Desktop/GitHubAccessHelp.swift`
Expected: no output.

- [ ] **Step 5: The model**

Replace `apps/macos/Runnir/Features/Desktop/Deployments.swift` with:

```swift
import Foundation
import Observation

/// Words and icons of a deployment.
enum DeploymentText {
    /// The run icon a deployment's state is drawn with.
    static func outcome(_ state: CoreDeploymentState) -> CoreRunOutcome {
        switch state {
        case .success: .succeeded
        case .failure, .error: .failed
        case .inProgress: .running
        case .queued, .pending: .queued
        case .inactive, .unknown: .neutral
        }
    }

    static func label(_ state: CoreDeploymentState) -> String {
        switch state {
        case .success: "Deployed"
        case .failure: "Failed"
        case .error: "Error"
        case .inProgress: "Deploying"
        case .queued: "Queued"
        case .pending: "Pending"
        case .inactive: "Inactive"
        case .unknown: "No status"
        }
    }

    /// "abc1234 · main": the short commit and the ref.
    static func commit(_ deployment: CoreDeployment) -> String {
        [String(deployment.sha.prefix(7)), deployment.ref].filter { !$0.isEmpty }.joined(separator: " · ")
    }
}

/// Where Open Run goes: Runnir's inspector for a run among the workspace's
/// saved runs, otherwise the run's page on GitHub.
enum DeploymentRunLink: Equatable {
    case inspector(Int64)
    case github(URL)

    static func resolve(_ deployment: CoreDeployment, savedRunIDs: Set<Int64>) -> DeploymentRunLink? {
        guard let id = deployment.runID else { return nil }
        if savedRunIDs.contains(id) { return .inspector(id) }
        return deployment.runURL.map(DeploymentRunLink.github)
    }
}

/// What the Deployments section shows: the environments with their latest
/// deployments, and one environment's history, read page by page. It reads
/// only when asked; the Core keeps answers a minute.
@MainActor @Observable
final class DeploymentsModel {
    enum Phase: Equatable {
        case loading
        case loaded
        case failed(CoreGitHubAccess)
    }

    private(set) var phase: Phase = .loading
    private(set) var environments: [CoreEnvironmentDeployment] = []
    private(set) var moreEnvironments = false
    /// The environment whose history is open; nil shows the environments.
    private(set) var selected: String?
    private(set) var history: [CoreDeployment] = []
    private(set) var historyPhase: Phase = .loaded
    private(set) var moreHistory = false
    @ObservationIgnored private var nextPage = 1
    @ObservationIgnored private let read: () async -> CoreDeployments
    @ObservationIgnored private let readPage: (String, Int) async -> CoreDeploymentPage

    init(read: @escaping () async -> CoreDeployments, readPage: @escaping (String, Int) async -> CoreDeploymentPage) {
        self.read = read
        self.readPage = readPage
    }

    /// Reads the environments; what is shown stays while it reads.
    func load() async {
        if environments.isEmpty { phase = .loading }
        let answer = await read()
        guard answer.access == .ok else {
            phase = .failed(answer.access)
            return
        }
        environments = answer.environments
        moreEnvironments = answer.moreEnvironments
        phase = .loaded
    }

    /// Opens an environment's history at its first page.
    func open(_ environment: String) async {
        selected = environment
        history = []
        moreHistory = false
        nextPage = 1
        await loadMore()
    }

    func close() {
        selected = nil
        history = []
        moreHistory = false
        historyPhase = .loaded
        nextPage = 1
    }

    /// Reads the next page of the open history; a failed page is read again
    /// by the next call.
    func loadMore() async {
        guard let environment = selected else { return }
        historyPhase = .loading
        let page = await readPage(environment, nextPage)
        guard selected == environment else { return }
        guard page.access == .ok else {
            historyPhase = .failed(page.access)
            return
        }
        history += page.deployments
        moreHistory = page.more && !page.deployments.isEmpty
        nextPage += 1
        historyPhase = .loaded
    }
}
```

- [ ] **Step 6: The view**

Replace `apps/macos/Runnir/Features/Desktop/DeploymentsView.swift` with:

```swift
import SwiftUI

/// The Deployments section: each environment on GitHub with its latest
/// deployment, and a click opens that environment's history.
struct DeploymentsView: View {
    let session: RepositorySession
    let hub: CoreHub
    let github: GitHubSession?
    /// Opens a saved run in Runnir's inspector.
    let showRun: (Int64) -> Void
    @State private var model: DeploymentsModel
    @Environment(\.openURL) private var openURL

    init(session: RepositorySession, hub: CoreHub, github: GitHubSession?, showRun: @escaping (Int64) -> Void) {
        self.session = session
        self.hub = hub
        self.github = github
        self.showRun = showRun
        let workspaceID = session.workspaceID
        _model = State(initialValue: DeploymentsModel(
            read: { await hub.deployments(workspaceID: workspaceID) },
            readPage: { await hub.environmentDeployments(workspaceID: workspaceID, environment: $0, page: $1) }))
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            if let environment = model.selected {
                history(environment)
            } else {
                environments
            }
        }
        .padding(24)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .task { await model.load() }
    }

    // MARK: Environments

    @ViewBuilder private var environments: some View {
        Text("Deployments").font(.system(size: 17, weight: .semibold))
        switch model.phase {
        case .loading:
            ProgressView().controlSize(.small)
        case .failed(let access):
            notice(access) { Task { await model.load() } }
        case .loaded:
            if model.environments.isEmpty {
                UnavailableFeature(title: "No deployments yet",
                                   detail: "GitHub has no environments for this repository. A workflow job with an environment creates one when it runs, and its deployments show here.",
                                   symbol: "server.rack")
            } else {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        ForEach(model.environments) { environment in
                            environmentRow(environment)
                            Divider()
                        }
                        if model.moreEnvironments {
                            Text("Showing the first 30 environments.")
                                .font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground).padding(.top, 10)
                        }
                    }
                }
            }
        }
    }

    private func environmentRow(_ environment: CoreEnvironmentDeployment) -> some View {
        HStack(spacing: 10) {
            Button { Task { await model.open(environment.name) } } label: {
                HStack(spacing: 10) {
                    if let latest = environment.latest {
                        RunOutcomeIcon(outcome: DeploymentText.outcome(latest.state))
                    } else {
                        Image(systemName: "minus.circle").font(.system(size: 14)).foregroundStyle(RunnirTheme.mutedForeground)
                    }
                    VStack(alignment: .leading, spacing: 3) {
                        Text(environment.name).font(.system(size: 13, weight: .medium))
                        Text(environment.latest.map(summary) ?? "Nothing deployed yet")
                            .font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
                    }
                    Spacer(minLength: 0)
                    Image(systemName: "chevron.right").font(.system(size: 11)).foregroundStyle(RunnirTheme.mutedForeground)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.hit)
            if let latest = environment.latest { openRun(latest) }
        }
        .padding(.vertical, 9)
    }

    // MARK: History

    @ViewBuilder private func history(_ environment: String) -> some View {
        Button { model.close() } label: { Label("All Environments", systemImage: "chevron.left") }
            .buttonStyle(DesignButtonStyle())
        Text(environment).font(.system(size: 17, weight: .semibold))
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                ForEach(model.history) { deployment in
                    deploymentRow(deployment)
                    Divider()
                }
                switch model.historyPhase {
                case .loading:
                    ProgressView().controlSize(.small).padding(.top, 10)
                case .failed(let access):
                    notice(access) { Task { await model.loadMore() } }.padding(.top, 10)
                case .loaded:
                    if model.history.isEmpty {
                        Text("Nothing deployed yet").font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
                    } else if model.moreHistory {
                        Button("More") { Task { await model.loadMore() } }.buttonStyle(DesignButtonStyle()).padding(.top, 10)
                    }
                }
            }
        }
    }

    private func deploymentRow(_ deployment: CoreDeployment) -> some View {
        HStack(spacing: 10) {
            RunOutcomeIcon(outcome: DeploymentText.outcome(deployment.state))
            VStack(alignment: .leading, spacing: 3) {
                Text(DeploymentText.commit(deployment)).font(.system(size: 13, weight: .medium, design: .monospaced))
                Text(summary(deployment)).font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
                if !deployment.description.isEmpty {
                    Text(deployment.description).font(.system(size: 12)).foregroundStyle(RunnirTheme.secondaryForeground)
                }
            }
            Spacer(minLength: 0)
            openRun(deployment)
        }
        .padding(.vertical, 9)
    }

    // MARK: Parts

    /// "Deployed · abc1234 · main · by octocat · 5 minutes ago"
    private func summary(_ deployment: CoreDeployment) -> String {
        var parts = [DeploymentText.label(deployment.state), DeploymentText.commit(deployment)]
        if !deployment.creator.isEmpty { parts.append("by \(deployment.creator)") }
        if let date = deployment.stateAt ?? deployment.createdAt { parts.append(date.formatted(.relative(presentation: .named))) }
        return parts.joined(separator: " · ")
    }

    @ViewBuilder private func openRun(_ deployment: CoreDeployment) -> some View {
        if let link = DeploymentRunLink.resolve(deployment, savedRunIDs: Set(session.runs.map(\.id))) {
            Button("Open Run") {
                switch link {
                case .inspector(let id): showRun(id)
                case .github(let url): openURL(url)
                }
            }
            .buttonStyle(DesignButtonStyle())
        }
    }

    private func notice(_ access: CoreGitHubAccess, retry: @escaping () -> Void) -> some View {
        let help = hub.accessHelp(access, workspaceID: session.workspaceID, purpose: .deployments, details: session.githubDetails)
            ?? GitHubAccessHelp(title: "GitHub could not be reached", message: "Check the connection and try again.", fix: .retry)
        return GitHubAccessNotice(help: help, style: .note, github: github, retry: retry)
    }
}
```

- [ ] **Step 7: Show it in the window**

In `apps/macos/Runnir/Features/Desktop/DesktopViews.swift`, in `content`, before `case .runs:`:

```swift
        case .deployments:
            if let session, let hub = desktop.core {
                DeploymentsView(session: session, hub: hub, github: desktop.github, showRun: { id in
                    state.selectedRunID = id
                    state.selectedSection = .runs
                })
            } else {
                coreUnavailable
            }
```

- [ ] **Step 8: Run the section's tests**

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests/DeploymentTextTests -only-testing:RunnirTests/DeploymentsModelTests -only-testing:RunnirTests/DeploymentsSectionTests -only-testing:RunnirTests/DesktopStateTests -only-testing:RunnirTests/AnalyticsTests 2>&1 | tail -3`
Expected: `** TEST SUCCEEDED **`. If the compiler names another exhaustive `switch` over `AppSection`, add `case .deployments` there with the value the `.runs` case has.

- [ ] **Step 9: All app tests**

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests 2>&1 | tail -3`
Expected: `** TEST SUCCEEDED **` (`DropdownTests` and `PointerCoverageTests` included).

- [ ] **Step 10: Commit**

```bash
git add apps/macos/Runnir/Features/Desktop/Deployments.swift apps/macos/Runnir/Features/Desktop/DeploymentsView.swift apps/macos/Runnir/App/Navigation/AppSection.swift apps/macos/Runnir/Features/Desktop/DesktopViews.swift apps/macos/Runnir/Features/Desktop/GitHubAccessHelp.swift apps/macos/Runnir/Features/Settings/PrivacySettings.swift apps/macos/RunnirTests/DeploymentTests.swift apps/macos/RunnirTests/DesktopStateTests.swift
git commit -S -m "App: a Deployments section shows what is deployed in each environment"
```

---

### Task 7: Docs and the final check

**Files:**
- Modify: `docs/product/mvp-implementation-checklist.md:143` (the B37 row)
- Modify: `docs/product/implementation-status.md` (after the B36 line, ~line 18)

**Interfaces:**
- Consumes: everything above.
- Produces: docs only.

- [ ] **Step 1: The checklist row**

Mark B37 built the way B36's row is marked (read the B36 row in the same table and copy its form), keeping the row's text.

- [ ] **Step 2: Implementation status**

After the B36 line of `docs/product/implementation-status.md`:

```markdown
- A Deployments section shows each environment of the repository on GitHub with its latest deployment (commit, ref, time, status, Open Run when the status links a run of the repository) and, on a click, its history 30 at a time (B37). "Deployments: read" is a required permission of the app and of fine-grained tokens; an installation whose owner has not accepted it says so. Read only while the section is open, kept in memory for a minute. Covered by Core and app tests; not yet tried with real deployments on GitHub, and the GitHub App settings do not ask for the permission yet.
```

- [ ] **Step 3: The whole check**

Run: `cd core && go test ./... && go vet ./... && go build ./...`
Expected: PASS, no vet output.

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash build 2>&1 | tail -1`
Expected: `** BUILD SUCCEEDED **`

Run: `xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'platform=macOS' -derivedDataPath build/crash test -only-testing:RunnirTests 2>&1 | tail -3`
Expected: `** TEST SUCCEEDED **`

- [ ] **Step 4: Commit**

```bash
git add docs/product/mvp-implementation-checklist.md docs/product/implementation-status.md
git commit -S -m "Docs: B37 is built"
```

---

## Not in this plan

- Adding "Deployments: read" to the Runnir Desktop GitHub App's settings on github.com: only the app's owner can, best near the release, since every installation is then asked to accept it.
- The website's permissions page: updated with the next `v*` tag, as AGENTS.md says.
- Trying the section against a repository with real deployments: a manual check after the merge.
