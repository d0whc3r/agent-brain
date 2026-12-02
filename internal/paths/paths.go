// Package paths finds the brain root, which holds the runtime files, and the brain home, which holds the data of the user.
package paths

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Root returns BRAIN_ROOT, or the directory of the brain binary when it holds flows/ and
// templates/, as the release archive lays them out.
func Root() (string, error) {
	if root := os.Getenv("BRAIN_ROOT"); root != "" {
		return root, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", err
	}
	dir := filepath.Dir(exe)
	if isDir(filepath.Join(dir, "flows")) && isDir(filepath.Join(dir, "templates")) {
		return dir, nil
	}
	return "", errors.New("cannot find the brain root: " + dir + " has no flows/ and templates/. Set BRAIN_ROOT to the directory that holds them")
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// Home returns BRAIN_HOME, or ~/.local/share/agent-brain/home: brain.config.json, memory,
// the standing DoDs, and the flows and skills of the user.
func Home() string {
	if home := os.Getenv("BRAIN_HOME"); home != "" {
		return home
	}
	return filepath.Join(userHome(), ".local", "share", "agent-brain", "home")
}

// ExpandHome replaces a leading ~/ with the home directory of the user.
func ExpandHome(path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(userHome(), rest)
	}
	return path
}

func userHome() string {
	home, err := os.UserHomeDir()
	if err != nil {
		panic("no home directory: " + err.Error())
	}
	return home
}
