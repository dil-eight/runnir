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
		case path == "/repos/o/r/actions/runs/812/jobs":
			// 812 holds release; its build finished.
			_, _ = w.Write([]byte(`{"total_count":2,"jobs":[
{"id":11,"run_id":812,"run_attempt":1,"name":"build","status":"completed","conclusion":"success","started_at":"2026-01-01T00:00:00Z"},
{"id":15,"run_id":812,"run_attempt":1,"name":"release","status":"in_progress","started_at":"2026-01-01T00:00:00Z"}]}`))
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

func TestAnApprovalIsTheWaitOfAJobWhoseOtherEntryWaitsForARunner(t *testing.T) {
	found := []*corev1.JobWait{
		{JobId: "deploy", Kind: corev1.WaitKind_WAIT_KIND_SELF_HOSTED},
		{JobId: "gpu", Kind: corev1.WaitKind_WAIT_KIND_SELF_HOSTED},
	}
	approvals := []*corev1.JobWait{{JobId: "deploy", Kind: corev1.WaitKind_WAIT_KIND_APPROVAL}}
	got := mergeWaits(found, approvals)
	if len(got) != 2 || got[0].JobId != "gpu" || got[1].JobId != "deploy" || got[1].Kind != corev1.WaitKind_WAIT_KIND_APPROVAL {
		t.Fatalf("waits = %v", got)
	}
}
