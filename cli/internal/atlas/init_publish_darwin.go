package atlas

import "golang.org/x/sys/unix"

func publishVault(stage, dest string) error {
	return unix.RenamexNp(stage, dest, unix.RENAME_EXCL)
}
