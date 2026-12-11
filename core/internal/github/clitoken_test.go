package github

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCLITokenOrder(t *testing.T) {
	gh := func(context.Context, ...string) (string, error) { return "from-gh\n", nil }
	noGh := func(context.Context, ...string) (string, error) { return "", errors.New("gh: not found") }
	env := func(values map[string]string) func(string) string {
		return func(name string) string { return values[name] }
	}
	cases := []struct {
		name          string
		env           map[string]string
		gh            func(context.Context, ...string) (string, error)
		token, source string
	}{
		{"GH_TOKEN wins", map[string]string{"GH_TOKEN": "a", "GITHUB_TOKEN": "b"}, gh, "a", "GH_TOKEN"},
		{"GITHUB_TOKEN next", map[string]string{"GITHUB_TOKEN": "b"}, gh, "b", "GITHUB_TOKEN"},
		{"gh last, trimmed", nil, gh, "from-gh", "gh"},
		{"blank is not a token", map[string]string{"GH_TOKEN": "  "}, noGh, "", ""},
		{"none", nil, noGh, "", ""},
	}
	for _, c := range cases {
		token, source := CLIToken(context.Background(), env(c.env), c.gh)
		if token != c.token || source != c.source {
			t.Errorf("%s: got %q from %q, want %q from %q", c.name, token, source, c.token, c.source)
		}
	}
}

func TestCLITokenAsksGhForDotcom(t *testing.T) {
	var asked []string
	gh := func(_ context.Context, args ...string) (string, error) { asked = args; return "t", nil }
	CLIToken(context.Background(), func(string) string { return "" }, gh)
	want := []string{"auth", "token", "--hostname", "github.com"}
	if len(asked) != len(want) {
		t.Fatalf("gh asked with %v", asked)
	}
	for i := range want {
		if asked[i] != want[i] {
			t.Fatalf("gh asked with %v", asked)
		}
	}
}

func TestEnterpriseTokensInOrder(t *testing.T) {
	env := map[string]string{"GITHUB_ENTERPRISE_TOKEN": "b"}
	var asked []string
	gh := func(_ context.Context, args ...string) (string, error) { asked = args; return "c\n", nil }
	get := func(n string) string { return env[n] }
	if token, source := EnterpriseToken(context.Background(), get, gh, "ghe.example.com", true); token != "b" || source != "GITHUB_ENTERPRISE_TOKEN" {
		t.Fatal(token, source)
	}
	env = map[string]string{}
	if token, source := EnterpriseToken(context.Background(), get, gh, "ghe.example.com", true); token != "c" || source != "gh" ||
		strings.Join(asked, " ") != "auth token --hostname ghe.example.com" {
		t.Fatal(token, source, asked)
	}
}

// As gh, an Enterprise token from the environment goes only to a host
// known as GitHub: the app's server, GH_HOST, or one gh is signed in to.
func TestEnterpriseTokensGoOnlyToAKnownHost(t *testing.T) {
	env := map[string]string{"GH_ENTERPRISE_TOKEN": "a"}
	get := func(n string) string { return env[n] }
	noGh := func(context.Context, ...string) (string, error) { return "", errors.New("not signed in") }
	if token, _ := EnterpriseToken(context.Background(), get, noGh, "gitlab.com", false); token != "" {
		t.Fatal("a token went to a host nobody named")
	}
	env["GH_HOST"] = "GitLab.com"
	if token, source := EnterpriseToken(context.Background(), get, noGh, "gitlab.com", false); token != "a" || source != "GH_ENTERPRISE_TOKEN" {
		t.Fatal(token, source)
	}
	delete(env, "GH_HOST")
	gh := func(context.Context, ...string) (string, error) { return "g", nil }
	if token, source := EnterpriseToken(context.Background(), get, gh, "ghe.other.org", false); token != "a" || source != "GH_ENTERPRISE_TOKEN" {
		t.Fatal(token, source)
	}
}

// gh returns GH_ENTERPRISE_TOKEN for any host, so it runs without the
// token variables and answers only its stored sign-ins.
func TestGhRunsWithoutTokenVariables(t *testing.T) {
	got := withoutTokens([]string{"PATH=/bin", "GH_TOKEN=a", "GITHUB_TOKEN=b", "GH_ENTERPRISE_TOKEN=c", "GITHUB_ENTERPRISE_TOKEN=d", "GH_HOST=h", "gh_enterprise_token=e"})
	if strings.Join(got, " ") != "PATH=/bin GH_HOST=h" {
		t.Fatal(got)
	}
}
