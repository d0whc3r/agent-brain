// Package gitx runs git.
package gitx

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// DefaultTimeout bounds a read-only git call, so a hung git does not hang the command.
const DefaultTimeout = 5 * time.Second

// Run runs git in cwd and returns stdout. A failure returns an error with the stderr of git.
// A timeout of 0 waits until git ends, as a commit with hooks needs.
func Run(cwd string, timeout time.Duration, args ...string) (string, error) {
	ctx := context.Background()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", cwd}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", errors.New(msg)
		}
		return "", errors.New("git " + args[0] + " failed: " + err.Error())
	}
	return stdout.String(), nil
}

// Git returns the stdout of git with trailing whitespace cut, and false when git fails or
// times out after DefaultTimeout. Output split by NUL (-z) keeps the whitespace at the end of each path.
func Git(cwd string, args ...string) (string, bool) {
	out, err := Run(cwd, DefaultTimeout, args...)
	if err != nil {
		return "", false
	}
	return strings.TrimRight(out, " \t\r\n"), true
}
