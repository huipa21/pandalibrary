//go:build !windows

package main

import (
	"fmt"
	"os"
	"syscall"
)

// restartProcess replaces the current process image so a staged restore is
// applied by a fresh start. syscall.Exec only returns when the replacement
// failed, in which case the operator has to restart the service by hand.
func restartProcess() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate executable for restart: %w", err)
	}
	// The process keeps its PID, working directory, and environment, so the
	// same data directory and listener configuration are reused.
	if err := syscall.Exec(exe, os.Args, os.Environ()); err != nil {
		return fmt.Errorf("restart %s: %w (restart the process or container manually)", exe, err)
	}
	return nil
}
