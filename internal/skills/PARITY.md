# Parity notes for the Go port of the skills commands

Each line names one known difference between the Go `brain link-skills`, `brain accept-skill`, and `brain skills` commands and the JS ones.

- Skills runner: Go prints and runs `npx -y skills@1.10.0 ...`, where JS runs the same version through pnpm.
- Skills working directory: Go runs skills in a temp dir that holds a link to `.agents` of the brain root and a copy of `skills-lock.json`, and copies the lock back after a run that passes. JS runs skills in the brain root. The project install still lands in `.agents/skills` of the brain root.
- A missing skills executable exits 2 in Go, where JS exits 1 with `ENOENT`.
- Catalog: Go writes only the `agents` and `skills` keys, and only `name`, `source`, and `kinds` in each row. JS keeps every key of `skills/third-party.json`.
- Order of `removed` lines in one target: Go sorts the names, where JS uses the order of `readdir`.
- A link target compares with the brain source dirs after `filepath.Dir`, which cleans the path. JS uses `path.dirname`, which keeps a doubled slash.
- A `name:` or `description:` line with CRLF endings: Go leaves the `\r` out of the match, as JS does, through `[^\r\n]*`.
- Invalid `skills/third-party.json` or `skills/internal.json`: Go prints the encoding/json text, not the JS `JSON.parse` text.
- `brain skills add`, `update`, `sync`, and `remove` run only in a brain root that holds `.git`. In a release install they exit 1 with `brain skills <cmd>: third-party skills come with each brain release. Run brain update to get new ones.` JS has no release install.
