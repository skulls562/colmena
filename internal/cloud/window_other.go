//go:build !windows

package cloud

import "os/exec"

func hideWindow(*exec.Cmd) {}
