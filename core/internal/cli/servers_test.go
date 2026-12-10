package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnEnterpriseServerComesFromTheAppOrTheHost(t *testing.T) {
	data := t.TempDir()
	if err := os.WriteFile(filepath.Join(data, "github-servers.json"), []byte(`{"version":1,"servers":[{"id":"8E1C2A57-1111-4D7E-9C3B-2A1F0E9D8C7B","name":"Work",
"webURL":"https://ghe.example.com","apiURL":"https://ghe.example.com/api/v3","login":"me"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	known, ok := enterpriseServer(data, "ghe.example.com")
	if !ok || known.GetId() != "8e1c2a57-1111-4d7e-9c3b-2a1f0e9d8c7b" || known.GetApiUrl() != "https://ghe.example.com/api/v3" || known.GetWebHost() != "ghe.example.com" {
		t.Fatal(known)
	}
	other, ok := enterpriseServer(data, "git.other.org")
	if ok || other.GetApiUrl() != "https://git.other.org/api/v3" || other.GetWebHost() != "git.other.org" || len(other.GetId()) != 36 {
		t.Fatal(other)
	}
	if again, _ := enterpriseServer(data, "git.other.org"); again.GetId() != other.GetId() {
		t.Fatal("the id of a host changed")
	}
}

func origin(t *testing.T, url string) string {
	t.Helper()
	tree := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tree, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tree, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	config := "[remote \"origin\"]\n\turl = " + url + "\n"
	if err := os.WriteFile(filepath.Join(tree, ".git", "config"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	return tree
}

func TestTheOriginHostIsRead(t *testing.T) {
	if got := originHost(origin(t, "git@ghe.example.com:team/repo.git")); got != "ghe.example.com" {
		t.Fatal(got)
	}
	if got := originHost(t.TempDir()); got != "" {
		t.Fatal(got)
	}
}

func TestTheAppsSignInIsTheLastSource(t *testing.T) {
	asked := []string{}
	signIn := func(_ context.Context, id string) (string, string) {
		asked = append(asked, id)
		return "ghu_0123456789abcdefghijklmnopqrstuvwxyzAB", ""
	}
	connection, err := Connect(context.Background(), Settings{DataDir: t.TempDir(), Folder: t.TempDir(),
		Env: func(string) string { return "" }, Gh: noGh, SignIn: signIn})
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if connection.TokenSource != "the Runnir app's sign-in" || connection.NoToken != "" || len(asked) != 1 || asked[0] != "" {
		t.Fatalf("%+v asked %v", connection, asked)
	}
}

func TestAnExpiredSignInSaysToOpenRunnir(t *testing.T) {
	signIn := func(context.Context, string) (string, string) {
		return "", "Runnir's sign-in has expired: open Runnir to renew it, or set GH_TOKEN."
	}
	connection, err := Connect(context.Background(), Settings{DataDir: t.TempDir(), Folder: t.TempDir(),
		Env: func(string) string { return "" }, Gh: noGh, SignIn: signIn})
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if connection.TokenSource != "" || !strings.Contains(connection.NoToken, "open Runnir to renew it") {
		t.Fatalf("%+v", connection)
	}
}

func TestAnEnterpriseOriginGetsItsServersToken(t *testing.T) {
	data := t.TempDir()
	if err := os.WriteFile(filepath.Join(data, "github-servers.json"), []byte(`{"servers":[{"id":"8e1c2a57-1111-4d7e-9c3b-2a1f0e9d8c7b",
"webURL":"https://ghe.example.com","apiURL":"https://ghe.example.com/api/v3"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	tree := origin(t, "https://ghe.example.com/team/repo.git")
	var asked []string
	signIn := func(_ context.Context, id string) (string, string) {
		asked = append(asked, id)
		if id == "8e1c2a57-1111-4d7e-9c3b-2a1f0e9d8c7b" {
			return "ghu_0123456789abcdefghijklmnopqrstuvwxyzAB", ""
		}
		return "", ""
	}
	connection, err := Connect(context.Background(), Settings{DataDir: data, Folder: tree,
		Env: func(string) string { return "" }, Gh: noGh, SignIn: signIn})
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if connection.Enterprise != "ghe.example.com" || connection.EnterpriseSource != "the Runnir app's sign-in" || connection.NoToken != "" {
		t.Fatalf("%+v asked %v", connection, asked)
	}

	// A host nobody named as GitHub gets no token, and the refusal says how
	// to name it.
	other := origin(t, "https://git.other.org/team/repo.git")
	connection, err = Connect(context.Background(), Settings{DataDir: data, Folder: other,
		Env: func(n string) string { return map[string]string{"GH_ENTERPRISE_TOKEN": "x"}[n] }, Gh: noGh, SignIn: signIn})
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if connection.EnterpriseSource != "" || !strings.Contains(connection.NoToken, "gh auth login --hostname git.other.org") {
		t.Fatalf("%+v", connection)
	}
}
