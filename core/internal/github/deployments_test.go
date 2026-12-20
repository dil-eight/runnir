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
