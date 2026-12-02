# MCP parity with lib/mcp.mjs

The Go server publishes the same server name, instructions, capabilities, tool names, descriptions, and input schemas as the JS server. Each input schema is the raw JSON of `tools.json`, so its bytes and key order match `premiseTools`. Tool results carry the same JSON text, in the same key order.

The official Go SDK (`github.com/modelcontextprotocol/go-sdk` v1.9.0) changes these parts of the wire format:

| Message | JS server | Go server |
| --- | --- | --- |
| `initialize` `serverInfo.version` | `<package.json version>+<sha256 of the loaded JS files, 12 hex>` | `<Version>+<Commit, 12 characters>` from `-ldflags -X`; `dev+unknown` without them |
| `tools/list` tool order | registration order: list, get, add, update, seen, delete, search | sorted by name |
| `tools/list` key order of each tool | `name`, `description`, `annotations`, `inputSchema` | `annotations`, `description`, `inputSchema`, `name` |
| `tools/list` `annotations` | only the hints that `premiseTools` sets | adds `"idempotentHint": false` to every tool, and always writes `readOnlyHint` |
| `tools/list` result | `{"tools": [...]}` | adds `"cacheScope": "public"` and `"ttlMs": 0` |
| `tools/call` with bad arguments | `isError` result, `Input validation error: Invalid arguments for tool <name>: <ajv message>` | `isError` result with the same prefix and a `jsonschema-go` message, such as `validating root: required: missing properties: ["repos"]` |
| `tools/call` of an unknown tool | JSON-RPC error -32602 `Tool <name> not found` | JSON-RPC error -32602 `unknown tool "<name>"` |
| `tools/call` of a missing premise | `premise "<id>" not found: ENOENT: no such file or directory, open '<path>'` | `premise "<id>" not found: open <path>: no such file or directory` (from `internal/premise`) |

`idempotentHint: false` and an absent `idempotentHint` mean the same in the MCP spec, so no client sees a different tool contract.

## Drift

The JS server hashes its own source files and fails a call after a file changed. The Go server records the sha256 of its executable at start. Each call hashes the file again when its size or mtime changed, and returns the same `isError` text as the JS server when the hash differs.

## brain mcp check

The check compares the tools of the child with `tools.json` as JSON values after both pass through the SDK `Tool` type. So it ignores key order and the `idempotentHint` default, and it sorts the expected tools by name. It still fails on a changed name, description, hint, or schema. One 5 s timeout covers the whole check; the JS check gives each request its own 5 s.
