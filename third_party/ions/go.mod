// The ions Runnir bundles for local workflow runs (ADR 0006). Building it
// from this module pins the version and checks every dependency against
// go.sum. Kept apart from the Core so ions's dependencies never change the
// Core's.
module runnir/third_party/ions

go 1.27.5

tool github.com/dil-eight/ions/cmd/ions

require (
	github.com/dil-eight/ions v0.0.0-20261222070824-9b82b6cdbaa7 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
)
