// Package install installs and uninstalls the brain for the agents, and keeps the install
// receipt.
package install

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/d0whc3r/agent-brain/internal/buildinfo"
	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/paths"
	"github.com/d0whc3r/agent-brain/internal/skills"
)

const installHelp = `Install or update the agent brain for the current user.
Safe to run again: each step changes only what differs from the last run.

Usage: brain install [--dry-run] [--home DIR] [--home-repo URL] [--no-git-guard] [--no-codex] [--no-agy] [--no-lsp] [--help]

  --dry-run        print what would change, and change nothing
  --home DIR       keep the brain home in DIR, and link ~/.local/share/agent-brain/home to it
  --home-repo URL  clone the brain home from your git repo when the home is empty
  --no-git-guard   skip the rules that ask before git commit, push, and destructive git commands
  --no-codex       skip the Codex MCP servers, hook, and instructions
  --no-agy         skip the brain plugin for agy (Antigravity CLI)
  --no-lsp         skip the code intelligence plugin and its language servers
  --help           print this help

It creates the brain home once, from templates/home: your config, premises, notes, flows, and
skills, with starter premises as candidates. With --home-repo, it clones the home instead, and
fills an empty repo from the template. It never pulls, and never changes a file of a home that
exists. docs/home.md describes the setup of a second machine and the sync.
It links the brain command, the code intelligence plugin, the skills, and the agents,
installs typescript-language-server with npm and ty with uv when they are missing, registers the
MCP servers in Claude Code and Codex, denies the chrome-devtools server of the ecc plugin in
Claude Code, adds the session premises hook and the git confirmation rules, and adds the brain
instructions to ~/.codex/AGENTS.md. It sets up Codex only when ~/.codex exists. It links the
brain plugin for agy into ~/.gemini/config/plugins only when ~/.gemini exists. After a move of
the brain, it removes the links and the Codex project trust of the old place, and it replaces
the links and the hooks of the node version. A changed config file keeps a .brain-bak copy. A
part that a --no- option skips keeps what an earlier install added.
brain uninstall removes all of it, except the brain home and the language servers that npm and
uv installed.

Environment:
  BRAIN_BIN_DIR   directory for the brain command (default: $HOME/.local/bin)
  NO_COLOR        print without colors
`

const installSteps = 16

// installer holds the options and the state that the install steps share.
type installer struct {
	*setup
	u          *ui
	binDir     string
	homeDir    string
	homeRepo   string
	noGitGuard bool
	noCodex    bool
	noAgy      bool
	noLSP      bool
	homeLink   string
	brainHome  string
	homeNew    bool
	homeCloned bool
	codexHook  bool
	old        *Receipt
	targets    []string
	// oldLinks holds the links of a replaced checkout that a dry run would remove, so the
	// skill step reports them as free.
	oldLinks map[string]bool
}

// RunInstall runs brain install.
func RunInstall(args []string, stdout, stderr io.Writer) (int, error) {
	f, err := cli.Parse(args, map[string]cli.Kind{
		"dry-run": cli.Bool, "home": cli.String, "home-repo": cli.String,
		"no-git-guard": cli.Bool, "no-codex": cli.Bool, "no-agy": cli.Bool, "no-lsp": cli.Bool,
	})
	if isHelp(err) {
		io.WriteString(stdout, installHelp)
		return 0, nil
	}
	if err != nil {
		return 1, err
	}
	if len(f.Pos) > 0 {
		return 1, cli.Usage("unknown option: " + f.Pos[0])
	}
	s, err := newSetup(f.Bool("dry-run"))
	if err != nil {
		return 2, err
	}
	in := &installer{
		setup: s, u: newUI(stdout, stderr, "brain install", installSteps, s.dryRun),
		binDir: filepath.Dir(s.bin), homeDir: f.Str("home"), homeRepo: f.Str("home-repo"),
		noGitGuard: f.Bool("no-git-guard"), noCodex: f.Bool("no-codex"), noAgy: f.Bool("no-agy"), noLSP: f.Bool("no-lsp"),
		homeLink: filepath.Join(dataDir(s.home), "home"), brainHome: paths.Home(),
	}
	if in.homeDir != "" && !filepath.IsAbs(in.homeDir) {
		if in.homeDir, err = filepath.Abs(in.homeDir); err != nil {
			return 2, err
		}
	}
	if err := in.run(); err != nil {
		in.u.failed(err)
		return 1, nil
	}
	return 0, nil
}

func isHelp(err error) bool {
	var usage *cli.UsageError
	return errors.As(err, &usage) && usage.Msg == ""
}

// newSetup finds the root, the home directory, and the brain command link. BRAIN_BIN_DIR
// moves the link.
func newSetup(dryRun bool) (*setup, error) {
	root, err := paths.Root()
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	binDir := os.Getenv("BRAIN_BIN_DIR")
	if binDir == "" {
		binDir = filepath.Join(home, ".local", "bin")
	}
	return &setup{home: home, root: strings.TrimSuffix(root, "/"), bin: filepath.Join(binDir, "brain"), dryRun: dryRun}, nil
}

func (in *installer) run() error {
	u := in.u
	fmt.Fprintf(u.out, "Installing the agent brain from %s\n", u.short(in.root))
	if in.dryRun {
		io.WriteString(u.out, "Dry run: nothing changes.\n")
	}
	old, err := ReadReceipt(ReceiptPath(in.home))
	if err != nil {
		return err
	}
	in.old = old
	if old != nil && old.Root != "" && old.Root != in.root {
		if exists(old.Root) {
			fmt.Fprintf(u.out, "The brain from %s is installed. This install replaces it.\n", u.short(old.Root))
		} else {
			fmt.Fprintf(u.out, "The checkout moved from %s. This install replaces its links.\n", u.short(old.Root))
		}
	}
	io.WriteString(u.out, "\n")
	steps := []struct {
		name string
		run  func() error
	}{
		{"Check tools", in.checkTools},
		{"Set up the brain home", in.setUpHome},
		{"Link the brain command", in.linkBrain},
		{"Link the code intelligence plugin", in.linkLSP},
		{"Link brain and third-party skills", in.linkSkills},
		{"Link agents", in.linkAllAgents},
		{"Create the Chrome profile directory", in.makeProfile},
		{"Register MCP servers in Claude Code", in.claudeMCP},
		{"Add the session premises hooks", in.addHooks},
		{"Ask before git commit, push, and destructive git commands", in.addGuard},
		{"Register MCP servers in Codex", in.codexMCP},
		{"Remove the Codex trust of a moved checkout", in.cleanTrust},
		{"Add the brain instructions to Codex", in.codexInstructions},
		{"Add the brain plugin to agy", in.agyPlugin},
		{"Write the install receipt", in.writeReceipt},
		{"Verify", in.verify},
	}
	for _, st := range steps {
		u.step(st.name)
		if err := st.run(); err != nil {
			return err
		}
	}
	u.endStep(false)
	return in.summary()
}

func hasTool(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func (in *installer) checkTools() error {
	out, err := exec.Command("git", "--version").Output()
	if err != nil {
		return fail("git not found. Install git.")
	}
	in.u.pass(strings.TrimSpace(string(out)))
	if !hasTool("npx") {
		in.u.warn("npx not found, so the chrome-devtools MCP server and the third-party skill commands cannot run. Install node, which brings npx.")
	}
	return nil
}

// linkOne points dest at source and records the change. A dry run changes nothing.
func (in *installer) linkOne(typ, source, dest string) error {
	current, _ := os.Readlink(dest)
	if current == source {
		return nil
	}
	if info, err := os.Lstat(dest); err == nil && info.Mode()&os.ModeSymlink == 0 {
		in.u.warn(dest + " exists and is not a link, so the install keeps it. Move it, then run brain install again.")
		return nil
	}
	if !in.dryRun {
		if err := replaceLink(source, dest); err != nil {
			return err
		}
	}
	status := "added"
	if current != "" {
		status = "updated"
	}
	in.u.change(status, typ, dest, 1)
	return nil
}

// newHome copies templates/home into an empty folder and starts a git repo there, so the user
// can commit the home and push it to a private remote.
func (in *installer) newHome(home string) error {
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	if err := os.CopyFS(home, os.DirFS(filepath.Join(in.root, "templates", "home"))); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(home, "gitignore"), filepath.Join(home, ".gitignore")); err != nil {
		return err
	}
	if exists(filepath.Join(home, ".git")) {
		return nil
	}
	return exec.Command("git", "-C", home, "init", "-q").Run()
}

// cloneHome clones --home-repo into an empty home, or checks that the home is a clone of it.
// The sync stays with the user: the install never pulls, so a conflict never stops it.
func (in *installer) cloneHome(home string) error {
	if entries, _ := os.ReadDir(home); len(entries) == 0 {
		if !in.dryRun {
			if out, err := exec.Command("git", "clone", "-q", in.homeRepo, home).CombinedOutput(); err != nil {
				return fmt.Errorf("git clone %s failed: %s", in.homeRepo, strings.TrimSpace(string(out)))
			}
		}
		in.u.change("added", "home", home+", cloned from "+in.homeRepo, 1)
		in.homeCloned = true
		return nil
	}
	out, _ := exec.Command("git", "-C", home, "remote", "get-url", "origin").Output()
	origin := strings.TrimSpace(string(out))
	if origin == in.homeRepo {
		return nil
	}
	if origin == "" {
		origin = "not set"
	}
	return fail(home + " exists, and its origin is " + origin + ", not " + in.homeRepo + ". Move the folder, or run without --home-repo.")
}

// homeIsEmpty reports whether home has nothing but .git, such as the clone of a new empty repo.
func homeIsEmpty(home string) bool {
	entries, _ := os.ReadDir(home)
	for _, e := range entries {
		if e.Name() != ".git" {
			return false
		}
	}
	return true
}

func (in *installer) setUpHome() error {
	home := in.homeLink
	if in.homeDir != "" {
		home = in.homeDir
	}
	if in.homeRepo != "" {
		if err := in.cloneHome(home); err != nil {
			return err
		}
	}
	// A dry run cannot see what a clone would bring, so it skips this check.
	if homeIsEmpty(home) && !(in.dryRun && in.homeCloned) {
		if !in.dryRun {
			if err := in.newHome(home); err != nil {
				return err
			}
		}
		starters, err := filepath.Glob(filepath.Join(in.root, "templates", "home", "memory", "premises", "*.md"))
		if err != nil {
			return err
		}
		in.u.change("added", "home", home+", with "+plural(len(starters), "starter premise")+" as candidates", 1)
		in.homeNew = true
	}
	if !in.homeNew {
		if err := in.updateHome(home); err != nil {
			return err
		}
	}
	if in.homeDir == "" {
		return nil
	}
	if info, err := os.Lstat(in.homeLink); err == nil && info.Mode()&os.ModeSymlink == 0 {
		return fail(in.homeLink + " is a folder. Move it, or run without --home.")
	}
	return in.linkOne("home", home, in.homeLink)
}

// updateHome adds each folder of a newer template, and never changes a file of the user. The
// chrome-devtools config belongs to the user once it exists, so an update only adds a missing one.
func (in *installer) updateHome(home string) error {
	template := filepath.Join(in.root, "templates", "home")
	var add []string
	err := filepath.WalkDir(template, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.Name() == ".gitkeep" {
			rel, _ := filepath.Rel(template, path)
			add = append(add, rel)
		}
		return err
	})
	if err != nil {
		return err
	}
	for _, rel := range append(add, filepath.Join("mcp", "chrome-devtools.json")) {
		dest := filepath.Join(home, rel)
		if exists(dest) {
			continue
		}
		if !in.dryRun {
			if err := copyFile(filepath.Join(template, rel), dest); err != nil {
				return err
			}
		}
		in.u.change("added", "home", dest, 1)
	}
	return nil
}

func copyFile(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	return os.WriteFile(to, data, 0o644)
}

// linkBrain links the brain command. It first removes the links of a node checkout that the
// receipt names, because link-skills keeps a live link into another checkout. A release under
// releases/ links through the current link, so an update only switches current.
func (in *installer) linkBrain() error {
	if in.old != nil && in.old.Root != in.root && replaced(in.old.Root) && exists(in.old.Root) {
		removed, err := removeLinks(in.old.Items, in.old.Root, in.dryRun)
		reportLinks(in.u, removed)
		if err != nil {
			return err
		}
		in.oldLinks = map[string]bool{}
		for _, item := range removed {
			in.oldLinks[item.Where] = in.dryRun
		}
	}
	target := filepath.Join(in.root, "brain")
	data := dataDir(in.home)
	if filepath.Dir(in.root) == filepath.Join(data, "releases") {
		current := filepath.Join(data, "current")
		if err := in.linkOne("bin", in.root, current); err != nil {
			return err
		}
		target = filepath.Join(current, "brain")
	}
	if err := in.linkOne("bin", target, in.bin); err != nil {
		return err
	}
	if !strings.Contains(":"+os.Getenv("PATH")+":", ":"+in.binDir+":") {
		in.u.warn(in.binDir + ` is not in PATH. Add it: export PATH="` + in.binDir + `:$PATH"`)
	}
	return nil
}

// reportLinks prints one line for each type of the removed links: the path of one link, or
// the count of many.
func reportLinks(u *ui, removed []Item) {
	for _, typ := range linkTypes {
		var last string
		count := 0
		for _, item := range removed {
			if item.Type == typ {
				count++
				last = item.Where
			}
		}
		if count == 1 {
			u.change("removed", typ, last, 1)
		}
		if count > 1 {
			u.change("removed", typ, plural(count, strings.TrimSuffix(typ, "s")+" link"), count)
		}
	}
}

// linkLSP links the code intelligence plugin and adds the language servers that npm and uv
// install. Claude Code loads a folder in ~/.claude/skills that holds .claude-plugin/plugin.json
// as a plugin. This step runs before the skill links, so a moved root updates this link before
// link-skills sees it as a dead brain link.
func (in *installer) linkLSP() error {
	if in.noLSP {
		in.u.skip("skipped (--no-lsp)")
		return nil
	}
	if err := in.linkOne("skills", filepath.Join(in.root, "plugins", "brain-lsp"), filepath.Join(in.home, ".claude", "skills", "brain-lsp")); err != nil {
		return err
	}
	// typescript-language-server serves a folder with no TypeScript from the tsserver.js of the
	// typescript package beside it. TypeScript 7 has no tsserver.js, so the install pins 6.
	// npm install -g needs root with the node of a Linux distro, so a failure warns.
	tsLSP := "typescript-language-server typescript@6"
	if !hasTool("typescript-language-server") {
		args := append([]string{"install", "-g", "--no-audit", "--no-fund", "--loglevel=error"}, strings.Fields(tsLSP)...)
		if in.dryRun || exec.Command("npm", args...).Run() == nil {
			in.u.change("added", "lsp", "typescript-language-server and typescript@6 with npm install -g", 1)
		} else {
			in.u.warn("npm install -g failed, so TypeScript files get no language server. Install it by hand: npm install -g " + tsLSP)
		}
	}
	switch {
	case hasTool("ty"):
	case !hasTool("uv"):
		in.u.warn("uv not found, so the install cannot add ty, and Python files get no language server. Install uv: brew install uv")
	case in.dryRun || exec.Command("uv", "tool", "install", "--quiet", "ty").Run() == nil:
		in.u.change("added", "lsp", "ty with uv tool install", 1)
	default:
		in.u.warn("uv tool install ty failed, so Python files get no language server. Install it by hand: uv tool install ty")
	}
	if !hasTool("gopls") {
		in.u.warn("gopls not found, so Go files get no language server. Install it: go install golang.org/x/tools/gopls@latest")
	}
	if !hasTool("buf") {
		in.u.warn("buf not found, so .proto files get no language server. Install it: brew install bufbuild/buf/buf")
	}
	return nil
}

// linkSkills prints the count of each change in the skill links, then each skipped link.
func (in *installer) linkSkills() error {
	text, found, err := readOptional(filepath.Join(in.root, "mcp", "link-targets.txt"))
	if err != nil {
		return err
	}
	if !found {
		return fail("missing mcp/link-targets.txt. It lists the skill folders, one path on each line.")
	}
	var dirs []string
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) != "" {
			dirs = append(dirs, l)
		}
	}
	if in.targets, err = skills.ReadLinkTargets(in.root); err != nil {
		return err
	}
	links, err := skills.LinkSkills(in.root, in.targets, !in.dryRun, in.brainHome)
	if err != nil {
		return err
	}
	counts := map[string]int{}
	var skipped []string
	for _, l := range links {
		status, rest, _ := strings.Cut(l, " ")
		if status == "skipped" && in.oldLinks[strings.TrimSuffix(rest, " (not a brain link)")] {
			status = "added"
		}
		counts[status]++
		if status == "skipped" {
			skipped = append(skipped, l)
		}
	}
	for _, status := range []string{"added", "updated", "removed"} {
		if n := counts[status]; n > 0 {
			in.u.change(status, "skills", plural(n, "skill link")+" in "+strings.Join(dirs, " and "), n)
		}
	}
	for _, l := range skipped {
		in.u.skip(l)
	}
	return nil
}

func isDeadBrainLink(path string) bool {
	if _, err := os.Readlink(path); err != nil {
		return false
	}
	_, err := os.Stat(path)
	return err != nil && strings.HasPrefix(filepath.Base(path), "brain")
}

// linkAgents links each agent of root, from its file in from, into to. A dead brain link of an
// agent that is gone is removed. linkOne replaces the dead link of an agent that stays, which a
// root that moved leaves.
func (in *installer) linkAgents(from, to string) error {
	links, _ := filepath.Glob(filepath.Join(to, "*.md"))
	for _, link := range links {
		if !isDeadBrainLink(link) || exists(filepath.Join(in.root, "agents", filepath.Base(link))) {
			continue
		}
		if !in.dryRun {
			if err := os.Remove(link); err != nil {
				return err
			}
		}
		in.u.change("removed", "agents", link, 1)
	}
	agents, err := filepath.Glob(filepath.Join(in.root, "agents", "*.md"))
	if err != nil {
		return err
	}
	for _, agent := range agents {
		name := filepath.Base(agent)
		if err := in.linkOne("agents", filepath.Join(from, name), filepath.Join(to, name)); err != nil {
			return err
		}
	}
	return nil
}

func (in *installer) linkAllAgents() error {
	if err := in.linkAgents(filepath.Join(in.root, "agents"), filepath.Join(in.home, ".claude", "agents")); err != nil {
		return err
	}
	opencode := filepath.Join(in.home, ".config", "opencode")
	if !exists(opencode) {
		in.u.skip("skipped OpenCode agents (OpenCode is not installed)")
		return nil
	}
	if !in.dryRun {
		if err := writeOpencodeAgents(in.root); err != nil {
			return err
		}
	}
	return in.linkAgents(filepath.Join(in.root, ".agents", "linked", "opencode-agents"), filepath.Join(opencode, "agents"))
}

func (in *installer) makeProfile() error {
	profile := filepath.Join(dataDir(in.home), "chrome-profiles")
	if exists(profile) {
		return nil
	}
	if !in.dryRun {
		if err := os.MkdirAll(profile, 0o755); err != nil {
			return err
		}
	}
	in.u.change("added", "profile", profile, 1)
	return nil
}

func (in *installer) claudeMCP() error {
	if !hasTool("claude") {
		in.u.warn("claude not found, so Claude Code has no brain MCP servers. Install Claude Code, then run brain install again.")
		return nil
	}
	for _, name := range serverNames {
		state, err := in.claudeState(name)
		if err != nil {
			return err
		}
		if state == "same" {
			continue
		}
		// A chrome-devtools server that differs from the brain server can belong to the user.
		if name == chromeServer && state == "different" {
			in.u.warn("Claude Code has another MCP server named chrome-devtools, so the install keeps it. Remove it to use the brain server: claude mcp remove -s user chrome-devtools")
			continue
		}
		if !in.dryRun {
			_ = exec.Command("claude", "mcp", "remove", "-s", "user", name).Run()
			out, err := exec.Command("claude", "mcp", "add-json", "-s", "user", name, compactJSON(in.server(name))).CombinedOutput()
			if err != nil {
				return fmt.Errorf("claude mcp add-json -s user %s failed: %v %s", name, err, strings.TrimSpace(string(out)))
			}
		}
		if state == "missing" {
			in.u.change("added", "mcp", "MCP server "+name+" to Claude Code", 1)
		} else {
			in.u.change("updated", "mcp", "MCP server "+name+" in Claude Code", 1)
		}
	}
	lines, err := in.editSettings(in.chromeDenyEntry(true))
	in.u.report("deny", lines)
	return err
}

// codexOn reports whether Codex gets the brain: only when it is installed, and only without
// --no-codex. why says why not.
func (in *installer) codexOn() (on bool, why string) {
	if in.noCodex {
		return false, "--no-codex"
	}
	if !exists(filepath.Join(in.home, ".codex")) {
		return false, "Codex is not installed"
	}
	return true, ""
}

func (in *installer) addHooks() error {
	skip := map[string]bool{}
	if on, _ := in.codexOn(); on {
		trust, err := in.removeOldHookTrust()
		in.u.report("trust", trust)
		if err != nil {
			return err
		}
	} else {
		skip["codex"] = true
	}
	lines, err := in.applyHooks(skip)
	in.u.report("hook", lines)
	codexHooks := filepath.Join(in.home, ".codex", "hooks.json")
	for _, l := range lines {
		if (l.status == "added" || l.status == "updated") && strings.Contains(l.text, codexHooks) {
			in.codexHook = true
		}
	}
	return err
}

func (in *installer) addGuard() error {
	if in.noGitGuard {
		in.u.skip("skipped (--no-git-guard)")
		return nil
	}
	lines, err := in.guardAdd()
	in.u.report("guard", lines)
	return err
}

func (in *installer) codexMCP() error {
	if on, why := in.codexOn(); !on {
		in.u.skip("skipped (" + why + ")")
		return nil
	}
	lines, err := in.editCodex(true)
	in.u.report("mcp", lines)
	return err
}

// cleanTrust removes the Codex trust of a moved root. Codex writes the trust of a project when
// the user gives it. The install never adds one.
func (in *installer) cleanTrust() error {
	oldRoot := ""
	if in.old != nil {
		oldRoot = in.old.Root
	}
	lines, err := in.editTrust(oldRoot, false)
	in.u.report("trust", lines)
	return err
}

func (in *installer) codexInstructions() error {
	if on, why := in.codexOn(); !on {
		in.u.skip("skipped (" + why + ")")
		return nil
	}
	block, err := in.instructionsBlock()
	if err != nil {
		return err
	}
	lines, err := in.editInstructions(filepath.Join(in.home, ".codex", "AGENTS.md"), block)
	in.u.report("instructions", lines)
	return err
}

// agyPlugin links the brain plugin. agy loads each folder in ~/.gemini/config/plugins as a
// plugin, enabled by default.
func (in *installer) agyPlugin() error {
	if in.noAgy {
		in.u.skip("skipped (--no-agy)")
		return nil
	}
	if !exists(filepath.Join(in.home, ".gemini")) {
		in.u.skip("skipped (agy is not installed)")
		return nil
	}
	if !in.dryRun {
		if err := in.writeAgyPlugin(in.brainHome); err != nil {
			return err
		}
	}
	return in.linkOne("plugin", agyPluginDir(in.root), filepath.Join(in.home, ".gemini", "config", "plugins", "brain"))
}

func (in *installer) writeReceipt() error {
	if in.dryRun {
		in.u.skip("skipped in a dry run")
		return nil
	}
	items, removed, err := WriteReceipt(in.root, ReceiptOptions{
		Home: in.home, BinDir: in.binDir, Targets: in.targets, Claude: hasTool("claude"), Args: in.rerunArgs(),
	})
	for _, item := range removed {
		in.u.change("removed", item.Type, item.Where, 1)
	}
	if err != nil {
		return err
	}
	in.u.pass(fmt.Sprintf("%d items in %s", len(items), ReceiptPath(in.home)))
	return nil
}

// rerunArgs lists the options that brain update passes to the next install. --home-repo is
// left out: it fills only an empty home, and its URL can hold a token.
func (in *installer) rerunArgs() []string {
	var args []string
	if in.homeDir != "" {
		args = append(args, "--home", in.homeDir)
	}
	flags := []struct {
		on   bool
		name string
	}{
		{in.noGitGuard, "--no-git-guard"}, {in.noCodex, "--no-codex"}, {in.noAgy, "--no-agy"}, {in.noLSP, "--no-lsp"},
	}
	for _, f := range flags {
		if f.on {
			args = append(args, f.name)
		}
	}
	return args
}

// brainOut runs the brain binary of root, not the brain command link, because that link can
// be a file of the user that linkOne kept.
func (in *installer) brainOut(args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(filepath.Join(in.root, "brain"), args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("brain %s failed: %w %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func (in *installer) verify() error {
	if in.dryRun {
		in.u.skip("skipped in a dry run")
		return nil
	}
	// skills check prints each missing skill and exits 1.
	missing, err := in.brainOut("skills", "check")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 && strings.TrimSpace(missing) != "" {
		fix := "brain update --apply"
		if exists(filepath.Join(in.root, ".git")) {
			fix = "brain skills sync"
		}
		return fail("missing third-party skills: " + strings.Join(strings.Fields(missing), " ") + ". Run: " + fix)
	}
	if err != nil {
		return err
	}
	in.u.pass("third-party skills are present")
	if _, err := in.brainOut("premise", "list"); err != nil {
		return err
	}
	in.u.pass("brain premise list works")
	check, err := in.brainOut("mcp", "check")
	if err != nil {
		return err
	}
	in.u.pass(strings.TrimSpace(check))
	return nil
}

func (in *installer) summary() error {
	u := in.u
	changes := u.changesText()
	if in.dryRun {
		fmt.Fprintf(u.out, "\n%sDry run:%s %s\n", u.bold, u.reset, orNoChange(changes))
		u.showWarnings()
		io.WriteString(u.out, "Run brain install without --dry-run to apply.\n")
		return nil
	}
	r, err := ReadReceipt(ReceiptPath(in.home))
	if err != nil {
		return err
	}
	var types []string
	for _, item := range r.Items {
		types = append(types, item.Type)
	}
	fmt.Fprintf(u.out, "\n%s✓ Installed:%s %s\n", u.green+u.bold, u.reset, tally(types))
	fmt.Fprintf(u.out, "  This run: %s\n", orNoChange(changes))
	u.showWarnings()
	if err := in.printChangelog(); err != nil {
		return err
	}
	next, err := in.nextSteps(changes != "")
	if err != nil {
		return err
	}
	if len(next) > 0 {
		io.WriteString(u.out, "\nNext:\n")
		for i, item := range next {
			fmt.Fprintf(u.out, "  %d. %s\n", i+1, item)
		}
	}
	io.WriteString(u.out, "\nRun \"brain installed\" to list each item. Run brain install again after an update or a skill change.\n")
	return nil
}

// released reports whether version names a release, not an empty or dev build.
func released(version string) bool { return version != "" && version != "dev" }

func orNoChange(s string) string {
	if s == "" {
		return "no change"
	}
	return s
}

// printChangelog prints the CHANGELOG.md lines of each release since the last install.
func (in *installer) printChangelog() error {
	if in.old == nil || !released(in.old.Version) || !released(buildinfo.Version) || in.old.Version == buildinfo.Version {
		return nil
	}
	text, err := os.ReadFile(filepath.Join(in.root, "CHANGELOG.md"))
	if err != nil {
		return err
	}
	fmt.Fprintf(in.u.out, "\nUpdated the brain from %s to %s:\n", in.old.Version, buildinfo.Version)
	for _, l := range changesSince(string(text), in.old.Version) {
		fmt.Fprintf(in.u.out, "  %s\n", l)
	}
	return nil
}

func (in *installer) nextSteps(changed bool) ([]string, error) {
	var next []string
	starters, err := in.brainOut("home", "starters")
	if err != nil {
		return nil, err
	}
	if n := strings.Count(starters, "\n"); !in.homeNew && n > 0 {
		next = append(next, "Run brain home starters to list "+plural(n, "new starter premise")+", and add --apply to add them as candidates.")
	}
	if in.homeNew {
		home := in.homeLink
		if in.homeDir != "" {
			home = in.homeDir
		}
		next = append(next,
			"Review the starter premises with brain premise list --status candidate, and run brain premise promote ID for each one you want.",
			"Add scopes for your repos to "+in.u.short(home)+"/brain.config.json, and commit the home to a private git repo.")
	}
	if changed {
		next = append(next, "Start a new Claude Code, Codex, OpenCode, or agy session to load the changes.")
	}
	if in.codexHook {
		next = append(next, "In Codex, trust the new hook once in /hooks.")
	}
	opencode, err := in.opencodeSteps()
	return append(next, opencode...), err
}

// opencodeSteps lists what the user adds to OpenCode by hand. OpenCode reads its MCP servers
// and AGENTS.md from dotfiles, so the install does not write them.
func (in *installer) opencodeSteps() ([]string, error) {
	dir := filepath.Join(in.home, ".config", "opencode")
	if !exists(dir) {
		return nil, nil
	}
	var config string
	for _, name := range []string{"opencode.json", "opencode.jsonc"} {
		text, _, err := readOptional(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		config += text
	}
	var next []string
	if !strings.Contains(config, "brain-premises") {
		next = append(next, "Add brain-premises and chrome-devtools from mcp/snippets/ to the OpenCode config in your dotfiles.")
	}
	if !strings.Contains(config, "ts-lsp.sh") {
		next = append(next, "Add the lsp block from docs/integrations.md to the OpenCode config in your dotfiles.")
	}
	block, err := in.instructionsBlock()
	if err != nil {
		return nil, err
	}
	dry := *in.setup
	dry.dryRun = true
	lines, err := dry.editInstructions(filepath.Join(dir, "AGENTS.md"), block)
	if err != nil {
		return nil, err
	}
	switch lines[0].status {
	case "added":
		next = append(next, "Paste templates/agent-instructions.md into ~/.config/opencode/AGENTS.md, between <!-- brain:start --> and <!-- brain:end -->.")
	case "updated":
		next = append(next, "Replace the brain block in ~/.config/opencode/AGENTS.md with templates/agent-instructions.md. It is out of date.")
	}
	return next, nil
}
