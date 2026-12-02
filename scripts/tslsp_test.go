package scripts

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// tsFixture makes a bin folder with a stub language server, and one project for each
// TypeScript version. Each stub prints its name and its arguments. node_modules/.bin/tsc
// belongs to another package, so the script must not run it.
func tsFixture(t *testing.T, server bool) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	stub := func(path, label string) { writeFile(t, path, "#!/bin/sh\necho \""+label+" $*\"\n") }
	if server {
		stub(filepath.Join(base, "bin", "typescript-language-server"), "tsls")
	}
	for _, version := range []string{"7.0.2", "6.0.3"} {
		modules := filepath.Join(base, "ts"+version[:1], "node_modules")
		writeFile(t, filepath.Join(modules, "typescript", "package.json"), "{\n  \"name\": \"typescript\",\n  \"version\": \""+version+"\"\n}\n")
		stub(filepath.Join(modules, "typescript", "bin", "tsc"), "tsc")
		stub(filepath.Join(modules, ".bin", "tsc"), "other-tsc")
	}
	return base
}

func tsLsp(t *testing.T, base, cwd string, env ...string) result {
	t.Helper()
	script, err := filepath.Abs(filepath.Join("..", "plugins", "brain-lsp", "scripts", "ts-lsp.sh"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/bash", script)
	cmd.Dir = cwd
	cmd.Env = append([]string{"PATH=" + filepath.Join(base, "bin") + ":/usr/bin:/bin"}, env...)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return result{code, stdout.String(), stderr.String()}
}

func TestTsLspStartsTheNativeServerOfTypeScript7(t *testing.T) {
	base := tsFixture(t, true)

	if got := tsLsp(t, base, filepath.Join(base, "ts7")).stdout; got != "tsc --lsp -stdio\n" {
		t.Errorf("ts7: %q", got)
	}
	if got := tsLsp(t, base, filepath.Join(base, "ts6"), "CLAUDE_PROJECT_DIR="+filepath.Join(base, "ts7")).stdout; got != "tsc --lsp -stdio\n" {
		t.Errorf("CLAUDE_PROJECT_DIR: %q", got)
	}
}

func TestTsLspStartsTheGlobalServerForOlderTypeScript(t *testing.T) {
	base := tsFixture(t, true)

	if got := tsLsp(t, base, filepath.Join(base, "ts6")).stdout; got != "tsls --stdio\n" {
		t.Errorf("ts6: %q", got)
	}
	if got := tsLsp(t, base, base).stdout; got != "tsls --stdio\n" {
		t.Errorf("a folder with no TypeScript gets the global server: %q", got)
	}
}

func TestTsLspFailsWithoutTheGlobalServer(t *testing.T) {
	base := tsFixture(t, false)

	r := tsLsp(t, base, filepath.Join(base, "ts6"))

	if r.code != 1 || r.stderr != "ts-lsp: typescript-language-server not found. Run brain install.\n" {
		t.Errorf("exit %d, stderr %q", r.code, r.stderr)
	}
}
