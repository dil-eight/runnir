package headless

import (
	"context"
	"errors"
	"strings"
	"testing"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/keychain"
	"runnir/core/internal/mcpbridge"
	"runnir/core/internal/workspace"
)

type fakeStore struct {
	values map[keychain.Key]string
	refuse map[keychain.Key]bool
	fail   string
	saves  int
	// failSaveAt makes that save (1, 2, …) fail.
	failSaveAt int
}

func (f *fakeStore) Keys(context.Context, string) ([]keychain.Key, error) {
	if f.fail != "" {
		return nil, keychain.Problem(f.fail)
	}
	keys := []keychain.Key{}
	for key := range f.values {
		keys = append(keys, key)
	}
	return keys, nil
}

func (f *fakeStore) Read(_ context.Context, _ string, keys []keychain.Key) (map[keychain.Key]string, []keychain.Key, error) {
	if f.fail != "" {
		return nil, nil, keychain.Problem(f.fail)
	}
	out, refused := map[keychain.Key]string{}, []keychain.Key{}
	for _, key := range keys {
		if f.refuse[key] {
			refused = append(refused, key)
		} else if value, ok := f.values[key]; ok {
			out[key] = value
		}
	}
	return out, refused, nil
}

func (f *fakeStore) Save(_ context.Context, _ string, key keychain.Key, value string) error {
	if f.saves++; f.fail != "" || f.saves == f.failSaveAt {
		return keychain.Problem("locked")
	}
	f.values[key] = value
	return nil
}

// fakeCoreFor answers one workflow whose job deploy deploys to production
// and reads secrets.API_KEY and vars.REGION.
func fakeCoreFor(t *testing.T) *fakeCore {
	return &fakeCore{index: workspace.OpenIndex(t.TempDir()), environments: []string{"production"},
		workflows: []*corev1.Workflow{{Id: ".github/workflows/deploy.yml", Secrets: []string{"API_KEY"}, Variables: []string{"REGION"},
			Jobs: []*corev1.Job{{Id: "deploy", Environment: "production", Secrets: []string{"API_KEY"}, Variables: []string{"REGION"}}}}}}
}

func TestRunValuesComeFromTheStore(t *testing.T) {
	root := tree(t)
	store := &fakeStore{values: map[keychain.Key]string{{Name: "API_KEY", Secret: true}: "s3cret"},
		refuse: map[keychain.Key]bool{{Name: "LOCKED", Secret: true}: true}}
	app := New(fakeCoreFor(t), Options{Folder: root, Store: store})
	got, err := app.RunValues(context.Background(), "cli", root, []*corev1.McpValueKey{
		{Name: "API_KEY", Secret: true}, {Name: "LOCKED", Secret: true}, {Name: "NONE"}})
	if err != nil || len(got.GetValues()) != 1 || got.GetValues()[0].GetValue() != "s3cret" ||
		len(got.GetRefused()) != 1 || got.GetRefused()[0].GetName() != "LOCKED" {
		t.Fatalf("%v %v", got, err)
	}
}

func TestAStoreThatFailsSaysWhyWithoutAValue(t *testing.T) {
	root := tree(t)
	store := &fakeStore{values: map[keychain.Key]string{}, fail: "Runnir's Keychain helper answers only Runnir's own programs, signed by the same team."}
	app := New(fakeCoreFor(t), Options{Folder: root, Store: store})
	var refusal mcpbridge.Refusal
	if _, err := app.RunValues(context.Background(), "cli", root, []*corev1.McpValueKey{{Name: "A"}}); !errors.As(err, &refusal) ||
		!strings.Contains(err.Error(), "signed by the same team") {
		t.Fatal(err)
	}
	if _, err := app.List(context.Background(), "cli", root); !errors.As(err, &refusal) {
		t.Fatal(err)
	}
}

func TestWithoutAStoreNothingIsSavedAndListingSaysWhy(t *testing.T) {
	root := tree(t)
	app := New(fakeCoreFor(t), Options{Folder: root, NoStore: "no helper here"})
	if got, err := app.RunValues(context.Background(), "cli", root, []*corev1.McpValueKey{{Name: "A"}}); err != nil || len(got.GetValues()) != 0 {
		t.Fatalf("%v %v", got, err)
	}
	sets, err := app.List(context.Background(), "cli", root)
	if err != nil || len(sets.GetSets()) != 2 || sets.GetSets()[0].GetName() != "Repository" ||
		sets.GetSets()[0].GetNames()[0].GetState() != corev1.McpValueState_MCP_VALUE_STATE_MISSING {
		t.Fatalf("names without saved values: %v %v", sets, err)
	}
	_, err = app.Set(context.Background(), &corev1.McpRequest{Repository: root, Set: "Repository", Secrets: []*corev1.McpValue{{Name: "A", Value: "x"}}})
	var refusal mcpbridge.Refusal
	if !errors.As(err, &refusal) || string(refusal) != "no helper here" {
		t.Fatal(err)
	}
}

func TestListingShowsSavedVariablesNotSecrets(t *testing.T) {
	root := tree(t)
	store := &fakeStore{values: map[keychain.Key]string{{Name: "API_KEY", Secret: true}: "s3cret", {Name: "REGION"}: "eu"}}
	sets, err := New(fakeCoreFor(t), Options{Folder: root, Store: store}).List(context.Background(), "cli", root)
	if err != nil {
		t.Fatal(err)
	}
	repository := sets.GetSets()[0]
	if sets.GetWorkspace() == "" || repository.GetNames()[0].GetValue() != "" || repository.GetNames()[1].GetValue() != "eu" {
		t.Fatalf("%v", sets)
	}
}

func TestSavingAsksFirstAndNamesNoValue(t *testing.T) {
	root := tree(t)
	store := &fakeStore{values: map[keychain.Key]string{}}
	var asked []string
	app := New(fakeCoreFor(t), Options{Folder: root, Store: store,
		SaveValues: func(_ context.Context, set string, secrets, variables []string) error {
			asked = append(append([]string{set}, secrets...), variables...)
			return nil
		}})
	saved, err := app.Set(context.Background(), &corev1.McpRequest{Repository: root, Set: "PRODUCTION",
		Secrets: []*corev1.McpValue{{Name: "api_key", Value: "s3cret"}}, Variables: []*corev1.McpValue{{Name: "REGION", Value: "eu"}}})
	if err != nil || saved.GetSet() != "production" || strings.Join(asked, " ") != "production API_KEY REGION" {
		t.Fatalf("%v %v %v", saved, asked, err)
	}
	if store.values[keychain.Key{Name: "API_KEY", Secret: true, Environment: "production"}] != "s3cret" ||
		store.values[keychain.Key{Name: "REGION", Environment: "production"}] != "eu" {
		t.Fatalf("not saved in production: %v", store.values)
	}
	if _, err := app.Set(context.Background(), &corev1.McpRequest{Repository: root, Set: "repository",
		Variables: []*corev1.McpValue{{Name: "REGION", Value: "us"}}}); err != nil || store.values[keychain.Key{Name: "REGION"}] != "us" {
		t.Fatalf("the Repository: %v %v", err, store.values)
	}
}

func TestANoStopsTheSave(t *testing.T) {
	root := tree(t)
	store := &fakeStore{values: map[keychain.Key]string{}}
	app := New(fakeCoreFor(t), Options{Folder: root, Store: store,
		SaveValues: func(context.Context, string, []string, []string) error { return mcpbridge.Refusal("Not saved.") }})
	if _, err := app.Set(context.Background(), &corev1.McpRequest{Repository: root, Set: "Repository",
		Variables: []*corev1.McpValue{{Name: "A", Value: "1"}}}); err == nil || store.saves != 0 {
		t.Fatalf("%v, %d saves", err, store.saves)
	}
	withoutAsking := New(fakeCoreFor(t), Options{Folder: root, Store: store, NoSave: "nobody to ask"})
	_, err := withoutAsking.Set(context.Background(), &corev1.McpRequest{Repository: root, Set: "Repository",
		Variables: []*corev1.McpValue{{Name: "A", Value: "1"}}})
	if err == nil || err.Error() != "nobody to ask" || store.saves != 0 {
		t.Fatalf("%v, %d saves", err, store.saves)
	}
}

func TestAFailedSaveSaysWhatWasSaved(t *testing.T) {
	root := tree(t)
	store := &fakeStore{values: map[keychain.Key]string{}, failSaveAt: 2}
	app := New(fakeCoreFor(t), Options{Folder: root, Store: store,
		SaveValues: func(context.Context, string, []string, []string) error { return nil }})
	_, err := app.Set(context.Background(), &corev1.McpRequest{Repository: root, Set: "Repository",
		Secrets: []*corev1.McpValue{{Name: "A", Value: "s3cret"}, {Name: "B", Value: "other"}}})
	if err == nil || err.Error() != "Keychain did not save B (locked); saved before it: A." {
		t.Fatal(err)
	}
	store = &fakeStore{values: map[keychain.Key]string{}, failSaveAt: 1}
	app = New(fakeCoreFor(t), Options{Folder: root, Store: store,
		SaveValues: func(context.Context, string, []string, []string) error { return nil }})
	_, err = app.Set(context.Background(), &corev1.McpRequest{Repository: root, Set: "Repository",
		Secrets: []*corev1.McpValue{{Name: "A", Value: "s3cret"}}})
	if err == nil || err.Error() != "Keychain did not save A (locked); nothing was saved." {
		t.Fatal(err)
	}
}

func TestAnUnknownSetIsRefusedBeforeAsking(t *testing.T) {
	root := tree(t)
	app := New(fakeCoreFor(t), Options{Folder: root, Store: &fakeStore{values: map[keychain.Key]string{}},
		SaveValues: func(context.Context, string, []string, []string) error { t.Fatal("asked"); return nil }})
	_, err := app.Set(context.Background(), &corev1.McpRequest{Repository: root, Set: "qa", Variables: []*corev1.McpValue{{Name: "A", Value: "1"}}})
	if err == nil || !strings.HasSuffix(err.Error(), "has no set named qa. Its sets: Repository, production.") {
		t.Fatal(err)
	}
}
