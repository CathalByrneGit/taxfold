//go:build !linux

package llm

import "os/exec"

func dieWithParent(*exec.Cmd) {}
