//go:build !windows

package main

import (
	"os"
	"syscall"
)

func lockDirectory(session *os.File) (*os.File, error) {
	return session, syscall.Flock(int(session.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}
