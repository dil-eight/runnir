package github

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// The link, the checklist and the token check are built from one list: a
// right added to the list shows in all three, and none holds one of its own.
func TestLinkChecklistAndCheckComeFromOneList(t *testing.T) {
	link, err := url.Parse(FineGrainedTokenURL(DotCom("").WebURL()))
	if err != nil {
		t.Fatal(err)
	}
	if link.Host != "github.com" || link.Path != "/settings/personal-access-tokens/new" || link.Query().Get("name") != "Runnir" || link.Query().Get("description") == "" {
		t.Fatalf("link = %s", link)
	}
	setup := TokenSetup{Kind: TokenFineGrained, Requirements: Requirements(TokenFineGrained)}
	for _, r := range setup.Requirements {
		if got := link.Query().Get(r.Key); got != string(r.Access) {
			t.Errorf("link has %s=%q, want %q", r.Key, got, r.Access)
		}
	}
	params := 0
	for key := range link.Query() {
		if key != "name" && key != "description" {
			params++
		}
	}
	if params != len(setup.Requirements) {
		t.Errorf("link has %d permissions, checklist %d", params, len(setup.Requirements))
	}

	// The check answers with a row for every requirement, with its text.
	client := tokenServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/user":
			_, _ = w.Write([]byte(`{"login":"octocat"}`))
		case r.URL.Path == "/user/repos":
			_, _ = w.Write([]byte(`[{"full_name":"o/r"}]`))
		default:
			_, _ = w.Write([]byte(`[]`))
		}
	})
	check, err := client.CheckToken(context.Background(), "github_pat_all")
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]TokenCheckItem{}
	for _, item := range check.Checks {
		if item.Key != "" {
			rows[item.Key] = item
		}
	}
	if len(rows) != len(setup.Requirements) {
		t.Fatalf("check rows = %v", rows)
	}
	for _, r := range setup.Requirements {
		row, ok := rows[r.Key]
		if !ok || row.Name != r.Title || row.Access != r.Access || row.Why != r.Why || row.Breaks != r.Breaks {
			t.Errorf("row %s = %+v, want %+v", r.Key, row, r)
		}
	}

	// A classic token is checked against the classic list the same way.
	classic := tokenServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-OAuth-Scopes", "gist")
		_, _ = w.Write([]byte(`{"login":"octocat"}`))
	})
	check, _ = classic.CheckToken(context.Background(), "ghp_none")
	var keys []string
	for _, item := range check.Checks {
		if item.Key != "" {
			keys = append(keys, item.Key)
			if item.State != CheckMissing || item.Breaks == "" {
				t.Errorf("classic row = %+v", item)
			}
		}
	}
	var want []string
	for _, r := range ClassicRequirements {
		want = append(want, r.Key)
	}
	if strings.Join(keys, ",") != strings.Join(want, ",") {
		t.Errorf("classic rows = %v, want %v", keys, want)
	}
	if classicLink := ClassicTokenURL(DotCom("").WebURL()); !strings.Contains(classicLink, "scopes="+strings.Join(want, "%2C")) || !strings.HasSuffix(classicLink, "&description=Runnir") {
		t.Errorf("classic link = %s", classicLink)
	}
}

func TestEveryRequirementIsComplete(t *testing.T) {
	for _, r := range append(append([]Requirement{}, FineGrainedRequirements...), ClassicRequirements...) {
		if r.Key == "" || r.Title == "" || r.Why == "" || r.Breaks == "" {
			t.Errorf("incomplete: %+v", r)
		}
	}
	for _, r := range FineGrainedRequirements {
		if r.probe == "" || (r.Access != AccessRead && r.Access != AccessWrite) {
			t.Errorf("fine-grained %s: %+v", r.Key, r)
		}
	}
}

func TestTokenTemplatesStartAtServer321(t *testing.T) {
	for version, want := range map[string]bool{
		"3.20.9": false, "3.19.0": false, "3.21.0": true, "3.21.4": true, "3.22.0": true, "4.0.0": true,
		"": false, "enterprise": false, "3": false,
	} {
		if got := SupportsTokenTemplates(version); got != want {
			t.Errorf("%q = %v", version, got)
		}
	}
}

func TestTokenSetupPicksTheFormByServerVersion(t *testing.T) {
	version := `{"installed_version":"3.21.1"}`
	status := http.StatusOK
	server := Server{ID: "0a0a0a0a-0a0a-0a0a-0a0a-0a0a0a0a0a0a", WebHost: "ghe.example.com"}
	client := tokenServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/meta" {
			t.Errorf("unexpected %s", r.URL)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(version))
	})
	ctx := context.Background()

	setup := client.TokenSetupFor(ctx, server, "")
	if setup.Kind != TokenFineGrained || !strings.HasPrefix(setup.URL, "https://ghe.example.com/settings/personal-access-tokens/new?") || setup.Reason != SetupNone {
		t.Fatalf("3.21 = %+v", setup)
	}
	// The web URL the user wrote keeps its port, when it is for this server.
	setup = client.TokenSetupFor(ctx, server, "https://GHE.example.com:8443/")
	if !strings.HasPrefix(setup.URL, "https://ghe.example.com:8443/settings/personal-access-tokens/new?") {
		t.Fatalf("with a port = %s", setup.URL)
	}
	for _, other := range []string{"https://evil.example.com:8443", "https://ghe.example.com/path", "https://user@ghe.example.com", "http://ghe.example.com", "ftp://ghe.example.com", "::"} {
		if got := client.TokenSetupFor(ctx, server, other).URL; !strings.HasPrefix(got, "https://ghe.example.com/settings/") {
			t.Errorf("web URL %q gave %s", other, got)
		}
	}
	version = `{"installed_version":"3.19.2"}`
	setup = client.TokenSetupFor(ctx, server, "https://ghe.example.com:8443")
	if !strings.HasPrefix(setup.URL, "https://ghe.example.com:8443/settings/tokens/new?scopes=repo") {
		t.Fatalf("classic with a port = %s", setup.URL)
	}
	setup = client.TokenSetupFor(ctx, server, "")
	if setup.Kind != TokenClassic || !strings.HasPrefix(setup.URL, "https://ghe.example.com/settings/tokens/new?scopes=repo") || setup.Reason != SetupServerTooOld || len(setup.Requirements) == 0 {
		t.Fatalf("3.19 = %+v", setup)
	}
	status, version = http.StatusUnauthorized, `{}`
	setup = client.TokenSetupFor(ctx, server, "")
	if setup.Kind != TokenClassic || setup.Reason != SetupVersionUnknown {
		t.Fatalf("unknown = %+v", setup)
	}
	// github.com never asks for a version.
	if setup := client.TokenSetupFor(ctx, DotCom(""), ""); setup.Kind != TokenFineGrained || !strings.HasPrefix(setup.URL, "https://github.com/") {
		t.Fatalf("github.com = %+v", setup)
	}
}
