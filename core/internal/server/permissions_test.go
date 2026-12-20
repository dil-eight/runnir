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
