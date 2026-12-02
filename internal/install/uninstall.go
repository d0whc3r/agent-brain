package install

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/d0whc3r/agent-brain/internal/cli"
	"github.com/d0whc3r/agent-brain/internal/skills"
)

const uninstallHelp = `Remove what brain install added for the current user.
Keeps the brain files, the brain home, and the Chrome profile.

Usage: brain uninstall [--dry-run] [--remove-backups] [--help]

  --dry-run          print what would be removed, and remove nothing
  --remove-backups   also remove the .brain-bak copies of the config files
  --help             print this help

It removes the skill, agent, and brain command links, the MCP servers in Claude Code and
Codex, the session premises hook, the git confirmation rules, and the brain instructions in
~/.codex/AGENTS.md. It removes the Codex trust of this brain and of the brain hook. It also
removes the dead brain links and the Codex project trust of a brain that moved, and the links
of the node version that the receipt names.

Environment:
  BRAIN_BIN_DIR   directory of the brain command (default: $HOME/.local/bin)
  NO_COLOR        print without colors
`

const uninstallSteps = 9

type uninstaller struct {
	*setup
	u             *ui
	removeBackups bool
	removed       []Item
	seen          map[string]bool
	oldRoot       string
	keptBackups   []string
}

// RunUninstall runs brain uninstall.
func RunUninstall(args []string, stdout, stderr io.Writer) (int, error) {
	f, err := cli.Parse(args, map[string]cli.Kind{"dry-run": cli.Bool, "remove-backups": cli.Bool})
	if isHelp(err) {
		io.WriteString(stdout, uninstallHelp)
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
	un := &uninstaller{
		setup: s, u: newUI(stdout, stderr, "brain uninstall", uninstallSteps, s.dryRun),
		removeBackups: f.Bool("remove-backups"), seen: map[string]bool{},
	}
	if err := un.run(); err != nil {
		un.u.failed(err)
		return 1, nil
	}
	return 0, nil
}

func (un *uninstaller) run() error {
	u := un.u
	fmt.Fprintf(u.out, "Removing the agent brain of %s\n", u.short(un.root))
	if un.dryRun {
		io.WriteString(u.out, "Dry run: nothing changes.\n")
	}
	io.WriteString(u.out, "\n")
	// The receipt names the root of the last install. Step 1 removes the receipt.
	old, err := ReadReceipt(ReceiptPath(un.home))
	if err != nil {
		return err
	}
	if old != nil {
		un.oldRoot = old.Root
	}
	steps := []struct {
		name string
		run  func() error
	}{
		{"Remove links", un.removeAllLinks},
		{"Remove MCP servers from Claude Code", un.claudeMCP},
		// Codex keys the trust of a hook by its place in ~/.codex/hooks.json, so this step runs
		// while the brain hook is still there.
		{"Remove the Codex trust", func() error { return un.reportTo("trust")(un.editTrust(un.oldRoot, true)) }},
		{"Remove the session premises hooks", func() error { return un.reportTo("hook")(un.removeHooks()) }},
		{"Remove the git confirmation rules", func() error { return un.reportTo("guard")(un.guardRemove()) }},
		{"Remove MCP servers from Codex", func() error { return un.reportTo("mcp")(un.editCodex(false)) }},
		{"Remove the brain instructions from Codex", func() error {
			return un.reportTo("instructions")(un.editInstructions(filepath.Join(un.home, ".codex", "AGENTS.md"), ""))
		}},
		{"Remove the generated copies", un.removeCopies},
		// The steps above write new copies, so this step runs last.
		{"Remove the config backups", un.removeBackupFiles},
	}
	for _, st := range steps {
		u.step(st.name)
		if err := st.run(); err != nil {
			return err
		}
	}
	u.endStep(false)
	un.summary()
	return nil
}

// reportTo returns a function that reports the lines of a config edit as typ.
func (un *uninstaller) reportTo(typ string) func([]line, error) error {
	return func(lines []line, err error) error {
		un.u.report(typ, lines)
		return err
	}
}

// record counts a link once, because the receipt and the folder scan can name one link twice.
func (un *uninstaller) record(typ, link string) bool {
	if un.seen[link] {
		return false
	}
	un.seen[link] = true
	un.removed = append(un.removed, Item{Type: typ, Where: link})
	return true
}

func (un *uninstaller) removeLink(typ, link string) error {
	if !un.record(typ, link) || un.dryRun {
		return nil
	}
	return os.Remove(link)
}

// ownsLink reports whether link points into one of dirs of the root, or into the current link
// or the releases folder.
func (un *uninstaller) ownsLink(link string, dirs ...string) bool {
	data := dataDir(un.home)
	if linkInto(link, filepath.Join(data, "current")) || linkInto(link, filepath.Join(data, "releases")) {
		return true
	}
	for _, dir := range dirs {
		if linkInto(link, filepath.Join(un.root, dir)) {
			return true
		}
	}
	return false
}

// removeAllLinks removes the links that the receipt lists, then scans the link folders for
// the links it does not list.
func (un *uninstaller) removeAllLinks() error {
	if !exists(filepath.Join(un.root, "mcp", "link-targets.txt")) {
		return fail("missing mcp/link-targets.txt. It lists the skill folders, one path on each line.")
	}
	removed, notes, err := RemoveReceipt(un.root, ReceiptOptions{Home: un.home, DryRun: un.dryRun})
	for _, item := range removed {
		un.record(item.Type, item.Where)
	}
	for _, note := range notes {
		un.u.skip(note)
	}
	if err != nil {
		return err
	}
	targets, err := skills.ReadLinkTargets(un.root)
	if err != nil {
		return err
	}
	var scan [][2]string
	for _, target := range targets {
		links, _ := filepath.Glob(filepath.Join(target, "*"))
		for _, link := range links {
			if un.ownsLink(link, "skills/active", ".agents/skills", ".agents/linked", "plugins") || isDeadBrainLink(link) {
				scan = append(scan, [2]string{"skills", link})
			}
		}
	}
	for _, dir := range []string{filepath.Join(un.home, ".claude", "agents"), filepath.Join(un.home, ".config", "opencode", "agents")} {
		links, _ := filepath.Glob(filepath.Join(dir, "*.md"))
		for _, link := range links {
			if un.ownsLink(link, "agents", ".agents/linked") || isDeadBrainLink(link) {
				scan = append(scan, [2]string{"agents", link})
			}
		}
	}
	bin, _ := os.Readlink(un.bin)
	if bin == filepath.Join(un.root, "brain") || un.ownsLink(un.bin) || isDeadBrainLink(un.bin) {
		scan = append(scan, [2]string{"bin", un.bin})
	}
	agy := filepath.Join(un.home, ".gemini", "config", "plugins", "brain")
	if target, _ := os.Readlink(agy); target == agyPluginDir(un.root) || un.ownsLink(agy) || isDeadBrainLink(agy) {
		scan = append(scan, [2]string{"plugin", agy})
	}
	for _, s := range scan {
		if err := un.removeLink(s[0], s[1]); err != nil {
			return err
		}
	}
	reportLinks(un.u, un.removed)
	return nil
}

func (un *uninstaller) claudeMCP() error {
	if hasTool("claude") {
		for _, name := range serverNames {
			state, err := un.claudeState(name)
			if err != nil {
				return err
			}
			// A chrome-devtools server that differs from the brain server can belong to the user.
			if name == chromeServer && state == "different" {
				un.u.warn("Claude Code has another MCP server named chrome-devtools, so the uninstall keeps it.")
				continue
			}
			if !un.dryRun && exec.Command("claude", "mcp", "remove", "-s", "user", name).Run() != nil {
				state = "missing"
			}
			if state == "missing" {
				un.u.skip(name + " was not registered")
			} else {
				un.u.change("removed", "mcp", "MCP server "+name+" from Claude Code", 1)
			}
		}
	} else {
		un.u.skip("claude not found. Skipped.")
	}
	return un.reportTo("deny")(un.editSettings(un.chromeDenyEntry(false)))
}

func (un *uninstaller) removeCopies() error {
	linked := filepath.Join(un.root, ".agents", "linked")
	if !exists(linked) {
		return nil
	}
	if !un.dryRun {
		if err := os.RemoveAll(linked); err != nil {
			return err
		}
	}
	un.u.change("removed", "", linked, 1)
	return nil
}

// configFiles are the config files that install and uninstall edit. Each edit keeps a
// .brain-bak copy.
func (un *uninstaller) configFiles() []string {
	return []string{
		un.settingsPath(),
		filepath.Join(un.home, ".codex", "hooks.json"),
		un.codexConfigPath(),
		filepath.Join(un.home, ".codex", "AGENTS.md"),
	}
}

func (un *uninstaller) removeBackupFiles() error {
	for _, file := range un.configFiles() {
		backup := file + ".brain-bak"
		if !exists(backup) {
			continue
		}
		if !un.removeBackups {
			un.keptBackups = append(un.keptBackups, backup)
			continue
		}
		if !un.dryRun {
			if err := os.Remove(backup); err != nil {
				return err
			}
		}
		un.u.change("removed", "backups", backup, 1)
	}
	if n := len(un.keptBackups); n > 0 {
		un.u.skip("kept " + plural(n, "backup") + ". Add --remove-backups to remove them")
	}
	return nil
}

func (un *uninstaller) summary() {
	u := un.u
	removed := u.tallyOf("removed")
	if un.dryRun {
		text := ""
		if removed != "" {
			text = "would remove " + removed
		}
		fmt.Fprintf(u.out, "\n%sDry run:%s %s\n", u.bold, u.reset, text)
		io.WriteString(u.out, "Run brain uninstall without --dry-run to apply.\n")
		return
	}
	if removed != "" {
		fmt.Fprintf(u.out, "\n%s✓ Removed:%s %s\n", u.green+u.bold, u.reset, removed)
	} else {
		fmt.Fprintf(u.out, "\n%s✓ Nothing to remove.%s\n", u.green+u.bold, u.reset)
	}
	fmt.Fprintf(u.out, "Kept:\n  %s (brain files)\n", u.short(un.root))
	if home := filepath.Join(dataDir(un.home), "home"); exists(home) {
		fmt.Fprintf(u.out, "  %s (brain home: your config, premises, notes, and skills)\n", u.short(home))
	}
	profile := filepath.Join(dataDir(un.home), "chrome-profiles")
	hasProfile := exists(profile)
	if hasProfile {
		fmt.Fprintf(u.out, "  %s (Chrome test logins)\n", u.short(profile))
	}
	for _, file := range un.keptBackups {
		fmt.Fprintf(u.out, "  %s (config copy from before the last brain edit)\n", u.short(file))
	}
	if hasProfile || len(un.keptBackups) > 0 {
		io.WriteString(u.out, "To remove them too:\n")
	}
	if hasProfile {
		fmt.Fprintf(u.out, "  rm -rf \"%s\"\n", profile)
	}
	if len(un.keptBackups) > 0 {
		io.WriteString(u.out, "  brain uninstall --remove-backups\n")
	}
	io.WriteString(u.out, "Run brain install to install again.\n")
}
