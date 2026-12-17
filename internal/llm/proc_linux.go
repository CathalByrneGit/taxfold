package llm

import (
	"os/exec"
	"syscall"
)

// dieWithParent has the kernel stop the child if taxfold is killed outright.
func dieWithParent(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
