package keychain

import (
	"context"
	"strings"
)

// Key is a saved value's place, as McpValueKey: a secret or a variable of
// the Repository, or of one environment.
type Key struct {
	Name        string
	Secret      bool
	Environment string
}

const environmentPrefix = "environment:"

// ValuesService is the app's service of one workspace's values
// (KeychainLocalRunValueStore).
func ValuesService(prefix, workspaceID string) string {
	return prefix + ".run-values." + strings.ToLower(workspaceID)
}

func kind(secret bool) string {
	if secret {
		return "secret"
	}
	return "variable"
}

// Account is the app's account of a value: "secret:NAME", or
// "environment:ENV:secret:NAME" for an environment.
func Account(key Key) string {
	account := kind(key.Secret) + ":" + key.Name
	if key.Environment != "" {
		return environmentPrefix + key.Environment + ":" + account
	}
	return account
}

// KeyOf reads an account back; an environment's name may hold a colon, a
// kind and a name do not.
func KeyOf(account string) (Key, bool) {
	rest, environment := account, ""
	if strings.HasPrefix(rest, environmentPrefix) {
		rest = rest[len(environmentPrefix):]
		nameColon := strings.LastIndex(rest, ":")
		if nameColon < 0 {
			return Key{}, false
		}
		kindColon := strings.LastIndex(rest[:nameColon], ":")
		if kindColon <= 0 {
			return Key{}, false
		}
		environment, rest = rest[:kindColon], rest[kindColon+1:]
	}
	kindText, name, ok := strings.Cut(rest, ":")
	if !ok || name == "" || strings.Contains(name, ":") || (kindText != "secret" && kindText != "variable") {
		return Key{}, false
	}
	return Key{Name: name, Secret: kindText == "secret", Environment: environment}, true
}

// Values are the saved values of local runs, by workspace.
type Values struct {
	client *Client
	prefix string
}

func NewValues(ctx context.Context, client *Client) (*Values, error) {
	prefix, err := client.Hello(ctx)
	if err != nil {
		return nil, err
	}
	return &Values{client: client, prefix: prefix}, nil
}

// Keys are the names saved for a workspace, without reading a value.
func (v *Values) Keys(ctx context.Context, workspaceID string) ([]Key, error) {
	accounts, err := v.client.Accounts(ctx, ValuesService(v.prefix, workspaceID))
	if err != nil {
		return nil, err
	}
	keys := make([]Key, 0, len(accounts))
	for _, account := range accounts {
		if key, ok := KeyOf(account); ok {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

// Read gives the values of keys that are saved; refused lists those
// Keychain would not give.
func (v *Values) Read(ctx context.Context, workspaceID string, keys []Key) (map[Key]string, []Key, error) {
	byAccount := make(map[string]Key, len(keys))
	accounts := make([]string, 0, len(keys))
	for _, key := range keys {
		byAccount[Account(key)] = key
		accounts = append(accounts, Account(key))
	}
	values, refused, err := v.client.Read(ctx, ValuesService(v.prefix, workspaceID), accounts)
	if err != nil {
		return nil, nil, err
	}
	out := make(map[Key]string, len(values))
	for account, value := range values {
		if key, ok := byAccount[account]; ok {
			out[key] = value
		}
	}
	var refusedKeys []Key
	for _, account := range refused {
		if key, ok := byAccount[account]; ok {
			refusedKeys = append(refusedKeys, key)
		}
	}
	return out, refusedKeys, nil
}

// Save writes one value with the label the app gives it.
func (v *Values) Save(ctx context.Context, workspaceID string, key Key, value string) error {
	label := "Runnir local run " + kind(key.Secret) + " " + key.Name
	if key.Environment != "" {
		label += " for " + key.Environment
	}
	return v.client.Write(ctx, ValuesService(v.prefix, workspaceID), Account(key), value, label)
}

// Delete removes one saved value.
func (v *Values) Delete(ctx context.Context, workspaceID string, key Key) error {
	return v.client.Delete(ctx, ValuesService(v.prefix, workspaceID), Account(key))
}
