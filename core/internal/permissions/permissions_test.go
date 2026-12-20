package permissions

import (
	"reflect"
	"testing"

	"go.yaml.in/yaml/v3"
)

// block parses `permissions: <text>` and returns its block.
func block(t *testing.T, text string) Block {
	t.Helper()
	var document yaml.Node
	if err := yaml.Unmarshal([]byte("permissions: "+text), &document); err != nil {
		t.Fatal(err)
	}
	return Parse(document.Content[0].Content[1])
}

func TestABlockIsReadAsWritten(t *testing.T) {
	mapping := block(t, "{contents: read, issues: write, packages: none}")
	if !mapping.Set || mapping.Unknown || mapping.All != "" ||
		!reflect.DeepEqual(mapping.Scopes, map[string]Level{"contents": Read, "issues": Write, "packages": None}) {
		t.Fatalf("mapping = %+v", mapping)
	}
	for text, all := range map[string]string{"read-all": "read-all", "write-all": "write-all", "{}": "none"} {
		if got := block(t, text); !got.Set || got.Unknown || got.All != all || len(got.Scopes) != 0 {
			t.Fatalf("%s = %+v", text, got)
		}
	}
	for _, text := range []string{"${{ inputs.permissions }}", "{contents: admin}", "{contents: [read]}", "[read]"} {
		if got := block(t, text); !got.Set || !got.Unknown {
			t.Fatalf("%s = %+v", text, got)
		}
	}
	if got := Parse(nil); got.Set {
		t.Fatalf("nil = %+v", got)
	}
}

func TestAJobsBlockReplacesTheWorkflows(t *testing.T) {
	workflow := block(t, "{contents: read, issues: write}")
	job := block(t, "{contents: write}")
	got := Resolve(workflow, job)
	if got.Source != SourceJob || !reflect.DeepEqual(got.Scopes, map[string]Level{"contents": Write}) {
		t.Fatalf("job = %+v", got)
	}
	if level, known := got.Level("issues"); level != None || !known {
		t.Fatalf("issues = %v, %v: a scope missing from the job's block is none", level, known)
	}
	if got := Resolve(workflow, Block{}); got.Source != SourceWorkflow || got.Scopes["issues"] != Write {
		t.Fatalf("workflow = %+v", got)
	}
}

func TestWithoutABlockTheDefaultIsUnknown(t *testing.T) {
	got := Resolve(Block{}, Block{})
	if got.Source != SourceDefault || got.Known() {
		t.Fatalf("default = %+v", got)
	}
	if _, known := got.Level("contents"); known {
		t.Fatal("the default's levels are not known")
	}
	if unknown := Resolve(block(t, "${{ x }}"), Block{}); unknown.Source != SourceUnknown || unknown.Known() {
		t.Fatalf("unknown = %+v", unknown)
	}
}

func TestAllBlocksGiveEveryScope(t *testing.T) {
	read := Resolve(block(t, "read-all"), Block{})
	if level, _ := read.Level("pull-requests"); level != Read {
		t.Fatalf("read-all pull-requests = %v", level)
	}
	if level, _ := read.Level("id-token"); level != None {
		t.Fatalf("read-all id-token = %v: id-token is write or none", level)
	}
	if level, _ := read.Level("copilot-requests"); level != None {
		t.Fatalf("read-all copilot-requests = %v: it is write or none", level)
	}
	if level, _ := read.Level("vulnerability-alerts"); level != Read {
		t.Fatalf("read-all vulnerability-alerts = %v", level)
	}
	write := Resolve(Block{}, block(t, "write-all"))
	for scope, want := range map[string]Level{"contents": Write, "artifact-metadata": Write, "code-quality": Write,
		"copilot-requests": Write, "id-token": Write, "vulnerability-alerts": Read} {
		if level, _ := write.Level(scope); level != want {
			t.Fatalf("write-all %s = %v, want %v", scope, level, want)
		}
	}
	if level, known := Resolve(block(t, "{}"), Block{}).Level("contents"); level != None || !known {
		t.Fatalf("{} = %v, %v", level, known)
	}
}

func TestACalledWorkflowThatAsksForMore(t *testing.T) {
	caller := Resolve(Block{}, block(t, "{contents: read}"))
	callee := []Effective{
		Resolve(Block{}, block(t, "{contents: write}")),
		Resolve(Block{}, block(t, "{pull-requests: write, contents: read}")),
		// A called job without a block gets the caller's permissions.
		Resolve(Block{}, Block{}),
	}
	got := Check(caller, "./.github/workflows/release.yml", callee, true)
	if got.State != CalledRead || !reflect.DeepEqual(got.Asked, map[string]Level{"contents": Write, "pull-requests": Write}) {
		t.Fatalf("called = %+v", got)
	}
	want := []Missing{{Scope: "contents", Asked: Write, Given: Read}, {Scope: "pull-requests", Asked: Write, Given: None}}
	if !reflect.DeepEqual(got.Missing, want) {
		t.Fatalf("missing = %+v", got.Missing)
	}
}

func TestACalledWorkflowThatGetsEnough(t *testing.T) {
	caller := Resolve(block(t, "write-all"), Block{})
	got := Check(caller, "./.github/workflows/release.yml", []Effective{Resolve(Block{}, block(t, "{contents: write}"))}, true)
	if got.State != CalledRead || len(got.Missing) != 0 || got.Asked["contents"] != Write {
		t.Fatalf("called = %+v", got)
	}
}

func TestACallerWithTheDefaultCannotBeChecked(t *testing.T) {
	got := Check(Resolve(Block{}, Block{}), "./.github/workflows/release.yml", []Effective{Resolve(Block{}, block(t, "{contents: write}"))}, true)
	if got.State != CalledCallerUnknown || got.Asked["contents"] != Write || len(got.Missing) != 0 {
		t.Fatalf("called = %+v", got)
	}
}

func TestOnlyALocalCalledFileIsRead(t *testing.T) {
	caller := Resolve(Block{}, block(t, "{contents: read}"))
	if got := Check(caller, "octo/shared/.github/workflows/deploy.yml@v1", nil, false); got.State != CalledRemote {
		t.Fatalf("remote = %+v", got)
	}
	if got := Check(caller, "./.github/workflows/gone.yml", nil, false); got.State != CalledUnreadable || len(got.Missing) != 0 {
		t.Fatalf("unreadable = %+v", got)
	}
	cases := map[string]string{
		"./.github/workflows/release.yml":             ".github/workflows/release.yml",
		" ./.github/workflows/release.yaml ":          ".github/workflows/release.yaml",
		"octo/shared/.github/workflows/deploy.yml@v1": "",
		"./.github/workflows/release.yml@main":        "",
	}
	for uses, want := range cases {
		if got := LocalPath(uses); got != want {
			t.Fatalf("LocalPath(%q) = %q", uses, got)
		}
	}
}

func TestACalledWriteAllWorkflowAgainstAReadAllCaller(t *testing.T) {
	caller := Resolve(block(t, "read-all"), Block{})
	got := Check(caller, "./.github/workflows/release.yml", []Effective{Resolve(block(t, "write-all"), Block{})}, true)
	var missing []string
	for _, m := range got.Missing {
		if m.Asked != Write || m.Given > Read {
			t.Fatalf("missing %+v", m)
		}
		missing = append(missing, m.Scope)
	}
	// Every scope but vulnerability-alerts, which is read at most.
	want := []string{
		"actions", "artifact-metadata", "attestations", "checks", "code-quality", "contents", "copilot-requests",
		"deployments", "discussions", "id-token", "issues", "packages", "pages", "pull-requests", "security-events", "statuses",
	}
	if !reflect.DeepEqual(missing, want) {
		t.Fatalf("missing = %v", missing)
	}
}
