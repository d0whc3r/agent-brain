// The Claude Code permission rules that install.sh adds to ~/.claude/settings.json.

import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";

import { isDryRun, parseJson } from "../hooks/install.mjs";

// Git commands that need a confirmation in Claude Code. They enforce the premises
// no-commit-push-unasked and no-schema-or-deploy-unasked for git, so the rule does not
// depend on the model reading it. After git-guardrails-claude-code in mattpocock/skills.
// brain home sync commits and pushes the home from node, where the git rules do not match.
export const guardRules = [
  "Bash(git commit:*)",
  "Bash(git push:*)",
  "Bash(git reset --hard:*)",
  "Bash(git clean:*)",
  "Bash(git branch -D:*)",
  "Bash(brain home sync:*)",
];

// The chrome-devtools server of the ecc plugin starts Chrome without the profile of the scope and
// keeps screenshots outside the screenshot folder, so Claude Code denies all of its tools.
export const chromeDeny = "mcp__plugin_ecc_chrome-devtools";

// setRules removes rules from permissions[key], then adds them back when add is true. Other rules
// stay.
function setRules(settings, { key, rules }, add) {
  const permissions = settings.permissions ?? {};
  const kept = (permissions[key] ?? []).filter((rule) => !rules.includes(rule));
  if (add) {
    kept.push(...rules);
  }
  const next = { ...permissions, [key]: kept };
  if (kept.length === 0) {
    delete next[key];
  }
  return { ...settings, permissions: next };
}

// rules defaults to every guard rule. A remove passes the rules that install added, so a rule
// that the user had before the install stays.
export const setGuards = (settings, add, rules = guardRules) => setRules(settings, { key: "ask", rules }, add);
export const setChromeDeny = (settings, add) => setRules(settings, { key: "deny", rules: [chromeDeny] }, add);

// The guard record lists the guard rules that install added, one on each line. Uninstall
// removes only these, so a rule that the user had before the install stays.
const guardRecordPath = (home) => join(home, ".local", "share", "agent-brain", "guard-rules.txt");
// Only the brain adds this rule, so it marks the guard rules of an install before the record.
const brainRule = "Bash(brain home sync:*)";

// readGuardRecord returns the recorded rules, or null when there is no record.
function readGuardRecord(home) {
  const path = guardRecordPath(home);
  return existsSync(path) ? readFileSync(path, "utf8").split("\n").filter(Boolean) : null;
}

// recordGuards runs before guard-add and after guard-remove. Before an add, it keeps the rules
// of the record and adds each guard rule that settings.json lacks. After a remove, it deletes
// the record. A dry run writes nothing.
export function recordGuards(home, add) {
  const path = guardRecordPath(home);
  if (isDryRun()) {
    return;
  }
  if (!add) {
    rmSync(path, { force: true });
    return;
  }
  const settings = join(home, ".claude", "settings.json");
  const ask = existsSync(settings) ? (parseJson(settings, readFileSync(settings, "utf8")).permissions?.ask ?? []) : [];
  const legacy = ask.includes(brainRule) ? guardRules.filter((rule) => ask.includes(rule)) : [];
  const owned = new Set([...(readGuardRecord(home) ?? legacy), ...guardRules.filter((rule) => !ask.includes(rule))]);
  mkdirSync(dirname(path), { recursive: true });
  writeFileSync(
    path,
    guardRules
      .filter((rule) => owned.has(rule))
      .map((rule) => `${rule}\n`)
      .join(""),
  );
}

// guardEntry is the guard rules entry of ~/.claude/settings.json for editEntry. A remove takes
// the recorded rules, or every guard rule when there is no record.
export function guardEntry(home, add) {
  const rules = add ? guardRules : (readGuardRecord(home) ?? guardRules);
  return {
    change: (settings) => setGuards(settings, add, rules),
    has: (text) => rules.some((rule) => text.includes(rule)),
    label: "git confirmation rules",
  };
}
