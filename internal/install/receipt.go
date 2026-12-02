package install

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/d0whc3r/agent-brain/internal/buildinfo"
)

// The receipt lists what install put on disk, so a later install or uninstall can name an item
// that the new version dropped, even when its link is already gone. Each line is type, name,
// then a path or a tool, split by one tab. The first line is root, the brain root, and the
// version that wrote the receipt. An options line after it holds the install options that
// brain update passes to the next install, one argument in each field.

// Item is one line of the receipt.
type Item struct {
	Type, Name, Where string
}

// Receipt is the parsed receipt.
type Receipt struct {
	Root, Version string
	Options       []string
	Items         []Item
}

// ReceiptOptions name the places that Collect reads. Targets are the skill link folders.
// Claude adds the MCP servers of Claude Code. Args are the install options to record.
type ReceiptOptions struct {
	Home    string
	BinDir  string
	Targets []string
	Claude  bool
	DryRun  bool
	Args    []string
}

var linkTypes = []string{"skills", "agents", "bin", "plugin"}

func dataDir(home string) string { return filepath.Join(home, ".local", "share", "agent-brain") }

// ReceiptPath returns ~/.local/share/agent-brain/installed.txt.
func ReceiptPath(home string) string { return filepath.Join(dataDir(home), "installed.txt") }

// ParseReceipt reads the receipt text. A text that does not start with a root line has no items.
func ParseReceipt(text string) Receipt {
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return Receipt{}
	}
	head := append(strings.Split(lines[0], "\t"), "", "")
	if head[0] != "root" {
		return Receipt{}
	}
	r := Receipt{Root: head[1], Version: head[2]}
	for _, l := range lines[1:] {
		f := strings.Split(l, "\t")
		if f[0] == "options" {
			r.Options = f[1:]
			continue
		}
		f = append(f, "", "")
		r.Items = append(r.Items, Item{f[0], f[1], f[2]})
	}
	return r
}

func formatReceipt(root string, items []Item, version string, args []string) string {
	var b strings.Builder
	b.WriteString("root\t" + root + "\t" + version + "\n")
	if len(args) > 0 {
		b.WriteString("options\t" + strings.Join(args, "\t") + "\n")
	}
	for _, i := range items {
		b.WriteString(i.Type + "\t" + i.Name + "\t" + i.Where + "\n")
	}
	return b.String()
}

// ReadReceipt returns the receipt at path, or nil when there is none.
func ReadReceipt(path string) (*Receipt, error) {
	text, found, err := readOptional(path)
	if !found {
		return nil, err
	}
	r := ParseReceipt(text)
	return &r, nil
}

// linkInto reports whether path is a link whose target is in dir.
func linkInto(path, dir string) bool {
	target, err := os.Readlink(path)
	return err == nil && strings.HasPrefix(target, dir+"/")
}

// liveLinks lists the names in dir that are live links into into. A broken link is not
// installed: the new version dropped what it pointed at.
func liveLinks(dir, into string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if _, err := os.Stat(path); err == nil && linkInto(path, into) {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// CollectInstalled reads what belongs to root on disk now.
func CollectInstalled(root string, o ReceiptOptions) ([]Item, error) {
	items, err := linkItems(root, o)
	if err != nil {
		return nil, err
	}
	tools := []string{"codex"}
	if o.Claude {
		tools = []string{"claude", "codex"}
	}
	for _, tool := range tools {
		for _, name := range serverNames {
			items = append(items, Item{"mcp", name, tool})
		}
	}
	config, err := configItems(root, o.Home)
	return append(items, config...), err
}

// linkItems lists the skill, agent, bin, and agy plugin links of root. The bin link of a
// release points into the current link, which points at the release.
func linkItems(root string, o ReceiptOptions) ([]Item, error) {
	var items []Item
	for _, target := range o.Targets {
		names, err := liveLinks(target, root)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			items = append(items, Item{"skills", name, filepath.Join(target, name)})
		}
	}
	agentDirs := [][2]string{
		{filepath.Join(o.Home, ".claude", "agents"), filepath.Join(root, "agents")},
		{filepath.Join(o.Home, ".config", "opencode", "agents"), filepath.Join(root, ".agents", "linked", "opencode-agents")},
	}
	for _, d := range agentDirs {
		names, err := liveLinks(d[0], d[1])
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			items = append(items, Item{"agents", strings.TrimSuffix(name, ".md"), filepath.Join(d[0], name)})
		}
	}
	bin := filepath.Join(o.BinDir, "brain")
	if linkInto(bin, root) || linkInto(bin, filepath.Join(dataDir(o.Home), "current")) {
		items = append(items, Item{"bin", "brain", bin})
	}
	agy := filepath.Join(o.Home, ".gemini", "config", "plugins", "brain")
	if linkInto(agy, filepath.Join(root, ".agents", "linked", "agy-plugin")) {
		items = append(items, Item{"plugin", "agy", agy})
	}
	return items, nil
}

// configItems lists the hook, the guard, the deny rule, and the Codex instructions that
// install wrote.
func configItems(root, home string) ([]Item, error) {
	settings := filepath.Join(home, ".claude", "settings.json")
	codexHooks := filepath.Join(home, ".codex", "hooks.json")
	codexAgents := filepath.Join(home, ".codex", "AGENTS.md")
	texts := map[string]string{}
	for _, path := range []string{settings, codexHooks, codexAgents} {
		text, _, err := readOptional(path)
		if err != nil {
			return nil, err
		}
		texts[path] = text
	}
	rows, err := loadCatalog(root)
	if err != nil {
		return nil, err
	}
	row, err := findRow(rows, "opencode")
	if err != nil {
		return nil, err
	}
	var items []Item
	for _, path := range []string{settings, codexHooks} {
		if hasHookMarker(texts[path]) {
			items = append(items, Item{"hook", "session-premises", path})
		}
	}
	plugin := filepath.Join(home, ".config", "opencode", "plugins", row.LinkName)
	if linkInto(plugin, filepath.Join(root, "hooks", "opencode")) {
		items = append(items, Item{"hook", "session-premises", plugin})
	}
	if slices.ContainsFunc(guardRules, func(rule string) bool { return strings.Contains(texts[settings], rule) }) {
		items = append(items, Item{"guard", "git-confirm", settings})
	}
	if strings.Contains(texts[settings], chromeDeny) {
		items = append(items, Item{"deny", "ecc-chrome-devtools", settings})
	}
	if strings.Contains(texts[codexAgents], blockStart) {
		items = append(items, Item{"instructions", "brain", codexAgents})
	}
	return items, nil
}

// replaced reports whether the root of an old receipt is gone, because it moved, or is a
// checkout of the node version, which the brain binary replaces.
func replaced(oldRoot string) bool {
	return !exists(oldRoot) || exists(filepath.Join(oldRoot, "bin", "brain.mjs"))
}

// removeLinks removes each link item that still points into root, and returns the removed
// items. A dry run removes nothing.
func removeLinks(items []Item, root string, dryRun bool) ([]Item, error) {
	var removed []Item
	for _, item := range items {
		if !slices.Contains(linkTypes, item.Type) || !linkInto(item.Where, root) {
			continue
		}
		if !dryRun {
			if err := os.Remove(item.Where); err != nil {
				return removed, err
			}
		}
		removed = append(removed, item)
	}
	return removed, nil
}

// WriteReceipt compares the old receipt with what is on disk now, and writes the new receipt.
// It removes each old link that the new version dropped when the link still points into root.
// When the old root is replaced, it removes the links of that root.
func WriteReceipt(root string, o ReceiptOptions) (items, removed []Item, err error) {
	path := ReceiptPath(o.Home)
	if items, err = CollectInstalled(root, o); err != nil {
		return nil, nil, err
	}
	old, err := ReadReceipt(path)
	if err != nil {
		return nil, nil, err
	}
	switch {
	case old == nil:
	case old.Root == root:
		var dropped []Item
		for _, i := range old.Items {
			if !slices.Contains(items, i) {
				dropped = append(dropped, i)
			}
		}
		removed, err = removeLinks(dropped, root, false)
	case replaced(old.Root):
		removed, err = removeLinks(old.Items, old.Root, false)
	}
	if err != nil {
		return nil, removed, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, removed, err
	}
	return items, removed, os.WriteFile(path, []byte(formatReceipt(root, items, buildinfo.Version, o.Args)), 0o600)
}

// RemoveReceipt removes each link in the receipt that points into root, and deletes the
// receipt. A receipt of another live root stays, and a note says so. A receipt of a replaced
// root goes with its links.
func RemoveReceipt(root string, o ReceiptOptions) (removed []Item, notes []string, err error) {
	path := ReceiptPath(o.Home)
	old, err := ReadReceipt(path)
	if err != nil || old == nil {
		return nil, []string{"no receipt"}, err
	}
	orphan := old.Root != root && replaced(old.Root)
	if old.Root != root && !orphan {
		return nil, []string{"receipt belongs to " + old.Root + ". Skipped."}, nil
	}
	if removed, err = removeLinks(old.Items, old.Root, o.DryRun); err != nil {
		return removed, nil, err
	}
	if orphan && !exists(old.Root) {
		notes = append(notes, "removed the receipt of "+old.Root+", a checkout that is gone")
	} else if orphan {
		notes = append(notes, "removed the receipt of "+old.Root+", a node checkout that the brain binary replaces")
	}
	if o.DryRun {
		return removed, notes, nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return removed, notes, err
	}
	return removed, notes, nil
}
