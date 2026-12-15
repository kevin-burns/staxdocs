//go:build windows

package cli

import (
	"errors"
	"syscall"
)

// errorNoData is ERROR_NO_DATA, "the pipe is being closed", which a write to a pipe whose
// reader has gone returns on Windows; syscall does not name it.
const errorNoData = syscall.Errno(232)

// brokenPipe: the reader of the pipe has gone.
func brokenPipe(err error) bool {
	return errors.Is(err, syscall.ERROR_BROKEN_PIPE) || errors.Is(err, errorNoData) || errors.Is(err, syscall.EPIPE)
}
