package fileutil

import (
	"errors"

	"golang.org/x/sys/windows"
)

func LockInstance(name string) (func(), error) {
	key, err := windows.UTF16PtrFromString(`Global\` + name)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateMutex(nil, false, key)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(handle)
		return nil, ErrInstanceRunning
	}
	if err != nil {
		return nil, err
	}
	return func() { _ = windows.CloseHandle(handle) }, nil
}
