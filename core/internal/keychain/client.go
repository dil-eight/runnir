// Package keychain reaches the Keychain items the Runnir app shares with
// the CLI, through RunnirKeychain.app (ADR 0009). A value never leaves
// this package except to its caller: no log line, no error holds one.
package keychain

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// Helper runs one request; the real one starts RunnirKeychain.
type Helper func(ctx context.Context, request []byte) ([]byte, error)

// Problem is a sentence for the user; it never holds a value.
type Problem string

func (p Problem) Error() string { return string(p) }

const unreachable = Problem("Runnir's Keychain helper did not answer.")

// Client speaks the helper's protocol: one JSON request, one JSON answer.
type Client struct{ helper Helper }

func New(helper Helper) *Client { return &Client{helper: helper} }

// helperPathFor is where an archive and the formula put the helper: next
// to runnir, which a formula links into bin.
func helperPathFor(executable string) string {
	return filepath.Join(filepath.Dir(executable), "RunnirKeychain.app", "Contents", "MacOS", "RunnirKeychain")
}

// Find is the helper next to the running executable (symlinks resolved),
// or nil when there is none or this is not macOS.
func Find() Helper {
	if runtime.GOOS != "darwin" {
		return nil
	}
	executable, err := os.Executable()
	if err != nil {
		return nil
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	path := helperPathFor(executable)
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	return func(ctx context.Context, request []byte) ([]byte, error) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, path)
		cmd.Stdin = bytes.NewReader(request)
		// Its diagnostics never hold a value, and are not needed here.
		return cmd.Output()
	}
}

func (c *Client) call(ctx context.Context, request map[string]any, answer any) error {
	data, err := json.Marshal(request)
	if err != nil {
		return err
	}
	out, err := c.helper(ctx, data)
	if err != nil {
		return unreachable
	}
	var failure struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(out, &failure) != nil {
		return unreachable
	}
	if failure.Error != "" {
		return Problem(failure.Error)
	}
	if answer == nil {
		return nil
	}
	if json.Unmarshal(out, answer) != nil {
		return unreachable
	}
	return nil
}

// Hello is the prefix of the build's services: com.runnir.app, .dev, .local.
func (c *Client) Hello(ctx context.Context) (string, error) {
	var a struct {
		Version int    `json:"version"`
		Prefix  string `json:"prefix"`
	}
	if err := c.call(ctx, map[string]any{"op": "hello"}, &a); err != nil {
		return "", err
	}
	if a.Version != 1 || a.Prefix == "" {
		return "", Problem("Runnir's Keychain helper is of another version than runnir.")
	}
	return a.Prefix, nil
}

func (c *Client) Accounts(ctx context.Context, service string) ([]string, error) {
	var a struct {
		Accounts []string `json:"accounts"`
	}
	err := c.call(ctx, map[string]any{"op": "accounts", "service": service}, &a)
	return a.Accounts, err
}

// Read gives the values found; refused lists the accounts Keychain would
// not give.
func (c *Client) Read(ctx context.Context, service string, accounts []string) (map[string]string, []string, error) {
	var a struct {
		Values  map[string]string `json:"values"`
		Refused []string          `json:"refused"`
	}
	err := c.call(ctx, map[string]any{"op": "read", "service": service, "accounts": accounts}, &a)
	return a.Values, a.Refused, err
}

func (c *Client) Write(ctx context.Context, service, account, value, label string) error {
	return c.call(ctx, map[string]any{"op": "write", "service": service, "account": account, "value": value, "label": label}, nil)
}

func (c *Client) Delete(ctx context.Context, service, account string) error {
	return c.call(ctx, map[string]any{"op": "delete", "service": service, "account": account}, nil)
}
