package github

import (
	"context"
	"errors"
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
