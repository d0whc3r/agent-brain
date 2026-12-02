//go:build !windows

package premise

import "syscall"

const noFollow = syscall.O_NOFOLLOW
