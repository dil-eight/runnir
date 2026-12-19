package flow

import (
	"strings"
	"testing"
)

// waitsFile has a workflow-level group, a job-level group and each form of
// runs-on: a label, a list, a runner group with labels, an expression.
const waitsFile = `name: Deploy
on: push
concurrency:
  group: deploy-${{ github.ref }}
  cancel-in-progress: false
jobs:
  build:
    runs-on: ubuntu-latest
    steps: [{run: make}]
  gpu:
    runs-on: [self-hosted, gpu]
    concurrency: gpu-${{ github.ref }}
    steps: [{run: make}]
  big:
    runs-on:
      group: large
      labels: [linux-x64]
    steps: [{run: make}]
  matrix:
    runs-on: ${{ matrix.os }}
    strategy: {matrix: {os: [ubuntu-latest]}}
    steps: [{run: make}]
`

func TestConcurrencyAndRunsOnAreRead(t *testing.T) {
	w := Parse(".github/workflows/deploy.yml", []byte(waitsFile))
	if w.ParseError != "" || w.Concurrency != "deploy-${{ github.ref }}" {
		t.Fatalf("workflow = %q, %q", w.Concurrency, w.ParseError)
	}
	byID := map[string]Job{}
	for _, j := range w.Jobs {
		byID[j.ID] = j
	}
	for id, want := range map[string]string{
		"build": "ubuntu-latest", "gpu": "self-hosted,gpu", "big": "group: large,linux-x64", "matrix": "${{ matrix.os }}",
	} {
		if got := strings.Join(byID[id].RunsOn, ","); got != want {
			t.Fatalf("%s runs-on = %q, want %q", id, got, want)
		}
	}
	if byID["gpu"].Concurrency != "gpu-${{ github.ref }}" || byID["build"].Concurrency != "" {
		t.Fatalf("job groups = %q, %q", byID["gpu"].Concurrency, byID["build"].Concurrency)
	}
}

func TestAGroupIsMadeFromTheRunsFacts(t *testing.T) {
	ctx := Context{"github.workflow": "Deploy", "github.ref": "refs/heads/main", "github.event.pull_request.number": float64(12)}
	if got := Interpolate("${{ github.workflow }}-${{ github.event.pull_request.number || github.ref }}", ctx); !got.Known || got.Value != "Deploy-12" {
		t.Fatalf("group = %+v", got)
	}
	if got := Interpolate("${{ github.workflow }}-${{ github.head_ref || github.ref }}", ctx); !got.Known || got.Value != "Deploy-refs/heads/main" {
		t.Fatalf("|| falls through to the ref: %+v", got)
	}
	got := Interpolate("deploy-${{ inputs.env }}-${{ vars.REGION }}", ctx)
	if got.Known || strings.Join(got.Unknown, ",") != "inputs.env,vars.REGION" {
		t.Fatalf("unknown = %+v", got)
	}
	if got := Interpolate("plain", nil); !got.Known || got.Value != "plain" {
		t.Fatalf("plain = %+v", got)
	}
	if got := Interpolate("deploy-${{ github.ref", ctx); got.Known {
		t.Fatalf("an unclosed expression is not known: %+v", got)
	}
}
