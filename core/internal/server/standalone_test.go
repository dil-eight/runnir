//go:build !windows

package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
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

// The CLI has no consent question and no switch, so a standalone Core
// leaves the analytics ledger alone and sends nothing.
func TestStandaloneCountsAndSendsNoAnalytics(t *testing.T) {
	var requests atomic.Int32
	posthog := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	defer posthog.Close()
	data := t.TempDir()
	core, err := NewStandalone(Options{DataDir: data, PostHogHost: posthog.URL, PostHogProjectToken: "phc_test",
		AnalyticsFirstSend: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	core.Close()
	if n := requests.Load(); n != 0 {
		t.Fatalf("%d analytics requests from a standalone Core", n)
	}
	entries, err := os.ReadDir(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		t.Errorf("a standalone Core without a repository wrote %s", filepath.Join(data, entry.Name()))
	}
}
