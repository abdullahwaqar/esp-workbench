package espworkbench

import (
	"os/exec"
	"strconv"
)

func setProcessGroup(*exec.Cmd) {}

// Windows has no reliable interrupt for a process tree, so it is ended.
func interruptGroup(cmd *exec.Cmd) { killGroup(cmd) }

func killGroup(cmd *exec.Cmd) {
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
}
