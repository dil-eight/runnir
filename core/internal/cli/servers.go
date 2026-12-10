package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/github"
	"runnir/core/internal/headless"
	"runnir/core/internal/keychain"
	"runnir/core/internal/scanner"
)

// appSignIn names the app's sign-in as a token's source.
const appSignIn = "the Runnir app's sign-in"

// enterpriseServer is the server of a web host: the app's entry in
// github-servers.json when the app added it (known), so the app's sign-in
// for it is found; otherwise one made from the host, with an id the host
// always gives.
func enterpriseServer(dataDir, host string) (server *corev1.GithubServer, known bool) {
	host = strings.ToLower(host)
	var file struct {
		Servers []struct {
			ID     string `json:"id"`
			WebURL string `json:"webURL"`
			APIURL string `json:"apiURL"`
		} `json:"servers"`
	}
	if data, err := os.ReadFile(filepath.Join(dataDir, "github-servers.json")); err == nil && len(data) <= 64<<10 {
		_ = json.Unmarshal(data, &file)
	}
	for _, s := range file.Servers {
		if web, err := url.Parse(s.WebURL); err == nil && strings.EqualFold(web.Hostname(), host) && s.ID != "" && s.APIURL != "" {
			return &corev1.GithubServer{Id: strings.ToLower(s.ID), ApiUrl: s.APIURL, WebHost: host}, true
		}
	}
	sum := sha256.Sum256([]byte("runnir-cli:" + host))
	id := fmt.Sprintf("%x-%x-%x-%x-%x", sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
	return &corev1.GithubServer{Id: id, ApiUrl: "https://" + host + "/api/v3", WebHost: host}, false
}

// originHost is the host of the working tree's origin, as the Core reads
// it; "" when there is none.
func originHost(folder string) string {
	tree, err := headless.WorkingTree(folder)
	if err != nil {
		return ""
	}
	host, _ := scanner.Origin(tree)
	return host
}

// signInFor is the app's sign-in for a server id ("" is github.com), and
// why there is none to take; the Keychain helper is asked once for its
// prefix.
func signInFor(settings Settings) func(ctx context.Context, serverID string) (string, string) {
	if settings.SignIn != nil {
		return settings.SignIn
	}
	var client *keychain.Client
	prefix, asked := "", false
	return func(ctx context.Context, serverID string) (string, string) {
		if !asked {
			asked = true
			if helper := keychain.Find(); helper != nil {
				if p, err := keychain.New(helper).Hello(ctx); err == nil {
					client, prefix = keychain.New(helper), p
				}
			}
		}
		if client == nil {
			return "", ""
		}
		token, why := keychain.SignIn(ctx, client, prefix, serverID, time.Now())
		return token, string(why)
	}
}

// tokens gives the Core github.com's token and, when the working tree's
// origin is on another host, that host's; it fills the connection's
// sources and what a refusal says when the repository's server has none.
func tokens(ctx context.Context, settings Settings, core interface {
	SetGitHubToken(string) error
	SetGitHubServerToken(string, *corev1.GithubServer) error
}, connection *Connection, env func(string) string, gh func(context.Context, ...string) (string, error)) {
	signIn := signInFor(settings)
	token, source := github.CLIToken(ctx, env, gh)
	why := ""
	if token == "" {
		if token, why = signIn(ctx, ""); token != "" {
			source = appSignIn
		}
	}
	// A token of a shape GitHub does not issue is left out, and the
	// commands say that no token was found.
	if token != "" && core.SetGitHubToken(token) == nil {
		connection.TokenSource = source
	}
	host := originHost(settings.Folder)
	if host == "" || host == github.DotComHost {
		if connection.TokenSource == "" {
			connection.NoToken = firstOf(why, "No GitHub token was found: set GH_TOKEN, sign in with `gh auth login`, or sign in to the Runnir app.")
		}
		return
	}
	connection.Enterprise = host
	server, known := enterpriseServer(settings.DataDir, host)
	token, source = github.EnterpriseToken(ctx, env, gh, host, known)
	why = ""
	if token == "" && known {
		if token, why = signIn(ctx, server.GetId()); token != "" {
			source = appSignIn
		}
	}
	if token != "" && core.SetGitHubServerToken(token, server) == nil {
		connection.EnterpriseSource = source
		return
	}
	switch {
	case why != "":
		connection.NoToken = why
	case known:
		connection.NoToken = fmt.Sprintf("No token for %s was found: set GH_ENTERPRISE_TOKEN, sign in with `gh auth login --hostname %s`, "+
			"or sign in to it in the Runnir app.", host, host)
	default:
		connection.NoToken = fmt.Sprintf("The origin's host %s is not a GitHub server known here: sign in with `gh auth login --hostname %s`, "+
			"set GH_HOST=%s with GH_ENTERPRISE_TOKEN, or add it in the Runnir app.", host, host, host)
	}
}

func firstOf(texts ...string) string {
	for _, text := range texts {
		if text != "" {
			return text
		}
	}
	return ""
}
