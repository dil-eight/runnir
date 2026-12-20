//go:build !windows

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

func TestANewCredentialReadsDeploymentsAgain(t *testing.T) {
	github := &deploymentsGitHub{environments: []string{"production"},
		deployments: map[string]string{"production#1": `[` + deployment(12, "bbbbbbb222", "main") + `]`}}
	client, id, ctx := linkedRig(t, github, "")
	count := func() int {
		github.mu.Lock()
		defer github.mu.Unlock()
		return github.requests
	}
	if _, err := client.ListDeployments(ctx, &corev1.ListDeploymentsRequest{RepositoryId: id}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.ListEnvironmentDeployments(ctx, &corev1.ListEnvironmentDeploymentsRequest{RepositoryId: id, Environment: "production"}); err != nil {
		t.Fatal(err)
	}
	before := count()
	if _, err := client.SetGitHubCredential(ctx, &corev1.SetGitHubCredentialRequest{Token: "ghu_other"}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.ListDeployments(ctx, &corev1.ListDeploymentsRequest{RepositoryId: id}); err != nil {
		t.Fatal(err)
	}
	afterList := count()
	if _, err := client.ListEnvironmentDeployments(ctx, &corev1.ListEnvironmentDeploymentsRequest{RepositoryId: id, Environment: "production"}); err != nil {
		t.Fatal(err)
	}
	if afterList == before || count() == afterList {
		t.Fatalf("requests %d, then %d after the list, %d after the history: a new credential must not reuse answers", before, afterList, count())
	}
}
