package keychain

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// SignIn is the app's sign-in for a server: serverID "" is github.com,
// otherwise the server's id as github-servers.json has it. It reads the
// sign-in without renewing it: renewal rotates the refresh token the app
// holds. An access token that expires within a minute is not taken; why
// then says to open Runnir. No sign-in, or one Keychain refuses, gives "".
func SignIn(ctx context.Context, client *Client, prefix, serverID string, now time.Time) (token string, why Problem) {
	account := "oauth-token"
	if serverID != "" {
		account = "enterprise:" + strings.ToLower(serverID)
	}
	values, refused, err := client.Read(ctx, prefix+".github", []string{account})
	if err != nil || len(refused) > 0 {
		return "", ""
	}
	// StoredCredential, its dates in seconds since 1970.
	var stored struct {
		AccessToken string   `json:"accessToken"`
		ExpiresAt   *float64 `json:"expiresAt"`
	}
	if text, ok := values[account]; !ok || json.Unmarshal([]byte(text), &stored) != nil || stored.AccessToken == "" {
		return "", ""
	}
	if stored.ExpiresAt != nil && !now.Before(time.Unix(int64(*stored.ExpiresAt), 0).Add(-time.Minute)) {
		variable := "GH_TOKEN"
		if serverID != "" {
			variable = "GH_ENTERPRISE_TOKEN"
		}
		return "", Problem("Runnir's sign-in has expired: open Runnir to renew it, or set " + variable + ".")
	}
	return stored.AccessToken, ""
}
