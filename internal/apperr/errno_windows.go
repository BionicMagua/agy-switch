//go:build windows

package apperr

import (
	"errors"
	"syscall"

	"golang.org/x/sys/windows"
)

func extractErrno(err error) (uint32, bool) {
	if err == nil {
		return 0, false
	}
	var we windows.Errno
	if errors.As(err, &we) {
		return uint32(we), true
	}
	var se syscall.Errno
	if errors.As(err, &se) {
		return uint32(se), true
	}
	return 0, false
}
