//go:build !windows

package backup

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func lockFile(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
}

func syncDirectory(dir string) error {
	file, err := os.Open(dir) // #nosec G304 -- service-owned directory opened only for fsync; no file content is read
	if err != nil {
		return err
	}
	return errors.Join(file.Sync(), file.Close())
}
