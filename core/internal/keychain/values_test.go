package keychain

import (
	"context"
	"encoding/json"
	"testing"
)

// fakeHelper answers like RunnirKeychain from a map of services.
type fakeHelper struct {
	prefix string
	items  map[string]map[string]string
	refuse map[string]bool
}

func (f *fakeHelper) run(_ context.Context, request []byte) ([]byte, error) {
	var r struct {
		Op, Service, Account, Value string
		Accounts                    []string
	}
	_ = json.Unmarshal(request, &r)
	out := map[string]any{}
	switch r.Op {
	case "hello":
		out = map[string]any{"version": 1, "prefix": f.prefix}
	case "accounts":
		names := []string{}
		for name := range f.items[r.Service] {
			names = append(names, name)
		}
		out["accounts"] = names
	case "read":
		values, refused := map[string]string{}, []string{}
		for _, a := range r.Accounts {
			if f.refuse[a] {
				refused = append(refused, a)
			} else if v, ok := f.items[r.Service][a]; ok {
				values[a] = v
			}
		}
		out["values"], out["refused"] = values, refused
	case "write":
		if f.items[r.Service] == nil {
			f.items[r.Service] = map[string]string{}
		}
		f.items[r.Service][r.Account] = r.Value
	case "delete":
		delete(f.items[r.Service], r.Account)
	}
	return json.Marshal(out)
}

const workspace = "11111111-1111-1111-1111-111111111111"

func TestAccountsMatchTheApp(t *testing.T) {
	cases := map[Key]string{
		{Name: "API_KEY", Secret: true}:                         "secret:API_KEY",
		{Name: "REGION"}:                                        "variable:REGION",
		{Name: "API_KEY", Secret: true, Environment: "prod:eu"}: "environment:prod:eu:secret:API_KEY",
		{Name: "REGION", Environment: "staging"}:                "environment:staging:variable:REGION",
	}
	for key, account := range cases {
		if got := Account(key); got != account {
			t.Errorf("Account(%v) = %q, want %q", key, got, account)
		}
		if back, ok := KeyOf(account); !ok || back != key {
			t.Errorf("KeyOf(%q) = %v %v", account, back, ok)
		}
	}
	for _, nonsense := range []string{"nonsense", "secret:", "token:X", "environment:secret:X", "environment::secret:X"} {
		if key, ok := KeyOf(nonsense); ok {
			t.Errorf("read %v from %q", key, nonsense)
		}
	}
	if got := ValuesService("com.runnir.app.dev", "AAAA-BB"); got != "com.runnir.app.dev.run-values.aaaa-bb" {
		t.Error(got)
	}
}

func TestValuesGoThroughTheHelper(t *testing.T) {
	fake := &fakeHelper{prefix: "com.runnir.app.dev", items: map[string]map[string]string{}, refuse: map[string]bool{"secret:LOCKED": true}}
	ctx := context.Background()
	values, err := NewValues(ctx, New(fake.run))
	if err != nil {
		t.Fatal(err)
	}
	key := Key{Name: "API_KEY", Secret: true}
	if err := values.Save(ctx, workspace, key, "s3cret"); err != nil {
		t.Fatal(err)
	}
	service := ValuesService("com.runnir.app.dev", workspace)
	fake.items[service]["secret:LOCKED"] = "x"
	fake.items[service]["garbage"] = "x"
	keys, err := values.Keys(ctx, workspace)
	if err != nil || len(keys) != 2 {
		t.Fatalf("keys %v %v", keys, err)
	}
	read, refused, err := values.Read(ctx, workspace, []Key{key, {Name: "LOCKED", Secret: true}, {Name: "MISSING"}})
	if err != nil || read[key] != "s3cret" || len(read) != 1 || len(refused) != 1 || refused[0].Name != "LOCKED" {
		t.Fatalf("read %d values, refused %v, %v", len(read), refused, err)
	}
	if err := values.Delete(ctx, workspace, key); err != nil || len(fake.items[service]) != 2 {
		t.Fatalf("delete: %v, %d left", err, len(fake.items[service]))
	}
}
