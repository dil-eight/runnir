package flow

import (
	"testing"

	"runnir/core/internal/permissions"
)

func TestJobPermissionsFollowOneCalledWorkflow(t *testing.T) {
	caller := Parse(".github/workflows/ci.yml", []byte(`name: CI
on: push
permissions:
  contents: read
jobs:
  build:
    runs-on: ubuntu-latest
    permissions:
      contents: write
    steps: [{run: echo}]
  lint:
    runs-on: ubuntu-latest
    steps: [{run: echo}]
  release:
    uses: ./.github/workflows/release.yml
  shared:
    uses: octo/shared/.github/workflows/deploy.yml@v1
`))
	called := Parse(".github/workflows/release.yml", []byte(`name: Release
on: workflow_call
jobs:
  publish:
    runs-on: ubuntu-latest
    permissions:
      contents: write
      id-token: write
    steps: [{run: echo}]
  nested:
    uses: ./.github/workflows/deep.yml
`))
	deep := Parse(".github/workflows/deep.yml", []byte(`on: workflow_call
permissions: write-all
jobs:
  all:
    runs-on: ubuntu-latest
    steps: [{run: echo}]
`))
	byPath := map[string]Workflow{caller.Path: caller, called.Path: called, deep.Path: deep}
	jobs := map[string]Job{}
	for _, j := range caller.Jobs {
		jobs[j.ID] = j
	}

	build, none := JobPermissions(caller, jobs["build"], byPath)
	if build.Source != permissions.SourceJob || build.Scopes["contents"] != permissions.Write || none != nil {
		t.Fatalf("build = %+v, %+v", build, none)
	}
	lint, _ := JobPermissions(caller, jobs["lint"], byPath)
	if lint.Source != permissions.SourceWorkflow || lint.Scopes["contents"] != permissions.Read {
		t.Fatalf("lint = %+v", lint)
	}
	_, release := JobPermissions(caller, jobs["release"], byPath)
	// deep.yml's write-all is not followed: one level only.
	want := []permissions.Missing{
		{Scope: "contents", Asked: permissions.Write, Given: permissions.Read},
		{Scope: "id-token", Asked: permissions.Write, Given: permissions.None},
	}
	if release == nil || release.State != permissions.CalledRead || len(release.Missing) != 2 ||
		release.Missing[0] != want[0] || release.Missing[1] != want[1] {
		t.Fatalf("release = %+v", release)
	}
	_, shared := JobPermissions(caller, jobs["shared"], byPath)
	if shared == nil || shared.State != permissions.CalledRemote {
		t.Fatalf("shared = %+v", shared)
	}
	delete(byPath, called.Path)
	if _, gone := JobPermissions(caller, jobs["release"], byPath); gone == nil || gone.State != permissions.CalledUnreadable {
		t.Fatalf("gone = %+v", gone)
	}
}
