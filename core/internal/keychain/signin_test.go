package keychain

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestTheSignInIsTakenUntilItExpires(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	fake := &fakeHelper{prefix: "com.runnir.app", items: map[string]map[string]string{"com.runnir.app.github": {
		"oauth-token": `{"accessToken":"ghu_valid","refreshToken":"ghr_x","expiresAt":1800003600}`,
		"enterprise:22222222-2222-2222-2222-222222222222": `{"accessToken":"ghu_old","expiresAt":1799999000}`,
		"enterprise:44444444-4444-4444-4444-444444444444": `{"accessToken":"ghp_forever"}`,
	}}}
	client := New(fake.run)
	if token, why := SignIn(context.Background(), client, "com.runnir.app", "", now); token != "ghu_valid" || why != "" {
		t.Fatalf("%q %q", token, why)
	}
	token, why := SignIn(context.Background(), client, "com.runnir.app", "22222222-2222-2222-2222-222222222222", now)
	if token != "" || !strings.Contains(string(why), "open Runnir") || !strings.Contains(string(why), "GH_ENTERPRISE_TOKEN") ||
		strings.Contains(string(why), "ghu_old") {
		t.Fatalf("an expired sign-in: %q %q", token, why)
	}
	if token, _ := SignIn(context.Background(), client, "com.runnir.app", "44444444-4444-4444-4444-444444444444", now); token != "ghp_forever" {
		t.Fatalf("a sign-in that never expires: %q", token)
	}
	if token, why := SignIn(context.Background(), client, "com.runnir.app", "33333333-3333-3333-3333-333333333333", now); token != "" || why != "" {
		t.Fatalf("no sign-in: %q %q", token, why)
	}
	fake.items["com.runnir.app.github"]["enterprise:aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"] = `{"accessToken":"ghu_upper"}`
	if token, _ := SignIn(context.Background(), client, "com.runnir.app", "AAAAAAAA-AAAA-AAAA-AAAA-AAAAAAAAAAAA", now); token != "ghu_upper" {
		t.Fatalf("the server's id is lowercased as the app writes it: %q", token)
	}
	// A sign-in about to expire within a minute is not taken.
	fake.items["com.runnir.app.github"]["oauth-token"] = `{"accessToken":"ghu_soon","expiresAt":1800000030}`
	if token, why := SignIn(context.Background(), client, "com.runnir.app", "", now); token != "" || why == "" {
		t.Fatalf("%q %q", token, why)
	}
}
