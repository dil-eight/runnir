package github

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const degradedSummary = `{"components":[{"name":"Git Operations","status":"operational"},{"name":"Actions","status":"degraded_performance"}],
"incidents":[{"name":"Slow Pages","shortlink":"https://stspg.io/pages","components":[{"name":"Pages"}]},
{"name":"Delayed Actions jobs","shortlink":"https://stspg.io/actions","components":[{"name":"Actions"}]}]}`

func TestTheStatusPageIsReadAtMostEveryFiveMinutes(t *testing.T) {
	var reads atomic.Int64
	body := degradedSummary
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		if r.Header.Get("Authorization") != "" || r.Header.Get("User-Agent") != "Runnir" {
			t.Errorf("the request carries %q, %q", r.Header.Get("Authorization"), r.Header.Get("User-Agent"))
		}
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	page := &StatusPage{URL: server.URL, Now: func() time.Time { return now }}

	got, err := page.Actions(context.Background())
	if err != nil || got.Operational || got.Title != "Delayed Actions jobs" || got.URL != "https://stspg.io/actions" {
		t.Fatalf("degraded = %+v, %v", got, err)
	}
	now = now.Add(4 * time.Minute)
	if again, _ := page.Actions(context.Background()); again != got || reads.Load() != 1 {
		t.Fatalf("within five minutes = %+v, %d reads", again, reads.Load())
	}
	body = `{"components":[{"name":"Actions","status":"operational"}],"incidents":[]}`
	now = now.Add(2 * time.Minute)
	if got, err := page.Actions(context.Background()); err != nil || !got.Operational || got.Title != "" || reads.Load() != 2 {
		t.Fatalf("operational = %+v, %v, %d reads", got, err, reads.Load())
	}
}

func TestAStatusPageWithoutActionsIsAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"components":[{"name":"Pages","status":"major_outage"}]}`))
	}))
	defer server.Close()
	if _, err := (&StatusPage{URL: server.URL}).Actions(context.Background()); err == nil {
		t.Fatal("a summary without Actions says nothing of Actions")
	}
}
