# Exporting a tool list

MCPstet compares files. It never contacts a server, so you need to save the
server's `tools/list` result first. Both recipes below **start the server**, so run
them where you would normally trust it.

## Recommended: save the raw response

For servers that run as a local command. Use a POSIX shell. On Windows, Git Bash works.

```sh
{
  echo '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"export","version":"1"}}}'
  echo '{"jsonrpc":"2.0","method":"notifications/initialized"}'
  echo '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
  sleep 5
} | <server command> | grep '"id":2[,}]' > export.json
```

This keeps exactly what the server sent. If the server needs longer to start, raise
the `sleep`. An empty or partial file is rejected by MCPstet, not treated as a match.

If the server splits its list into pages, MCPstet says so and refuses the file. Use
Inspector in that case.

## Alternative: MCP Inspector

For HTTP servers, servers that need sign-in and servers that page their list.

```sh
npx @modelcontextprotocol/inspector --cli <server command or URL> --method tools/list --output export.json
```

Inspector changes the list in two ways, and reports neither (tested with 2.19.0):

- **It drops tools that fail its own checks.** A test server sent two tools, one with
  `"annotations": []`. The export held one tool, and Inspector exited 0 without a
  warning. A more lenient client could still load the missing tool.
- **It removes fields it does not know.** For Chrome DevTools MCP it removed
  `annotations.category` from every tool.

So with Inspector, MCPstet can only vouch for what Inspector kept.

## Either way

- **Use one recipe per server.** The two give different files for the same server, so
  switching between them shows up as changes.
- **Use the same credentials and scopes.** A server may list different tools for
  different callers.
- **Do not use `>` in Windows PowerShell 5.1.** It writes UTF-16, which MCPstet
  rejects with an explanation.
