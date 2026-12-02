# Parity notes for the Go port of brain workspace check

Each line names one known difference between the Go `brain workspace check` and the JS one.

- Broken `skills-lock.json`: Go prints the encoding/json text, such as `invalid character 'b' looking for beginning of object key string`, where JS prints `Expected property name or '}' in JSON at position 2 (line 1 column 3)`.
- A `skills-lock.json` that holds valid JSON `null`: Go accepts it, where JS reports a broken lock.
