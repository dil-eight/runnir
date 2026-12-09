package cli

import (
	"os/exec"
	"syscall"
)

// detach starts the process without this console and in a group of its
// own (DETACHED_PROCESS, CREATE_NEW_PROCESS_GROUP).
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000008 | 0x00000200}
}
