package chrome

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// homeWithConfig makes a brain home that holds the template config.
func homeWithConfig(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	data, err := os.ReadFile(filepath.Join("..", "..", "templates", "home", "mcp", "chrome-devtools.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "mcp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "mcp", "chrome-devtools.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return home
}

func mustServer(t *testing.T, home, scopeName, user string) Server {
	t.Helper()
	server, err := ChromeServer(home, scopeName, user)
	if err != nil {
		t.Fatal(err)
	}
	return server
}

func TestChromeMCPFillsTheScope(t *testing.T) {
	home := homeWithConfig(t)
	server := mustServer(t, home, "qdrant", "/u")
	if server.Command != "npx" {
		t.Errorf("command = %q", server.Command)
	}
	for _, want := range []string{"--user-data-dir=/u/.local/share/agent-brain/chrome-profiles/qdrant", "--filesystemRoot=" + home + "/memory/sessions/screenshots/qdrant"} {
		if !slices.Contains(server.Args, want) {
			t.Errorf("args %v lack %s", server.Args, want)
		}
	}
	if slices.ContainsFunc(server.Args, func(arg string) bool { return strings.Contains(arg, "${") }) {
		t.Errorf("args keep a placeholder: %v", server.Args)
	}
}

func TestChromeMCPUsesDefaultOutsideAScope(t *testing.T) {
	home := homeWithConfig(t)
	server := mustServer(t, home, "", "/u")
	for _, want := range []string{"--user-data-dir=/u/.local/share/agent-brain/chrome-profiles/default", "--filesystemRoot=" + home + "/memory/sessions/screenshots/default"} {
		if !slices.Contains(server.Args, want) {
			t.Errorf("args %v lack %s", server.Args, want)
		}
	}
}

func TestScreenshotDirReadsTheFlag(t *testing.T) {
	home := homeWithConfig(t)
	if dir, err := ScreenshotDir(home, "qdrant"); err != nil || dir != home+"/memory/sessions/screenshots/qdrant" {
		t.Errorf("ScreenshotDir = %q, %v", dir, err)
	}
	if err := os.WriteFile(filepath.Join(home, "mcp", "chrome-devtools.json"), []byte(`{"command":"npx","args":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if dir, err := ScreenshotDir(home, "qdrant"); err != nil || dir != "" {
		t.Errorf("ScreenshotDir without the flag = %q, %v", dir, err)
	}
}

func TestChromeMCPKeepsSpecialCharsInPaths(t *testing.T) {
	home := homeWithConfig(t)
	for _, user := range []string{`/u/a"b\c`, "/u/$&$'x"} {
		server := mustServer(t, home, "qdrant", user)
		want := "--user-data-dir=" + user + "/.local/share/agent-brain/chrome-profiles/qdrant"
		if !slices.Contains(server.Args, want) {
			t.Errorf("args %v lack %s", server.Args, want)
		}
	}
}

func TestCLIChromeMCPFailsWithoutHomeConfig(t *testing.T) {
	root := t.TempDir()
	t.Setenv("BRAIN_HOME", root)
	code, err := Run(nil, io.Discard, io.Discard)
	if code != 1 || !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("code %d, err %v", code, err)
	}
	pattern := "no " + regexp.QuoteMeta(filepath.Join(root, "mcp", "chrome-devtools.json")) + ": run brain install"
	if !regexp.MustCompile(pattern).MatchString(err.Error()) {
		t.Errorf("err = %v", err)
	}
}

func TestServeReturnsTheChildCode(t *testing.T) {
	code, err := serve(Server{Command: "sh", Args: []string{"-c", "exit 3"}}, t.TempDir(), io.Discard, io.Discard)
	if code != 3 || err != nil {
		t.Errorf("code %d, err %v", code, err)
	}
}

func TestTemplateStripsAutomationFlagsForSignIn(t *testing.T) {
	home := homeWithConfig(t)
	server := mustServer(t, home, "personal", "/u")
	for _, want := range []string{
		"--ignore-default-chrome-arg=--enable-automation",
		"--chrome-arg=--disable-blink-features=AutomationControlled",
	} {
		if !slices.Contains(server.Args, want) {
			t.Errorf("args %v lack %s", server.Args, want)
		}
	}
}

func TestChromeMCPAppendsScopeSpecificArgsOnlyForMatchingScope(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "mcp"), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := `{
		"command": "npx",
		"args": ["--user-data-dir=${HOME}/profiles/${SCOPE}"],
		"scopes": {
			"work": ["--proxy-server=socks5://localhost:1055", "--chrome-arg=--proxy-bypass-list=local.work"]
		}
	}`
	if err := os.WriteFile(filepath.Join(home, "mcp", "chrome-devtools.json"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	work := mustServer(t, home, "work", "/u")
	if !slices.Contains(work.Args, "--proxy-server=socks5://localhost:1055") {
		t.Errorf("work args %v lack proxy", work.Args)
	}
	personal := mustServer(t, home, "personal", "/u")
	if slices.Contains(personal.Args, "--proxy-server=socks5://localhost:1055") {
		t.Errorf("personal args %v unexpectedly include work proxy", personal.Args)
	}
	fallback := mustServer(t, home, "", "/u")
	if slices.Contains(fallback.Args, "--proxy-server=socks5://localhost:1055") {
		t.Errorf("default args %v unexpectedly include work proxy", fallback.Args)
	}
}
