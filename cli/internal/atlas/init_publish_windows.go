package atlas

import "golang.org/x/sys/windows"

func publishVault(stage, dest string) error {
	from, err := windows.UTF16PtrFromString(stage)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(dest)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, 0) // Move within the volume without replacing dest.
}
