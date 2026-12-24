// Runs MCPstet on real data and saves what it prints and answers.
// Usage: node record.mjs [folder]   (the default is work/ in the output folder)
// Nothing is downloaded, no settings of this computer are read or changed, and no browser opens.
import { execFileSync, spawn } from "node:child_process";
import { createHash } from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { createInterface } from "node:readline";
import { fileURLToPath } from "node:url";
import { goBuild, readJSON, recordingFiles, run, save } from "./kit.mjs";
import { terminal } from "./terminal.mjs";
import { cases } from "./cases.mjs";
import config from "./demo.config.mjs";

const here = path.dirname(fileURLToPath(import.meta.url)), repo = path.resolve(here, "../.."), work = path.resolve(here, config.out, "work"), to = path.resolve(process.argv[2] ?? work);
// Its own home folder, so that MCPstet finds only the settings that are written here. It is always
// at the same place, because MCPstet makes the ids of the servers from it, and it can't be in the
// temporary folder, because MCPstet refuses to be set up from there.
const box = path.join(work, "sandbox"), home = path.join(box, "home"), project = path.join(home, "project"), bin = path.join(box, "bin");
fs.rmSync(box, { recursive: true, force: true });
for (const dir of [project, bin, path.join(project, ".git")]) fs.mkdirSync(dir, { recursive: true });

const exe = path.join(bin, "mcpstet.exe"), helper = path.join(bin, "helper/mcpstet.exe");
goBuild(repo, exe);
goBuild(repo, helper, { files: recordingFiles });

const lists = {
  chrome: { before: path.join(repo, "testdata/chrome-devtools-mcp/1.13.0.json"), after: path.join(repo, "testdata/chrome-devtools-mcp/1.14.0.json") },
  svelte: { before: path.join(here, "data/svelte/before.json"), after: path.join(here, "data/svelte/after.json") },
};
const env = { ...process.env, USERPROFILE: home, HOME: home, APPDATA: path.join(home, "AppData/Roaming"), LOCALAPPDATA: path.join(home, "AppData/Local"), PATH: bin + path.delimiter + process.env.PATH, NO_COLOR: "1", MCPSTET_DEMO_LINK: path.join(box, "link"), SSH_CONNECTION: "", SSH_TTY: "" };
// The home folder of this computer is nobody's business, and longer than a real one.
const tidy = text => text.replaceAll(home, "C:\\Users\\you").replaceAll(home.replaceAll("\\", "\\\\"), "C:\\\\Users\\\\you").replaceAll(helper, "mcpstet");

// ---- One day with the guard: set up, then the server changes. ----
const latest = "chrome-devtools-mcp@latest", svelte = "@sveltejs/mcp", now = path.join(box, "now.json");
const serve = which => fs.writeFileSync(now, JSON.stringify({
  [latest]: { name: "chrome_devtools", version: which === "after" ? "1.14.0" : "1.13.0", list: lists.chrome[which] },
  [svelte]: { name: "Svelte MCP", version: "", list: lists.svelte.before },
}));
fs.writeFileSync(path.join(bin, "npx.cmd"), `@"${process.execPath}" "${path.join(here, "replay.mjs")}" "${now}" %*\r\n`);
// In the settings, MCPstet writes where it is itself. "go install" puts it into this folder.
const settings = path.join(home, ".claude.json"), quoted = p => p.replaceAll("\\", "\\\\"), readSettings = () => tidy(fs.readFileSync(settings, "utf8").replaceAll(quoted(helper), quoted("C:\\Users\\you\\go\\bin\\mcpstet.exe")));
fs.writeFileSync(settings, JSON.stringify({ mcpServers: { "chrome-devtools": { command: "npx", args: ["-y", latest] }, svelte: { command: "npx", args: ["-y", svelte] } } }, null, 2) + "\n");

const settingsBefore = readSettings(), first = [];
serve("before");
const on = await terminal(helper, helper, ["guard", "on"], { cwd: project, env, answers: [["Continue? [y/N]:", "y"]], approve: r => first.push({ title: r.title, step: r.step, answers: r.answers, yes: r.yes }) });
if (on.code !== 0) throw new Error(`guard on ended with ${on.code}\n${on.text}`);
const settingsAfter = readSettings();

// What an app does: it starts the command in its settings, and asks for the tools.
function app(name, calls = []) {
  const entry = JSON.parse(fs.readFileSync(settings, "utf8")).mcpServers[name];
  return new Promise((resolve, reject) => {
    const child = spawn(entry.command, entry.args, { cwd: project, env, stdio: ["pipe", "pipe", "ignore"] }), answers = [];
    const ask = [["initialize", { protocolVersion: "2025-11-25", capabilities: {}, clientInfo: { name: "demo", version: "1" } }], ["tools/list", {}], ...calls.map(tool => ["tools/call", { name: tool, arguments: {} }])];
    const send = id => child.stdin.write(JSON.stringify({ jsonrpc: "2.0", id, method: ask[id][0], params: ask[id][1] }) + "\n");
    child.on("error", reject);
    createInterface({ input: child.stdout }).on("line", line => {
      const m = JSON.parse(line);
      if (m.id === undefined) return;
      answers.push(m);
      if (m.id === 0) child.stdin.write(JSON.stringify({ jsonrpc: "2.0", method: "notifications/initialized" }) + "\n");
      m.id + 1 < ask.length ? send(m.id + 1) : child.stdin.end();
    });
    child.on("close", () => (answers.length === ask.length ? resolve(answers) : reject(new Error(`the app got ${answers.length} answers`))));
    send(0);
  });
}
const digest = tools => createHash("sha256").update(JSON.stringify(tools)).digest("hex");
const sent = which => readJSON(lists.chrome[which]).result.tools;
const text = (tools, name) => tools.find(t => t.name === name).description;
const [, quiet] = await app("chrome-devtools");
serve("after");
const [, changed, called] = await app("chrome-devtools", ["resize_page"]);
const day = {
  sameBefore: digest(quiet.result.tools.map(t => t.name)) === digest(sent("before").map(t => t.name)),
  tools: changed.result.tools.length,
  resize: { server: text(sent("after"), "resize_page"), app: text(changed.result.tools, "resize_page"), called: called.result.content.map(c => c.text) },
};

const session = (args, codes) => run(helper, args, { cwd: project, env, codes, shown: "mcpstet" }).then(r => ({ ...r, text: tidy(r.text) }));
const status = await session(["guard", "status"], [1]);
const off = await session(["guard", "off", "--all"], [0]), restored = readSettings() === settingsBefore;
// The same with servers in all three apps, as proof that it finds them.
const one = name => JSON.stringify({ mcpServers: { [name]: { command: "npx", args: ["-y", svelte] } } });
for (const [file, name] of [["AppData/Roaming/Claude/claude_desktop_config.json", "in-desktop"], [".cursor/mcp.json", "in-cursor"]]) { fs.mkdirSync(path.dirname(path.join(home, file)), { recursive: true }); fs.writeFileSync(path.join(home, file), one(name)); }
const apps = await session(["guard", "status"], [0, 1]);

// ---- In a repository: the first list, then the check in a pull request. ----
const repository = path.join(box, "repository"), list = (name, from) => fs.copyFileSync(from, path.join(repository, name));
fs.mkdirSync(repository);
list("chrome-devtools.json", lists.chrome.before);
const snapshot = await terminal(helper, exe, ["snapshot", "chrome-devtools.json", "--name", "chrome-devtools", "--terminal"], { cwd: repository, env, answers: [["Press Enter to", "chrome-devtools"]] });
if (snapshot.code !== 0) throw new Error(`snapshot ended with ${snapshot.code}\n${snapshot.text}`);
const baseline = fs.readFileSync(path.join(repository, ".mcpstet/chrome-devtools.json"), "utf8");
const commands = [];
for (const [state, from] of [["same", lists.chrome.before], ["changed", lists.chrome.after]]) {
  list("chrome-devtools.json", from);
  for (const args of [["verify"], ["diff"], ["verify", "--json"]]) {
    const [command, ...options] = args, { ms: _, ...r } = await run(exe, [command, "chrome-devtools.json", "--name", "chrome-devtools", ...options], { cwd: repository, env, codes: [0, 1] });
    commands.push({ state, ...r });
  }
}

// ---- The reviews that the page runs live, here with the native program. ----
const asked = cases(lists).map(({ change, ...more }) => ({ ...more, change: { ...change, approved: Buffer.from(change.approved).toString("base64"), sent: Buffer.from(change.sent).toString("base64") } }));
const other = path.join(box, "answers");
fs.mkdirSync(other);
const answers = JSON.parse(execFileSync(helper, ["demo-answers"], { cwd: other, env: { ...env, USERPROFILE: other, HOME: other }, input: JSON.stringify(asked.map(({ change, approve }) => ({ change, approve }))), encoding: "utf8", maxBuffer: 1 << 28 }));
for (const [i, a] of answers.entries()) if (a.error && !asked[i].mayFail) throw new Error(`${asked[i].name}: ${a.error}`);

save(path.join(to, "runs.json"), {
  runs: { on: { command: ["mcpstet", "guard", "on"], text: tidy(on.text), code: on.code, ms: on.ms }, status, off, apps },
  restored,
  settings: { before: settingsBefore, after: settingsAfter }, first, day, baseline, commands,
  // When something was held depends on the clock.
  answers: asked.map(({ name, approve }, i) => ({ name, approve, ...answers[i], held: answers[i].held?.replace(/("(?:since|instructionsSince)": ?)"[^"]+"/g, '$1"(the time)"') })),
});
fs.rmSync(box, { recursive: true, force: true });
console.log(`4 runs, ${commands.length} commands and ${answers.length} reviews in ${to}`);
