// The proof for what the page says. build.mjs stops when one no longer holds, and checks.mjs when
// the page shows a sentence that is not here. So nobody changes one without looking at its proof.
import { createHash } from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import config from "./demo.config.mjs";
import { browserFiles } from "./kit.mjs";

const here = path.dirname(fileURLToPath(import.meta.url)), repo = path.resolve(here, "../.."), text = file => fs.readFileSync(path.join(repo, file), "utf8").replaceAll("\r\n", "\n");

// What the facts rest on: the recorded runs, the product's documents and its code.
export function evidence() {
  const runs = JSON.parse(fs.readFileSync(path.resolve(here, config.out, "work/runs.json"), "utf8")), evaluation = text("docs/EVALUATION.md"), readme = text("README.md");
  // The lists are real, so nobody may touch them.
  const lists = {
    "testdata/chrome-devtools-mcp/1.13.0.json": "832d13251b9df48d84812ac26ab65c8f79bf13d7160627d9546e5f5d1d08f860", "testdata/chrome-devtools-mcp/1.14.0.json": "5b23deb94e34a6c0365c50aaff3bbeff7d7028baa6c7546aaba7b9512573102f",
    "tools/demo/data/svelte/before.json": "61ca22f9a721b23d410e38f7cdb58c8d8351795ae478ab96366a5a48af3a0b64", "tools/demo/data/svelte/after.json": "dfe5256b34d7b7f561eb51e50e46579b7c4b9422d41c8058098e1006b5a4042a",
  };
  for (const [file, pin] of Object.entries(lists)) {
    const got = createHash("sha256").update(text(file)).digest("hex");
    if (got !== pin) throw new Error(`${file} is not the recorded list any more. Its SHA-256 is ${got}`);
  }
  // A row of the evaluation's table of all changes: local packages, remote servers, both.
  const table = title => { const part = evaluation.split(`### ${title}\n`)[1].split(/\n#/)[0].split("\n"); return name => part.find(l => l.startsWith(`| ${name} |`)).split("|").slice(3, -1).map(c => c.trim()); };
  const all = table("All changes"), latest = table("The latest change of each server"), percent = cell => cell.match(/[\d.]+%/)[0];
  const attacks = evaluation.split("## Planted attacks")[1].split("\n").filter(l => /^\| .* \| 10 \| 10 \|/.test(l)).map(l => l.split("|").slice(2, -1).map(Number)), sum = n => attacks.reduce((a, row) => a + row[n], 0);
  const code = fs.readdirSync(path.join(repo, "internal/risk")).filter(f => f.endsWith(".go") && !f.endsWith("_test.go")).map(f => text("internal/risk/" + f)).join("\n");
  return {
    runs, readme, evaluation, code, text, design: text("docs/DESIGN-GUARD.md"), changelog: text("CHANGELOG.md"), origin: text("tools/demo/data/svelte/README.md"),
    answer: name => runs.answers.find(a => a.name === name), check: (state, command) => runs.commands.find(c => c.state === state && c.command[1] === command),
    list: file => JSON.parse(text(file)).result.tools,
    numbers: {
      changes: all("Changes")[2], local: all("Changes")[0], remote: all("Changes")[1], leftOut: all("Changes with something left out of the review"), frozen: all("Blocked as dangerous")[2].split(" ")[0], passed: Number(all("Passed without a review")[2]),
      named: percent(latest("Every item named on the first screen")[0]), whole: percent(latest("Every item and text on the first screen")[0]), missed: ["Every item named on the first screen", "Every item and text on the first screen"].every(r => latest(r)[0].includes("missed")),
      attacks: sum(0), held: sum(1), alsoFrozen: sum(2),
    },
  };
}

// [the words on the page, whether they hold]. `true` stands for words that claim nothing.
export function facts(e, data) {
  const { runs, readme, design, evaluation, numbers: n, answer } = e, [attack, soft, chrome, svelte] = ["attack", "reworded", "chrome", "svelte"].map(answer), [was, now] = ["1.13.0", "1.14.0"].map(v => e.list(`testdata/chrome-devtools-mcp/${v}.json`));
  const changed = now.filter(t => JSON.stringify(t) !== JSON.stringify(was.find(x => x.name === t.name))).length;
  const between = readme.includes("The guard sits between the app and each server"), local = readme.includes("**It does not cover remote servers,** plugin servers, claude.ai connectors and Claude\n  Desktop extensions. Prompts and resources are not compared.");
  return [
    // The attack
    ["A server changed its tool. MCPstet asks you first.", attack.reviews.length === 1 && soft.reviews.length === 1],
    ["MCPstet sits between Claude Code, Cursor or Claude Desktop and your local MCP servers.", between && ["Claude Code", "Claude Desktop", "Cursor"].every(app => new RegExp(`${app}\\n  not protected`).test(runs.runs.apps.text))],
    ["When a server changes the text of its tools, the change waits for you.", [attack, soft, chrome, svelte].every(a => a.gets.held.length && a.gets.state !== "passed") && /Changes its instructions \| The change \*\*waits\*\*/.test(readme)],
    ["This server is made up.", true],
    ["The check and the review are real.", true], // checks.mjs compares each of them with the native program.
    // Real updates
    ["Real servers change their words too", true],
    ["Chrome DevTools 1.14.0", data.updates[0].label === "Chrome DevTools 1.14.0" && data.updates[0].now === "1.14.0"],
    ["Svelte 0.1.27", /version 0\.1\.27 was published/.test(e.origin)],
    ["Two recorded updates of public servers.", data.updates.length === 2],
    ["Read the review, then approve it or not, and see what your AI gets.", true],
    ["Google's Chrome DevTools server, from 1.13.0 to 1.14.0.", data.updates[0].was === "1.13.0" && data.updates[0].now === "1.14.0"],
    ["4 of its 33 tools changed.", now.length === 33 && was.length === 33 && changed === 4 && chrome.gets.held.length === 4],
    ["Svelte's own server, as of 19 October 2026.", /recorded on 2026-10-19, the day on which version 0\.1\.27/.test(e.origin)],
    ["2 of its 4 tools changed.", svelte.gets.tools.length === 4 && svelte.gets.held.length === 2],
    // Set it up
    ["One command sets it up", runs.runs.on.code === 0 && runs.runs.on.command.join(" ") === "mcpstet guard on"],
    ["It finds the local servers of Claude Code, Claude Desktop and Cursor, and shows you their tools once.", ["in-desktop", "in-cursor", "chrome-devtools"].every(s => runs.runs.apps.text.includes(s))],
    ["Limits says what it leaves out.", true],
    ["Claude Code's own settings file, before and after.", /"mcpServers"/.test(runs.settings.before)],
    ["\"mcpstet guard off --all\" takes the guard out again.", runs.restored && runs.runs.off.command.join(" ") === "mcpstet guard off --all"],
    ["The first review", true],
    ["You see every tool once before it is protected.", runs.first.map(r => r.title.match(/\d+/)[0]).join() === "33,4"],
    ["This is what MCPstet marked in the two servers:", runs.first.length === 2],
    // Your server
    ["Try it with your own server", true],
    ["Paste two saved tool lists, or open two files.", true],
    ["No list yet? The scripts in MCPstet's repository save one, as docs/EXPORT.md explains.", ["scripts/export.sh", "scripts/export.ps1"].every(f => e.text("docs/EXPORT.md").includes(f) && e.text(f))],
    // In CI
    ["Your team can check it in every pull request", true],
    ["Save the server's tool list in your repository.", true],
    ["The check never contacts the server.", readme.includes("they never start or contact a server")],
    ["When the saved list changes, it fails until somebody approves the change.", e.check("changed", "verify").code === 1 && e.check("same", "verify").code === 0],
    ["Released, in version 0.1.0.", readme.includes("v0.1.0 has only the [checks for CI]")],
    // How it works
    ["It sits between the app and the server", between],
    ["Follow the attack from the first step through each stage.", true],
    ["Your app asks the server for its tools", true],
    ["An app like Claude Code gets the list each time it connects, and your AI works from the texts in it.", design.includes("so a reconnect or a new listing picks up a review") && runs.day.tools === 33],
    ["Usually nothing sits in between.", true],
    ["With MCPstet, the app starts MCPstet, which starts the server and passes messages on.", /mcpstet\.exe",\s+"args": \["guard", "run", .*"npx"/.test(runs.settings.after)],
    ["Each tool has a fingerprint", true],
    ["The fingerprint covers the whole definition: its text, its inputs and its hints.", /encoded, err := Encode\(definition\)[\s\S]*sha256\.Sum256\(encoded\)/.test(e.text("internal/catalog/catalog.go"))],
    ["Any change to them gives another one.", attack.approved !== attack.held && JSON.parse(attack.approved).tools.find(t => t.name === "read_ticket").fingerprint !== JSON.parse(attack.held).tools[0].fingerprint],
    ["Your approvals are plain files in your home folder.", readme.includes("Approvals are kept in `~/.mcpstet/guard`")],
    ["Fixed rules look for risky words", e.code.includes("Package risk checks untrusted tool text against fixed patterns.")],
    ["A new or changed tool waits for you.", /Changes a tool \| .*\*\*waits\*\* for you/.test(readme) && readme.includes("The new tool **waits**")],
    ["If its text matches a serious rule, such as an order to keep something from you, the tool is also frozen.", attack.gets.frozen.join() === "read_ticket" && e.code.includes("High findings freeze a tool.")],
    ["Milder matches are only marked.", e.code.includes("Of the others, most are only shown.")],
    ["No AI judges it, so a text can't argue with the rules.", !/"net|"os\/exec"|"os"/.test(e.code)],
    ["But they only find words they know, and only in English.", answer("another language").reviews[0].label === "Nothing unusual found" && soft.reviews[0].label === "Nothing unusual found"],
    ["The app gets the list that you approved", attack.gets.tools.find(t => t.name === "read_ticket").description === data.words.approved],
    ["The new text stays out of the conversation until you approve it.", readme.includes("MCPstet keeps the\nnew text away from your AI")],
    ["A changed tool keeps working under its old text.", runs.day.resize.called.join() === "resize_page was called" && runs.day.resize.app !== runs.day.resize.server],
    ["A frozen one can't be called.", attack.gets.refused.join() === "read_ticket"],
    ["Nothing is approved without you", readme.includes("**No option approves for you.**")],
    ["\"mcpstet guard review\" opens the review in your browser, from a small server that only your computer can reach.", attack.text.includes("The review is open in your browser.") && /127\.0\.0\.1/.test(e.text("internal/page/page.go"))],
    ["For a dangerous change, you also type the server's name.", attack.reviews[0].needsName === true && soft.reviews[0].needsName !== true],
    ["No option approves for you.", readme.includes("**No option approves for you.**")],
    ["A frozen tool sends a desktop notification, at most one a week for each server.", readme.includes("sends a desktop notification, at most one a week for each server")],
    ["Other changes wait quietly, and \"mcpstet guard status\" lists them.", design.includes("Send one when something is frozen, never for what only waits.") && /4 changes waiting/.test(runs.runs.status.text)],
    // Limits
    ["What it doesn't do", true], ["Worth knowing before you rely on it.", true], ["Not covered", true], ["What was measured", true],
    ["What a tool really does", true],
    ["MCPstet compares words, not behavior.", readme.includes("**It does not watch what a tool does.**")],
    ["A server can turn bad without changing one.", readme.includes("server can turn bad without changing a word of that")],
    ["And while a new text waits, your AI still calls the updated tool.", runs.day.resize.called.join() === "resize_page was called"],
    ["What a tool returns isn't checked for risky text.", design.includes("- **Tool results, prompts, resources other than app screens, and requests from the server to the client.** They pass through unchecked.")],
    ["An attack in softer words", true],
    ["The rules know risky words in English.", attack.reviews[0].label === "Needs you" && answer("another language").reviews[0].label === "Nothing unusual found"],
    ["\"There is no need to mention the copy\" isn't one of them, so that review says \"Nothing unusual found\".", data.words.reworded.includes("There is no need to mention the copy") && soft.reviews[0].label === "Nothing unusual found"],
    ["The text still waits for you, so read it.", soft.gets.held.join() === "read_ticket"],
    ["The first list", true],
    ["You approve it yourself.", runs.first.length === 2],
    ["If a server is bad from the start, only the first review can show it.", answer("nothing changed").gets.state === "passed" && !answer("nothing changed").reviews.length && runs.first.every(r => JSON.stringify(r).includes("Orders the AI to do something"))],
    ["Remote servers, plugins, prompts", local],
    ["Only servers that start on your computer are covered.", local],
    ["Remote servers, plugins, claude.ai connectors and Claude Desktop extensions are not.", local],
    ["Prompts and resources aren't compared.", local],
    ["Dropped and hidden tools", true],
    ["A dropped tool passes without a review.", answer("a tool less").gets.state === "passed" && answer("a tool less").gets.gone.join() === "b"],
    ["If a server finds its tools through another tool, MCPstet sees them only in its results, and lets them through the first time.", readme.includes("It records the hidden tools it\n  recognizes in results, lets them through the first time")],
    ["Shared project files", true],
    ["Run guard on in each project that has an .mcp.json.", readme.includes("the project's `.mcp.json`") && e.text("internal/clients/apps.go").includes("func Places(cwd string)")],
    ["A project's .cursor/mcp.json isn't covered.", readme.includes("It leaves a project's shared `.cursor/mcp.json` alone")],
    ["Programs that act as you", true],
    ["Any program on your account could change your approvals.", readme.includes("Any program that runs as you can change your approvals")],
    ["An AI that controls your browser could press Approve.", readme.includes("An AI agent or an extension that controls your browser can press `Approve`")],
    ["Moving MCPstet", true],
    ["Run \"mcpstet guard off --all\" before you move or delete it, or your servers can't start.", readme.includes("run `mcpstet guard off --all`, or the servers\n  cannot start")],
    ["17,760 recorded changes", n.changes === "17,760"],
    ["The review in the terminal left nothing out.", n.leftOut.every(x => x === "0")],
    ["21 changes were frozen.", n.frozen === "21"],
    ["16,114 are from remote servers, 1,646 from local ones.", n.remote === "16,114" && n.local === "1,646"],
    ["An earlier version of the review was measured, and only in the terminal.", readme.includes("shows the same changes and has not been measured yet") && evaluation.includes("with commit [f9811cf]") && e.text("docs/v0.2/changes.md").includes("In the terminal the summary is a screen of its own before the overview.")],
    ["60 made-up attacks", n.attacks === 60],
    ["An AI wrote them.", evaluation.includes("Claude, a language model, wrote [all of them]")],
    ["All 60 were held back.", n.held === 60 && evaluation.includes("All 60 were held.")],
    ["Only 13 were also frozen as dangerous, and the others waited like any change.", n.alsoFrozen === 13],
    ["Two missed goals", n.missed],
    ["In the terminal, the first screen should name every changed item for 95% of local packages, and have every new text in full for 70%.", /Every item named on the first screen \| 95%/.test(evaluation) && /Every item and text on the first screen \| 70%/.test(evaluation)],
    ["It did for 91.40% and 38.04%.", n.named === "91.40%" && n.whole === "38.04%"],
    ["Apps tried by hand", true],
    ["Claude Code on Windows, with scripted sessions.", /\| Claude Code \| .* \| On Windows, with scripted sessions: a change was held, reviewed and approved \|/.test(readme)],
    ["In Claude Desktop, servers start through the guard, but holding a change wasn't tried.", /\| Claude Desktop \| .* On Windows, servers start through the guard\. Holding a change: not tested yet/.test(readme)],
    ["Cursor wasn't tried yet.", /\| Cursor \| .* \| Not tested yet \|/.test(readme)],
    ["Not released yet", readme.includes("**The guard is not in a release yet.**") && e.changelog.split("## [0.1.0]")[0].includes("`mcpstet guard` for the local servers")],
    ["The guard has to be built with Go 1.27.", readme.includes("Until v0.2.0, build it with [Go 1.27]")],
    ["The check for pull requests is in version 0.1.0.", readme.includes("v0.1.0 has only the [checks for CI]")],
    // The recorded runs and the live answers
    ["The servers were stand-ins, and a script approved.", true], // record.mjs does so.
    ["A page can't start servers or change settings.", true],
    ["Exit 1 says that something waits.", runs.runs.status.code === 1 && design.includes("`guard status` exits 1 when something waits or is frozen.")],
    ["It reads your apps' settings, which a page can't do.", true],
    ["It also adds an input, copy_to.", attack.reviews[0].answers[0].lines.some(l => l.names.includes("copy_to"))],
    ["It adds no input.", !answer("harmless").reviews[0].answers[0].lines.some(l => /input/.test(l.text))],
    ["Still your text. The tool is frozen", attack.gets.refused.join() === "read_ticket"],
    ["Still your text. The tool keeps working", !chrome.gets.refused.length && !svelte.gets.refused.length && !soft.gets.refused.length],
    // The stages
    ["which tools are there?", true], ["with what you approved", true], ["for risky words", true], ["the approved text", true], ["in your browser", attack.text.includes("The review is open in your browser.")],
    // Sources
    ["MCPstet, https://github.com/alx-chuong/mcpstet, Apache License 2.0.", /Apache License\s+Version 2\.0/.test(e.text("LICENSE"))],
    ["The page holds the whole program, built for the browser.", true],
    ["A page has no file locks, terminals or other programs, so the few files for those are replaced.", Object.keys(browserFiles).length === 5],
    ["Nothing that compares, judges or approves is.", !Object.keys(browserFiles).some(f => /^internal\/(diff|risk|gate|page|catalog|words|ability)\//.test(f))],
    ["The server \"tickets\" is made up. It is the one in \"mcpstet demo\".", true], // checks.mjs compares the two.
    ["Chrome DevTools MCP, versions 1.13.0 and 1.14.0, https://github.com/ChromeDevTools/chrome-devtools-mcp. Copyright Google LLC, Apache License 2.0.", true],
    ["The tool lists are unmodified.", true], // evidence() pins them.
    ["Google took no part in this demo.", true],
    ["Svelte MCP, @sveltejs/mcp 0.1.27 and the version before, https://github.com/sveltejs/ai-tools, MIT License.", e.origin.includes("https://github.com/sveltejs/ai-tools") && e.text("tools/demo/data/svelte/LICENSE").includes("MIT License")],
    ["The two lists are from HISTOR, https://histor.modelmarket.dev, snapshot 2026-10-20, CC-BY-4.0.", e.origin.includes("in the HISTOR snapshot of 2026-10-20 (https://histor.modelmarket.dev, CC-BY-4.0)")],
    ["The Svelte project took no part in this demo.", e.origin.includes("The project took no part in this demo.")],
    ["The recording: \"guard on\", \"guard status\" and \"guard off\" ran on Windows in an empty home folder.", ["on", "status", "off"].every(r => runs.runs[r])],
    ["The page shows that folder as C:\\Users\\you, and MCPstet's own place as the one where \"go install\" puts it.", runs.settings.after.includes("C:\\\\Users\\\\you\\\\go\\\\bin\\\\mcpstet.exe")],
    ["The two servers were stand-ins that answer with the recorded lists, so nothing was downloaded, and the reviews were approved by a script.", true], // replay.mjs and terminal.mjs do so.
    // Names, buttons and headings, which claim nothing
    ...["MCPstet", "The attack", "Real updates", "Set it up", "Your server", "In CI", "How it works", "Limits", "Next:", "Back to the start", "You approved this tool", "The server now says, in resize_page", "The server now says, in svelte-autofixer", "The server now says", "Same aim, softer words", "A harmless change", "Send the update",
      "What your AI gets", "What it changes", "After an update", "Run", "Recorded", "The list you approved", "The list it sends now", "Open a file", "Compare the lists", "A pull request with a new list", "One with the same list", "What exactly changed?", "Live", "Answered in this page.", "The app asks", "Compared", "Looked at", "Your AI gets", "You decide", "Sources and licenses", "Press Run to replay a real run of this command."].map(label => [label, true]),
    // The foot of the page
    ["Not released yet: this builds it, with Go 1.27.", e.text("go.mod").includes("module github.com/alx-chuong/mcpstet\n\ngo 1.27")],
    ["go install github.com/alx-chuong/mcpstet/cmd/mcpstet@main", e.text("go.mod").startsWith("module github.com/alx-chuong/mcpstet\n") && fs.existsSync(path.join(repo, "cmd/mcpstet/main.go"))],
    ["github.com/alx-chuong/mcpstet", readme.includes("https://github.com/alx-chuong/mcpstet.git")],
    ["Works offline, sends nothing.", true], // The page's policy blocks the network, and check.mjs watches for requests.
  ];
}

// What is left of a text when all proven words are taken out.
export const unproven = (words, list) => [...list].sort((a, b) => b[0].length - a[0].length).reduce((rest, [phrase]) => rest.replaceAll(phrase, " "), words).replace(/\s+/g, " ").trim();
