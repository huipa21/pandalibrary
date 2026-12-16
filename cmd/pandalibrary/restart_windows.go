//go:build windows

package main

import "errors"

// restartProcess cannot replace the running image on Windows, so the operator
// has to restart the service or container.
func restartProcess() error {
	return errors.New("self-restart is not supported on Windows; restart the process manually")
}
