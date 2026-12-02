package install

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// configBox is a setup with an empty home and a root that holds the catalog, the OpenCode
// plugin, and the agent instructions.
func configBox(t *testing.T) *setup {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "root")
	home := filepath.Join(base, "home")
	write(t, filepath.Join(root, "hooks", "catalog.json"), newCatalog)
	write(t, filepath.Join(root, "hooks", "opencode", "session-premises.js"), "")
	write(t, filepath.Join(root, "templates", "agent-instructions.md"), "rules\n")
	mkdir(t, home)
	return &setup{home: home, root: root, bin: filepath.Join(home, ".local", "bin", "brain")}
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func text(lines []line) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.status + " " + l.text + "\n")
	}
	return b.String()
}

func TestJSONKeepsKeyOrderAndFormat(t *testing.T) {
	in := `{"b":1,"a":{"z":[],"y":{}},"c":[1,"x<y>&"],"d":null,"e":true}`
	v := must[any](t)(parseJSON("f", in))
	equal(t, compactJSON(v), in)
	equal(t, formatJSON(v), "{\n  \"b\": 1,\n  \"a\": {\n    \"z\": [],\n    \"y\": {}\n  },\n  \"c\": [\n    1,\n    \"x<y>&\"\n  ],\n  \"d\": null,\n  \"e\": true\n}\n")
	for _, bad := range []string{"{", "{} x", ""} {
		if _, err := parseJSON("/p", bad); err == nil || !strings.HasPrefix(err.Error(), "/p is not valid JSON: ") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestHooksApplyReplacesOnlyBrainHook(t *testing.T) {
	s := configBox(t)
	path := s.settingsPath()
	write(t, path, `{"model":"opus","hooks":{"SessionStart":[{"matcher":"startup","hooks":[{"type":"command","command":"other-hook"}]},{"hooks":[{"type":"command","command":"node /old/bin/session-premises.mjs"}]}]}}`)
	skip := map[string]bool{"codex": true, "opencode": true}

	must[[]line](t)(s.applyHooks(skip))
	added := read(t, path)
	has(t, added, `"model": "opus"`)
	has(t, added, `"matcher": "startup"`)
	hasNot(t, added, "session-premises.mjs")
	has(t, added, `"command": "\"`+s.bin+`\" hook session-start 2>/dev/null || true",`)
	must[[]line](t)(s.applyHooks(skip))
	equal(t, read(t, path), added)

	must[[]line](t)(s.removeHooks())
	equal(t, read(t, path), "{\n  \"model\": \"opus\",\n  \"hooks\": {\n    \"SessionStart\": [\n      {\n        \"matcher\": \"startup\",\n        \"hooks\": [\n          {\n            \"type\": \"command\",\n            \"command\": \"other-hook\"\n          }\n        ]\n      }\n    ]\n  }\n}\n")
}

func TestCodexTables(t *testing.T) {
	in := strings.Join([]string{
		"[mcp_servers.keep]", `command = "a"`, "",
		"[mcp_servers.brain-premises]", `command = "old"`, "",
		"[mcp_servers.brain-premises.env]", `BRAIN_ROOT = "/old"`, "",
		"[features]", "x = true", "",
	}, "\n")

	out := dropTables(in, []string{"mcp_servers.brain-premises"})
	hasNot(t, out, "brain-premises")
	has(t, out, "[mcp_servers.keep]")
	has(t, out, "[features]")

	equal(t, tomlTable("demo", server{Command: "cmd", Args: []string{"-y", "x"}, Env: map[string]string{"K": "v"}}),
		"[mcp_servers.demo]\ntype = \"stdio\"\ncommand = \"cmd\"\nargs = [\"-y\", \"x\"]\n\n[mcp_servers.demo.env]\nK = \"v\"")
}

func TestDropKeepsOtherTomlTables(t *testing.T) {
	removed := "[mcp_servers.brain-premises] # old server\ncommand = \"old\"\n"
	kept := "[features] # user settings\nx = true\n\n[[agents]]\nname = \"kept\"\n"
	equal(t, dropTables(removed+kept, []string{"mcp_servers.brain-premises"}), kept)
	equal(t, dropTables("[mcp_servers.brain-premises]\ncommand = \"old\"\n[[agents]]\nname = \"kept\"\n", []string{"mcp_servers.brain-premises"}), "[[agents]]\nname = \"kept\"\n")
}

func TestInstallCreatesConfig(t *testing.T) {
	s := configBox(t)
	skip := map[string]bool{"codex": true, "opencode": true}
	must[[]line](t)(s.applyHooks(skip))
	must[[]line](t)(s.editCodex(true))
	hookText := read(t, s.settingsPath())
	codexText := read(t, s.codexConfigPath())
	has(t, hookText, "hook session-start")
	has(t, codexText, "[mcp_servers.brain-premises]")
	has(t, codexText, "[mcp_servers.chrome-devtools]")

	must[[]line](t)(s.applyHooks(skip))
	must[[]line](t)(s.editCodex(true))
	equal(t, read(t, s.settingsPath()), hookText)
	equal(t, read(t, s.codexConfigPath()), codexText)
	equal(t, names(t, filepath.Join(s.home, ".claude")), []string{"settings.json"})
	equal(t, names(t, filepath.Join(s.home, ".codex")), []string{"config.toml"})
}

func TestHooksApplyWritesThreeTools(t *testing.T) {
	s := configBox(t)
	plugins := filepath.Join(s.home, ".config", "opencode", "plugins")
	mkdir(t, plugins)
	codexHooks := filepath.Join(s.home, ".codex", "hooks.json")
	write(t, codexHooks, `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"herdr-state","timeout":10}]}]}}`)
	link := filepath.Join(plugins, "brain-session-premises.js")

	first := text(must[[]line](t)(s.applyHooks(nil)))
	codex := read(t, codexHooks)
	has(t, codex, `"command": "herdr-state"`)
	has(t, codex, `"command": "\"`+s.bin+`\" hook session-start 2>/dev/null || true"`)
	equal(t, readlink(t, link), filepath.Join(s.root, "hooks", "opencode", "session-premises.js"))
	has(t, first, "added session premises hook to "+s.settingsPath()+"\n")
	has(t, first, "added session premises hook to "+codexHooks+"\n")
	has(t, first, "added "+link+"\n")

	claudeText := read(t, s.settingsPath())
	has(t, text(must[[]line](t)(s.applyHooks(nil))), "unchanged")
	equal(t, read(t, s.settingsPath()), claudeText)
	equal(t, read(t, codexHooks), codex)

	removed := text(must[[]line](t)(s.removeHooks()))
	has(t, removed, "removed session premises hook from "+codexHooks+"\n")
	has(t, removed, "removed "+link+"\n")
	equal(t, read(t, codexHooks), "{\n  \"hooks\": {\n    \"SessionStart\": [\n      {\n        \"hooks\": [\n          {\n            \"type\": \"command\",\n            \"command\": \"herdr-state\",\n            \"timeout\": 10\n          }\n        ]\n      }\n    ]\n  }\n}\n")
	equal(t, read(t, s.settingsPath()), "{\n  \"hooks\": {}\n}\n")
	if exists(link) {
		t.Error("the plugin link stays")
	}
}

func TestRemoveSkipsMissingConfig(t *testing.T) {
	s := configBox(t)
	must[[]line](t)(s.removeHooks())
	must[[]line](t)(s.editCodex(false))
	equal(t, names(t, s.home), []string{})
}

func TestInstallKeepsConfigSymlink(t *testing.T) {
	s := configBox(t)
	target := filepath.Join(s.home, "shared.toml")
	path := s.codexConfigPath()
	original := "[features] # keep this\nx = true\n"
	write(t, target, original)
	symlink(t, target, path)

	must[[]line](t)(s.editCodex(true))
	equal(t, readlink(t, path), target)
	has(t, read(t, target), "[features] # keep this\nx = true")
	equal(t, read(t, path+".brain-bak"), original)
	must[[]line](t)(s.editCodex(false))
	equal(t, read(t, target), original)
}

func TestConfigLinesNameTheEntry(t *testing.T) {
	s := configBox(t)
	settings := s.settingsPath()
	agents := filepath.Join(s.home, ".codex", "AGENTS.md")
	deny := func(add bool) string { return text(must[[]line](t)(s.editSettings(s.chromeDenyEntry(add)))) }
	instructions := func(block string) string { return text(must[[]line](t)(s.editInstructions(agents, block))) }

	equal(t, text(must[[]line](t)(s.guardAdd())), "added git confirmation rules to "+settings+"\n")
	equal(t, text(must[[]line](t)(s.guardAdd())), "unchanged git confirmation rules in "+settings+"\n")
	equal(t, text(must[[]line](t)(s.guardRemove())), "removed git confirmation rules from "+settings+"\n")
	equal(t, text(must[[]line](t)(s.guardRemove())), "unchanged git confirmation rules in "+settings+"\n")
	equal(t, deny(true), "added deny rule for the ecc chrome-devtools server to "+settings+"\n")
	equal(t, deny(true), "unchanged deny rule for the ecc chrome-devtools server in "+settings+"\n")
	equal(t, deny(false), "removed deny rule for the ecc chrome-devtools server from "+settings+"\n")
	write(t, agents, "# mine\n")
	equal(t, instructions("rules\n"), "added brain instructions to "+agents+"\n")
	write(t, agents, strings.Replace(read(t, agents), blockEnd, "old\n"+blockEnd, 1))
	equal(t, instructions("rules\n"), "updated brain instructions in "+agents+"\n")
	equal(t, instructions(""), "removed brain instructions from "+agents+"\n")
	equal(t, read(t, agents), "# mine\n")
}

func TestCodexLinesNameEachServer(t *testing.T) {
	s := configBox(t)
	codex := s.codexConfigPath()
	each := func(status, prep string) string {
		return status + " MCP server brain-premises " + prep + " " + codex + "\n" + status + " MCP server chrome-devtools " + prep + " " + codex + "\n"
	}
	edit := func(add bool) string { return text(must[[]line](t)(s.editCodex(add))) }

	equal(t, edit(true), each("added", "to"))
	equal(t, edit(true), each("unchanged", "in"))
	write(t, codex, strings.Replace(read(t, codex), `["mcp"]`, `["mcp-old"]`, 1))
	equal(t, edit(true), "updated MCP server brain-premises in "+codex+"\nunchanged MCP server chrome-devtools in "+codex+"\n")
	equal(t, edit(false), each("removed", "from"))
	equal(t, edit(false), each("unchanged", "in"))
}

func TestCodexKeepsUserChrome(t *testing.T) {
	s := configBox(t)
	codex := s.codexConfigPath()
	must[[]line](t)(s.editCodex(true))
	write(t, codex, strings.Replace(read(t, codex), `"chrome-mcp"`, `"--mine"`, 1))
	mine := read(t, codex)
	warning := "warning MCP server chrome-devtools in " + codex + " is not the brain server, so it stays\n"

	equal(t, text(must[[]line](t)(s.editCodex(true))), warning+"unchanged MCP server brain-premises in "+codex+"\n")
	equal(t, read(t, codex), mine)
	equal(t, text(must[[]line](t)(s.editCodex(false))), warning+"removed MCP server brain-premises from "+codex+"\n")
	after := read(t, codex)
	hasNot(t, after, "brain-premises")
	match(t, after, `(?s)\[mcp_servers\.chrome-devtools\].*"--mine"`)
}

func TestCodexComparesWholeTables(t *testing.T) {
	s := configBox(t)
	codex := s.codexConfigPath()
	must[[]line](t)(s.editCodex(true))
	// The node version wrote BRAIN_ROOT under brain-premises. The new table is a prefix of it.
	write(t, codex, strings.Replace(read(t, codex), `args = ["mcp"]`, "args = [\"mcp\"]\n\n[mcp_servers.brain-premises.env]\nBRAIN_ROOT = \"/old\"", 1))

	equal(t, text(must[[]line](t)(s.editCodex(true))), "updated MCP server brain-premises in "+codex+"\nunchanged MCP server chrome-devtools in "+codex+"\n")
	hasNot(t, read(t, codex), "BRAIN_ROOT")
}

func TestCodexKnowsItsReformattedChrome(t *testing.T) {
	s := configBox(t)
	codex := s.codexConfigPath()
	write(t, codex, "[mcp_servers.chrome-devtools]\ncommand = \""+s.bin+"\"\nargs = [ \"chrome-mcp\" ]\n")

	equal(t, text(must[[]line](t)(s.editCodex(true))), "added MCP server brain-premises to "+codex+"\nunchanged MCP server chrome-devtools in "+codex+"\n")
}

func TestGuardRemoveKeepsUserRules(t *testing.T) {
	s := configBox(t)
	path := s.settingsPath()
	write(t, path, `{"permissions":{"ask":["Bash(git push:*)"]}}`)

	must[[]line](t)(s.guardAdd())
	must[[]line](t)(s.guardAdd())
	for _, rule := range guardRules {
		equal(t, strings.Count(read(t, path), rule), 1)
	}
	equal(t, text(must[[]line](t)(s.guardRemove())), "removed git confirmation rules from "+path+"\n")
	equal(t, read(t, path), "{\n  \"permissions\": {\n    \"ask\": [\n      \"Bash(git push:*)\"\n    ]\n  }\n}\n")
}

func TestDryRunWritesNothing(t *testing.T) {
	s := configBox(t)
	s.dryRun = true
	mkdir(t, filepath.Join(s.home, ".config", "opencode", "plugins"))

	match(t, text(must[[]line](t)(s.applyHooks(nil))), `(?m)^added session premises hook to `)
	match(t, text(must[[]line](t)(s.guardAdd())), `^added git confirmation rules to `)
	match(t, text(must[[]line](t)(s.editCodex(true))), `^added MCP server brain-premises to `)
	equal(t, names(t, s.home), []string{".config"})
	equal(t, names(t, filepath.Join(s.home, ".config", "opencode", "plugins")), []string{})
}

func TestClaudeState(t *testing.T) {
	s := configBox(t)
	config := filepath.Join(s.home, ".claude.json")
	state := func() string { return must[string](t)(s.claudeState("brain-premises")) }

	equal(t, state(), "missing")
	write(t, config, `{"mcpServers":{"brain-premises":`+compactJSON(s.server("brain-premises"))+`}}`)
	equal(t, state(), "same")
	write(t, config, `{"mcpServers":{"brain-premises":{"type":"stdio","command":"`+s.bin+`","args":[]}}}`)
	equal(t, state(), "different")
	write(t, config, `{"mcpServers":{"brain-premises":{"command":"`+s.bin+`","type":"stdio","args":["mcp"]}}}`)
	equal(t, state(), "different")
}

func TestServerGetsRootOnlyInACheckout(t *testing.T) {
	s := configBox(t)
	equal(t, compactJSON(s.server("brain-premises")), `{"type":"stdio","command":"`+s.bin+`","args":["mcp"]}`)
	equal(t, compactJSON(s.server("chrome-devtools")), `{"type":"stdio","command":"`+s.bin+`","args":["chrome-mcp"]}`)
	mkdir(t, filepath.Join(s.root, ".git"))
	equal(t, compactJSON(s.server("brain-premises")), `{"type":"stdio","command":"`+s.bin+`","args":["mcp"],"env":{"BRAIN_ROOT":"`+s.root+`"}}`)
}

func TestSetGuardsKeepsOtherRules(t *testing.T) {
	settings := must[object](t)(parseObject("s", `{"model":"opus","permissions":{"allow":["Read"],"ask":["Bash(rm:*)","Bash(git push:*)"]}}`))
	added := setRules(settings, "ask", guardRules, true)
	equal(t, compactJSON(added), `{"model":"opus","permissions":{"allow":["Read"],"ask":["Bash(rm:*)","`+strings.Join(guardRules, `","`)+`"]}}`)
	equal(t, compactJSON(setRules(added, "ask", guardRules, true)), compactJSON(added))
	equal(t, compactJSON(setRules(added, "ask", guardRules, false)), `{"model":"opus","permissions":{"allow":["Read"],"ask":["Bash(rm:*)"]}}`)
	equal(t, compactJSON(setRules(object{}, "ask", guardRules, false)), `{"permissions":{}}`)
}

func TestSetChromeDenyKeepsOtherRules(t *testing.T) {
	settings := must[object](t)(parseObject("s", `{"permissions":{"ask":["Bash(git push:*)"],"deny":["Bash(rm -rf:*)"]}}`))
	added := setRules(settings, "deny", []string{chromeDeny}, true)
	equal(t, compactJSON(added), `{"permissions":{"ask":["Bash(git push:*)"],"deny":["Bash(rm -rf:*)","`+chromeDeny+`"]}}`)
	equal(t, compactJSON(setRules(added, "deny", []string{chromeDeny}, false)), compactJSON(settings))
}

func TestSetBlockKeepsUserText(t *testing.T) {
	added := setBlock("# mine\n", "rules")
	equal(t, added, "# mine\n\n<!-- brain:start -->\nrules\n<!-- brain:end -->\n")
	equal(t, setBlock(added, "rules"), added)
	equal(t, setBlock(added, ""), "# mine\n")
	equal(t, setBlock("", ""), "")
}

func TestOpencodeAgentTurnsOffMissingTools(t *testing.T) {
	out := must[string](t)(opencodeAgent("---\nname: brain-x\ndescription: \"Reads.\"\ntools: Read, Bash, Write, WebFetch\n---\nBody\n"))
	equal(t, out, "---\ndescription: \"Reads.\"\nmode: subagent\ntools:\n  edit: false\n  write: true\n  bash: true\n  webfetch: true\n  websearch: false\n---\nBody\n")
	if _, err := opencodeAgent("Body\n"); err == nil {
		t.Error("no error without frontmatter")
	}
}

func TestHooksSayWhyTheySkip(t *testing.T) {
	s := configBox(t)
	plugin := filepath.Join(s.home, ".config", "opencode", "plugins", "brain-session-premises.js")
	other := filepath.Join(s.home, "other", "session-premises.js")
	write(t, other, "")

	has(t, text(must[[]line](t)(s.applyHooks(nil))), "skipped "+plugin+" (OpenCode is not installed)\n")
	write(t, plugin, "mine")
	has(t, text(must[[]line](t)(s.applyHooks(nil))), "skipped "+plugin+" (a file, not a link)\n")
	has(t, text(must[[]line](t)(s.removeHooks())), "skipped "+plugin+" (a file, not a link)\n")
	equal(t, read(t, plugin), "mine")
	if err := os.Remove(plugin); err != nil {
		t.Fatal(err)
	}
	symlink(t, other, plugin)
	has(t, text(must[[]line](t)(s.removeHooks())), "skipped "+plugin+" (links to another checkout)\n")
	equal(t, readlink(t, plugin), other)
}

func TestConfigNamesBrokenJSON(t *testing.T) {
	s := configBox(t)
	settings := s.settingsPath()
	write(t, settings, "{")
	edits := map[string]func() ([]line, error){
		"guard-add":          s.guardAdd,
		"guard-remove":       s.guardRemove,
		"chrome-deny-add":    func() ([]line, error) { return s.editSettings(s.chromeDenyEntry(true)) },
		"chrome-deny-remove": func() ([]line, error) { return s.editSettings(s.chromeDenyEntry(false)) },
		"hooks-apply":        func() ([]line, error) { return s.applyHooks(nil) },
		"hooks-remove":       s.removeHooks,
	}
	for name, edit := range edits {
		if _, err := edit(); err == nil || !strings.HasPrefix(err.Error(), settings+" is not valid JSON: ") {
			t.Errorf("%s: %v", name, err)
		}
	}
	equal(t, read(t, settings), "{")
}

// trustBox writes a Codex config with the trust of the root, of a gone old root, of a live
// other root, of a dead project that is not a brain, and of the brain hook at 1:0.
func trustBox(t *testing.T) (s *setup, dirs map[string]string, before string, hook func(int) string) {
	s = configBox(t)
	hooks := filepath.Join(s.home, ".codex", "hooks.json")
	dirs = map[string]string{"root": s.root, "gone": filepath.Join(s.home, "gone"), "live": filepath.Join(s.home, "live"), "dead": otherProject}
	mkdir(t, dirs["live"])
	write(t, hooks, `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"herdr-state","timeout":10}]},{"hooks":[{"type":"command","command":"node /x/bin/session-premises.mjs","timeout":10}]}]}}`)
	table := func(key, l string) string { return "[" + key + "]\n" + l + "\n" }
	hook = func(n int) string {
		return table(`hooks.state."`+hooks+`:session_start:`+string(rune('0'+n))+`:0"`, `trusted_hash = "sha256:`+string(rune('0'+n))+`"`)
	}
	parts := []string{"[features]\nhooks = true\n"}
	for _, key := range []string{"root", "gone", "live", "dead"} {
		parts = append(parts, table(`projects."`+dirs[key]+`"`, `trust_level = "trusted"`))
	}
	parts = append(parts, "[hooks.state]\n", hook(0), hook(1))
	before = strings.Join(parts, "\n")
	write(t, s.codexConfigPath(), before)
	return s, dirs, before, hook
}

func TestCodexTrustRemoveKeepsOtherProjects(t *testing.T) {
	s, dirs, before, hook := trustBox(t)
	path := s.codexConfigPath()
	lines := func(status, prep string) string {
		var out string
		for _, label := range []string{"trusted project " + dirs["root"], "trusted project " + dirs["gone"], "trust of the session premises hook"} {
			out += status + " " + label + " " + prep + " " + path + "\n"
		}
		return out
	}

	dry := *s
	dry.dryRun = true
	equal(t, text(must[[]line](t)(dry.editTrust(dirs["gone"], true))), lines("removed", "from"))
	equal(t, read(t, path), before)
	equal(t, text(must[[]line](t)(s.editTrust(dirs["gone"], true))), lines("removed", "from"))

	after := read(t, path)
	for _, gone := range []string{dirs["root"] + `"`, dirs["gone"] + `"`, ":session_start:1:0"} {
		hasNot(t, after, gone)
	}
	for _, kept := range []string{dirs["live"], dirs["dead"], "[features]", "[hooks.state]\n", hook(0)} {
		has(t, after, kept)
	}
	equal(t, read(t, path+".brain-bak"), before)
	equal(t, text(must[[]line](t)(s.editTrust(dirs["gone"], true))), lines("unchanged", "in"))
}

func TestCodexTrustCleanRemovesOnlyAGoneRoot(t *testing.T) {
	s, dirs, before, _ := trustBox(t)
	path := s.codexConfigPath()

	for _, old := range []string{"", dirs["live"], dirs["root"]} {
		equal(t, text(must[[]line](t)(s.editTrust(old, false))), "")
	}
	equal(t, read(t, path), before)

	equal(t, text(must[[]line](t)(s.editTrust(dirs["gone"], false))), "removed trusted project "+dirs["gone"]+" from "+path+"\n")
	equal(t, read(t, path), strings.Replace(before, `[projects."`+dirs["gone"]+`"]`+"\ntrust_level = \"trusted\"\n\n", "", 1))
}

func TestOldHookTrustGoes(t *testing.T) {
	s, _, _, hook := trustBox(t)
	path := s.codexConfigPath()

	equal(t, text(must[[]line](t)(s.removeOldHookTrust())), "removed trust of the old session premises hook from "+path+"\n")
	hasNot(t, read(t, path), ":session_start:1:0")
	has(t, read(t, path), hook(0))
}

func TestChangesSinceListsNewerReleases(t *testing.T) {
	log := strings.Join([]string{
		"# Changelog", "",
		"## [0.3.0](https://example.invalid/compare/v0.2.0...v0.3.0) (2026-11-02)", "",
		"### Features", "",
		"* add a thing ([abc1234](https://example.invalid/commit/abc1234))", "",
		"## [0.2.0](https://example.invalid/compare/v0.1.0...v0.2.0) (2026-10-26)", "",
		"### Bug Fixes", "",
		"* fix a thing ([def5678](https://example.invalid/commit/def5678))", "",
	}, "\n")

	equal(t, changesSince(log, "0.2.0"), []string{"0.3.0 (2026-11-02)", "Features", "* add a thing"})
	equal(t, len(changesSince(log, "0.3.0")), 0)
	equal(t, len(changesSince(log, "0.1.9")), 6)
}

func TestHasHookMarkerMatchesBothVersions(t *testing.T) {
	for _, command := range []string{`"/b/brain" hook session-start 2>/dev/null || true`, `node "/r/bin/session-premises.mjs"`} {
		if !hasHookMarker(command) {
			t.Error(command)
		}
	}
	if slices.ContainsFunc([]string{"other-hook", "herdr-state"}, hasHookMarker) {
		t.Error("a user hook matches")
	}
}
