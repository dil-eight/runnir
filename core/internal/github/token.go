package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// TokenKind is what issued a token, which decides what Runnir can read with
// it and how its rights are set.
type TokenKind int

const (
	TokenOther TokenKind = iota
	// TokenAppUser comes from signing in to the Runnir Desktop app (Device
	// Flow): it reaches the repositories where the app is installed.
	TokenAppUser
	// TokenClassic is a personal access token (classic): scopes.
	TokenClassic
	// TokenFineGrained is a fine-grained personal access token: chosen
	// repositories and permissions.
	TokenFineGrained
	// TokenOAuth comes from an OAuth app: scopes, like a classic token.
	TokenOAuth
)

// KindOf tells a token's kind from GitHub's published prefixes.
func KindOf(token string) TokenKind {
	switch {
	case strings.HasPrefix(token, "ghu_"):
		return TokenAppUser
	case strings.HasPrefix(token, "ghp_"):
		return TokenClassic
	case strings.HasPrefix(token, "github_pat_"):
		return TokenFineGrained
	case strings.HasPrefix(token, "gho_"):
		return TokenOAuth
	default:
		return TokenOther
	}
}

// Kind is the kind of the held token; TokenOther when none is held.
func (c *Credential) Kind() TokenKind {
	token, _ := c.Token()
	return KindOf(token)
}

// CheckState says whether a token has what one check needs.
type CheckState int

const (
	CheckPassed CheckState = iota
	CheckMissing
	// CheckUnknown: GitHub does not tell without trying a change.
	CheckUnknown
)

// TokenCheckItem is one thing a token needs, and what GitHub showed.
type TokenCheckItem struct {
	Name   string
	State  CheckState
	Detail string
	// Key, Access, Why and Breaks are set when the item is one of the
	// Requirements: the same row the checklist shows before the token exists.
	Key    string
	Access Access
	Why    string
	Breaks string
}

// requirementItem is a checklist row for a requirement with what was found.
func requirementItem(r Requirement, state CheckState, detail string) TokenCheckItem {
	return TokenCheckItem{Name: r.Title, State: state, Detail: detail, Key: r.Key, Access: r.Access, Why: r.Why, Breaks: r.Breaks}
}

// unchecked lists every requirement as not known, for a token whose
// repositories could not be probed.
func unchecked(detail string) []TokenCheckItem {
	var items []TokenCheckItem
	for _, r := range FineGrainedRequirements {
		items = append(items, requirementItem(r, CheckUnknown, detail))
	}
	return items
}

// TokenCheck is what Runnir found out about a token before using it.
type TokenCheck struct {
	Kind  TokenKind
	Login string
	// Scopes of a classic or OAuth token.
	Scopes []string
	// When the token expires; zero when it does not or GitHub does not say.
	ExpiresAt time.Time
	// Repositories the token reaches, counted up to 100.
	Repositories int
	Checks       []TokenCheckItem
	// Nothing Runnir needs is missing; unknown checks do not count.
	Suitable bool
}

// CheckToken asks GitHub what token can do, without holding it: it must be
// accepted, and reach repositories with Actions and Contents readable.
// Starting, cancelling and re-running need Actions write, which only a
// change shows; that check stays unknown for fine-grained tokens. Errors are
// those of reading the user (ErrUnauthorized for a token GitHub refuses).
func (c *Client) CheckToken(ctx context.Context, token string) (TokenCheck, error) {
	probe := &Credential{}
	if err := probe.Set(token); err != nil {
		return TokenCheck{}, err
	}
	client := &Client{credential: probe, baseURL: c.baseURL, http: c.http, userAgent: c.userAgent}
	check := TokenCheck{Kind: KindOf(token)}

	data, _, header, err := client.exchange(ctx, http.MethodGet, "/user", nil, nil, "application/vnd.github+json")
	if err != nil {
		return TokenCheck{}, err
	}
	var user struct {
		Login string `json:"login"`
	}
	if json.Unmarshal(data, &user) != nil || user.Login == "" {
		return TokenCheck{}, ErrInvalid
	}
	check.Login = user.Login
	check.ExpiresAt = tokenExpiry(header.Get("GitHub-Authentication-Token-Expiration"))
	scopesHeader, hasScopes := header["X-Oauth-Scopes"]
	if hasScopes {
		check.Scopes = splitScopes(strings.Join(scopesHeader, ","))
	}
	check.Checks = append(check.Checks, TokenCheckItem{Name: "GitHub accepts the token", State: CheckPassed, Detail: "Signed in as " + user.Login + "."})

	switch {
	case check.Kind == TokenAppUser:
		check.Checks = append(check.Checks, TokenCheckItem{Name: "Repositories", State: CheckPassed,
			Detail: "This token comes from the Runnir Desktop app and reaches the repositories where the app is installed."})
	case check.Kind == TokenClassic || check.Kind == TokenOAuth || hasScopes:
		check.Checks = append(check.Checks, scopeCheck(check.Scopes)...)
	default:
		check.Checks = append(check.Checks, client.fineGrainedChecks(ctx, &check)...)
	}
	if sso := header.Get("X-Github-Sso"); sso != "" {
		check.Checks = append(check.Checks, TokenCheckItem{Name: "Single sign-on", State: CheckMissing,
			Detail: "An organization asks to authorize this token for single sign-on: " + ssoURL(sso)})
	}
	check.Suitable = true
	for _, item := range check.Checks {
		if item.State == CheckMissing {
			check.Suitable = false
		}
	}
	return check, nil
}

func scopeCheck(scopes []string) []TokenCheckItem {
	has := map[string]bool{}
	for _, scope := range scopes {
		has[scope] = true
	}
	var items []TokenCheckItem
	for _, r := range ClassicRequirements {
		switch {
		case has[r.Key]:
			items = append(items, requirementItem(r, CheckPassed, r.Why))
		case r.Key == "repo" && has["public_repo"]:
			items = append(items, requirementItem(r, CheckMissing,
				"The token has public_repo only: private repositories and starting workflows in them need repo."))
		default:
			items = append(items, requirementItem(r, CheckMissing, r.Breaks))
		}
	}
	return items
}

// fineGrainedChecks counts the repositories the token reaches and probes
// each permission in the most recently pushed one. Reading proves a
// permission only for a read requirement: a write one stays unknown once
// its read half works, since GitHub shows write only when it is tried.
func (c *Client) fineGrainedChecks(ctx context.Context, check *TokenCheck) []TokenCheckItem {
	var repositories []struct {
		FullName string `json:"full_name"`
	}
	query := url.Values{"per_page": {"100"}, "sort": {"pushed"}}
	if err := c.get(ctx, "/user/repos", query, &repositories); err != nil {
		return append([]TokenCheckItem{{Name: "Repository access", State: CheckUnknown, Detail: "GitHub did not list the token's repositories."}},
			unchecked("Not checked: GitHub did not list the token's repositories.")...)
	}
	check.Repositories = len(repositories)
	if len(repositories) == 0 {
		return append([]TokenCheckItem{{Name: "Repository access", State: CheckMissing, Detail: "The token reaches no repositories."}},
			unchecked("Not checked: the token reaches no repositories.")...)
	}
	items := []TokenCheckItem{{Name: "Repository access", State: CheckPassed, Detail: repositoryCount(len(repositories)) + "."}}
	first := repositories[0].FullName
	owner, name, ok := strings.Cut(first, "/")
	if !ok {
		return append(items, unchecked("Not checked: GitHub did not name a repository.")...)
	}
	for _, r := range FineGrainedRequirements {
		var ignored json.RawMessage
		err := c.get(ctx, repoPath(owner, name, r.probe), url.Values{"per_page": {"1"}}, &ignored)
		switch {
		case err == nil && r.Access == AccessWrite:
			items = append(items, requirementItem(r, CheckUnknown,
				"Readable in "+first+". Write shows only when a change is tried; choose "+r.Title+": "+r.AccessTitle()+"."))
		case err == nil:
			items = append(items, requirementItem(r, CheckPassed, "Readable in "+first+"."))
		case errors.Is(err, ErrPermissionMissing), errors.Is(err, ErrNotVisible):
			items = append(items, requirementItem(r, CheckMissing, "Not readable in "+first+": the token needs "+r.Title+": "+r.AccessTitle()+"."))
		default:
			items = append(items, requirementItem(r, CheckUnknown, "GitHub did not answer for "+first+"."))
		}
	}
	return items
}

func repositoryCount(n int) string {
	switch {
	case n >= 100:
		return "Reaches 100 or more repositories"
	case n == 1:
		return "Reaches 1 repository"
	default:
		return "Reaches " + strconv.Itoa(n) + " repositories"
	}
}

func splitScopes(header string) []string {
	var scopes []string
	for _, scope := range strings.Split(header, ",") {
		if scope = strings.TrimSpace(scope); scope != "" {
			scopes = append(scopes, scope)
		}
	}
	sort.Strings(scopes)
	return scopes
}

// tokenExpiry reads GitHub's "2026-11-20 10:00:00 UTC" style header.
func tokenExpiry(value string) time.Time {
	for _, layout := range []string{"2006-01-02 15:04:05 MST", "2006-01-02 15:04:05 -0700", time.RFC3339} {
		if t, err := time.Parse(layout, strings.TrimSpace(value)); err == nil {
			return t
		}
	}
	return time.Time{}
}

// ssoURL takes the url from "required; url=https://github.com/orgs/o/sso?...".
func ssoURL(header string) string {
	for _, part := range strings.Split(header, ";") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(part), "url="); ok {
			return value
		}
	}
	return "authorize it in the token's settings on GitHub."
}
