//go:build !windows

package utils

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

func Daemonize(logFile string) error {
	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to get executable path: %w", err)
	}

	args := append([]string{"serve", "--daemon"}, os.Args[2:]...)

	cmd := exec.Command(exePath, args...)
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start daemon: %w", err)
	}

	return WritePIDFile(cmd.Process.Pid)
}
