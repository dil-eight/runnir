package server

import (
	"testing"
	"time"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/github"
	"runnir/core/internal/workspace"
)

func TestActionsStateTellsTheEmptyCasesApart(t *testing.T) {
	ok := corev1.GithubAccess_GITHUB_ACCESS_OK
	synced := time.Now()
	workflow := []github.Workflow{{ID: 1}}
	for name, c := range map[string]struct {
		snap  workspace.Snapshot
		local int
		want  corev1.ActionsState
	}{
		"no workflows, no runs":      {workspace.Snapshot{Access: ok, SyncedAt: synced}, 0, corev1.ActionsState_ACTIONS_STATE_NO_WORKFLOWS},
		"a local workflow, no runs":  {workspace.Snapshot{Access: ok, SyncedAt: synced}, 1, corev1.ActionsState_ACTIONS_STATE_NO_RUNS},
		"a remote workflow, no runs": {workspace.Snapshot{Access: ok, SyncedAt: synced, Workflows: workflow}, 0, corev1.ActionsState_ACTIONS_STATE_NO_RUNS},
		"runs":                       {workspace.Snapshot{Access: ok, SyncedAt: synced, CachedRuns: 3}, 0, corev1.ActionsState_ACTIONS_STATE_HAS_RUNS},
		"actions off":                {workspace.Snapshot{Access: ok, SyncedAt: synced, Actions: workspace.ActionsDisabled}, 0, corev1.ActionsState_ACTIONS_STATE_DISABLED},
		"list refused, cached":       {workspace.Snapshot{Access: ok, SyncedAt: synced, Workflows: workflow, Actions: workspace.ActionsListFailed}, 0, corev1.ActionsState_ACTIONS_STATE_NO_RUNS},
		"list refused":               {workspace.Snapshot{Access: ok, SyncedAt: synced, Actions: workspace.ActionsListFailed}, 1, corev1.ActionsState_ACTIONS_STATE_LIST_FAILED},
		"old runs outlive the error": {workspace.Snapshot{Access: ok, SyncedAt: synced, CachedRuns: 2, Actions: workspace.ActionsDisabled}, 0, corev1.ActionsState_ACTIONS_STATE_HAS_RUNS},
		// Access and network problems keep their banners: no state is claimed.
		"no access":    {workspace.Snapshot{Access: corev1.GithubAccess_GITHUB_ACCESS_NOT_VISIBLE, SyncedAt: synced}, 0, corev1.ActionsState_ACTIONS_STATE_UNSPECIFIED},
		"no network":   {workspace.Snapshot{Access: corev1.GithubAccess_GITHUB_ACCESS_UNAVAILABLE, SyncedAt: synced}, 0, corev1.ActionsState_ACTIONS_STATE_UNSPECIFIED},
		"not yet read": {workspace.Snapshot{Access: ok}, 0, corev1.ActionsState_ACTIONS_STATE_UNSPECIFIED},
	} {
		if got := actionsState(c.snap, c.local); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
