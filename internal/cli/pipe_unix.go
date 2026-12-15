//go:build !windows

package cli

import (
	"errors"
	"syscall"
)

// brokenPipe: the reader of the pipe has gone (EPIPE). main ignores SIGPIPE so that the
// write returns this error instead of the runtime killing the process.
func brokenPipe(err error) bool { return errors.Is(err, syscall.EPIPE) }
