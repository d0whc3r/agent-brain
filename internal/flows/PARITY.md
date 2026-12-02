# Parity of internal/flows with lib/flows.mjs

`brain next`, `brain next --json`, `brain next --no-pr --json`, and `brain flows` print the same bytes and exit with the same code as `node bin/brain.mjs`. The check ran on this repo and on a scratch repo with a scratch home that holds a home flow with nested keys and a date.

## Accepted differences

- `brain next --request TEXT` prints the confidence with `%.2f`, which rounds an exact tie such as 0.125 to even (`0.12`). JS `toFixed(2)` rounds it up (`0.13`).
- A flow signal `scopes`, `repos`, or `pr` with a scalar value matches as a list of one item. JS tests `scopes` and `repos` as a substring of the string, and throws for a `null` `scopes`, `repos`, or `kinds`. Go does not match these flows.
- `gh pr view` output that is not JSON gives the PR state `unknown`. JS throws.
- `changed` is sorted by bytes. JS sorts by UTF-16 code units, which differ only for characters outside the Basic Multilingual Plane.
- `--json` escapes U+2028, U+2029, and invalid UTF-8 in strings, and writes a float exponent as `1e+21`, where JS writes `1e21`.
