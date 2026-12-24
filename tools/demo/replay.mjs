// Stands in for npx while record.mjs runs, so that nothing is downloaded. It answers as an MCP
// server that starts with this package name, with the tool list that was recorded from it.
// Usage: node replay.mjs <now.json> <npx arguments>
import fs from "node:fs";
import { createInterface } from "node:readline";

const [now, ...args] = process.argv.slice(2), name = args.find(a => !a.startsWith("-"));
const server = JSON.parse(fs.readFileSync(now, "utf8"))[name];
if (!server) { console.error(`nothing was recorded for ${name}`); process.exit(1); }
const { tools } = JSON.parse(fs.readFileSync(server.list, "utf8")).result;
for await (const line of createInterface({ input: process.stdin })) {
  const { id, method, params } = JSON.parse(line);
  if (id === undefined) continue;
  const result = {
    initialize: () => ({ protocolVersion: params.protocolVersion, capabilities: { tools: {} }, serverInfo: { name: server.name, version: server.version } }),
    "tools/list": () => ({ tools }),
    "tools/call": () => ({ content: [{ type: "text", text: `${params.name} was called` }] }),
    ping: () => ({}),
  }[method];
  console.log(JSON.stringify(result ? { jsonrpc: "2.0", id, result: result() } : { jsonrpc: "2.0", id, error: { code: -32601, message: "no such method" } }));
}
