//go:build !windows

package server

import (
	"context"
	"testing"
)

func TestStandaloneOpensARepositoryWithItsDatabase(t *testing.T) {
	data := t.TempDir()
	tree := linkedRepository(t, "https://github.com/o/r.git")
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
