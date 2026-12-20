//go:build !windows

package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
)

const deployWorkflow = `name: Deploy
on:
  workflow_dispatch:
    inputs:
      environment:
        type: choice
        required: true
        options: [staging, production]
      dry_run:
        type: boolean
        default: true
jobs: {}
`

// pipelineWorkflow has jobs in two steps: build needs lint and unit.
const pipelineWorkflow = `name: Deploy
on: push
jobs:
  lint:
    runs-on: ubuntu-latest
    steps: []
  unit:
    name: unit-tests
    runs-on: ubuntu-latest
    steps: []
  build:
    needs: [lint, unit]
    runs-on: ubuntu-latest
    steps: []
`

// skipsWorkflow has a job for each reason a job is skipped (B35).
const skipsWorkflow = `name: Deploy
on: [push, pull_request]
jobs:
  lint: {runs-on: x, steps: []}
  build:
    needs: lint
    runs-on: x
    steps: []
  publish:
    needs: build
    runs-on: x
    steps: []
  docs:
    if: github.event_name == 'pull_request'
    runs-on: x
    steps: []
  changelog:
    if: vars.RELEASE_NOTES == 'true'
    runs-on: x
    steps: []
  preview:
    runs-on: x
    steps: []
`

const skipsJobs = `{"total_count":5,"jobs":[
{"id":1,"run_attempt":1,"name":"lint","status":"completed","conclusion":"success"},
{"id":2,"run_attempt":1,"name":"build","status":"completed","conclusion":"failure"},
{"id":3,"run_attempt":1,"name":"publish","status":"completed","conclusion":"skipped"},
{"id":4,"run_attempt":1,"name":"docs","status":"completed","conclusion":"skipped"},
{"id":5,"run_attempt":1,"name":"changelog","status":"completed","conclusion":"skipped"}]}`

// rerunJobs are run 35's second attempt, a re-run of its failed jobs: build
// and publish ran again and passed, the others keep their first attempt.
const rerunJobs = `{"total_count":5,"jobs":[
{"id":1,"run_attempt":1,"name":"lint","status":"completed","conclusion":"success"},
{"id":12,"run_attempt":2,"name":"build","status":"completed","conclusion":"success"},
{"id":13,"run_attempt":2,"name":"publish","status":"completed","conclusion":"success"},
{"id":4,"run_attempt":1,"name":"docs","status":"completed","conclusion":"skipped"},
{"id":5,"run_attempt":1,"name":"changelog","status":"completed","conclusion":"skipped"}]}`

// rerunRun is run 35's second attempt; run35 its first.
const (
	run35    = `{"id":35,"workflow_id":7,"name":"Deploy","event":"push","head_branch":"main","head_sha":"skips","status":"completed","conclusion":"failure","run_attempt":1,"actor":{"login":"eugene"},"created_at":"2026-10-27T10:00:00Z","updated_at":"2026-10-27T10:05:00Z"}`
	rerunRun = `{"id":35,"workflow_id":7,"name":"Deploy","event":"push","head_branch":"main","head_sha":"skips","status":"completed","conclusion":"success","run_attempt":2,"actor":{"login":"eugene"},"created_at":"2026-10-27T10:00:00Z","updated_at":"2026-10-27T10:20:00Z"}`
)

// deployWithTokenWorkflow also asks for a token, which a history must not keep.
const deployWithTokenWorkflow = `name: Deploy
on:
  workflow_dispatch:
    inputs:
      environment:
        type: choice
        required: true
        options: [staging, production]
      deploy_token:
        type: string
        description: Token for the registry
      notes:
        type: string
        description: Anything the run should know
jobs: {}
`

type fakeDispatchGitHub struct {
	mu sync.Mutex
	// workflowReads counts the reads of runs and files a run's graph makes.
	workflowReads int
	dispatches    []map[string]any
	reject        string
	runID         int64
	// rerun: run 35 was run again, and the runs list shows it.
	rerun bool
	// running: run 35 goes on; down: GitHub does not answer for it.
	running, down bool
}

func (f *fakeDispatchGitHub) reran() bool { return f.is(&f.rerun) }

func (f *fakeDispatchGitHub) is(flag *bool) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return *flag
}

func (f *fakeDispatchGitHub) set(flag *bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	*flag = true
}

func (f *fakeDispatchGitHub) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/repos/o/r/actions/runs/3") || strings.HasPrefix(r.URL.Path, "/repos/o/r/contents/") {
			f.mu.Lock()
			f.workflowReads++
			f.mu.Unlock()
		}
		switch {
		case r.URL.Path == "/repos/o/r":
			_, _ = w.Write([]byte(`{"full_name":"O/r","private":true,"visibility":"private","default_branch":"main","html_url":"https://github.com/O/r"}`))
		case r.URL.Path == "/repos/o/hidden":
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == "/repos/o/r/branches":
			_, _ = w.Write([]byte(`[{"name":"main"},{"name":"release/1.0"}]`))
		case r.URL.Path == "/repos/o/r/tags":
			_, _ = w.Write([]byte(`[{"name":"v1.0.0"}]`))
		case r.URL.Path == "/repos/o/r/actions/workflows/7":
			_, _ = w.Write([]byte(`{"id":7,"path":".github/workflows/deploy.yml"}`))
		case r.URL.Path == "/repos/o/r/actions/runs/31/jobs" || r.URL.Path == "/repos/o/r/actions/runs/34/jobs":
			_, _ = w.Write([]byte(`{"total_count":3,"jobs":[{"id":1,"name":"lint","status":"completed","conclusion":"success"},{"id":2,"name":"unit-tests","status":"completed","conclusion":"success"},{"id":3,"name":"build","status":"completed","conclusion":"success"}]}`))
		case r.URL.Path == "/repos/o/r/actions/runs/35/jobs" && f.reran():
			_, _ = w.Write([]byte(rerunJobs))
		case r.URL.Path == "/repos/o/r/actions/runs/35/jobs" || r.URL.Path == "/repos/o/r/actions/runs/36/jobs":
			_, _ = w.Write([]byte(skipsJobs))
		case r.URL.Path == "/repos/o/r/actions/runs/35" && f.is(&f.down):
			w.WriteHeader(http.StatusBadGateway)
		case r.URL.Path == "/repos/o/r/actions/runs/35" && f.reran():
			_, _ = w.Write([]byte(rerunRun))
		case r.URL.Path == "/repos/o/r/actions/runs/35" && f.is(&f.running):
			_, _ = w.Write([]byte(strings.Replace(run35, `"status":"completed","conclusion":"failure"`, `"status":"in_progress","conclusion":null`, 1)))
		case r.URL.Path == "/repos/o/r/actions/runs/35":
			_, _ = w.Write([]byte(run35))
		case r.URL.Path == "/repos/o/r/actions/runs" && f.reran():
			_, _ = w.Write([]byte(`{"total_count":1,"workflow_runs":[` + rerunRun + `]}`))
		case r.URL.Path == "/repos/o/r/actions/runs/36":
			_, _ = w.Write([]byte(`{"id":36,"workflow_id":7,"name":"Deploy","event":"pull_request","head_branch":"feature","head_sha":"skips","status":"completed","conclusion":"failure","pull_requests":[{"number":12,"base":{"repo":{"url":"https://api.github.com/repos/o/r"}}}]}`))
		case r.URL.Path == "/repos/o/r/actions/runs/31":
			_, _ = w.Write([]byte(`{"id":31,"workflow_id":7,"head_sha":"pipeline","status":"completed","conclusion":"success"}`))
		case r.URL.Path == "/repos/o/r/actions/runs/32":
			_, _ = w.Write([]byte(`{"id":32,"workflow_id":7,"head_sha":"gone","status":"completed","conclusion":"success"}`))
		case r.URL.Path == "/repos/o/r/actions/runs/33":
			_, _ = w.Write([]byte(`{"id":33,"workflow_id":7,"head_sha":"broken","status":"completed","conclusion":"success"}`))
		case r.URL.Path == "/repos/o/r/actions/runs/34":
			// A run of the file before it was renamed to deploy.yml.
			_, _ = w.Write([]byte(`{"id":34,"workflow_id":7,"head_sha":"renamed","path":".github/workflows/old-deploy.yml@refs/heads/main","status":"completed","conclusion":"success"}`))
		case r.URL.Path == "/repos/o/r/contents/.github/workflows/old-deploy.yml" && r.URL.Query().Get("ref") == "renamed":
			_, _ = w.Write([]byte(pipelineWorkflow))
		case r.URL.Path == "/repos/o/r/contents/.github/workflows/deploy.yml":
			if r.Header.Get("Accept") != "application/vnd.github.raw+json" {
				t.Errorf("accept = %q", r.Header.Get("Accept"))
			}
			switch r.URL.Query().Get("ref") {
			case "main":
				_, _ = w.Write([]byte(deployWorkflow))
			case "pipeline":
				_, _ = w.Write([]byte(pipelineWorkflow))
			case "skips":
				_, _ = w.Write([]byte(skipsWorkflow))
			case "with-token":
				_, _ = w.Write([]byte(deployWithTokenWorkflow))
			case "broken":
				_, _ = w.Write([]byte("on: [workflow_dispatch\n"))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		case r.URL.Path == "/repos/o/r/actions/workflows/7/dispatches" && r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			var decoded map[string]any
			_ = json.Unmarshal(body, &decoded)
			f.mu.Lock()
			f.dispatches = append(f.dispatches, decoded)
			reject, runID := f.reject, f.runID
			f.mu.Unlock()
			if reject != "" {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"message":"` + reject + `"}`))
				return
			}
			if runID > 0 {
				_, _ = w.Write([]byte(`{"workflow_run_id":` + itoa(runID) + `}`))
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func itoa(v int64) string { b, _ := json.Marshal(v); return string(b) }

func dispatchRig(t *testing.T) (corev1.RunnirCoreClient, string, *fakeDispatchGitHub, context.Context) {
	t.Helper()
	fake := &fakeDispatchGitHub{}
	client, id, ctx := linkedRig(t, fake.handler(t), "")
	return client, id, fake, ctx
}

// linkedRig is a Core reading GitHub from handler, signed in, with a
// repository linked to o/r open (in workspaceID when not ""): the client,
// the repository's id and a context of 15 seconds.
func linkedRig(t *testing.T, handler http.Handler, workspaceID string) (corev1.RunnirCoreClient, string, context.Context) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	path := socketPath(t)
	stop := startWith(t, path, Options{GitHubBaseURL: server.URL})
	t.Cleanup(func() { _ = stop() })
	client := connect(t, path)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	opened, err := client.OpenRepository(ctx, &corev1.OpenRepositoryRequest{Path: linkedRepository(t, "https://github.com/o/r.git"), WorkspaceId: workspaceID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.SetGitHubCredential(ctx, &corev1.SetGitHubCredentialRequest{Token: "ghu_test"}); err != nil {
		t.Fatal(err)
	}
	return client, opened.Repository.Id, ctx
}

func TestRefsAndDispatchDefinitionAtARef(t *testing.T) {
	client, id, _, ctx := dispatchRig(t)
	refs, err := client.ListGitHubRefs(ctx, &corev1.ListGitHubRefsRequest{RepositoryId: id})
	if err != nil || refs.DefaultBranch != "main" || strings.Join(refs.Branches, ",") != "main,release/1.0" || strings.Join(refs.Tags, ",") != "v1.0.0" {
		t.Fatalf("refs = %v, %v", refs, err)
	}
	described, err := client.DescribeWorkflowDispatch(ctx, &corev1.DescribeWorkflowDispatchRequest{RepositoryId: id, WorkflowPath: ".github/workflows/deploy.yml", Ref: "main"})
	if err != nil || !described.Dispatchable || len(described.Inputs) != 2 ||
		described.Inputs[0].Type != corev1.DispatchInputType_DISPATCH_INPUT_TYPE_CHOICE || !described.Inputs[0].Required ||
		described.Inputs[1].DefaultValue != "true" {
		t.Fatalf("described = %v, %v", described, err)
	}
	missing, err := client.DescribeWorkflowDispatch(ctx, &corev1.DescribeWorkflowDispatchRequest{RepositoryId: id, WorkflowPath: ".github/workflows/deploy.yml", Ref: "old"})
	if err != nil || missing.Status.Access != corev1.GithubAccess_GITHUB_ACCESS_NOT_VISIBLE {
		t.Fatalf("missing at ref = %v, %v", missing, err)
	}
	broken, err := client.DescribeWorkflowDispatch(ctx, &corev1.DescribeWorkflowDispatchRequest{RepositoryId: id, WorkflowPath: ".github/workflows/deploy.yml", Ref: "broken"})
	if err != nil || broken.ParseError == "" {
		t.Fatalf("broken = %v, %v", broken, err)
	}
}

func TestRepositoryDetailsComeFromGitHub(t *testing.T) {
	client, id, _, ctx := dispatchRig(t)
	repository, err := client.GetGitHubRepository(ctx, &corev1.GetGitHubRepositoryRequest{RepositoryId: id})
	if err != nil || repository.Status.Access != corev1.GithubAccess_GITHUB_ACCESS_OK || repository.FullName != "O/r" ||
		repository.Visibility != "private" || repository.DefaultBranch != "main" || repository.HtmlUrl != "https://github.com/O/r" {
		t.Fatalf("repository = %v, %v", repository, err)
	}
	hidden, err := client.OpenRepository(ctx, &corev1.OpenRepositoryRequest{Path: linkedRepository(t, "git@github.com:o/hidden.git")})
	if err != nil {
		t.Fatal(err)
	}
	notVisible, err := client.GetGitHubRepository(ctx, &corev1.GetGitHubRepositoryRequest{RepositoryId: hidden.Repository.Id})
	if err != nil || notVisible.Status.Access != corev1.GithubAccess_GITHUB_ACCESS_NOT_VISIBLE || notVisible.FullName != "" {
		t.Fatalf("not visible = %v, %v", notVisible, err)
	}
	local, err := client.OpenRepository(ctx, &corev1.OpenRepositoryRequest{Path: linkedRepository(t, "https://gitlab.com/o/r.git")})
	if err != nil {
		t.Fatal(err)
	}
	noRemote, err := client.GetGitHubRepository(ctx, &corev1.GetGitHubRepositoryRequest{RepositoryId: local.Repository.Id})
	if err != nil || noRemote.Status.Access != corev1.GithubAccess_GITHUB_ACCESS_NO_REMOTE {
		t.Fatalf("no remote = %v, %v", noRemote, err)
	}
}

func TestADispatchRunsOnlyAfterItsSingleConfirmation(t *testing.T) {
	client, id, fake, ctx := dispatchRig(t)

	invalid, err := client.PrepareWorkflowDispatch(ctx, &corev1.PrepareWorkflowDispatchRequest{
		RepositoryId: id, WorkflowId: 7, Ref: "main", Inputs: map[string]string{"environment": "qa"},
	})
	if err != nil || invalid.DispatchId != "" || len(invalid.Problems) == 0 {
		t.Fatalf("invalid inputs = %v, %v", invalid, err)
	}

	prepared, err := client.PrepareWorkflowDispatch(ctx, &corev1.PrepareWorkflowDispatchRequest{
		RepositoryId: id, WorkflowId: 7, Ref: "main", Inputs: map[string]string{"environment": "staging"},
	})
	if err != nil || prepared.DispatchId == "" || prepared.WorkflowPath != ".github/workflows/deploy.yml" || prepared.ExpiresAt == nil {
		t.Fatalf("prepared = %v, %v", prepared, err)
	}
	fake.mu.Lock()
	sentBefore := len(fake.dispatches)
	fake.mu.Unlock()
	if sentBefore != 0 {
		t.Fatal("prepare must not dispatch")
	}

	confirmed, err := client.ConfirmWorkflowDispatch(ctx, &corev1.ConfirmWorkflowDispatchRequest{DispatchId: prepared.DispatchId})
	if err != nil || confirmed.Status.Access != corev1.GithubAccess_GITHUB_ACCESS_OK || confirmed.DispatchedAt == nil || confirmed.Rejection != "" {
		t.Fatalf("confirmed = %v, %v", confirmed, err)
	}
	fake.mu.Lock()
	sent := fake.dispatches
	fake.mu.Unlock()
	if len(sent) != 1 || sent[0]["ref"] != "main" || sent[0]["inputs"].(map[string]any)["environment"] != "staging" {
		t.Fatalf("sent = %v", sent)
	}

	if _, err := client.ConfirmWorkflowDispatch(ctx, &corev1.ConfirmWorkflowDispatchRequest{DispatchId: prepared.DispatchId}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("second confirm = %v, want FailedPrecondition", err)
	}
}

func TestGitHubRejectionsAndRunIDsAreReported(t *testing.T) {
	client, id, fake, ctx := dispatchRig(t)
	prepare := func() string {
		t.Helper()
		prepared, err := client.PrepareWorkflowDispatch(ctx, &corev1.PrepareWorkflowDispatchRequest{
			RepositoryId: id, WorkflowId: 7, Ref: "main", Inputs: map[string]string{"environment": "production"},
		})
		if err != nil || prepared.DispatchId == "" {
			t.Fatalf("prepare = %v, %v", prepared, err)
		}
		return prepared.DispatchId
	}

	fake.mu.Lock()
	fake.reject = "Workflow does not have 'workflow_dispatch' trigger"
	fake.mu.Unlock()
	rejected, err := client.ConfirmWorkflowDispatch(ctx, &corev1.ConfirmWorkflowDispatchRequest{DispatchId: prepare()})
	if err != nil || !strings.Contains(rejected.Rejection, "workflow_dispatch") || rejected.DispatchedAt != nil {
		t.Fatalf("rejected = %v, %v", rejected, err)
	}

	fake.mu.Lock()
	fake.reject, fake.runID = "", 4242
	fake.mu.Unlock()
	withRun, err := client.ConfirmWorkflowDispatch(ctx, &corev1.ConfirmWorkflowDispatchRequest{DispatchId: prepare()})
	if err != nil || withRun.RunId != 4242 {
		t.Fatalf("with run id = %v, %v", withRun, err)
	}

	// A closed repository cannot be dispatched with an older confirmation.
	pending := prepare()
	if _, err := client.CloseRepository(ctx, &corev1.CloseRepositoryRequest{RepositoryId: id}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.ConfirmWorkflowDispatch(ctx, &corev1.ConfirmWorkflowDispatchRequest{DispatchId: pending}); status.Code(err) != codes.NotFound {
		t.Fatalf("closed repository = %v", err)
	}
}

func TestDispatchNeedsASignIn(t *testing.T) {
	client, id, _, ctx := dispatchRig(t)
	if _, err := client.ClearGitHubCredential(ctx, &corev1.ClearGitHubCredentialRequest{}); err != nil {
		t.Fatal(err)
	}
	prepared, err := client.PrepareWorkflowDispatch(ctx, &corev1.PrepareWorkflowDispatchRequest{RepositoryId: id, WorkflowId: 7, Ref: "main"})
	if err != nil || prepared.Status.Access != corev1.GithubAccess_GITHUB_ACCESS_SIGNED_OUT || prepared.DispatchId != "" {
		t.Fatalf("signed out = %v, %v", prepared, err)
	}
	if _, err := client.PrepareWorkflowDispatch(ctx, &corev1.PrepareWorkflowDispatchRequest{RepositoryId: id, Ref: "main"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("missing workflow id = %v", err)
	}
}

func TestARepositoryWithoutALocalCloneIsReadAndRunByName(t *testing.T) {
	fake := &fakeDispatchGitHub{runID: 99}
	inner := fake.handler(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user/installations":
			_, _ = w.Write([]byte(`{"total_count":1,"installations":[{"id":5,"account":{"login":"o","type":"Organization"},"repository_selection":"selected","html_url":"https://github.com/organizations/o/settings/installations/5","permissions":{"actions":"read","contents":"read","deployments":"read","metadata":"read","pull_requests":"read"}}]}`))
		case "/user/installations/5/repositories":
			_, _ = w.Write([]byte(`{"total_count":1,"repositories":[{"full_name":"o/r","name":"r","owner":{"login":"o"},"private":true,"default_branch":"main","html_url":"https://github.com/o/r","permissions":{"push":true}}]}`))
		case "/repos/o/r/actions/workflows":
			_, _ = w.Write([]byte(`{"total_count":1,"workflows":[{"id":7,"name":"Deploy","path":".github/workflows/deploy.yml","state":"active"}]}`))
		case "/repos/o/locked/actions/workflows":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"Resource not accessible by integration"}`))
		default:
			inner(w, r)
		}
	}))
	defer server.Close()

	client, ctx := servedWith(t, Options{GitHubBaseURL: server.URL})

	listed, err := client.ListGitHubRepositories(ctx, &corev1.ListGitHubRepositoriesRequest{})
	if err != nil || listed.Status.Access != corev1.GithubAccess_GITHUB_ACCESS_SIGNED_OUT {
		t.Fatalf("signed out = %v, %v", listed, err)
	}
	if _, err := client.SetGitHubCredential(ctx, &corev1.SetGitHubCredentialRequest{Token: "ghu_test"}); err != nil {
		t.Fatal(err)
	}
	listed, err = client.ListGitHubRepositories(ctx, &corev1.ListGitHubRepositoriesRequest{})
	if err != nil || listed.Status.Access != corev1.GithubAccess_GITHUB_ACCESS_OK || len(listed.Repositories) != 1 ||
		listed.Repositories[0].FullName != "o/r" || !listed.Repositories[0].CanPush || len(listed.Installations) != 1 ||
		listed.Installations[0].RepositorySelection != "selected" {
		t.Fatalf("listed = %v, %v", listed, err)
	}

	workflows, err := client.ListGitHubWorkflows(ctx, &corev1.ListGitHubWorkflowsRequest{GithubRepository: "o/r"})
	if err != nil || workflows.Status.Access != corev1.GithubAccess_GITHUB_ACCESS_OK || len(workflows.Workflows) != 1 {
		t.Fatalf("workflows = %v, %v", workflows, err)
	}
	refs, err := client.ListGitHubRefs(ctx, &corev1.ListGitHubRefsRequest{GithubRepository: "o/r"})
	if err != nil || refs.DefaultBranch != "main" || len(refs.Branches) != 2 {
		t.Fatalf("refs = %v, %v", refs, err)
	}
	described, err := client.DescribeWorkflowDispatch(ctx, &corev1.DescribeWorkflowDispatchRequest{GithubRepository: "o/r", WorkflowPath: ".github/workflows/deploy.yml", Ref: "main"})
	if err != nil || !described.Dispatchable || len(described.Inputs) != 2 {
		t.Fatalf("described = %v, %v", described, err)
	}
	prepared, err := client.PrepareWorkflowDispatch(ctx, &corev1.PrepareWorkflowDispatchRequest{
		GithubRepository: "o/r", WorkflowId: 7, Ref: "main", Inputs: map[string]string{"environment": "staging"},
	})
	if err != nil || prepared.DispatchId == "" {
		t.Fatalf("prepared = %v, %v", prepared, err)
	}
	confirmed, err := client.ConfirmWorkflowDispatch(ctx, &corev1.ConfirmWorkflowDispatchRequest{DispatchId: prepared.DispatchId})
	if err != nil || confirmed.Status.Access != corev1.GithubAccess_GITHUB_ACCESS_OK || confirmed.RunId != 99 {
		t.Fatalf("confirmed = %v, %v", confirmed, err)
	}
	fake.mu.Lock()
	sent := fake.dispatches
	fake.mu.Unlock()
	if len(sent) != 1 || sent[0]["ref"] != "main" {
		t.Fatalf("dispatches = %v", sent)
	}
	// Still single use.
	if _, err := client.ConfirmWorkflowDispatch(ctx, &corev1.ConfirmWorkflowDispatchRequest{DispatchId: prepared.DispatchId}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("second confirm = %v", err)
	}

	// The owner's installation has not accepted Actions write yet.
	repository, err := client.GetGitHubRepository(ctx, &corev1.GetGitHubRepositoryRequest{GithubRepository: "o/r"})
	if err != nil || repository.Status.Access != corev1.GithubAccess_GITHUB_ACCESS_OK || repository.CanPush ||
		repository.Installation == nil || strings.Join(repository.Installation.MissingPermissions, ",") != "actions: write" {
		t.Fatalf("repository = %v, %v", repository, err)
	}
	locked, err := client.ListGitHubWorkflows(ctx, &corev1.ListGitHubWorkflowsRequest{GithubRepository: "o/locked"})
	if err != nil || locked.Status.Access != corev1.GithubAccess_GITHUB_ACCESS_PERMISSION_MISSING {
		t.Fatalf("locked = %v, %v", locked, err)
	}

	hidden, err := client.ListGitHubWorkflows(ctx, &corev1.ListGitHubWorkflowsRequest{GithubRepository: "o/hidden"})
	if err != nil || hidden.Status.Access != corev1.GithubAccess_GITHUB_ACCESS_NOT_VISIBLE {
		t.Fatalf("hidden = %v, %v", hidden, err)
	}
	for _, name := range []string{"o", "o/r/x", "../o/r", "o/..", "o/r?x"} {
		if _, err := client.ListWorkflowRuns(ctx, &corev1.ListWorkflowRunsRequest{GithubRepository: name}); status.Code(err) != codes.InvalidArgument {
			t.Errorf("%q: %v", name, err)
		}
	}
}
