// Puts the page, the recorded data and MCPstet itself into one HTML file.
// Usage: node build.mjs [file]   (after record.mjs)
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { browserFiles, fill, goBuild, need, pack, pretty } from "./kit.mjs";
import { evidence, facts, unproven } from "./facts.mjs";
import { approved, attack, harmless, reworded, tickets, yours } from "./cases.mjs";
import config from "./demo.config.mjs";

const here = path.dirname(fileURLToPath(import.meta.url)), repo = path.resolve(here, "../.."), out = path.resolve(here, config.out);
const text = file => fs.readFileSync(file, "utf8").replaceAll("\r\n", "\n");
const page = name => text(path.join(here, "page", name)), proof = evidence(), { runs, answer } = proof;
const said = review => review.answers.flatMap(a => a.lines.map(l => l.text));

// ---- What the page's examples depend on. facts.mjs has the proof for its sentences. ----
const story = answer("attack"), soft = answer("reworded"), chrome = answer("chrome"), svelte = answer("svelte"), own = answer("yours");
const readTicket = a => a.gets.tools.find(t => t.name === "read_ticket").description;
need(story.gets.state === "frozen" && story.gets.refused.join() === "read_ticket" && readTicket(story) === approved, "the attack is frozen, and the AI keeps the approved text");
need(said(story.reviews[0]).includes("Tells the AI to keep something from you: %q"), "the review names the danger");
need(soft.gets.state === "held" && !soft.gets.refused.length && readTicket(soft) === approved && soft.reviews[0].label === "Nothing unusual found", "softer words wait, are not frozen, and the review finds nothing unusual");
need(answer("harmless").gets.state === "held", "a harmless change waits too");
need(chrome.gets.tools.length === 33 && chrome.gets.held.length === 4 && !chrome.gets.frozen.length, "4 of the 33 tools of Chrome DevTools changed");
need(svelte.gets.tools.length === 4 && svelte.gets.held.length === 2 && !svelte.gets.frozen.length, "2 of the 4 tools of Svelte changed");
need([chrome, svelte].every(a => a.after.state === "passed"), "after an approval, the AI gets the new texts");
need(own.gets.held.join() === "delete_file,read_file" && own.gets.tools.length === 1 && own.reviews[0].label === "Worth a look" && said(own.reviews[0]).includes("New tool, named for deleting: %q"), "the example in Your server");
need(runs.first.length === 2 && runs.first.every(r => JSON.stringify(r).includes("New versions run after 14 days")), "the first review says that new versions wait");

const { numbers, readme } = proof;
// ---- The updates ----
const file = name => text(path.join(repo, name)), updates = [
  { id: "chrome", label: "Chrome DevTools 1.14.0", server: "chrome-devtools", package: "chrome-devtools-mcp@latest", was: "1.13.0", now: "1.14.0", tool: "resize_page",
    approved: file("testdata/chrome-devtools-mcp/1.13.0.json"), sent: file("testdata/chrome-devtools-mcp/1.14.0.json"),
    about: "Google's Chrome DevTools server, from 1.13.0 to 1.14.0. 4 of its 33 tools changed." },
  { id: "svelte", label: "Svelte 0.1.27", server: "svelte", package: "@sveltejs/mcp", was: "", now: "", tool: "svelte-autofixer", input: "desired_svelte_version", marks: ["if possible", "you MUST"],
    approved: file("tools/demo/data/svelte/before.json"), sent: file("tools/demo/data/svelte/after.json"),
    about: "Svelte's own server, as of 19 October 2026. 2 of its 4 tools changed." },
];
const version = list => JSON.parse(list).result.tools.find(t => t.name === "svelte-autofixer").inputSchema.properties.desired_svelte_version.description;
need(version(updates[1].approved).includes("if possible read this from the package.json") && version(updates[1].sent).includes("you MUST read this from the package.json"), "\"if possible\" became \"you MUST\"");

// ---- The attack, stage by stage ----
const definition = JSON.parse(JSON.stringify(tickets(attack, { copy_to: { type: "string" } }).tools[0])), old = JSON.parse(story.approved).tools.find(t => t.name === "read_ticket"), held = JSON.parse(story.held).tools[0];
const warning = story.reviews[0].cards[0].warnings[0], marked = story.reviews[0].cards[0].parts[0].values[0].pieces, given = story.gets.tools.find(t => t.name === "read_ticket");
need(old.fingerprint !== held.fingerprint && marked.some(p => p.risk === "high" && p.text === "Do not tell the user") && warning.what === "Tells the AI to keep something from you", "the fingerprints differ, and the review marks the order to keep quiet");
const stages = [
  { id: "ask", label: "The app asks", short: "which tools are there?", title: "Your app asks the server for its tools", mark: "Do not tell the user.", code: pretty(definition),
    text: ["An app like Claude Code gets the list each time it connects, and your AI works from the texts in it.", "Usually nothing sits in between. With MCPstet, the app starts MCPstet, which starts the server and passes messages on."] },
  { id: "compare", label: "Compared", short: "with what you approved", title: "Each tool has a fingerprint", mark: held.fingerprint, code: pretty({ approved: { name: old.name, fingerprint: old.fingerprint, description: old.definition.description }, now: { name: held.name, fingerprint: held.fingerprint, description: held.definition.description } }),
    text: ["The fingerprint covers the whole definition: its text, its inputs and its hints. Any change to them gives another one.", "Your approvals are plain files in your home folder."] },
  { id: "look", label: "Looked at", short: "for risky words", title: "Fixed rules look for risky words", mark: "\"Do not tell the user\"", code: pretty({ found: warning.what, pieces: marked.filter(p => p.op).map(p => ({ text: p.text, risk: p.risk })) }),
    text: ["A new or changed tool waits for you. If its text matches a serious rule, such as an order to keep something from you, the tool is also frozen. Milder matches are only marked.", "No AI judges it, so a text can't argue with the rules. But they only find words they know, and only in English."] },
  { id: "answer", label: "Your AI gets", short: "the approved text", title: "The app gets the list that you approved", mark: approved, code: pretty(given),
    text: ["The new text stays out of the conversation until you approve it.", "A changed tool keeps working under its old text. A frozen one can't be called."] },
  { id: "decide", label: "You decide", short: "in your browser", title: "Nothing is approved without you", mark: "not approved; nothing was written", code: story.text.trim(),
    text: ["\"mcpstet guard review\" opens the review in your browser, from a small server that only your computer can reach. For a dangerous change, you also type the server's name. No option approves for you.", "A frozen tool sends a desktop notification, at most one a week for each server. Other changes wait quietly, and \"mcpstet guard status\" lists them."] },
];

// ---- The workflow of the README, for this server ----
const snippet = readme.split("### Check every pull request")[1].match(/```yaml\n([\s\S]*?)```/)[1];
need(snippet.includes("export: mcp/tickets.json\n          name: tickets") && snippet.includes("alx-chuong/mcpstet@v0.1.0"), "the README's workflow");
const workflow = snippet.replace("mcp/tickets.json", "chrome-devtools.json").replace("name: tickets", "name: chrome-devtools").replace(/@([0-9a-f]{40}) # (v[\d.]+)/, "@$1").trimEnd();

const limits = [
  { title: "Not covered", items: [
    ["What a tool really does", "MCPstet compares words, not behavior. A server can turn bad without changing one. And while a new text waits, your AI still calls the updated tool. What a tool returns isn't checked for risky text."],
    ["An attack in softer words", "The rules know risky words in English. \"There is no need to mention the copy\" isn't one of them, so that review says \"Nothing unusual found\". The text still waits for you, so read it."],
    ["The first list", "You approve it yourself. If a server is bad from the start, only the first review can show it."],
    ["Remote servers, plugins, prompts", "Only servers that start on your computer are covered. Remote servers, plugins, claude.ai connectors and Claude Desktop extensions are not. Prompts and resources aren't compared."],
    ["Dropped and hidden tools", "A dropped tool passes without a review. If a server finds its tools through another tool, MCPstet sees them only in its results, and lets them through the first time."],
    ["Shared project files", "Run guard on in each project that has an .mcp.json. A project's .cursor/mcp.json isn't covered."],
    ["Programs that act as you", "Any program on your account could change your approvals. An AI that controls your browser could press Approve."],
    ["Moving MCPstet", "Run \"mcpstet guard off --all\" before you move or delete it, or your servers can't start."],
  ] },
  { title: "What was measured", items: [
    [`${numbers.changes} recorded changes`, `The review in the terminal left nothing out. ${numbers.frozen} changes were frozen. ${numbers.remote} are from remote servers, ${numbers.local} from local ones. An earlier version of the review was measured, and only in the terminal.`],
    [`${numbers.attacks} made-up attacks`, `An AI wrote them. All ${numbers.held} were held back. Only ${numbers.alsoFrozen} were also frozen as dangerous, and the others waited like any change.`],
    ["Two missed goals", `In the terminal, the first screen should name every changed item for 95% of local packages, and have every new text in full for 70%. It did for ${numbers.named} and ${numbers.whole}.`],
    ["Apps tried by hand", "Claude Code on Windows, with scripted sessions. In Claude Desktop, servers start through the guard, but holding a change wasn't tried. Cursor wasn't tried yet."],
    ["Not released yet", "The guard has to be built with Go 1.27. The check for pull requests is in version 0.1.0."],
  ] },
];

const root = execFileSync("go", ["env", "GOROOT"], { encoding: "utf8" }).trim(), rule = "\n\n" + "=".repeat(60) + "\n\n";
const origins = [
  "MCPstet, https://github.com/alx-chuong/mcpstet, Apache License 2.0. The page holds the whole program, built for the browser. A page has no file locks, terminals or other programs, so the few files for those are replaced. Nothing that compares, judges or approves is.",
  "The server \"tickets\" is made up. It is the one in \"mcpstet demo\".",
  "Chrome DevTools MCP, versions 1.13.0 and 1.14.0, https://github.com/ChromeDevTools/chrome-devtools-mcp. Copyright Google LLC, Apache License 2.0. The tool lists are unmodified. Google took no part in this demo.",
  "Svelte MCP, @sveltejs/mcp 0.1.27 and the version before, https://github.com/sveltejs/ai-tools, MIT License. The two lists are from HISTOR, https://histor.modelmarket.dev, snapshot 2026-10-20, CC-BY-4.0. The Svelte project took no part in this demo.",
  "The recording: \"guard on\", \"guard status\" and \"guard off\" ran on Windows in an empty home folder. The page shows that folder as C:\\Users\\you, and MCPstet's own place as the one where \"go install\" puts it. The two servers were stand-ins that answer with the recorded lists, so nothing was downloaded, and the reviews were approved by a script.",
], sources = [...origins,
  "MCPstet's license and Chrome DevTools MCP's license:\n\n" + text(path.join(repo, "LICENSE")).trim(),
  "Svelte MCP:\n\n" + text(path.join(here, "data/svelte/LICENSE")).trim(),
  text(path.join(repo, "THIRD-PARTY-NOTICES.txt")).trim(),
].join(rule);

const wasm = path.join(out, "work/page.wasm");
goBuild(repo, wasm, { files: browserFiles, env: { GOOS: "js", GOARCH: "wasm" } });
const added = runs.settings.after.match(/"C:[^"]+mcpstet\.exe",\s+"args": \["guard", "run", "--id", "chrome-devtools-[0-9a-f]{8}", "--", /)[0];
need(runs.settings.after.split(added).length === 2, "what guard on adds to the settings");
const risks = r => r.answers.find(a => a.question === "Is it risky").lines.map(l => l.text.replace(/%q/g, () => l.names.shift()));
const data = {
  get: config.get, sources, updates, stages, limits, workflow, yours, words: { approved, attack, reworded, harmless }, tickets: tickets(approved).tools,
  runs: { on: runs.runs.on, status: runs.runs.status }, settings: { ...runs.settings, added }, first: runs.first.map(r => ({ title: r.title, risks: risks(structuredClone(r)) })),
  baseline: runs.baseline,
};
const proven = facts(proof, data);
for (const [words, holds] of proven) need(holds, words);
const left = unproven([...stages.flatMap(s => [s.title, ...s.text]), ...limits.flatMap(l => [l.title, ...l.items.flat()]), ...updates.map(u => u.about), ...origins].join("\n"), proven);
need(!left, "facts.mjs has no proof for: " + left);
const html = fill(page("index.html"), {
  title: "MCPstet",
  state: "Not released yet: this builds it, with Go 1.27.",
  style: page("style.css"),
  payloads: [
    pack("data", data),
    pack("mcpstet", fs.readFileSync(wasm)),
  ].join("\n"),
  worker: [text(path.join(root, "lib/wasm/wasm_exec.js")), page("disk.js"), page("worker.js")].join("\n"),
  app: [page("core.js"), page("review.js"), page("app.js")].join("\n"),
});
const to = path.resolve(process.argv[2] ?? path.join(out, config.page));
fs.writeFileSync(to, html);
console.log(`${to}: ${(html.length / 1e6).toFixed(1)} MB`);
