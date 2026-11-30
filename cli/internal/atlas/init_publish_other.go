//go:build !darwin && !linux && !windows

package atlas

import "errors"

func publishVault(stage, dest string) error {
	return errors.New("atomic vault initialization is unavailable on this platform")
}
