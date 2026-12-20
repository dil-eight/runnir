package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Access is the level a requirement asks for.
type Access string

const (
	// AccessNone is for a classic scope, which has no levels.
	AccessNone  Access = ""
	AccessRead  Access = "read"
	AccessWrite Access = "write"
)

// Requirement is one right a token needs: a fine-grained permission or a
// classic scope. The lists below are the only place the rights are written
// down; the token form link, the checklist and the token check are all built
// from them, so the three cannot disagree.
type Requirement struct {
	// Key is GitHub's name for it: the URL parameter of a fine-grained
	// permission ("actions"), or the scope ("repo").
	Key string
	// Title is what GitHub's token form calls it.
	Title  string
	Access Access
	// Why Runnir wants it, in one phrase.
	Why string
	// Breaks is what stops working without it.
	Breaks string
	// probe is a repository path (below /repos/{owner}/{repo}) that only a
	// token with the permission can read; empty when GitHub shows nothing.
	probe string
}

// AccessTitle is the level as GitHub's token form words it.
func (r Requirement) AccessTitle() string {
	switch r.Access {
	case AccessRead:
		return "Read-only"
	case AccessWrite:
		return "Read and write"
	default:
		return ""
	}
}

// FineGrainedRequirements are the repository permissions of a fine-grained
// token. GitHub adds Metadata (read) to every token itself.
var FineGrainedRequirements = []Requirement{
	{Key: "actions", Title: "Actions", Access: AccessWrite, probe: "/actions/runs",
		Why:    "Read workflows, runs and logs, and start, cancel and re-run them.",
		Breaks: "Workflows, runs and logs are not shown, and nothing can be started, cancelled or re-run."},
	{Key: "contents", Title: "Contents", Access: AccessRead, probe: "/branches",
		Why:    "Read branches and workflow files.",
		Breaks: "Branches and workflow files cannot be read, so workflows cannot be listed or started."},
	{Key: "pull_requests", Title: "Pull requests", Access: AccessRead, probe: "/pulls",
		Why:    "Show pull requests and the runs they started.",
		Breaks: "Pull requests and their runs are not shown."},
	{Key: "deployments", Title: "Deployments", Access: AccessRead, probe: "/deployments",
		Why:    "Show what is deployed in each environment.",
		Breaks: "What is deployed in each environment is not shown."},
}

// ClassicRequirements are the scopes of a classic token.
var ClassicRequirements = []Requirement{
	{Key: "repo", Title: "repo",
		Why:    "Read Actions in public and private repositories, and start, cancel and re-run workflows.",
		Breaks: "Actions in private repositories cannot be read, and workflows cannot be started, cancelled or re-run."},
}

// Requirements are the rights a token of that kind needs.
func Requirements(kind TokenKind) []Requirement {
	if kind == TokenFineGrained {
		return FineGrainedRequirements
	}
	return ClassicRequirements
}

const (
	tokenName        = "Runnir"
	tokenDescription = "Runnir: watch and run GitHub Actions workflows"
)

// Fine-grained token links with the form pre-filled are in GitHub Enterprise
// Server from this version (3.21.0 release notes).
const (
	minTemplateMajor = 3
	minTemplateMinor = 21
)

// SupportsTokenTemplates says whether an Enterprise server version, such as
// "3.21.1", has pre-filled fine-grained token links. An empty or unreadable
// version does not.
func SupportsTokenTemplates(version string) bool {
	major, minor, ok := parseVersion(version)
	return ok && (major > minTemplateMajor || major == minTemplateMajor && minor >= minTemplateMinor)
}

func parseVersion(version string) (major, minor int, ok bool) {
	parts := strings.SplitN(strings.TrimSpace(version), ".", 3)
	if len(parts) < 2 {
		return 0, 0, false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	return major, minor, err1 == nil && err2 == nil
}

// WebURL is the server's web address, "https://github.com" for github.com.
func (s Server) WebURL() string {
	scheme := "https"
	if s.ID != "" {
		if api, err := url.Parse(s.APIURL); err == nil && api.Scheme == "http" {
			scheme = "http"
		}
	}
	return scheme + "://" + s.WebHost
}

// WebBase is the address the token forms open on. For an Enterprise server it
// is the web URL the user wrote, so a port is kept (the server itself holds
// the host only), when that URL is for this server: its host, no user info,
// query or path, https or http on a loopback host. Otherwise it is WebURL.
func (s Server) WebBase(webURL string) string {
	if s.ID == "" || webURL == "" {
		return s.WebURL()
	}
	u, err := url.Parse(webURL)
	if err != nil || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return s.WebURL()
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && isLoopback(u.Hostname()):
	default:
		return s.WebURL()
	}
	if strings.ToLower(u.Hostname()) != s.WebHost {
		return s.WebURL()
	}
	return u.Scheme + "://" + strings.ToLower(u.Host)
}

// FineGrainedTokenURL opens GitHub's new fine-grained token form, on the web
// address base, with the name, description and permissions filled in.
func FineGrainedTokenURL(base string) string {
	var b strings.Builder
	b.WriteString(base + "/settings/personal-access-tokens/new")
	b.WriteString("?name=" + url.QueryEscape(tokenName))
	b.WriteString("&description=" + url.QueryEscape(tokenDescription))
	for _, r := range FineGrainedRequirements {
		b.WriteString("&" + r.Key + "=" + string(r.Access))
	}
	return b.String()
}

// ClassicTokenURL opens GitHub's new classic token form, on the web address
// base, with the scopes and description filled in.
func ClassicTokenURL(base string) string {
	scopes := make([]string, len(ClassicRequirements))
	for i, r := range ClassicRequirements {
		scopes[i] = r.Key
	}
	return base + "/settings/tokens/new?scopes=" + url.QueryEscape(strings.Join(scopes, ",")) +
		"&description=" + url.QueryEscape(tokenName)
}

// SetupReason says why the classic token form is offered instead of a
// fine-grained one.
type SetupReason int

const (
	SetupNone SetupReason = iota
	// SetupServerTooOld: an Enterprise server older than 3.21.
	SetupServerTooOld
	// SetupVersionUnknown: the server did not tell its version.
	SetupVersionUnknown
)

// TokenSetup is how a user creates a token Runnir can use: which form to
// open and what to tick in it.
type TokenSetup struct {
	// Kind is TokenFineGrained or TokenClassic.
	Kind         TokenKind
	URL          string
	Requirements []Requirement
	Reason       SetupReason
}

// ServerVersion asks an Enterprise server for its version ("3.21.1"); empty
// when it does not say.
func (c *Client) ServerVersion(ctx context.Context) string {
	// Unauthenticated: this is asked before any token exists, and sends
	// nothing but the request itself.
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/meta", nil)
	if err != nil {
		return ""
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", c.userAgent)
	response, err := c.http.Do(request)
	if err != nil {
		return ""
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return ""
	}
	var meta struct {
		Installed string `json:"installed_version"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&meta) != nil {
		return ""
	}
	return meta.Installed
}

// TokenSetupFor decides the token form for a server. github.com always has
// fine-grained links; an Enterprise server only from 3.21, and the classic
// form, with its checklist, is the fallback when it is older or its version
// is unknown. webURL is the web address as the user wrote it, when known (see
// WebBase).
func (c *Client) TokenSetupFor(ctx context.Context, server Server, webURL string) TokenSetup {
	base := server.WebBase(webURL)
	if server.ID == "" {
		return fineGrainedSetup(base)
	}
	version := c.ServerVersion(ctx)
	switch {
	case SupportsTokenTemplates(version):
		return fineGrainedSetup(base)
	case version == "":
		return classicSetup(base, SetupVersionUnknown)
	default:
		if _, _, ok := parseVersion(version); !ok {
			return classicSetup(base, SetupVersionUnknown)
		}
		return classicSetup(base, SetupServerTooOld)
	}
}

func fineGrainedSetup(base string) TokenSetup {
	return TokenSetup{Kind: TokenFineGrained, URL: FineGrainedTokenURL(base), Requirements: FineGrainedRequirements}
}

func classicSetup(base string, reason SetupReason) TokenSetup {
	return TokenSetup{Kind: TokenClassic, URL: ClassicTokenURL(base), Requirements: ClassicRequirements, Reason: reason}
}
