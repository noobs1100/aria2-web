package main

import (
	"os"
	"syscall"
)

// Keep the session itself writable by aria2.
func lockDirectory(session *os.File) (*os.File, error) {
	name := session.Name() + ".lock"
	path, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(path, syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), name), nil
}
