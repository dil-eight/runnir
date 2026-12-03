package workspace

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/github"
)

// A request is sent with token A, token B is saved, then GitHub answers 401
// for A. B and the signed-in account stay; a 401 for the token that is still
// set forgets it.
func TestALateRejectionDoesNotForgetTheTokenThatReplacedIt(t *testing.T) {
	inFlight, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer ghu_a" {
			close(inFlight)
			<-release
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)
	accounts := github.NewAccounts(server.URL, "test")
	account, _ := accounts.Get("")
	if err := account.Credential.Set("ghu_a"); err != nil {
		t.Fatal(err)
	}

	result := make(chan error, 1)
	go func() {
		_, err := account.Client.Runs(context.Background(), "o", "r", "", 0)
		result <- err
	}()
	<-inFlight
	if err := account.Credential.Set("ghu_b"); err != nil {
		t.Fatal(err)
	}
	close(release)
	err := <-result

	access, _, cancelled := Access(account, err)
	if cancelled != nil {
		t.Fatal(cancelled)
	}
	if token, ok := account.Credential.Token(); !ok || token != "ghu_b" {
		t.Fatalf("the new token was forgotten after a late 401 for the old one (token set: %v)", ok)
	}
	if access == corev1.GithubAccess_GITHUB_ACCESS_TOKEN_REJECTED || access == corev1.GithubAccess_GITHUB_ACCESS_OK {
		t.Fatalf("a late 401 for a replaced token reads as %v", access)
	}

	// A 401 for the token that is still set ends it.
	_, err = account.Client.Runs(context.Background(), "o", "r", "", 0)
	access, _, _ = Access(account, err)
	if _, ok := account.Credential.Token(); ok || access != corev1.GithubAccess_GITHUB_ACCESS_TOKEN_REJECTED {
		t.Fatalf("a 401 for the current token: access %v, token still set %v", access, ok)
	}
}
