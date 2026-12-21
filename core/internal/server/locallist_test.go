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

func TestListLocalRunsAnswersForAnOpenRepository(t *testing.T) {
	path := socketPath(t)
	stop := startWith(t, path, Options{DataDir: t.TempDir()})
	t.Cleanup(func() { _ = stop() })
	client := connect(t, path)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	opened, err := client.OpenRepository(ctx, &corev1.OpenRepositoryRequest{Path: t.TempDir(), WorkspaceId: "5ce88ff0-5c16-43b3-8f20-8e33e852b019"})
	if err != nil {
		t.Fatal(err)
	}
	listed, err := client.ListLocalRuns(ctx, &corev1.ListLocalRunsRequest{RepositoryId: opened.Repository.Id})
	if err != nil || len(listed.Runs) != 0 {
		t.Fatalf("listed = %v, %v", listed, err)
	}
	if _, err := client.ListLocalRuns(ctx, &corev1.ListLocalRunsRequest{RepositoryId: "nope"}); err == nil {
		t.Fatal("an unknown repository is refused")
	}
}
