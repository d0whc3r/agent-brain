package install

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/d0whc3r/agent-brain/internal/cli"
)

const (
	// hookMarker is in the command of the session premises hook. oldHookMarker is in the hook
	// of the node version, which an install or uninstall also removes.
	hookMarker    = "hook session-start"
	oldHookMarker = "session-premises.mjs"
	blockStart    = "<!-- brain:start -->"
	blockEnd      = "<!-- brain:end -->"
	// The chrome-devtools server of the ecc plugin starts Chrome without the profile of the scope
	// and keeps screenshots outside the screenshot folder, so Claude Code denies all of its tools.
	chromeDeny   = "mcp__plugin_ecc_chrome-devtools"
	chromeServer = "chrome-devtools"
)

// guardRules are the git commands that need a confirmation in Claude Code. They enforce the
// premises no-commit-push-unasked and no-schema-or-deploy-unasked for git.
// brain home sync commits and pushes the home itself, where the git rules do not match.
var guardRules = []string{
	"Bash(git commit:*)",
	"Bash(git push:*)",
	"Bash(git reset --hard:*)",
	"Bash(git clean:*)",
	"Bash(git branch -D:*)",
	"Bash(brain home sync:*)",
}

// Only the brain adds this rule, so it marks the guard rules of an install before the record.
const brainRule = "Bash(brain home sync:*)"

var serverNames = []string{"brain-premises", chromeServer}

// setup holds the paths and the mode that every config edit shares.
type setup struct {
	home   string
	root   string
	bin    string
	dryRun bool
}

func hasHookMarker(s string) bool {
	return strings.Contains(s, hookMarker) || strings.Contains(s, oldHookMarker)
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// readOptional returns the text of path, and false when the file is missing.
func readOptional(path string) (string, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	return string(data), err == nil, err
}

// entryStatus names the change to one brain entry in a config file.
func entryStatus(had, add, changed bool) string {
	if !add {
		if had {
			return "removed"
		}
		return "unchanged"
	}
	if !changed {
		return "unchanged"
	}
	if had {
		return "updated"
	}
	return "added"
}

var prepositions = map[string]string{"added": "to", "removed": "from", "updated": "in", "unchanged": "in"}

// entryLine is "STATUS LABEL to|in|from PATH".
func entryLine(status, label, path string) line {
	return line{status, label + " " + prepositions[status] + " " + path}
}

// writeConfig keeps a .brain-bak copy and writes in place, so a linked config stays a link.
func (s *setup) writeConfig(path, text string) error {
	if s.dryRun {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	old, found, err := readOptional(path)
	if err != nil {
		return err
	}
	if found {
		if err := os.WriteFile(path+".brain-bak", []byte(old), 0o600); err != nil {
			return err
		}
	}
	return os.WriteFile(path, []byte(text), 0o600)
}

// entry is one brain entry in a config file. has tells whether a text holds it. A missing
// file starts as initial when create is set, or stays missing, as a remove needs.
type entry struct {
	change  func(string) (string, error)
	has     func(string) bool
	add     bool
	label   string
	create  bool
	initial string
}

// editEntry applies the change to the text of path and returns the status of the entry. An
// unchanged entry leaves the file as it is.
func (s *setup) editEntry(path string, e entry) (line, error) {
	text, found, err := readOptional(path)
	if err != nil {
		return line{}, err
	}
	if !found && !e.create {
		return entryLine("unchanged", e.label, path), nil
	}
	if !found {
		text = e.initial
	}
	after, err := e.change(text)
	if err != nil {
		return line{}, err
	}
	status := entryStatus(e.has(text), e.add, after != text)
	if status != "unchanged" {
		err = s.writeConfig(path, after)
	}
	return entryLine(status, e.label, path), err
}

// jsonChange turns a change of the parsed JSON into a change of the file text.
func jsonChange(path string, change func(object) object) func(string) (string, error) {
	return func(text string) (string, error) {
		o, err := parseObject(path, text)
		if err != nil {
			return "", err
		}
		return formatJSON(change(o)), nil
	}
}

func (s *setup) settingsPath() string { return filepath.Join(s.home, ".claude", "settings.json") }

// editSettings edits one brain entry in ~/.claude/settings.json. An add creates the file.
func (s *setup) editSettings(e entry) ([]line, error) {
	e.create, e.initial = e.add, "{}"
	l, err := s.editEntry(s.settingsPath(), e)
	return []line{l}, err
}

// setRules removes rules from permissions[key], then adds them back when add is true. Other
// rules stay.
func setRules(settings object, key string, rules []string, add bool) object {
	permissions, _ := settings.get("permissions").(object)
	current, _ := permissions.get(key).([]any)
	kept := []any{}
	for _, rule := range current {
		if s, ok := rule.(string); ok && slices.Contains(rules, s) {
			continue
		}
		kept = append(kept, rule)
	}
	if add {
		for _, rule := range rules {
			kept = append(kept, rule)
		}
	}
	next := permissions.with(key, kept)
	if len(kept) == 0 {
		next = next.without(key)
	}
	return settings.with("permissions", next)
}

func (s *setup) chromeDenyEntry(add bool) entry {
	path := s.settingsPath()
	return entry{
		change: jsonChange(path, func(o object) object { return setRules(o, "deny", []string{chromeDeny}, add) }),
		has:    func(text string) bool { return strings.Contains(text, chromeDeny) },
		add:    add,
		label:  "deny rule for the ecc chrome-devtools server",
	}
}

// The guard record lists the guard rules that install added, one on each line. Uninstall
// removes only these, so a rule that the user had before the install stays.
func (s *setup) guardRecordPath() string {
	return filepath.Join(s.home, ".local", "share", "agent-brain", "guard-rules.txt")
}

// readGuardRecord returns the recorded rules, and false when there is no record.
func (s *setup) readGuardRecord() ([]string, bool, error) {
	text, found, err := readOptional(s.guardRecordPath())
	if !found {
		return nil, false, err
	}
	var rules []string
	for _, rule := range strings.Split(text, "\n") {
		if rule != "" {
			rules = append(rules, rule)
		}
	}
	return rules, true, nil
}

// recordGuards runs before a guard add and after a guard remove. Before an add, it keeps the
// rules of the record and adds each guard rule that settings.json lacks. After a remove, it
// deletes the record. A dry run writes nothing.
func (s *setup) recordGuards(add bool) error {
	path := s.guardRecordPath()
	if s.dryRun {
		return nil
	}
	if !add {
		err := os.Remove(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	ask, err := s.askRules()
	if err != nil {
		return err
	}
	owned, found, err := s.readGuardRecord()
	if err != nil {
		return err
	}
	if !found && slices.Contains(ask, brainRule) {
		for _, rule := range guardRules {
			if slices.Contains(ask, rule) {
				owned = append(owned, rule)
			}
		}
	}
	var out strings.Builder
	for _, rule := range guardRules {
		if slices.Contains(owned, rule) || !slices.Contains(ask, rule) {
			out.WriteString(rule + "\n")
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(out.String()), 0o644)
}

// askRules returns the string rules of permissions.ask in ~/.claude/settings.json.
func (s *setup) askRules() ([]string, error) {
	path := s.settingsPath()
	text, found, err := readOptional(path)
	if !found {
		return nil, err
	}
	settings, err := parseObject(path, text)
	if err != nil {
		return nil, err
	}
	permissions, _ := settings.get("permissions").(object)
	list, _ := permissions.get("ask").([]any)
	var rules []string
	for _, rule := range list {
		if r, ok := rule.(string); ok {
			rules = append(rules, r)
		}
	}
	return rules, nil
}

// guardEntry is the guard rules entry. A remove takes the recorded rules, or every guard rule
// when there is no record.
func (s *setup) guardEntry(add bool) (entry, error) {
	rules := guardRules
	if !add {
		recorded, found, err := s.readGuardRecord()
		if err != nil {
			return entry{}, err
		}
		if found {
			rules = recorded
		}
	}
	path := s.settingsPath()
	return entry{
		change: jsonChange(path, func(o object) object { return setRules(o, "ask", rules, add) }),
		has: func(text string) bool {
			return slices.ContainsFunc(rules, func(rule string) bool { return strings.Contains(text, rule) })
		},
		add:   add,
		label: "git confirmation rules",
	}, nil
}

func (s *setup) guardAdd() ([]line, error) {
	if err := s.recordGuards(true); err != nil {
		return nil, err
	}
	e, err := s.guardEntry(true)
	if err != nil {
		return nil, err
	}
	return s.editSettings(e)
}

func (s *setup) guardRemove() ([]line, error) {
	e, err := s.guardEntry(false)
	if err != nil {
		return nil, err
	}
	lines, err := s.editSettings(e)
	if err != nil {
		return nil, err
	}
	return lines, s.recordGuards(false)
}

// setBlock removes the brain block from text, then appends block when it is set.
func setBlock(text, block string) string {
	out := text
	start := strings.Index(text, blockStart)
	end := strings.Index(text, blockEnd)
	if start != -1 && end > start {
		out = regexp.MustCompile(`\n{3,}`).ReplaceAllString(text[:start]+text[end+len(blockEnd):], "\n\n")
	}
	out = strings.TrimRightFunc(out, unicode.IsSpace)
	if block != "" {
		if out != "" {
			out += "\n\n"
		}
		out += blockStart + "\n" + strings.TrimRightFunc(block, unicode.IsSpace) + "\n" + blockEnd
	}
	if out == "" {
		return ""
	}
	return out + "\n"
}

// editInstructions sets the brain block in a global instruction file. An empty block removes it.
func (s *setup) editInstructions(path, block string) ([]line, error) {
	l, err := s.editEntry(path, entry{
		change: func(text string) (string, error) { return setBlock(text, block), nil },
		has:    func(text string) bool { return strings.Contains(text, blockStart) },
		add:    block != "",
		label:  "brain instructions",
		create: block != "",
	})
	return []line{l}, err
}

func (s *setup) instructionsBlock() (string, error) {
	data, err := os.ReadFile(filepath.Join(s.root, "templates", "agent-instructions.md"))
	return string(data), err
}

// server is an MCP server entry. Claude Code and Codex take the type. agy takes the rest.
type server struct {
	Type    string            `json:"type,omitempty"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env,omitempty"`
}

// server returns the brain MCP server name. brain-premises gets BRAIN_ROOT only in a git
// checkout, because a release finds its root from the binary.
func (s *setup) server(name string) server {
	if name == chromeServer {
		return server{Type: "stdio", Command: s.bin, Args: []string{"chrome-mcp"}}
	}
	srv := server{Type: "stdio", Command: s.bin, Args: []string{"mcp"}}
	if exists(filepath.Join(s.root, ".git")) {
		srv.Env = map[string]string{"BRAIN_ROOT": s.root}
	}
	return srv
}

// claudeState compares the server that Claude Code stores in ~/.claude.json with the brain
// server: missing, same, or different. The compare keeps the key order, as Claude Code does.
func (s *setup) claudeState(name string) (string, error) {
	path := filepath.Join(s.home, ".claude.json")
	text, found, err := readOptional(path)
	if !found {
		return "missing", err
	}
	config, err := parseObject(path, text)
	if err != nil {
		return "", err
	}
	servers, _ := config.get("mcpServers").(object)
	current := servers.get(name)
	if current == nil {
		return "missing", nil
	}
	if compactJSON(current) == compactJSON(s.server(name)) {
		return "same", nil
	}
	return "different", nil
}

var tableHeader = regexp.MustCompile(`^\s*\[{1,2}([^\]]+)\]{1,2}\s*(?:#.*)?$`)

// dropTables removes each named table, such as mcp_servers.NAME, and its subtables from TOML text.
func dropTables(text string, tables []string) string {
	var out []string
	skip := false
	for _, l := range strings.Split(text, "\n") {
		if m := tableHeader.FindStringSubmatch(l); m != nil {
			name := strings.TrimSpace(m[1])
			skip = slices.ContainsFunc(tables, func(t string) bool { return name == t || strings.HasPrefix(name, t+".") })
		}
		if !skip {
			out = append(out, l)
		}
	}
	joined := strings.Join(out, "\n")
	if strings.HasSuffix(joined, "\n") {
		joined = strings.TrimRight(joined, "\n") + "\n"
	}
	return joined
}

// tableBlock returns the lines of a table and its subtables in TOML text, so two tables compare
// whole and not as a prefix of each other.
func tableBlock(text, table string) string {
	var out []string
	in := false
	for _, l := range strings.Split(text, "\n") {
		if m := tableHeader.FindStringSubmatch(l); m != nil {
			name := strings.TrimSpace(m[1])
			in = name == table || strings.HasPrefix(name, table+".")
		}
		if in {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// sameTable compares two TOML tables without white space and without the type line, because
// Codex rewrites the spacing of a table and drops type = "stdio".
func sameTable(a, b string) bool {
	return tomlKey(a) == tomlKey(b)
}

func tomlKey(block string) string {
	var out []string
	for _, l := range strings.Split(block, "\n") {
		l = strings.Join(strings.Fields(l), "")
		if l != "" && l != `type="stdio"` {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func hasTable(text, table string) bool {
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "["+table+"]") {
			return true
		}
	}
	return false
}

func tomlTable(name string, srv server) string {
	args := make([]string, len(srv.Args))
	for i, a := range srv.Args {
		args[i] = cli.Quote(a)
	}
	lines := []string{
		"[mcp_servers." + name + "]",
		`type = "stdio"`,
		"command = " + cli.Quote(srv.Command),
		"args = [" + strings.Join(args, ", ") + "]",
	}
	if len(srv.Env) > 0 {
		lines = append(lines, "", "[mcp_servers."+name+".env]")
		keys := make([]string, 0, len(srv.Env))
		for k := range srv.Env {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			lines = append(lines, k+" = "+cli.Quote(srv.Env[k]))
		}
	}
	return strings.Join(lines, "\n")
}

func (s *setup) codexConfigPath() string { return filepath.Join(s.home, ".codex", "config.toml") }

// editCodex removes the brain MCP server tables from ~/.codex/config.toml, then adds them back
// when add is true. An add and a remove keep a chrome-devtools table that differs from the brain
// table, because it can belong to the user.
func (s *setup) editCodex(add bool) ([]line, error) {
	path := s.codexConfigPath()
	before, found, err := readOptional(path)
	if err != nil {
		return nil, err
	}
	defined := found || add
	tables := map[string]string{}
	for _, name := range serverNames {
		tables[name] = tomlTable(name, s.server(name))
	}
	var lines []line
	names := serverNames
	isSame := func(name string) bool {
		return sameTable(tableBlock(before, "mcp_servers."+name), tables[name])
	}
	if found && hasTable(before, "mcp_servers."+chromeServer) && !isSame(chromeServer) {
		lines = append(lines, line{"warning", "MCP server " + chromeServer + " in " + path + " is not the brain server, so it stays"})
		names = []string{"brain-premises"}
	}
	changed := false
	for _, name := range names {
		had := defined && hasTable(before, "mcp_servers."+name)
		status := entryStatus(had, add, !isSame(name))
		lines = append(lines, entryLine(status, "MCP server "+name, path))
		changed = changed || status != "unchanged"
	}
	if !changed {
		return lines, nil
	}
	var drop, keep []string
	for _, name := range names {
		drop = append(drop, "mcp_servers."+name)
		keep = append(keep, tables[name])
	}
	out := strings.TrimRightFunc(dropTables(before, drop), unicode.IsSpace)
	if add {
		if out != "" {
			out += "\n\n"
		}
		out += strings.Join(keep, "\n\n")
	}
	if out != "" {
		out += "\n"
	}
	return lines, s.writeConfig(path, out)
}

// hookTrustTables names the [hooks.state."KEY"] table of each brain handler in
// ~/.codex/hooks.json whose command matches. Codex keys the trust of a hook by its place: the
// file, the event in snake case, the group index, and the handler index.
func (s *setup) hookTrustTables(match func(string) bool) ([]string, error) {
	path := filepath.Join(s.home, ".codex", "hooks.json")
	text, found, err := readOptional(path)
	if !found {
		return nil, err
	}
	config, err := parseObject(path, text)
	if err != nil {
		return nil, err
	}
	hooks, _ := config.get("hooks").(object)
	var tables []string
	for _, event := range hooks {
		groups, _ := event.val.([]any)
		for i, group := range groups {
			g, _ := group.(object)
			handlers, _ := g.get("hooks").([]any)
			for j, handler := range handlers {
				if !match(commandOf(handler)) {
					continue
				}
				key := path + ":" + snakeCase(event.key) + ":" + strconv.Itoa(i) + ":" + strconv.Itoa(j)
				tables = append(tables, "hooks.state."+cli.Quote(key))
			}
		}
	}
	return tables, nil
}

func snakeCase(s string) string {
	var b strings.Builder
	for i, r := range s {
		if i > 0 && unicode.IsUpper(r) && unicode.IsLower(rune(s[i-1])) {
			b.WriteByte('_')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

func commandOf(handler any) string {
	h, _ := handler.(object)
	command, _ := h.get("command").(string)
	return command
}

// trustTable is a table that editTrust removes, with the label of its status line.
type trustTable struct{ table, label string }

// trustTables lists the trust that editTrust removes: the [projects."DIR"] table of oldRoot,
// the root of the last install, when that root is gone. With all, it adds the table of this
// root and the trust of the brain hook.
func (s *setup) trustTables(oldRoot string, all bool) ([]trustTable, error) {
	var dirs []string
	if all {
		dirs = append(dirs, s.root)
	}
	if oldRoot != "" && oldRoot != s.root && !exists(oldRoot) {
		dirs = append(dirs, oldRoot)
	}
	var out []trustTable
	for _, dir := range dirs {
		out = append(out, trustTable{"projects." + cli.Quote(dir), "trusted project " + dir})
	}
	if !all {
		return out, nil
	}
	hooks, err := s.hookTrustTables(hasHookMarker)
	for _, table := range hooks {
		out = append(out, trustTable{table, "trust of the session premises hook"})
	}
	return out, err
}

// removeTrust removes trust tables from ~/.codex/config.toml. The brain never adds a trust:
// the user gives it in Codex.
func (s *setup) removeTrust(tables []trustTable) ([]line, error) {
	path := s.codexConfigPath()
	before, _, err := readOptional(path)
	if err != nil {
		return nil, err
	}
	var lines []line
	var found []string
	for _, t := range tables {
		had := hasTable(before, t.table)
		lines = append(lines, entryLine(entryStatus(had, false, false), t.label, path))
		if had {
			found = append(found, t.table)
		}
	}
	if len(found) == 0 {
		return lines, nil
	}
	return lines, s.writeConfig(path, dropTables(before, found))
}

func (s *setup) editTrust(oldRoot string, all bool) ([]line, error) {
	tables, err := s.trustTables(oldRoot, all)
	if err != nil {
		return nil, err
	}
	return s.removeTrust(tables)
}
