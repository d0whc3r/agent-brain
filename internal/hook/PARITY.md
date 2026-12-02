# Parity of internal/hook with bin/session-premises.mjs

`brain hook session-start` and `brain hook session-start --format agy` print the same bytes as `node bin/session-premises.mjs` with and without `--format agy`, for the stdin forms `{"cwd": DIR}` and `{"workspacePaths": [DIR]}`. The check ran on this repo and on a scratch repo with a scratch home.

## Accepted differences

- The line `The brain checkout is N commits behind origin` needs a `.git` in the brain root. A release install has none and prints nothing.
- Stdin that is not JSON prints `The brain cannot load premises: ... Tell the user.` and exits 0. JS throws and exits 1.
- The background `git pull --ff-only` of the home runs in the process group of the hook. JS starts it in a new session (`detached: true`). Both do not wait for it, and both send its output to the null device.
- An error text comes from Go, such as `brain.config.json: unexpected end of JSON input`, where JS prints the V8 JSON error text.
