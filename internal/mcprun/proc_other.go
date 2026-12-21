//go:build !linux

package mcprun

import "os/exec"

func dieWithLauncher(*exec.Cmd) func() { return func() {} }
