# Parity notes for the Go port of the premise store

Each line names one known difference between the Go `brain premise` and `brain scope` commands and the JS ones.

- YAML syntax error reason: Go prints the go.yaml.in/yaml/v4 text, such as `yaml: line 1: mapping values are not allowed in this context`, where JS prints `Nested mappings are not allowed in compact mappings at line 1, column 4`.
- Missing note: Go prints `premise "x" not found: open PATH: no such file or directory`, where JS prints `premise "x" not found: ENOENT: no such file or directory, open 'PATH'`.
- Symbolic link note: the suffix after `Replace it with the file:` is the Go error `open PATH: too many levels of symbolic links`, not the JS `ELOOP: ...` text.
- Invalid brain.config.json: Go prints the encoding/json text, such as `invalid character 'b' looking for beginning of object key string`, where JS prints `Expected property name or '}' in JSON at position 2 (line 1 column 3)`.
- brain.config.json with a wrong value type, such as `"owners": "x"`: Go fails with a JSON type error, where JS accepts it.
- A YAML number keeps its source text in Go (`1.50`, `0x1F`), where JS prints the parsed number (`1.5`, `31`).
- `premise seen --date ""`: Go records today, where JS writes an empty date and fails the seen check.
- Update of a frontmatter key edits only its value lines. JS reserializes the whole frontmatter, so it also normalizes spacing, flow collections of other keys, and comments on the changed line, which Go keeps as they are.
- A changed block scalar (`>` or `|`) keeps its indicator with `-` chomping and one line of text in both, but Go does not reproduce other JS block options such as an explicit indent.
- Usage text: Go adds the lines for `brain version`, `brain install`, `brain uninstall`, and `brain hook session-start`.
