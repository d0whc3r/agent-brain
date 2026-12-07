// Package chrome starts the Chrome DevTools MCP server with the brain profile.
package chrome

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/paths"
	"github.com/d0whc3r/agent-brain/internal/scope"
)

// The chrome-devtools MCP server lives in the brain home, so the user owns its flags. ${SCOPE}
// gives each scope its own Chrome profile and screenshots folder: the logins of one scope never
// reach another.
var configPath = filepath.Join("mcp", "chrome-devtools.json")

// A folder in no scope fills ${SCOPE} with this name.
const noScope = "default"

// Server is the command line of the chrome-devtools MCP server.
type Server struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

type configFile struct {
	Command string              `json:"command"`
	Args    []string            `json:"args"`
	Scopes  map[string][]string `json:"scopes,omitempty"`
}

type missingConfig struct{ path string }

func (e missingConfig) Error() string {
	return "no " + e.path + ": run brain install to add it"
}

func (e missingConfig) Is(target error) bool { return target == fs.ErrNotExist }

// ChromeServer reads the config in home and fills ${HOME} with user, ${BRAIN_HOME}, and ${SCOPE}.
// When the config defines a scopes entry for the resolved scope, those extra args are appended only
// for that scope.
func ChromeServer(home, scopeName, user string) (Server, error) {
	path := filepath.Join(home, configPath)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Server{}, missingConfig{path: path}
	}
	if err != nil {
		return Server{}, err
	}
	var cfg configFile
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Server{}, err
	}
	if scopeName == "" {
		scopeName = noScope
	}
	// Fill after the parse, so a quote or a backslash in a path cannot break the JSON.
	fill := strings.NewReplacer("${HOME}", user, "${BRAIN_HOME}", home, "${SCOPE}", scopeName)
	args := make([]string, 0, len(cfg.Args)+len(cfg.Scopes[scopeName]))
	for _, arg := range cfg.Args {
		args = append(args, fill.Replace(arg))
	}
	for _, arg := range cfg.Scopes[scopeName] {
		args = append(args, fill.Replace(arg))
	}
	return Server{Command: fill.Replace(cfg.Command), Args: args}, nil
}

// ScreenshotDir returns the folder of the --filesystemRoot=DIR flag of the server of scope, or
// "" when the config has no such flag.
func ScreenshotDir(home, scopeName string) (string, error) {
	user, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	server, err := ChromeServer(home, scopeName, user)
	if err != nil {
		return "", err
	}
	for _, arg := range server.Args {
		if dir, ok := strings.CutPrefix(arg, "--filesystemRoot="); ok {
			return dir, nil
		}
	}
	return "", nil
}

// Run serves the chrome-devtools MCP server of the brain home on stdio, with the Chrome profile
// and the screenshots folder of the scope of the current folder.
func Run(args []string, stdout, stderr io.Writer) (int, error) {
	f, err := cli.Parse(args, map[string]cli.Kind{})
	if err != nil {
		return 1, err
	}
	if len(f.Pos) > 0 {
		return 1, cli.Usage("")
	}
	home := paths.Home()
	config, err := scope.Load(home)
	if err != nil {
		return 2, err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return 2, err
	}
	user, err := os.UserHomeDir()
	if err != nil {
		return 2, err
	}
	server, err := ChromeServer(home, scope.ResolveRepo(cwd, config).Scope, user)
	if err != nil {
		return 1, err
	}
	return serve(server, home, stdout, stderr)
}

// serve runs server in cwd on the stdio of this process, passes a stop signal on to it, and
// returns its exit code. The cwd is not the repo: npx aborts with EBADDEVENGINES in a repo whose
// devEngines.packageManager is pnpm.
func serve(server Server, cwd string, stdout, stderr io.Writer) (int, error) {
	cmd := exec.Command(server.Command, server.Args...)
	cmd.Dir = cwd
	cmd.Stdin = os.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	defer close(stop)
	defer signal.Stop(stop)
	if err := cmd.Start(); err != nil {
		return 2, err
	}
	go func() {
		for sig := range stop {
			_ = cmd.Process.Signal(sig)
		}
	}()
	err := cmd.Wait()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return 2, err
	}
	// A child killed by a signal has no exit code.
	code := cmd.ProcessState.ExitCode()
	if code < 0 {
		return 1, nil
	}
	return code, nil
}
