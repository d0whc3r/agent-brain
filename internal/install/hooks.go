package install

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// hookRow is one row of hooks/catalog.json. A command row runs on event in claude, codex, or
// agy. The opencode row links plugin into the OpenCode plugin folder as linkName.
type hookRow struct {
	ID       string
	Tool     string
	Event    string
	Command  string
	Timeout  int
	Plugin   string
	LinkName string
}

func loadCatalog(root string) ([]hookRow, error) {
	data, err := os.ReadFile(filepath.Join(root, "hooks", "catalog.json"))
	if err != nil {
		return nil, err
	}
	var rows []hookRow
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, errors.New(filepath.Join(root, "hooks", "catalog.json") + " is not valid JSON: " + err.Error())
	}
	return rows, nil
}

func findRow(rows []hookRow, tool string) (hookRow, error) {
	for _, row := range rows {
		if row.Tool == tool {
			return row, nil
		}
	}
	return hookRow{}, errors.New("hooks/catalog.json has no " + tool + " row")
}

// fillCommand puts the brain command link and the root into a catalog command.
func (s *setup) fillCommand(template string) string {
	return strings.NewReplacer("${BRAIN_BIN}", s.bin, "${BRAIN_ROOT}", s.root).Replace(template)
}

func timeoutOf(row hookRow) int {
	if row.Timeout == 0 {
		return 10
	}
	return row.Timeout
}

// setCommandHook removes the brain handlers, then adds command on event. Claude Code and Codex
// share this shape. A second call with the same command leaves the config unchanged.
func setCommandHook(config object, event, command string, timeout int) object {
	hooks, _ := config.get("hooks").(object)
	groups, _ := hooks.get(event).([]any)
	kept := []any{}
	for _, group := range groups {
		g, _ := group.(object)
		handlers, _ := g.get("hooks").([]any)
		rest := []any{}
		for _, h := range handlers {
			if !hasHookMarker(commandOf(h)) {
				rest = append(rest, h)
			}
		}
		if len(rest) > 0 {
			kept = append(kept, g.with("hooks", rest))
		}
	}
	if command != "" {
		handler := object{{"type", "command"}, {"command", command}, {"timeout", timeout}}
		kept = append(kept, object{{"hooks", []any{handler}}})
	}
	if len(kept) > 0 {
		hooks = hooks.with(event, kept)
	} else {
		hooks = hooks.without(event)
	}
	return config.with("hooks", hooks)
}

// writeCommandHook sets the hook of a claude or codex row. An empty command removes it.
func (s *setup) writeCommandHook(row hookRow, command string) (line, error) {
	path := filepath.Join(s.home, ".codex", "hooks.json")
	if row.Tool == "claude" {
		path = s.settingsPath()
	}
	return s.editEntry(path, entry{
		change: jsonChange(path, func(o object) object {
			return setCommandHook(o, row.Event, command, timeoutOf(row))
		}),
		has:     hasHookMarker,
		add:     command != "",
		label:   strings.ReplaceAll(row.ID, "-", " ") + " hook",
		create:  command != "",
		initial: "{}\n",
	})
}

func (s *setup) pluginLink(row hookRow) string {
	return filepath.Join(s.home, ".config", "opencode", "plugins", row.LinkName)
}

// readLink returns the target of link, "" when link is missing, and false when link is a file.
func readLink(link string) (string, bool) {
	target, err := os.Readlink(link)
	if errors.Is(err, fs.ErrNotExist) {
		return "", true
	}
	return target, err == nil
}

// linkPlugin points the OpenCode plugin link at this root. It skips a file.
func (s *setup) linkPlugin(row hookRow) (line, error) {
	link := s.pluginLink(row)
	if !exists(filepath.Join(s.home, ".config", "opencode")) {
		return line{"skipped", link + " (OpenCode is not installed)"}, nil
	}
	current, isLink := readLink(link)
	target := filepath.Join(s.root, row.Plugin)
	if !isLink {
		return line{"skipped", link + " (a file, not a link)"}, nil
	}
	if current == target {
		return line{"unchanged", link}, nil
	}
	status := "added"
	if current != "" {
		status = "updated"
	}
	if s.dryRun {
		return line{status, link}, nil
	}
	return line{status, link}, replaceLink(target, link)
}

// replaceLink points link at target and creates its folder.
func replaceLink(target, link string) error {
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	if err := os.Remove(link); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Symlink(target, link)
}

// unlinkPlugin removes the plugin link when it points at this root or at nothing.
func (s *setup) unlinkPlugin(row hookRow) (line, error) {
	link := s.pluginLink(row)
	current, isLink := readLink(link)
	if !isLink {
		return line{"skipped", link + " (a file, not a link)"}, nil
	}
	if current == "" {
		return line{"unchanged", link}, nil
	}
	if _, err := os.Stat(link); err == nil && current != filepath.Join(s.root, row.Plugin) {
		return line{"skipped", link + " (links to another checkout)"}, nil
	}
	if s.dryRun {
		return line{"removed", link}, nil
	}
	return line{"removed", link}, os.Remove(link)
}

// applyHooks registers every catalog row except the tools in skip. agy gets its hook in the
// agy plugin. It does not trust a Codex hook.
func (s *setup) applyHooks(skip map[string]bool) ([]line, error) {
	return s.walkHooks(func(row hookRow) (line, error) {
		if skip[row.Tool] {
			return line{}, nil
		}
		if row.Tool == "opencode" {
			return s.linkPlugin(row)
		}
		return s.writeCommandHook(row, s.fillCommand(row.Command))
	})
}

// removeHooks drops every catalog row. A missing file stays missing.
func (s *setup) removeHooks() ([]line, error) {
	return s.walkHooks(func(row hookRow) (line, error) {
		if row.Tool == "opencode" {
			return s.unlinkPlugin(row)
		}
		return s.writeCommandHook(row, "")
	})
}

func (s *setup) walkHooks(each func(hookRow) (line, error)) ([]line, error) {
	rows, err := loadCatalog(s.root)
	if err != nil {
		return nil, err
	}
	var lines []line
	for _, row := range rows {
		if row.Tool == "agy" {
			continue
		}
		l, err := each(row)
		if err != nil {
			return lines, err
		}
		if l.status != "" {
			lines = append(lines, l)
		}
	}
	return lines, nil
}

// removeOldHookTrust removes the Codex trust of the hook of the node version, before the hook
// step replaces that hook.
func (s *setup) removeOldHookTrust() ([]line, error) {
	tables, err := s.hookTrustTables(func(command string) bool { return strings.Contains(command, oldHookMarker) })
	if err != nil || len(tables) == 0 {
		return nil, err
	}
	var trust []trustTable
	for _, table := range tables {
		trust = append(trust, trustTable{table, "trust of the old session premises hook"})
	}
	return s.removeTrust(trust)
}
