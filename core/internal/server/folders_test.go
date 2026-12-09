//go:build !windows

package server

import (
	"testing"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/workspace"
)

func TestFolderWorkspaceIdFollowsTheIndex(t *testing.T) {
	data := t.TempDir()
	tree := linkedRepository(t, "https://github.com/o/r.git")
	client, ctx := servedWith(t, Options{DataDir: data})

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
	tree := linkedRepository(t, "https://github.com/o/r.git")
	client, ctx := servedWith(t, Options{DataDir: data})
	const id = "0b6f1f0e-6f0a-4a57-9a39-0d2f6f3c1a11"
	if _, err := client.OpenRepository(ctx, &corev1.OpenRepositoryRequest{Path: tree, WorkspaceId: id}); err != nil {
		t.Fatal(err)
	}
	if found, ok, _ := workspace.OpenIndex(data).Lookup(tree); !ok || found != id {
		t.Fatalf("the index has %q", found)
	}
}

func TestFolderWorkspaceIdRefusesARelativePath(t *testing.T) {
	client, ctx := servedWith(t, Options{DataDir: t.TempDir()})
	if _, err := client.GetFolderWorkspaceId(ctx, &corev1.GetFolderWorkspaceIdRequest{Path: "relative"}); err == nil {
		t.Fatal("a relative path was answered")
	}
}
