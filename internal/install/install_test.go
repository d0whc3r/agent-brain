package install

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/d0whc3r/agent-brain/internal/buildinfo"
)

// These tests run install and uninstall in a copy of the brain files, with an empty HOME and
// stub tools on PATH, so they never touch the real checkout or the real home directory. The
// verify step runs the brain binary that TestMain builds.

var (
	repo     string
	brainBin string
	testBin  string
)

// newCatalog holds the hook rows of the brain binary for a test root without the repo copy.
const newCatalog = `[
  {"id": "session-premises", "tool": "claude", "event": "SessionStart", "command": "\"${BRAIN_BIN}\" hook session-start 2>/dev/null || true", "timeout": 10},
  {"id": "session-premises", "tool": "codex", "event": "SessionStart", "command": "\"${BRAIN_BIN}\" hook session-start 2>/dev/null || true", "timeout": 10},
  {"id": "session-premises", "tool": "agy", "event": "SessionStart", "command": "\"${BRAIN_BIN}\" hook session-start --format agy 2>/dev/null || true", "timeout": 10},
  {"id": "session-premises", "tool": "opencode", "plugin": "hooks/opencode/session-premises.js", "linkName": "brain-session-premises.js"}
]
`

const (
	installTotal   = 16
	uninstallTotal = 9
)

func TestMain(m *testing.M) {
	if os.Getenv("BRAIN_STUB") == "claude" {
		os.Exit(claudeStub(os.Args[1:]))
	}
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	wd, _ := os.Getwd()
	repo = filepath.Dir(filepath.Dir(wd))
	testBin, _ = os.Executable()
	dir, err := os.MkdirTemp("", "brain-bin-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	brainBin = filepath.Join(dir, "brain")
	build := exec.Command("go", "build", "-o", brainBin, "./cmd/brain")
	build.Dir = repo
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintln(os.Stderr, string(out))
		return 1
	}
	return m.Run()
}

// claudeStub keeps the user MCP servers in ~/.claude.json, as Claude Code does, so a second
// install sees them. remove fails for a server that is not there.
func claudeStub(args []string) int {
	path := filepath.Join(os.Getenv("HOME"), ".claude.json")
	config := object{}
	if text, found, _ := readOptional(path); found {
		config, _ = parseObject(path, text)
	}
	servers, _ := config.get("mcpServers").(object)
	switch args[1] {
	case "add-json":
		v, _ := parseJSON("arg", args[5])
		servers = servers.with(args[4], v)
	case "remove":
		if servers.get(args[4]) == nil {
			return 1
		}
		servers = servers.without(args[4])
	}
	config = config.with("mcpServers", servers)
	if err := os.WriteFile(path, []byte(compactJSON(config)), 0o600); err != nil {
		return 2
	}
	return 0
}

// A stub writes its name and arguments to STUB_LOG. It exits 1 when STUB_FAIL is its name and
// its second argument, such as "claude add-json".
const stub = `#!/bin/sh
echo "$(basename "$0") $*" >> "$STUB_LOG"
if [ "$STUB_FAIL" = "$(basename "$0") $2" ]; then
  exit 1
fi
`

type box struct {
	t                            *testing.T
	base, root, home, stubs, log string
}

var noTools = []string{}

var defaultTools = []string{"claude", "gopls", "buf", "typescript-language-server", "ty", "npx"}

// notCopied names what the copy of the repo skips: large, generated, or not part of a release.
var notCopied = []string{"node_modules", ".git", ".agents/linked", ".claude", "internal", "cmd", "site", "lib", "scripts", "bin", "docs"}

func sandbox(t *testing.T, tools ...string) *box {
	t.Helper()
	if tools == nil {
		tools = defaultTools
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := &box{t: t, base: base, root: filepath.Join(base, "repo"), home: filepath.Join(base, "home"),
		stubs: filepath.Join(base, "stubs"), log: filepath.Join(base, "stubs.log")}
	copyRepo(t, b.root)
	if err := os.Link(brainBin, filepath.Join(b.root, "brain")); err != nil {
		t.Fatal(err)
	}
	mkdir(t, filepath.Join(b.home, ".codex"))
	mkdir(t, b.stubs)
	for _, tool := range tools {
		b.addTool(tool, "")
	}
	t.Setenv("HOME", b.home)
	t.Setenv("PATH", b.stubs+":/usr/bin:/bin")
	t.Setenv("STUB_LOG", b.log)
	t.Setenv("STUB_FAIL", "")
	t.Setenv("BRAIN_ROOT", b.root)
	t.Setenv("BRAIN_HOME", "")
	t.Setenv("BRAIN_BIN_DIR", "")
	t.Setenv("NO_COLOR", "")
	return b
}

func copyRepo(t *testing.T, dest string) {
	t.Helper()
	err := filepath.WalkDir(repo, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(repo, path)
		if slices.Contains(notCopied, rel) && d.IsDir() {
			return filepath.SkipDir
		}
		if slices.Contains(notCopied, rel) {
			return nil
		}
		to := filepath.Join(dest, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(to, 0o755)
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(target, to)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, _ := d.Info()
		return os.WriteFile(to, data, info.Mode().Perm())
	})
	if err != nil {
		t.Fatal(err)
	}
}

// addTool writes text, the logging stub, or the claude stub as tool.
func (b *box) addTool(tool, text string) {
	if text == "" {
		text = stub
	}
	if tool == "claude" && text == stub {
		text = stub + `BRAIN_STUB=claude exec "` + testBin + `" "$@"` + "\n"
	}
	if err := os.WriteFile(filepath.Join(b.stubs, tool), []byte(text), 0o755); err != nil {
		b.t.Fatal(err)
	}
}

type result struct {
	code        int
	stdout, err string
}

func (r result) out() string { return r.stdout + r.err }

func call(cmd func([]string, io.Writer, io.Writer) (int, error), flags ...string) result {
	var out, errOut bytes.Buffer
	code, err := cmd(flags, &out, &errOut)
	if err != nil {
		errOut.WriteString(err.Error() + "\n")
	}
	return result{code, out.String(), errOut.String()}
}

func (b *box) install(flags ...string) result { return call(RunInstall, flags...) }

func (b *box) uninstall(flags ...string) result { return call(RunUninstall, flags...) }

func (b *box) installOK(flags ...string) result {
	b.t.Helper()
	r := b.install(flags...)
	if r.code != 0 {
		b.t.Fatalf("install exit %d:\n%s", r.code, r.out())
	}
	return r
}

func (b *box) uninstallOK(flags ...string) result {
	b.t.Helper()
	r := b.uninstall(flags...)
	if r.code != 0 {
		b.t.Fatalf("uninstall exit %d:\n%s", r.code, r.out())
	}
	return r
}

type boxPaths struct {
	skills                                                     []string
	agents, bin, lsp, settings                                 string
	codexConfig, codexHooks, codexAgents, receipt, profile, oc string
	plugin                                                     string
}

func (b *box) paths() boxPaths {
	h := b.home
	return boxPaths{
		skills:      []string{filepath.Join(h, ".claude", "skills"), filepath.Join(h, ".agents", "skills")},
		agents:      filepath.Join(h, ".claude", "agents"),
		bin:         filepath.Join(h, ".local", "bin", "brain"),
		lsp:         filepath.Join(h, ".claude", "skills", "brain-lsp"),
		settings:    filepath.Join(h, ".claude", "settings.json"),
		codexConfig: filepath.Join(h, ".codex", "config.toml"),
		codexHooks:  filepath.Join(h, ".codex", "hooks.json"),
		codexAgents: filepath.Join(h, ".codex", "AGENTS.md"),
		receipt:     filepath.Join(h, ".local", "share", "agent-brain", "installed.txt"),
		profile:     filepath.Join(h, ".local", "share", "agent-brain", "chrome-profiles"),
		oc:          filepath.Join(h, ".config", "opencode"),
		plugin:      filepath.Join(h, ".config", "opencode", "plugins", "brain-session-premises.js"),
	}
}

func (b *box) brainHome() string {
	return filepath.Join(b.home, ".local", "share", "agent-brain", "home")
}

func write(t *testing.T, path, text string) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	mkdir(t, filepath.Dir(link))
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func readText(path string) string {
	data, _ := os.ReadFile(path)
	return string(data)
}

func readlink(t *testing.T, path string) string {
	t.Helper()
	target, err := os.Readlink(path)
	if err != nil {
		t.Fatal(err)
	}
	return target
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func countLines(text, pattern string) int {
	re := regexp.MustCompile(pattern)
	n := 0
	for _, l := range strings.Split(text, "\n") {
		if re.MatchString(l) {
			n++
		}
	}
	return n
}

func has(t *testing.T, text, want string) {
	t.Helper()
	if !strings.Contains(text, want) {
		t.Errorf("missing %q in:\n%s", want, text)
	}
}

func hasNot(t *testing.T, text, unwanted string) {
	t.Helper()
	if strings.Contains(text, unwanted) {
		t.Errorf("unexpected %q in:\n%s", unwanted, text)
	}
}

func match(t *testing.T, text, pattern string) {
	t.Helper()
	if !regexp.MustCompile(pattern).MatchString(text) {
		t.Errorf("no match for %s in:\n%s", pattern, text)
	}
}

func noMatch(t *testing.T, text, pattern string) {
	t.Helper()
	if regexp.MustCompile(pattern).MatchString(text) {
		t.Errorf("unexpected match for %s in:\n%s", pattern, text)
	}
}

func skillDirs(t *testing.T, dir string) []string {
	var out []string
	for _, name := range names(t, dir) {
		if exists(filepath.Join(dir, name, "SKILL.md")) {
			out = append(out, name)
		}
	}
	return out
}

func agentNames(t *testing.T, root string) []string {
	var out []string
	for _, name := range names(t, filepath.Join(root, "agents")) {
		if strings.HasSuffix(name, ".md") {
			out = append(out, strings.TrimSuffix(name, ".md"))
		}
	}
	return out
}

// expectedSkills lists each skill link that the install makes in one folder.
func expectedSkills(t *testing.T, root string) []string {
	all := skillDirs(t, filepath.Join(root, "skills", "active"))
	for _, name := range skillDirs(t, filepath.Join(root, ".agents", "skills")) {
		all = append(all, "brain-tp-"+name)
	}
	all = append(all, agentNames(t, root)...)
	slices.Sort(all)
	return slices.Compact(all)
}

func assertSteps(t *testing.T, stdout string, total int) {
	t.Helper()
	last := -1
	for i := 1; i <= total; i++ {
		at := strings.Index(stdout, fmt.Sprintf("[%d/%d] ", i, total))
		if at <= last {
			t.Fatalf("step %d/%d is missing or out of order:\n%s", i, total, stdout)
		}
		last = at
	}
	hasNot(t, stdout, fmt.Sprintf("[%d/%d]", total+1, total))
}

func sorted(list []string) []string {
	out := slices.Clone(list)
	slices.Sort(out)
	return out
}

func equal(t *testing.T, got, want any) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// otherProject is a project that Codex trusts and that is not a brain root. It does not exist.
const otherProject = "/nowhere/other-app"

// addTrust appends the Codex trust of each dir and of each hook key, in the form Codex writes.
func addTrust(t *testing.T, path string, dirs []string, hooks ...string) {
	var tables []string
	for _, dir := range dirs {
		tables = append(tables, `[projects."`+dir+`"]`+"\n"+`trust_level = "trusted"`+"\n")
	}
	for _, key := range hooks {
		tables = append(tables, `[hooks.state."`+key+`"]`+"\n"+`trusted_hash = "sha256:x"`+"\n")
	}
	write(t, path, readText(path)+"\n"+strings.Join(tables, "\n"))
}

func TestInstallSetsUpEveryTool(t *testing.T) {
	b := sandbox(t)
	p := b.paths()
	r := b.installOK()

	assertSteps(t, r.stdout, installTotal)
	hasNot(t, r.out(), "\033[")
	skills := expectedSkills(t, b.root)
	equal(t, sorted(names(t, p.skills[0])), sorted(append(slices.Clone(skills), "brain-lsp")))
	equal(t, sorted(names(t, p.skills[1])), skills)
	for _, dir := range p.skills {
		for _, name := range skills {
			if _, err := os.Stat(filepath.Join(dir, name, "SKILL.md")); err != nil {
				t.Error(err)
			}
		}
	}
	has(t, r.stdout, fmt.Sprintf("✓ added %d skill links in ~/.claude/skills and ~/.agents/skills\n", len(skills)*2))
	equal(t, readlink(t, p.lsp), filepath.Join(b.root, "plugins", "brain-lsp"))
	has(t, r.stdout, "✓ added ~/.claude/skills/brain-lsp\n")
	hasNot(t, r.out(), "not found, so")
	agents := agentNames(t, b.root)
	var agentFiles []string
	for _, a := range agents {
		agentFiles = append(agentFiles, a+".md")
	}
	equal(t, sorted(names(t, p.agents)), sorted(agentFiles))
	equal(t, readlink(t, p.bin), filepath.Join(b.root, "brain"))
	if !exists(p.profile) {
		t.Error("no profile")
	}

	settings := read(t, p.settings)
	has(t, settings, `"command": "\"`+p.bin+`\" hook session-start 2>/dev/null || true"`)
	has(t, settings, `"Bash(git commit:*)"`)
	has(t, read(t, p.codexHooks), "hook session-start")
	for _, name := range serverNames {
		match(t, read(t, p.codexConfig), `(?m)^\[mcp_servers\.`+name+`\]$`)
	}
	has(t, read(t, p.codexConfig), `command = "`+p.bin+`"`)
	hasNot(t, read(t, p.codexConfig), "BRAIN_ROOT")
	has(t, read(t, p.codexAgents), "<!-- brain:start -->")

	log := readText(b.log)
	for _, name := range serverNames {
		match(t, log, `(?m)^claude mcp add-json -s user `+name+` \{`)
		has(t, r.stdout, "✓ added MCP server "+name+" to Claude Code\n")
	}
	has(t, readText(filepath.Join(b.home, ".claude.json")), `"brain-premises":{"type":"stdio","command":"`+p.bin+`","args":["mcp"]}`)

	receipt := read(t, p.receipt)
	equal(t, strings.Split(receipt, "\n")[0], "root\t"+b.root+"\t"+buildinfo.Version)
	match(t, receipt, "(?m)^mcp\tbrain-premises\tclaude$")
	summary := fmt.Sprintf("agents %d, bin 1, deny 1, guard 1, hook 2, instructions 1, mcp 4, skills %d", len(agents), len(skills)*2+1)
	has(t, r.stdout, "✓ Installed: "+summary+"\n")
	run := strings.Replace(strings.Replace(summary, "guard 1, ", "guard 1, home 1, ", 1), "mcp 4, ", "mcp 4, profile 1, ", 1)
	has(t, r.stdout, "  This run: added "+run+"\n")
	match(t, r.stdout, `(?m)^\[1/16\] Check tools: git version \S+`)
	match(t, r.stdout, `(?m)^  1\. Review the starter premises with brain premise list --status candidate`)
	match(t, r.stdout, `(?m)^  3\. Start a new Claude Code, Codex, OpenCode, or agy session`)
	match(t, r.stdout, `(?m)^  4\. In Codex, trust the new hook once in /hooks\.$`)
	noMatch(t, r.stdout, `OpenCode config|opencode/AGENTS\.md`)
	equal(t, countLines(r.out(), "is not in PATH"), 2)
	has(t, r.out(), `export PATH="`+filepath.Join(b.home, ".local", "bin")+`:$PATH"`)
	has(t, r.stdout, "- skipped OpenCode agents (OpenCode is not installed)")
	has(t, r.stdout, "- skipped ~/.config/opencode/plugins/brain-session-premises.js (OpenCode is not installed)")
}

func TestInstallTwiceChangesNothing(t *testing.T) {
	b := sandbox(t)
	p := b.paths()
	b.installOK()
	files := []string{p.settings, p.codexConfig, p.codexHooks, p.codexAgents, p.receipt}
	var before []string
	for _, f := range files {
		before = append(before, readText(f))
	}

	r := b.installOK()

	for i, f := range files {
		equal(t, readText(f), before[i])
	}
	noMatch(t, r.stdout, `✓ (added|updated|removed)`)
	for _, name := range []string{
		"Link the code intelligence plugin",
		"Link brain and third-party skills",
		"Create the Chrome profile directory",
		"Register MCP servers in Claude Code",
		"Ask before git commit, push, and destructive git commands",
		"Register MCP servers in Codex",
		"Remove the Codex trust of a moved checkout",
		"Add the brain instructions to Codex",
	} {
		has(t, r.stdout, "] "+name+": no change\n")
	}
	match(t, r.stdout, `(?m)^  This run: no change$`)
	hasNot(t, r.stdout, "Next:")
	equal(t, strings.Count(readText(b.log), "add-json"), 2)
}

func TestInstallAndUninstallKeepUserConfig(t *testing.T) {
	b := sandbox(t)
	p := b.paths()
	userSettings := `{
  "model": "opus",
  "permissions": {
    "ask": [
      "Bash(rm:*)"
    ]
  },
  "hooks": {
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "my-hook"
          }
        ]
      }
    ]
  }
}
`
	userToml := "[mcp_servers.mine]\ncommand = \"mine\"\n"
	userAgents := "# My rules\n"
	write(t, p.settings, userSettings)
	write(t, p.codexConfig, userToml)
	write(t, p.codexAgents, userAgents)

	b.installOK()

	settings := read(t, p.settings)
	match(t, settings, `^\{\n  "model": "opus",\n  "permissions"`)
	has(t, settings, `"Bash(rm:*)",`)
	match(t, settings, `(?s)my-hook.*hook session-start`)
	if !exists(p.settings + ".brain-bak") {
		t.Error("no backup")
	}
	if !strings.HasPrefix(read(t, p.codexConfig), userToml) || !strings.HasPrefix(read(t, p.codexAgents), userAgents) {
		t.Error("the user config is not first")
	}

	b.uninstallOK()

	equal(t, read(t, p.settings), userSettings)
	equal(t, read(t, p.codexConfig), userToml)
	equal(t, read(t, p.codexAgents), userAgents)
}

func TestInstallRemovesStaleLinksAndKeepsForeignEntries(t *testing.T) {
	b := sandbox(t)
	p := b.paths()
	claudeSkills := p.skills[0]
	// Left by an older version: a skill and an agent that this root no longer has.
	symlink(t, filepath.Join(b.root, "skills", "active", "brain-gone"), filepath.Join(claudeSkills, "brain-gone"))
	symlink(t, filepath.Join(b.root, "agents", "brain-old.md"), filepath.Join(p.agents, "brain-old.md"))
	write(t, p.receipt, "root\t"+b.root+"\nagents\tbrain-dropped\t"+filepath.Join(p.agents, "brain-dropped.md")+"\n")
	// Owned by the user or by another install.
	write(t, filepath.Join(claudeSkills, "brain-next", "SKILL.md"), "mine")
	symlink(t, "/elsewhere/skill", filepath.Join(claudeSkills, "other-tool"))
	write(t, filepath.Join(p.agents, "mine.md"), "mine")

	r := b.installOK()

	if exists(filepath.Join(claudeSkills, "brain-gone")) || exists(filepath.Join(p.agents, "brain-old.md")) {
		t.Error("a stale link stays")
	}
	has(t, r.stdout, "✓ removed 1 skill link in ~/.claude/skills and ~/.agents/skills\n")
	has(t, r.stdout, "✓ removed ~/.claude/agents/brain-old.md\n")
	hasNot(t, r.stdout, "brain-dropped")
	equal(t, read(t, filepath.Join(claudeSkills, "brain-next", "SKILL.md")), "mine")
	has(t, r.stdout, "- skipped ~/.claude/skills/brain-next (not a brain link)\n")
	equal(t, readlink(t, filepath.Join(claudeSkills, "other-tool")), "/elsewhere/skill")
	equal(t, read(t, filepath.Join(p.agents, "mine.md")), "mine")
	has(t, r.stdout, fmt.Sprintf("✓ added %d skill links in", len(expectedSkills(t, b.root))*2-1))
}

func TestInstallLinksOpenCodeWhenInstalled(t *testing.T) {
	b := sandbox(t)
	p := b.paths()
	mkdir(t, p.oc)

	r := b.installOK()

	agents := agentNames(t, b.root)
	dir := filepath.Join(p.oc, "agents")
	equal(t, len(names(t, dir)), len(agents))
	for _, name := range agents {
		match(t, read(t, filepath.Join(dir, name+".md")), `(?m)^mode: subagent$`)
	}
	equal(t, readlink(t, p.plugin), filepath.Join(b.root, "hooks", "opencode", "session-premises.js"))
	has(t, r.stdout, "✓ added ~/.config/opencode/plugins/brain-session-premises.js\n")
	hasNot(t, r.stdout, "OpenCode is not installed")
	has(t, r.stdout, ". Add brain-premises and chrome-devtools from mcp/snippets/ to the OpenCode config")
	has(t, r.stdout, ". Paste templates/agent-instructions.md into ~/.config/opencode/AGENTS.md")
	match(t, r.stdout, `(?m)\. Add the lsp block from docs/integrations.md to the OpenCode config in your dotfiles\.$`)
	has(t, r.stdout, fmt.Sprintf("✓ Installed: agents %d, bin 1, deny 1, guard 1, hook 3,", len(agents)*2))
}

func TestInstallWithoutClaudeWarns(t *testing.T) {
	b := sandbox(t, "typescript-language-server", "npx")

	r := b.installOK()

	equal(t, countLines(r.out(), "claude not found"), 2)
	noMatch(t, read(t, b.paths().receipt), "(?m)\tclaude$")
	has(t, r.stdout, ", mcp 2, ")
}

func TestInstallWithoutLanguageServers(t *testing.T) {
	b := sandbox(t, "claude", "npm", "uv", "npx")

	r := b.installOK()

	equal(t, countLines(r.out(), "gopls not found, so Go files get no language server"), 2)
	equal(t, countLines(r.out(), `buf not found, so \.proto files get no language server`), 2)
	if !exists(b.paths().lsp) {
		t.Error("the plugin link does not need the servers")
	}
	log := readText(b.log)
	has(t, log, "npm install -g --no-audit --no-fund --loglevel=error typescript-language-server typescript@6\n")
	has(t, r.stdout, "✓ added typescript-language-server and typescript@6 with npm install -g\n")
	has(t, log, "uv tool install --quiet ty\n")
	has(t, r.stdout, "✓ added ty with uv tool install\n")
	b.uninstallOK()
	noMatch(t, strings.TrimPrefix(readText(b.log), log), `(?m)^(npm|uv) `)
}

func TestInstallWarnsWithoutUv(t *testing.T) {
	b := sandbox(t, "claude", "gopls", "buf", "typescript-language-server", "npx")
	equal(t, countLines(b.installOK().out(), "uv not found, so the install cannot add ty"), 2)
}

func TestInstallWarnsWhenUvFails(t *testing.T) {
	b := sandbox(t, "claude", "uv", "gopls", "buf", "typescript-language-server", "npx")
	t.Setenv("STUB_FAIL", "uv install")
	equal(t, countLines(b.installOK().out(), "uv tool install ty failed, so Python files get no language server"), 2)
}

func TestInstallWarnsWhenNpmGlobalFails(t *testing.T) {
	b := sandbox(t, "claude", "npm", "uv", "gopls", "buf", "npx")
	t.Setenv("STUB_FAIL", "npm -g")
	has(t, b.installOK().stdout, "! npm install -g failed, so TypeScript files get no language server.")
}

func TestInstallWarnsWithoutNpx(t *testing.T) {
	b := sandbox(t, "claude", "gopls", "buf", "typescript-language-server", "ty")
	r := b.installOK()
	equal(t, countLines(r.out(), "npx not found, so the chrome-devtools MCP server"), 2)
	match(t, r.stdout, `(?m)^\[1/16\] Check tools\n  ✓ git version`)
}

func TestInstallStopsWithoutGit(t *testing.T) {
	b := sandbox(t)
	t.Setenv("PATH", b.stubs)

	r := b.install()

	equal(t, r.code, 1)
	has(t, r.err, "✗ git not found. Install git.\n")
	has(t, r.err, "✗ Step 1/16 failed: Check tools\n")
	has(t, r.err, "run brain install again")
	equal(t, names(t, b.home), []string{".codex"})
	equal(t, readText(b.log), "")
}

func TestInstallKeepsAFileWhereALinkGoes(t *testing.T) {
	b := sandbox(t)
	file := filepath.Join(b.paths().agents, agentNames(t, b.root)[0]+".md")
	write(t, file, "mine\n")

	r := b.installOK()

	equal(t, read(t, file), "mine\n")
	equal(t, countLines(r.out(), regexp.QuoteMeta(file)+" exists and is not a link, so the install keeps it"), 2)
}

func TestInstallVerifiesWithoutTheBinOfTheUser(t *testing.T) {
	b := sandbox(t)
	bin := b.paths().bin
	write(t, bin, "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}

	b.installOK()

	equal(t, read(t, bin), "#!/bin/sh\nexit 1\n")
}

func TestChromeDevtoolsOfTheUserStays(t *testing.T) {
	b := sandbox(t)
	config := filepath.Join(b.home, ".claude.json")
	write(t, config, `{"mcpServers":{"chrome-devtools":{"type":"stdio","command":"mine","args":[]}}}`)

	has(t, b.installOK().out(), "Claude Code has another MCP server named chrome-devtools, so the install keeps it")
	b.uninstallOK()

	noMatch(t, readText(b.log), `(?m)^claude mcp (remove|add-json) -s user chrome-devtools`)
	has(t, read(t, config), `"chrome-devtools":{"type":"stdio","command":"mine","args":[]}`)
}

func TestInstallNamesTheFailedStep(t *testing.T) {
	b := sandbox(t)
	t.Setenv("STUB_FAIL", "claude add-json")

	r := b.install()

	equal(t, r.code, 1)
	has(t, r.err, "✗ Step 8/16 failed: Register MCP servers in Claude Code\n")
	has(t, r.err, "Each step is safe to run again")
	hasNot(t, r.stdout, "[9/16]")
	if exists(b.paths().receipt) {
		t.Error("a receipt after a failure")
	}
}

func TestInstallNamesBrokenSettings(t *testing.T) {
	b := sandbox(t)
	p := b.paths()
	write(t, p.settings, "{")

	r := b.install()

	equal(t, r.code, 1)
	has(t, r.err, "~/.claude/settings.json is not valid JSON")
	has(t, r.err, "✗ Step 8/16 failed: Register MCP servers in Claude Code\n")
	equal(t, read(t, p.settings), "{")
}

func TestInstallStopsOnMissingSkill(t *testing.T) {
	for _, c := range []struct {
		name, fix string
		dev       bool
	}{{"release", "brain update --apply", false}, {"dev", "brain skills sync", true}} {
		t.Run(c.name, func(t *testing.T) {
			b := sandbox(t)
			if c.dev {
				write(t, filepath.Join(b.root, ".git", "HEAD"), "ref: refs/heads/main\n")
			}
			name := skillDirs(t, filepath.Join(b.root, ".agents", "skills"))[0]
			if err := os.RemoveAll(filepath.Join(b.root, ".agents", "skills", name)); err != nil {
				t.Fatal(err)
			}

			r := b.install()

			equal(t, r.code, 1)
			has(t, r.err, "missing third-party skills: ")
			has(t, r.err, name)
			has(t, r.err, ". Run: "+c.fix+"\n")
			has(t, r.err, "✗ Step 16/16 failed: Verify\n")
		})
	}
}

func TestInstallStopsWithoutLinkTargets(t *testing.T) {
	b := sandbox(t)
	if err := os.Remove(filepath.Join(b.root, "mcp", "link-targets.txt")); err != nil {
		t.Fatal(err)
	}

	r := b.install()

	equal(t, r.code, 1)
	has(t, r.err, "✗ missing mcp/link-targets.txt. It lists the skill folders")
	has(t, r.err, "✗ Step 5/16 failed: Link brain and third-party skills\n")
	equal(t, names(t, filepath.Join(b.home, ".claude", "skills")), []string{"brain-lsp"})

	u := b.uninstall()
	equal(t, u.code, 1)
	has(t, u.err, "✗ Step 1/9 failed: Remove links\n")
}

func TestInstallWithBinDirOnPath(t *testing.T) {
	b := sandbox(t)
	bin := filepath.Join(b.base, "bin")
	targets := filepath.Join(b.root, "mcp", "link-targets.txt")
	write(t, targets, "\n"+read(t, targets)+"   \n\n")
	t.Setenv("BRAIN_BIN_DIR", bin)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	r := b.installOK()

	assertSteps(t, r.stdout, installTotal)
	equal(t, readlink(t, filepath.Join(bin, "brain")), filepath.Join(b.root, "brain"))
	if exists(b.paths().bin) {
		t.Error("a link in the default bin dir")
	}
	hasNot(t, r.out(), "is not in PATH")
	match(t, read(t, b.paths().receipt), "(?m)^bin\tbrain\t"+regexp.QuoteMeta(filepath.Join(bin, "brain"))+"$")
	has(t, read(t, b.paths().settings), `\"`+filepath.Join(bin, "brain")+`\" hook session-start`)
	has(t, r.stdout, "skill links in ~/.claude/skills and ~/.agents/skills\n")
	equal(t, sorted(names(t, b.base)), []string{"bin", "home", "repo", "stubs", "stubs.log"})
}

func TestUninstallRemovesWhatInstallAdded(t *testing.T) {
	b := sandbox(t)
	p := b.paths()
	mkdir(t, p.oc)
	b.installOK()
	logBefore := readText(b.log)

	r := b.uninstallOK()

	assertSteps(t, r.stdout, uninstallTotal)
	skills := expectedSkills(t, b.root)
	agents := agentNames(t, b.root)
	has(t, r.stdout, fmt.Sprintf("✓ removed %d skill links\n", len(skills)*2+1))
	has(t, r.stdout, fmt.Sprintf("✓ removed %d agent links\n", len(agents)*2))
	has(t, r.stdout, "✓ removed ~/.local/bin/brain\n")
	has(t, r.stdout, "✓ removed session premises hook from ~/.claude/settings.json\n")
	has(t, r.stdout, "✓ removed git confirmation rules from ~/.claude/settings.json\n")
	has(t, r.stdout, "✓ removed brain instructions from ~/.codex/AGENTS.md\n")
	has(t, r.stdout, fmt.Sprintf("✓ Removed: agents %d, bin 1, deny 1, guard 1, hook 3, instructions 1, mcp 4, skills %d\n", len(agents)*2, len(skills)*2+1))
	log := strings.TrimPrefix(readText(b.log), logBefore)
	for _, name := range serverNames {
		has(t, log, "claude mcp remove -s user "+name+"\n")
		has(t, r.stdout, "✓ removed MCP server "+name+" from Claude Code\n")
		has(t, r.stdout, "✓ removed MCP server "+name+" from ~/.codex/config.toml\n")
	}
	for _, dir := range append(slices.Clone(p.skills), p.agents, filepath.Join(p.oc, "agents")) {
		equal(t, names(t, dir), []string{})
	}
	for _, gone := range []string{p.bin, p.plugin, p.receipt, filepath.Join(b.root, ".agents", "linked")} {
		if exists(gone) {
			t.Error("stays: " + gone)
		}
	}
	noMatch(t, read(t, p.settings), `hook session-start|git commit`)
	hasNot(t, read(t, p.codexHooks), "hook session-start")
	hasNot(t, read(t, p.codexConfig), "mcp_servers.brain-premises")
	hasNot(t, read(t, p.codexAgents), "brain:start")
	if !exists(p.profile) || !exists(filepath.Join(b.root, "skills", "active")) {
		t.Error("the profile or the brain files are gone")
	}
	has(t, r.stdout, "\nKept:\n")
	has(t, r.stdout, "~/.local/share/agent-brain/chrome-profiles (Chrome test logins)\n")
	has(t, r.stdout, "~/.claude/settings.json.brain-bak (config copy from before the last brain edit)\n")
	has(t, r.stdout, `rm -rf "`+p.profile+`"`)
	has(t, r.stdout, "[9/9] Remove the config backups: kept 4 backups. Add --remove-backups to remove them\n")
	match(t, r.stdout, `(?m)^  brain uninstall --remove-backups$`)
}

func TestUninstallOnCleanHomeChangesNothing(t *testing.T) {
	b := sandbox(t, noTools...)
	targets := filepath.Join(b.root, "mcp", "link-targets.txt")
	write(t, targets, "\n"+read(t, targets)+"   \n\n")

	r := b.uninstallOK()

	for _, l := range []string{
		"[1/9] Remove links: no receipt",
		"[2/9] Remove MCP servers from Claude Code: claude not found. Skipped.",
		"[3/9] Remove the Codex trust: no change",
		"[4/9] Remove the session premises hooks: no change",
		"[8/9] Remove the generated copies: no change",
		"[9/9] Remove the config backups: no change",
		"✓ Nothing to remove.",
	} {
		has(t, r.stdout, l+"\n")
	}
	noMatch(t, r.stdout, `✓ (removed|updated)|brain-bak|To remove them too`)
	equal(t, names(t, b.home), []string{".codex"})
}

func TestUninstallWithoutReceiptFindsLinks(t *testing.T) {
	b := sandbox(t)
	p := b.paths()
	b.installOK()
	if err := os.Remove(p.receipt); err != nil {
		t.Fatal(err)
	}

	r := b.uninstallOK()

	has(t, r.stdout, "- no receipt\n")
	has(t, r.stdout, fmt.Sprintf("✓ removed %d skill links\n", len(expectedSkills(t, b.root))*2+1))
	has(t, r.stdout, fmt.Sprintf("✓ removed %d agent links\n", len(agentNames(t, b.root))))
	has(t, r.stdout, "✓ removed ~/.local/bin/brain\n")
	for _, dir := range append(slices.Clone(p.skills), p.agents) {
		equal(t, names(t, dir), []string{})
	}
}

func TestUninstallKeepsForeignEntries(t *testing.T) {
	b := sandbox(t, noTools...)
	p := b.paths()
	other := filepath.Join(b.base, "other")
	foreign := map[string]string{
		filepath.Join(p.skills[0], "brain-next"):     other + "/skills/active/brain-next",
		filepath.Join(p.agents, "brain-reviewer.md"): other + "/agents/brain-reviewer.md",
		p.bin: other + "/brain",
	}
	for link, target := range foreign {
		symlink(t, target, link)
		write(t, target, "")
	}
	mkdir(t, filepath.Join(p.skills[0], "mine"))
	write(t, p.receipt, "root\t"+other+"\nbin\tbrain\t"+p.bin+"\n")

	r := b.uninstallOK()

	has(t, r.stdout, "[1/9] Remove links: receipt belongs to "+other+". Skipped.\n")
	if !exists(p.receipt) || !exists(filepath.Join(p.skills[0], "mine")) {
		t.Error("the receipt or the folder of the user is gone")
	}
	for link, target := range foreign {
		equal(t, readlink(t, link), target)
	}
	hasNot(t, r.stdout, "✓ removed")
}

func TestUninstallRemovesLinksOfMovedCheckout(t *testing.T) {
	b := sandbox(t, noTools...)
	p := b.paths()
	gone := filepath.Join(b.base, "gone")
	dead := map[string]string{
		filepath.Join(p.skills[0], "brain-next"):     gone + "/skills/active/brain-next",
		filepath.Join(p.agents, "brain-reviewer.md"): gone + "/agents/brain-reviewer.md",
		p.bin:    gone + "/bin/brain.mjs",
		p.plugin: gone + "/hooks/opencode/session-premises.js",
	}
	mine := filepath.Join(p.skills[0], "mine")
	symlink(t, gone+"/mine", mine)
	for link, target := range dead {
		symlink(t, target, link)
	}

	r := b.uninstallOK()

	for link := range dead {
		if exists(link) {
			t.Error("stays: " + link)
		}
		has(t, r.stdout, "✓ removed "+strings.Replace(link, b.home, "~", 1)+"\n")
	}
	if !exists(mine) {
		t.Error("a dead link without the brain name is gone")
	}
}

func TestUninstallReportsUnregisteredServers(t *testing.T) {
	b := sandbox(t, "claude")
	t.Setenv("STUB_FAIL", "claude remove")

	r := b.uninstallOK()

	for _, name := range serverNames {
		has(t, r.stdout, "- "+name+" was not registered\n")
	}
}

func TestUninstallNamesBrokenSettings(t *testing.T) {
	b := sandbox(t, noTools...)
	p := b.paths()
	write(t, p.settings, "{")

	r := b.uninstall()

	equal(t, r.code, 1)
	has(t, r.err, "~/.claude/settings.json is not valid JSON")
	has(t, r.err, "✗ Step 2/9 failed: Remove MCP servers from Claude Code\n")
	equal(t, read(t, p.settings), "{")
}

func TestInstallDryRunChangesNothing(t *testing.T) {
	b := sandbox(t)

	r := b.installOK("--dry-run")

	assertSteps(t, r.stdout, installTotal)
	match(t, r.stdout, `(?m)^Dry run: nothing changes\.$`)
	has(t, r.stdout, "~ would add ~/.local/bin/brain\n")
	has(t, r.stdout, "~ would add MCP server brain-premises to Claude Code\n")
	has(t, r.stdout, "[15/16] Write the install receipt: skipped in a dry run\n")
	match(t, r.stdout, `\nDry run: would add agents \d+, bin 1, deny 1, guard 1, home 1, hook 2, instructions 1, mcp 4, profile 1, skills \d+\n`)
	equal(t, names(t, b.home), []string{".codex"})
	equal(t, readText(b.log), "")
	if exists(filepath.Join(b.root, ".agents", "linked")) {
		t.Error("a dry run wrote .agents/linked")
	}
}

func TestUninstallDryRunRemovesNothing(t *testing.T) {
	b := sandbox(t)
	p := b.paths()
	b.installOK()
	logBefore := readText(b.log)
	settings := read(t, p.settings)
	addTrust(t, p.codexConfig, []string{b.root})
	codex := read(t, p.codexConfig)

	r := b.uninstallOK("--dry-run")

	assertSteps(t, r.stdout, uninstallTotal)
	has(t, r.stdout, fmt.Sprintf("~ would remove %d skill links\n", len(expectedSkills(t, b.root))*2+1))
	has(t, r.stdout, "~ would remove MCP server brain-premises from Claude Code\n")
	has(t, r.stdout, "~ would remove trusted project "+b.root+" from ~/.codex/config.toml\n")
	match(t, r.stdout, `\nDry run: would remove agents \d+, bin 1, deny 1, guard 1, hook 2, instructions 1, mcp 4, skills \d+, trust 1\n`)
	equal(t, read(t, p.settings), settings)
	equal(t, read(t, p.codexConfig), codex)
	if !exists(p.receipt) || !exists(p.bin) {
		t.Error("a dry run removed the receipt or the bin link")
	}
	equal(t, readText(b.log), logBefore)
}

func TestCommandsPrintHelp(t *testing.T) {
	b := sandbox(t, noTools...)

	help := b.install("--help")
	equal(t, help.code, 0)
	has(t, help.stdout, "\nUsage: brain install [--dry-run] [--home DIR] [--home-repo URL] [--no-git-guard] [--no-codex] [--no-agy] [--no-lsp] [--help]\n")
	match(t, help.stdout, `(?m)^  BRAIN_BIN_DIR `)
	help = b.uninstall("-h")
	equal(t, help.code, 0)
	has(t, help.stdout, "\nUsage: brain uninstall [--dry-run] [--remove-backups] [--help]\n")
	for _, cmd := range []func(...string) result{b.install, b.uninstall} {
		bad := cmd("--nope")
		equal(t, bad.code, 1)
		equal(t, bad.err, "unknown flag --nope\n")
	}
	equal(t, names(t, b.home), []string{".codex"})
}

func (b *box) move() *box {
	moved := *b
	moved.root = filepath.Join(b.base, "moved")
	if err := os.Rename(b.root, moved.root); err != nil {
		b.t.Fatal(err)
	}
	b.t.Setenv("BRAIN_ROOT", moved.root)
	return &moved
}

func TestInstallAfterMoveReplacesLinks(t *testing.T) {
	b := sandbox(t)
	p := b.paths()
	b.installOK()
	moved := b.move()
	addTrust(t, p.codexConfig, []string{b.root, moved.root, otherProject})

	r := moved.installOK()

	match(t, r.stdout, `(?m)^The checkout moved from `+regexp.QuoteMeta(b.root)+`\. This install replaces its links\.$`)
	skills := expectedSkills(t, moved.root)
	has(t, r.stdout, fmt.Sprintf("✓ updated %d skill links in", len(skills)*2))
	has(t, r.stdout, "✓ removed trusted project "+b.root+" from ~/.codex/config.toml\n")
	match(t, r.stdout, fmt.Sprintf(`This run: updated agents %d, bin 1, skills \d+; removed trust 1\n`, len(agentNames(t, moved.root))))
	codex := read(t, p.codexConfig)
	hasNot(t, codex, `"`+b.root+`"`)
	for _, dir := range []string{moved.root, otherProject} {
		has(t, codex, `[projects."`+dir+`"]`)
	}
	equal(t, readlink(t, filepath.Join(p.skills[0], "brain-next")), filepath.Join(moved.root, "skills", "active", "brain-next"))
	equal(t, readlink(t, p.bin), filepath.Join(moved.root, "brain"))
	match(t, read(t, p.receipt), `^root\t`+regexp.QuoteMeta(moved.root)+`\t`)
}

func TestUninstallRemovesOrphanReceipt(t *testing.T) {
	b := sandbox(t)
	p := b.paths()
	b.installOK()
	moved := b.move()
	addTrust(t, p.codexConfig, []string{b.root, moved.root, otherProject}, p.codexHooks+":session_start:0:0")

	r := moved.uninstallOK()

	has(t, r.stdout, "- removed the receipt of "+b.root+", a checkout that is gone\n")
	for _, label := range []string{"trusted project " + moved.root, "trusted project " + b.root, "trust of the session premises hook"} {
		has(t, r.stdout, "✓ removed "+label+" from ~/.codex/config.toml\n")
	}
	codex := read(t, p.codexConfig)
	noMatch(t, codex, `hooks\.state\.|(?s)trust_level.*trust_level`)
	has(t, codex, `[projects."`+otherProject+`"]`)
	for _, dir := range p.skills {
		equal(t, names(t, dir), []string{})
	}
	if exists(p.receipt) || exists(p.bin) {
		t.Error("the receipt or the bin link stays")
	}
}

func TestInstallSkipsOpenCodeStepsWhenDone(t *testing.T) {
	b := sandbox(t)
	p := b.paths()
	write(t, filepath.Join(p.oc, "opencode.json"), `{ "mcp": { "brain-premises": {} }, "lsp": { "ts": { "command": ["/brain/plugins/brain-lsp/scripts/ts-lsp.sh"] } } }`+"\n")
	write(t, filepath.Join(p.oc, "AGENTS.md"), setBlock("# mine\n", read(t, filepath.Join(b.root, "templates", "agent-instructions.md"))))

	noMatch(t, b.installOK().stdout, `OpenCode config|opencode/AGENTS\.md`)
}

func TestUninstallRemovesBackupsOnRequest(t *testing.T) {
	b := sandbox(t)
	p := b.paths()
	b.installOK()
	userCopy := p.settings + ".bak"
	write(t, userCopy, "mine")
	var backups []string
	for _, f := range []string{p.settings, p.codexHooks, p.codexConfig, p.codexAgents} {
		backups = append(backups, f+".brain-bak")
	}
	b.uninstallOK()

	dry := b.uninstallOK("--dry-run", "--remove-backups")

	has(t, dry.stdout, "~ would remove ~/.claude/settings.json.brain-bak\n")
	has(t, dry.stdout, "\nDry run: would remove backups 4\n")
	for _, backup := range backups {
		if !exists(backup) {
			t.Error("a dry run removed " + backup)
		}
	}

	r := b.uninstallOK("--remove-backups")

	assertSteps(t, r.stdout, uninstallTotal)
	for _, backup := range backups {
		if exists(backup) {
			t.Error("stays: " + backup)
		}
		has(t, r.stdout, "✓ removed "+strings.Replace(backup, b.home, "~", 1)+"\n")
	}
	has(t, r.stdout, "✓ Removed: backups 4\n")
	noMatch(t, r.stdout, `(?m)config copy|--remove-backups$`)
	equal(t, read(t, userCopy), "mine")
}

func TestInstallCreatesHomeOnceAndUninstallKeepsIt(t *testing.T) {
	b := sandbox(t)
	home := b.brainHome()

	b.installOK()

	equal(t, read(t, filepath.Join(home, "brain.config.json")), read(t, filepath.Join(b.root, "templates", "home", "brain.config.json")))
	match(t, read(t, filepath.Join(home, ".gitignore")), `(?m)^memory/\*\*$`)
	if info, err := os.Stat(filepath.Join(home, ".git")); err != nil || !info.IsDir() {
		t.Error("no git repo in the home")
	}
	starters, _ := filepath.Glob(filepath.Join(home, "memory", "premises", "*.md"))
	if len(starters) < 10 {
		t.Errorf("only %d starters", len(starters))
	}
	for _, path := range starters {
		match(t, read(t, path), `(?m)^status: candidate$`)
	}

	// A second install keeps the home as the user left it.
	write(t, filepath.Join(home, "brain.config.json"), `{ "scopes": { "mine": { "roots": ["~/code"] } } }`+"\n")
	hasNot(t, b.installOK().stdout, "starter premise")
	has(t, read(t, filepath.Join(home, "brain.config.json")), `"mine"`)

	r := b.uninstallOK()
	if _, err := os.Stat(filepath.Join(home, "brain.config.json")); err != nil {
		t.Error(err)
	}
	match(t, r.stdout, `home/? \(brain home: your config, premises, notes, and skills\)`)
}

func TestInstallLinksHomeToFolder(t *testing.T) {
	b := sandbox(t)
	mine := filepath.Join(b.base, "my-home")

	b.installOK("--home", mine)

	equal(t, readlink(t, b.brainHome()), mine)
	if _, err := os.Stat(filepath.Join(mine, "brain.config.json")); err != nil {
		t.Error(err)
	}
}

func TestInstallSkipsOptionalParts(t *testing.T) {
	b := sandbox(t)
	p := b.paths()

	r := b.installOK("--no-git-guard", "--no-codex", "--no-lsp")

	has(t, r.stdout, "Ask before git commit, push, and destructive git commands: skipped (--no-git-guard)\n")
	has(t, r.stdout, "Register MCP servers in Codex: skipped (--no-codex)\n")
	has(t, r.stdout, "Link the code intelligence plugin: skipped (--no-lsp)\n")
	hasNot(t, readText(p.settings), "git push")
	for _, path := range []string{p.codexConfig, p.codexHooks, p.lsp} {
		if exists(path) {
			t.Error("exists: " + path)
		}
	}
}

func TestInstallSkipsCodexWhenMissing(t *testing.T) {
	b := sandbox(t)
	if err := os.RemoveAll(filepath.Join(b.home, ".codex")); err != nil {
		t.Fatal(err)
	}

	has(t, b.installOK().stdout, "Register MCP servers in Codex: skipped (Codex is not installed)\n")
	if exists(filepath.Join(b.home, ".codex")) {
		t.Error("the install made ~/.codex")
	}
}

func TestInstallUpdateAddsTemplateFoldersAndOffersStarters(t *testing.T) {
	b := sandbox(t)
	home := b.brainHome()
	b.installOK()
	if err := os.RemoveAll(filepath.Join(home, "flows")); err != nil {
		t.Fatal(err)
	}
	starters, _ := filepath.Glob(filepath.Join(home, "memory", "premises", "*.md"))
	if err := os.Remove(starters[0]); err != nil {
		t.Fatal(err)
	}

	r := b.installOK()

	has(t, r.stdout, "✓ added ~/.local/share/agent-brain/home/flows/.gitkeep\n")
	if !exists(filepath.Join(home, "flows", ".gitkeep")) {
		t.Error("no flows/.gitkeep")
	}
	has(t, r.stdout, "Run brain home starters to list 1 new starter premise, and add --apply")
}

func TestInstallAddsMissingChromeDevtoolsHomeConfig(t *testing.T) {
	b := sandbox(t)
	config := filepath.Join(b.brainHome(), "mcp", "chrome-devtools.json")
	template := read(t, filepath.Join(b.root, "templates", "home", "mcp", "chrome-devtools.json"))
	b.installOK()
	equal(t, read(t, config), template)
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}

	has(t, b.installOK().stdout, "✓ added ~/.local/share/agent-brain/home/mcp/chrome-devtools.json\n")
	equal(t, read(t, config), template)
}

func TestInstallKeepsChromeDevtoolsHomeConfig(t *testing.T) {
	b := sandbox(t)
	config := filepath.Join(b.brainHome(), "mcp", "chrome-devtools.json")
	b.installOK()
	mine := `{ "command": "npx", "args": ["mine"] }` + "\n"
	write(t, config, mine)

	hasNot(t, b.installOK().stdout, "chrome-devtools.json")
	equal(t, read(t, config), mine)
}

func TestInstallPrintsTheChangesSinceTheLastVersion(t *testing.T) {
	b := sandbox(t)
	old := buildinfo.Version
	buildinfo.Version = "0.4.1"
	t.Cleanup(func() { buildinfo.Version = old })
	b.installOK()
	p := b.paths()
	receipt := read(t, p.receipt)
	write(t, p.receipt, strings.Replace(receipt, "\t0.4.1\n", "\t0.0.1\n", 1))

	r := b.installOK()

	has(t, r.stdout, "\nUpdated the brain from 0.0.1 to 0.4.1:\n")
	match(t, r.stdout, `(?m)^  \* serve brain-premises with MCP SDK v2$`)
	match(t, read(t, p.receipt), `^root\t`+regexp.QuoteMeta(b.root)+`\t0\.4\.1\n`)
}

func gitAs(t *testing.T, cwd string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=test", "-c", "user.email=test@example.invalid"}, args...)...)
	cmd.Dir = cwd
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// homeRepo makes a bare git repo in the sandbox, with files in its first commit when given.
func homeRepo(t *testing.T, b *box, files map[string]string) string {
	bare := filepath.Join(b.base, "home-repo.git")
	gitAs(t, b.base, "init", "-q", "--bare", "-b", "main", bare)
	if files == nil {
		return bare
	}
	work := filepath.Join(b.base, "home-work")
	gitAs(t, b.base, "clone", "-q", bare, work)
	for rel, text := range files {
		write(t, filepath.Join(work, rel), text)
	}
	gitAs(t, work, "add", "-A")
	gitAs(t, work, "commit", "-q", "-m", "home")
	gitAs(t, work, "push", "-q", "origin", "HEAD:main")
	return bare
}

func origin(t *testing.T, dir string) string {
	out, err := exec.Command("git", "-C", dir, "remote", "get-url", "origin").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

const myRule = "---\nid: my-rule\ntext: \"My rule.\"\nstrength: always\nscope: \"*\"\nrepos:\n  - \"*\"\nstatus: active\n---\n"

func TestInstallClonesHomeRepo(t *testing.T) {
	b := sandbox(t)
	url := homeRepo(t, b, map[string]string{
		"brain.config.json":          `{ "scopes": { "mine": { "roots": ["~/code"] } } }` + "\n",
		"memory/premises/my-rule.md": myRule,
	})
	home := b.brainHome()

	r := b.installOK("--home-repo", url)

	has(t, r.stdout, "✓ added ~/.local/share/agent-brain/home, cloned from ")
	noMatch(t, r.stdout, `with \d+ starter premises as candidates`)
	has(t, read(t, filepath.Join(home, "brain.config.json")), `"mine"`)
	equal(t, read(t, filepath.Join(home, "memory", "premises", "my-rule.md")), myRule)
	equal(t, origin(t, home), url)

	hasNot(t, b.installOK("--home-repo", url).stdout, "cloned from")
}

func TestInstallFillsAnEmptyHomeRepo(t *testing.T) {
	b := sandbox(t)
	url := homeRepo(t, b, nil)
	home := b.brainHome()

	has(t, b.installOK("--home-repo", url).stdout, "starter premises as candidates")
	equal(t, read(t, filepath.Join(home, "brain.config.json")), read(t, filepath.Join(b.root, "templates", "home", "brain.config.json")))
	equal(t, origin(t, home), url)
}

func TestInstallStopsOnHomeWithAnotherOrigin(t *testing.T) {
	b := sandbox(t)
	b.installOK()
	url := homeRepo(t, b, nil)

	r := b.install("--home-repo", url)

	equal(t, r.code, 1)
	match(t, r.err, `its origin is not set, not .*home-repo\.git\. Move the folder, or run without --home-repo\.`)
}

func TestInstallLinksTheAgyPluginAndUninstallRemovesIt(t *testing.T) {
	b := sandbox(t)
	mkdir(t, filepath.Join(b.home, ".gemini"))
	link := filepath.Join(b.home, ".gemini", "config", "plugins", "brain")

	r := b.installOK()

	plugin := agyPluginDir(b.root)
	equal(t, readlink(t, link), plugin)
	has(t, r.stdout, "✓ added ~/.gemini/config/plugins/brain\n")
	has(t, read(t, filepath.Join(plugin, "hooks.json")), `"command": "\"`+b.paths().bin+`\" hook session-start --format agy 2>/dev/null || true"`)
	mcp := read(t, filepath.Join(plugin, "mcp_config.json"))
	match(t, mcp, `(?s)^\{\n  "mcpServers": \{\n    "brain-premises": \{\n      "command": .*"chrome-devtools"`)
	hasNot(t, mcp, `"type"`)
	if !slices.Contains(names(t, filepath.Join(plugin, "skills")), "brain-dod") {
		t.Error("no brain-dod skill in the plugin")
	}
	match(t, read(t, b.paths().receipt), "plugin\tagy\t")

	u := b.uninstallOK()
	if exists(link) {
		t.Error("the plugin link stays")
	}
	has(t, u.stdout, "✓ removed ~/.gemini/config/plugins/brain\n")
}

func TestInstallSkipsAgyWhenMissingOrNoAgy(t *testing.T) {
	b := sandbox(t)
	link := filepath.Join(b.home, ".gemini", "config", "plugins", "brain")

	has(t, b.installOK().stdout, "Add the brain plugin to agy: skipped (agy is not installed)")
	mkdir(t, filepath.Join(b.home, ".gemini"))
	has(t, b.installOK("--no-agy").stdout, "Add the brain plugin to agy: skipped (--no-agy)")
	if exists(link) {
		t.Error("a plugin link with --no-agy")
	}
}

// nodeInstall writes what the node version installed from a checkout that still exists: a
// receipt, a skill link into it, its hooks, and the Codex trust of its hook.
func nodeInstall(t *testing.T, b *box) (oldRoot, skillLink string) {
	p := b.paths()
	oldRoot = filepath.Join(b.base, "agent-brain")
	write(t, filepath.Join(oldRoot, "bin", "brain.mjs"), "")
	mkdir(t, filepath.Join(oldRoot, "skills", "active", "brain-next"))
	skillLink = filepath.Join(p.skills[0], "brain-next")
	symlink(t, filepath.Join(oldRoot, "skills", "active", "brain-next"), skillLink)
	symlink(t, filepath.Join(oldRoot, "bin", "brain.mjs"), p.bin)
	write(t, p.receipt, "root\t"+oldRoot+"\t0.4.1\nskills\tbrain-next\t"+skillLink+"\nbin\tbrain\t"+p.bin+"\n")
	hook := `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"node \"` + oldRoot + `/bin/session-premises.mjs\" 2>/dev/null || true","timeout":10}]}]}}`
	write(t, p.settings, hook)
	write(t, p.codexHooks, hook)
	write(t, p.codexConfig, "")
	addTrust(t, p.codexConfig, []string{oldRoot}, p.codexHooks+":session_start:0:0")
	return oldRoot, skillLink
}

func TestInstallReplacesTheNodeVersion(t *testing.T) {
	b := sandbox(t)
	p := b.paths()
	oldRoot, skillLink := nodeInstall(t, b)

	r := b.installOK()

	has(t, r.stdout, "The brain from "+oldRoot+" is installed. This install replaces it.\n")
	match(t, r.stdout, `\[3/16\] Link the brain command\n  ✓ removed ~/.claude/skills/brain-next\n  ✓ removed ~/.local/bin/brain\n  ✓ added ~/.local/bin/brain\n`)
	equal(t, readlink(t, skillLink), filepath.Join(b.root, "skills", "active", "brain-next"))
	for _, path := range []string{p.settings, p.codexHooks} {
		text := read(t, path)
		has(t, text, "hook session-start")
		hasNot(t, text, "session-premises.mjs")
		has(t, r.stdout, "✓ updated session premises hook in "+strings.Replace(path, b.home, "~", 1)+"\n")
	}
	has(t, r.stdout, "✓ removed trust of the old session premises hook from ~/.codex/config.toml\n")
	codex := read(t, p.codexConfig)
	hasNot(t, codex, "hooks.state")
	has(t, codex, `[projects."`+oldRoot+`"]`)
	match(t, read(t, p.receipt), `^root\t`+regexp.QuoteMeta(b.root)+`\t`)
}

func TestDryRunCountsNodeLinksAsFree(t *testing.T) {
	b := sandbox(t)
	_, skillLink := nodeInstall(t, b)

	r := b.installOK("--dry-run")

	hasNot(t, r.stdout, "not a brain link")
	equal(t, readlink(t, skillLink), filepath.Join(b.base, "agent-brain", "skills", "active", "brain-next"))
}

func TestUninstallRemovesTheNodeVersion(t *testing.T) {
	b := sandbox(t)
	p := b.paths()
	_, skillLink := nodeInstall(t, b)

	r := b.uninstallOK()

	has(t, r.stdout, "- removed the receipt of "+filepath.Join(b.base, "agent-brain")+", a node checkout that the brain binary replaces\n")
	for _, link := range []string{skillLink, p.bin} {
		if exists(link) {
			t.Error("stays: " + link)
		}
	}
	for _, path := range []string{p.settings, p.codexHooks} {
		hasNot(t, read(t, path), "session-premises.mjs")
	}
	hasNot(t, read(t, p.codexConfig), "hooks.state")
}

func TestInstallLinksAReleaseThroughCurrent(t *testing.T) {
	b := sandbox(t)
	p := b.paths()
	data := filepath.Join(b.home, ".local", "share", "agent-brain")
	release := filepath.Join(data, "releases", "1.0.0")
	mkdir(t, filepath.Dir(release))
	if err := os.Rename(b.root, release); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BRAIN_ROOT", release)
	b.root = release

	r := b.installOK()

	current := filepath.Join(data, "current")
	equal(t, readlink(t, current), release)
	equal(t, readlink(t, p.bin), filepath.Join(current, "brain"))
	has(t, r.stdout, "✓ added ~/.local/share/agent-brain/current\n")
	match(t, read(t, p.receipt), "(?m)^bin\tbrain\t"+regexp.QuoteMeta(p.bin)+"$")

	u := b.uninstallOK()
	has(t, u.stdout, "✓ removed ~/.local/bin/brain\n")
	if exists(p.bin) || len(names(t, p.skills[0])) > 0 {
		t.Error("a link stays")
	}
	equal(t, readlink(t, current), release)
}
