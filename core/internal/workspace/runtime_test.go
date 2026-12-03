//go:build !windows

package workspace

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/github"
	"runnir/core/internal/store"
)

const runsPath = "/repos/o/r/actions/runs"

func waitRefresh(t *testing.T, r *Runtime) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.Refresh(ctx, true); err != nil {
		t.Fatal(err)
	}
}

func TestTheFirstPassStoresActivityAndMakesItLive(t *testing.T) {
	_, accounts := newFake(t)
	r := startRuntime(t, t.TempDir(), fixedResolver(accounts, "o", "r"), nil)
	waitRefresh(t, r)
	snap, err := r.Snapshot(context.Background(), 50)
	if err != nil || snap.Provenance != Live || len(snap.Runs) != 1 || len(snap.Workflows) != 1 ||
		snap.Access != corev1.GithubAccess_GITHUB_ACCESS_OK || snap.SyncedAt.IsZero() {
		t.Fatalf("snapshot = %+v, %v", snap, err)
	}
}

func TestConcurrentRefreshesShareOnePass(t *testing.T) {
	fake, accounts := newFake(t)
	gate := make(chan struct{})
	fake.set(func(f *fakeGitHub) { f.gate = gate })
	r := startRuntime(t, t.TempDir(), fixedResolver(accounts, "o", "r"), nil)
	// The opening pass is held at the gate; five windows ask meanwhile.
	deadline := time.Now().Add(5 * time.Second)
	for fake.count(runsPath) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); waitRefresh(t, r) }()
	}
	time.Sleep(50 * time.Millisecond)
	close(gate)
	wg.Wait()
	if n := fake.count(runsPath); n != 2 {
		t.Fatalf("runs requests = %d, want the opening pass and one merged pass", n)
	}
}

func TestANotModifiedPassKeepsChangedAt(t *testing.T) {
	_, accounts := newFake(t)
	r := startRuntime(t, t.TempDir(), fixedResolver(accounts, "o", "r"), nil)
	waitRefresh(t, r)
	first, _ := r.Snapshot(context.Background(), 50)
	time.Sleep(5 * time.Millisecond)
	waitRefresh(t, r)
	second, _ := r.Snapshot(context.Background(), 50)
	if !second.ChangedAt.Equal(first.ChangedAt) || !second.SyncedAt.After(first.SyncedAt) || len(second.Runs) != 1 {
		t.Fatalf("first %+v second %+v", first, second)
	}
}

func TestLosingAccessKeepsTheCache(t *testing.T) {
	fake, accounts := newFake(t)
	r := startRuntime(t, t.TempDir(), fixedResolver(accounts, "o", "r"), nil)
	waitRefresh(t, r)
	fake.set(func(f *fakeGitHub) { f.status = http.StatusUnauthorized })
	waitRefresh(t, r)
	snap, _ := r.Snapshot(context.Background(), 50)
	if snap.Access != corev1.GithubAccess_GITHUB_ACCESS_TOKEN_REJECTED || len(snap.Runs) != 1 || snap.Provenance != Live {
		t.Fatalf("snapshot = %+v", snap)
	}
	account, _ := accounts.Get("")
	if _, ok := account.Credential.Token(); ok {
		t.Fatal("rejected token kept")
	}
}

func TestCachedActivityIsServedBeforeAnyPass(t *testing.T) {
	dir := t.TempDir()
	fake, accounts := newFake(t)
	first := startRuntime(t, dir, fixedResolver(accounts, "o", "r"), nil)
	waitRefresh(t, first)
	first.Close()
	_ = first.Store().Close()

	gate := make(chan struct{})
	t.Cleanup(func() { close(gate) })
	fake.set(func(f *fakeGitHub) { f.gate = gate })
	second := startRuntime(t, dir, fixedResolver(accounts, "o", "r"), nil)
	snap, err := second.Snapshot(context.Background(), 50)
	if err != nil || snap.Provenance != Cached || len(snap.Runs) != 1 || !snap.Syncing && snap.CheckedAt.IsZero() {
		t.Fatalf("snapshot = %+v, %v", snap, err)
	}
}

func TestAnotherOriginNeverShowsTheOldRepository(t *testing.T) {
	fake, accounts := newFake(t)
	var mu sync.Mutex
	name := "r"
	resolve := func() (Target, corev1.GithubAccess) {
		mu.Lock()
		defer mu.Unlock()
		account, _ := accounts.Get("")
		return Target{Account: account, Owner: "o", Name: name}, corev1.GithubAccess_GITHUB_ACCESS_OK
	}
	r := startRuntime(t, t.TempDir(), resolve, nil)
	waitRefresh(t, r)
	mu.Lock()
	name = "other" // the fake answers 404 for it
	mu.Unlock()
	waitRefresh(t, r)
	snap, _ := r.Snapshot(context.Background(), 50)
	if snap.Provenance != NoData || len(snap.Runs) != 0 || snap.Access != corev1.GithubAccess_GITHUB_ACCESS_NOT_VISIBLE {
		t.Fatalf("snapshot = %+v", snap)
	}
	_ = fake
}

func TestNoRemoteMeansNoRequests(t *testing.T) {
	fake, _ := newFake(t)
	r := startRuntime(t, t.TempDir(), func() (Target, corev1.GithubAccess) {
		return Target{}, corev1.GithubAccess_GITHUB_ACCESS_NO_REMOTE
	}, nil)
	waitRefresh(t, r)
	snap, _ := r.Snapshot(context.Background(), 50)
	if snap.Access != corev1.GithubAccess_GITHUB_ACCESS_NO_REMOTE || fake.count(runsPath) != 0 {
		t.Fatalf("snapshot = %+v, requests %d", snap, fake.count(runsPath))
	}
}

func TestACredentialChangeStartsAPass(t *testing.T) {
	fake, accounts := newFake(t)
	accounts.Clear("") // signed out
	log := &eventLog{}
	r := startRuntime(t, t.TempDir(), fixedResolver(accounts, "o", "r"), log)
	waitRefresh(t, r)
	if snap, _ := r.Snapshot(context.Background(), 50); snap.Access != corev1.GithubAccess_GITHUB_ACCESS_SIGNED_OUT {
		t.Fatalf("signed out = %+v", snap)
	}
	_, _ = accounts.Set(github.Server{}, "ghu_test")
	before := log.count.Load()
	r.credentialChanged("")
	deadline := time.Now().Add(5 * time.Second)
	for fake.count(runsPath) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if fake.count(runsPath) != 1 || log.count.Load() <= before {
		t.Fatalf("requests %d, events %d -> %d", fake.count(runsPath), before, log.count.Load())
	}
}

func TestEveryPassAnnouncesItselfForItsRepository(t *testing.T) {
	_, accounts := newFake(t)
	log := &eventLog{}
	r := startRuntime(t, t.TempDir(), fixedResolver(accounts, "o", "r"), log)
	waitRefresh(t, r)
	// A pass announces its end just after it lets Refresh return.
	deadline := time.Now().Add(5 * time.Second)
	for log.count.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	log.mu.Lock()
	defer log.mu.Unlock()
	if len(log.events) < 2 {
		t.Fatalf("events = %v", log.events)
	}
	for _, e := range log.events {
		if e.Type != corev1.CoreEventType_CORE_EVENT_TYPE_ACTIVITY_CHANGED || e.RepositoryID != "repo_1" {
			t.Fatalf("event = %+v", e)
		}
	}
}

func TestClosingStopsTheLoop(t *testing.T) {
	_, accounts := newFake(t)
	r := startRuntime(t, t.TempDir(), fixedResolver(accounts, "o", "r"), nil)
	r.Close()
	if err := r.Refresh(context.Background(), true); err != ErrClosed {
		t.Fatalf("refresh after close = %v", err)
	}
}

func TestClearCacheEmptiesAndSyncsAgain(t *testing.T) {
	fake, accounts := newFake(t)
	r := startRuntime(t, t.TempDir(), fixedResolver(accounts, "o", "r"), nil)
	waitRefresh(t, r)
	if err := r.ClearCache(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitRefresh(t, r)
	snap, _ := r.Snapshot(context.Background(), 50)
	if len(snap.Runs) != 1 || fake.count(runsPath) < 2 {
		t.Fatalf("snapshot = %+v", snap)
	}
	_ = store.Source{}
}

func TestASavedStatusIsNotReportedBeforeAPass(t *testing.T) {
	dir := t.TempDir()
	saved, _ := store.Open(dir, store.Options{})
	_, _ = saved.ApplySync(context.Background(), store.Pass{Source: store.Source{Repository: "o/r"}, At: time.Now().Add(-time.Hour), OK: true,
		Access: int32(corev1.GithubAccess_GITHUB_ACCESS_OK),
		Runs:   &store.RunsUpdate{Runs: []github.Run{{ID: 7, Status: "completed", CreatedAt: time.Now().Add(-2 * time.Hour)}}, Complete: true}})
	// The last pass of an earlier session: the token was rejected then.
	_, _ = saved.ApplySync(context.Background(), store.Pass{Source: store.Source{Repository: "o/r"}, At: time.Now().Add(-time.Minute),
		Access: int32(corev1.GithubAccess_GITHUB_ACCESS_TOKEN_REJECTED)})
	_ = saved.Close()

	fake, accounts := newFake(t)
	gate := make(chan struct{})
	t.Cleanup(func() { close(gate) })
	fake.set(func(f *fakeGitHub) { f.gate = gate }) // no pass finishes during the check
	r := startRuntime(t, dir, fixedResolver(accounts, "o", "r"), nil)
	snap, err := r.Snapshot(context.Background(), 50)
	if err != nil || snap.Access != corev1.GithubAccess_GITHUB_ACCESS_UNSPECIFIED || !snap.RetryAfter.IsZero() ||
		len(snap.Runs) != 1 || snap.Provenance != Cached {
		t.Fatalf("snapshot = %+v, %v", snap, err)
	}
}

func TestAnUnfinishedRunBeyondTheNewestPageIsReadAgain(t *testing.T) {
	fake, accounts := newFake(t)
	// 52 runs: the two oldest, beyond the newest page of 50, are unfinished.
	var runs []string
	for i := 51; i >= 0; i-- {
		status, conclusion := "completed", `"success"`
		if i < 2 {
			status, conclusion = "queued", "null"
		}
		at := time.Date(2026, 10, 18, 10, i, 0, 0, time.UTC).Format(time.RFC3339)
		runs = append(runs, fmt.Sprintf(`{"id":%d,"workflow_id":3,"name":"CI","run_number":%d,"run_attempt":1,"status":%q,"conclusion":%s,"created_at":%q,"updated_at":%q}`,
			100+i, 100+i, status, conclusion, at, at))
	}
	fake.set(func(f *fakeGitHub) {
		f.runs = `{"workflow_runs":[` + strings.Join(runs, ",") + `]}`
		f.extra["/repos/o/r/actions/runs/100"] = `{"id":100,"workflow_id":3,"name":"CI","run_number":100,"run_attempt":1,"status":"completed","conclusion":"failure","created_at":"2026-10-18T10:00:00Z","updated_at":"2026-10-18T11:00:00Z"}`
		f.extra["/repos/o/r/actions/runs/101"] = `{"id":101,"workflow_id":3,"name":"CI","run_number":101,"run_attempt":1,"status":"in_progress","created_at":"2026-10-18T10:01:00Z","updated_at":"2026-10-18T11:00:00Z"}`
	})
	r := startRuntime(t, t.TempDir(), fixedResolver(accounts, "o", "r"), nil)
	waitRefresh(t, r)
	a, err := r.Saved(context.Background())
	if err != nil || len(a.Runs) != 52 {
		t.Fatalf("saved = %d runs, %v", len(a.Runs), err)
	}
	if oldest := a.Runs[51]; oldest.ID != 100 || oldest.Status != "completed" || oldest.Conclusion != "failure" {
		t.Fatalf("oldest = %+v", oldest)
	}
	if a.Runs[50].Status != "in_progress" || fake.count("/repos/o/r/actions/runs/100") != 1 || fake.count("/repos/o/r/actions/runs/101") != 1 {
		t.Fatalf("next = %+v, reads %d and %d", a.Runs[50], fake.count("/repos/o/r/actions/runs/100"), fake.count("/repos/o/r/actions/runs/101"))
	}
	waitRefresh(t, r)
	if fake.count("/repos/o/r/actions/runs/101") != 1 {
		t.Fatal("read again within Intervals.Unfinished")
	}
}

func TestARepositoryWithNothingAskedWhetherActionsIsOn(t *testing.T) {
	fake, accounts := newFake(t)
	fake.set(func(f *fakeGitHub) {
		f.runs = `{"workflow_runs":[]}`
		f.workflows = `{"total_count":0,"workflows":[]}`
		f.extra["/repos/o/r/actions/permissions"] = `{"enabled":false}`
	})
	r := startRuntime(t, t.TempDir(), fixedResolver(accounts, "o", "r"), nil)
	waitRefresh(t, r)
	snap, _ := r.Snapshot(context.Background(), 50)
	if snap.Actions != ActionsDisabled || len(snap.Workflows) != 0 {
		t.Fatalf("disabled: %+v", snap)
	}
	// Turned on, or not said (a token without admin rights): just no workflows.
	fake.set(func(f *fakeGitHub) { f.extra["/repos/o/r/actions/permissions"] = `{"enabled":true}` })
	r.mu.Lock()
	r.actionsProbedAt = time.Time{}
	r.mu.Unlock()
	fake.set(func(f *fakeGitHub) { f.etag = `"v2"` })
	waitRefresh(t, r)
	if snap, _ = r.Snapshot(context.Background(), 50); snap.Actions != ActionsFine {
		t.Fatalf("enabled: %+v", snap)
	}
}

// Actions turned on or off without a new run leaves both lists unchanged
// (304): the finding is still asked for again once the interval has run out.
func TestAnEmptyRepositoryWhoseListsDoNotChangeIsAskedAboutActionsAgain(t *testing.T) {
	fake, accounts := newFake(t)
	fake.set(func(f *fakeGitHub) {
		f.runs = `{"workflow_runs":[]}`
		f.workflows = `{"total_count":0,"workflows":[]}`
		f.workflowsTag = `"w1"`
		f.extra["/repos/o/r/actions/permissions"] = `{"enabled":false}`
	})
	r := startRuntime(t, t.TempDir(), fixedResolver(accounts, "o", "r"), nil)
	waitRefresh(t, r)
	if snap, _ := r.Snapshot(context.Background(), 50); snap.Actions != ActionsDisabled {
		t.Fatalf("disabled: %+v", snap)
	}
	// Still inside the interval: not asked again, and still disabled.
	waitRefresh(t, r)
	if snap, _ := r.Snapshot(context.Background(), 50); snap.Actions != ActionsDisabled || fake.count("/repos/o/r/actions/permissions") != 1 {
		t.Fatalf("inside the interval: %+v, asked %d times", snap, fake.count("/repos/o/r/actions/permissions"))
	}
	fake.set(func(f *fakeGitHub) { f.extra["/repos/o/r/actions/permissions"] = `{"enabled":true}` })
	r.mu.Lock()
	r.actionsProbedAt = time.Time{}
	r.mu.Unlock()
	waitRefresh(t, r)
	if snap, _ := r.Snapshot(context.Background(), 50); snap.Actions != ActionsFine {
		t.Fatalf("turned on, lists unchanged: %+v", snap)
	}
}

// A refusal of the workflow list ends when GitHub answers it again, also
// with 304 for the list the cache holds.
func TestARefusedWorkflowListIsOverWhenItIsUnchangedAgain(t *testing.T) {
	fake, accounts := newFake(t)
	fake.set(func(f *fakeGitHub) { f.workflowsTag = `"w1"` })
	r := startRuntime(t, t.TempDir(), fixedResolver(accounts, "o", "r"), nil)
	waitRefresh(t, r)
	fake.set(func(f *fakeGitHub) { f.workflowsStatus = http.StatusNotFound })
	waitRefresh(t, r)
	if snap, _ := r.Snapshot(context.Background(), 50); snap.Actions != ActionsListFailed {
		t.Fatalf("refused: %+v", snap)
	}
	fake.set(func(f *fakeGitHub) { f.workflowsStatus = 0 })
	waitRefresh(t, r)
	if snap, _ := r.Snapshot(context.Background(), 50); snap.Actions != ActionsFine || len(snap.Workflows) != 1 {
		t.Fatalf("answering again: %+v", snap)
	}
}

func TestAWorkflowListThatIsRefusedDoesNotFailThePass(t *testing.T) {
	fake, accounts := newFake(t)
	fake.set(func(f *fakeGitHub) { f.workflowsStatus = http.StatusNotFound })
	r := startRuntime(t, t.TempDir(), fixedResolver(accounts, "o", "r"), nil)
	waitRefresh(t, r)
	snap, _ := r.Snapshot(context.Background(), 50)
	if snap.Actions != ActionsListFailed || snap.Access != corev1.GithubAccess_GITHUB_ACCESS_OK || len(snap.Runs) != 1 {
		t.Fatalf("list refused: %+v", snap)
	}
}

func TestARepositoryWithWorkflowsOrRunsIsNotAskedAboutActions(t *testing.T) {
	fake, accounts := newFake(t)
	r := startRuntime(t, t.TempDir(), fixedResolver(accounts, "o", "r"), nil)
	waitRefresh(t, r)
	if snap, _ := r.Snapshot(context.Background(), 50); snap.Actions != ActionsFine {
		t.Fatalf("fine: %+v", snap)
	}
	if n := fake.count("/repos/o/r/actions/permissions"); n != 0 {
		t.Fatalf("permissions asked %d times", n)
	}
}
