//go:build windows

package localrun

import "os/exec"

// PassesValues is false: Go cannot hand a Windows child extra descriptors,
// so ions gets empty secret and variable files there.
const PassesValues = false

func setProcessGroup(*exec.Cmd) {}

// Windows has no process-group interrupt for console programs started this
// way; ions is stopped at once and the cleanup removes its containers.
func interruptGroup(cmd *exec.Cmd) error { return cmd.Process.Kill() }

func killGroup(cmd *exec.Cmd) error { return cmd.Process.Kill() }
