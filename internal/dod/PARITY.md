# Parity notes for the Go port of brain dod

Each line names one known difference between the Go `brain dod` command and the JS one.

- `dod run` with a non-numeric `GIT_CONFIG_COUNT`: Go stops with `GIT_CONFIG_COUNT is not a number` and exit 2. JS uses `Number()`, so `0x2` counts as 2 and `abc` writes `GIT_CONFIG_KEY_NaN`, which makes each git call of the checks fail.
- `dod run` output over 64 MiB: JS stops the check with status `ENOBUFS`. Go keeps the whole output.
- `dod run` at the 10 minute timeout: both send SIGTERM to the shell and write `exit ETIMEDOUT`. Go waits at most 5 more seconds for a child process that holds the output pipe open.
- `dod run` output with bytes that are not UTF-8: Go replaces each run of bad bytes with one U+FFFD. JS can write more than one U+FFFD for the same run.
- Tree fingerprint: Go sorts the changed paths by byte, JS by UTF-16 code unit. The order differs only for a path that mixes characters above U+FFFF with characters from U+E000 to U+FFFF.
- Case-insensitive lint patterns: JS with the `iu` flags also matches U+017F and U+212A as `s` and `k` in `\w`. Go does not.
- `dod list` with two DoDs that changed in the same millisecond: Go keeps them in file name order, JS in the order of its recursive directory read.
- Usage text of `brain dod` with a bad subcommand: Go adds the lines for `brain version`, `brain install`, `brain uninstall`, and `brain hook session-start` (cmd/brain/main.go).
