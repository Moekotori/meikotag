//go:build !windows

package preview

import "os/exec"

func hideWindow(*exec.Cmd) {}
