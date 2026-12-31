//go:build !windows

package apperr

import (
	"errors"
	"syscall"
)

func extractErrno(err error) (uint32, bool) {
	if err == nil {
		return 0, false
	}
	var se syscall.Errno
	if errors.As(err, &se) {
		return uint32(se), true
	}
	return 0, false
}
