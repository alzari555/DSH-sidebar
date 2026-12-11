//go:build windows

package proc

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

const createNoWindow = 0x08000000

// ConfigureCmd makes a child process start without a console window.
func ConfigureCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

// KillTree force-terminates a process and all of its descendants.
func KillTree(pid int) {
	if pid <= 0 {
		return
	}
	cmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
	ConfigureCmd(cmd)
	_ = cmd.Run()
}

// AttachParentConsole lets the GUI-subsystem binary print to the terminal it
// was launched from (used only for CLI flags such as --setup, never for
// Native Messaging mode, which owns stdin/stdout).
func AttachParentConsole() {
	const attachParentProcess = ^uintptr(0)
	r, _, _ := kernel32.NewProc("AttachConsole").Call(attachParentProcess)
	if r == 0 {
		return
	}
	if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout = f
		os.Stderr = f
	}
}
