package hook

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// pluginChecks imports the OpenCode plugin through its link and checks it against the stub
// brain. STUB_FAIL makes the stub exit 3.
const pluginChecks = `
import assert from "node:assert/strict";
import { writeFile } from "node:fs/promises";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

const [plugin, scratch] = process.argv.slice(2);
const { attach, loadPremiseText, markerTime } = await import(pathToFileURL(plugin).href);

function context(event, get) {
  return { session: { hook: (_name, fn) => fn(event), get } };
}

const event = { sessionID: "ses_1", system: [] };
await attach(context(event, () => ({ location: { directory: "/repo" } })), async () => "Brain: repo demo.\n");
assert.equal(event.system[0].text, "Brain: repo demo.\n");

const quiet = { sessionID: "ses_1", system: [] };
const logged = [];
const error = console.error;
console.error = (...args) => logged.push(args);
await attach(context(quiet, () => { throw new Error("down"); }), async () => "x");
console.error = error;
assert.deepEqual(quiet.system, []);
assert.equal(logged.length, 1);
assert.equal(logged[0][0], "brain session-premises:");
assert.equal(logged[0][1].message, "down");

assert.equal(await loadPremiseText("/repo-a"), "Brain: from the stub.\n");
assert.equal(await loadPremiseText("/repo-a"), "Brain: from the stub.\n");

process.env.STUB_FAIL = "1";
await assert.rejects(loadPremiseText("/repo-b"), /session-premises exited 3: stub failed/u);
assert.equal(await loadPremiseText("/repo-b"), "");

const file = join(scratch, "file");
await writeFile(file, "");
assert.equal(await markerTime(join(scratch, "missing")), 0);
await assert.rejects(markerTime(join(file, "premises")), { code: "ENOTDIR" });
`

func TestOpencodePluginRunsBrain(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not on PATH")
	}
	source, err := os.ReadFile(filepath.Join("..", "..", "hooks", "opencode", "session-premises.js"))
	if err != nil {
		t.Fatal(err)
	}
	root, base := t.TempDir(), t.TempDir()
	plugin := filepath.Join(root, "hooks", "opencode", "session-premises.js")
	writeFile(t, plugin, string(source))
	calls := filepath.Join(base, "calls.txt")
	writeFile(t, filepath.Join(root, "brain"), "#!/bin/sh\necho \"$*\" >> '"+calls+"'\ncat >> '"+calls+"'\necho >> '"+calls+"'\n"+
		"if [ -n \"$STUB_FAIL\" ]; then echo 'stub failed' >&2; exit 3; fi\necho 'Brain: from the stub.'\n")
	if err := os.Chmod(filepath.Join(root, "brain"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "plugins", "brain-session-premises.js")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(plugin, link); err != nil {
		t.Fatal(err)
	}
	checks := filepath.Join(base, "checks.mjs")
	writeFile(t, checks, pluginChecks)

	cmd := exec.Command(node, checks, link, base)
	cmd.Env = append(os.Environ(), "BRAIN_BIN=", "BRAIN_HOME="+filepath.Join(base, "home"), "STUB_FAIL=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	data, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	want := "hook session-start\n{\"cwd\":\"/repo-a\"}\nhook session-start\n{\"cwd\":\"/repo-b\"}\n"
	if string(data) != want {
		t.Errorf("calls = %q", data)
	}
}
