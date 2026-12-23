//go:build !windows

package analysis

import "os/exec"

func configure(*exec.Cmd)  {}
func steamDecoder() string { return "" }
