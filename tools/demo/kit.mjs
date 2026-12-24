// Helpers for record.mjs and build.mjs.
import { execFileSync, spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { gzipSync } from "node:zlib";

// A clean checkout of one commit of a public repository. The download gets its real name
// once it is complete, so a broken one is never used.
export function checkout(url, commit, dir) {
  const git = (cwd, ...args) => execFileSync("git", ["-c", "core.autocrlf=false", ...args], { cwd, encoding: "utf8" }).trim();
  if (!fs.existsSync(dir)) {
    const part = `${dir}.part-${process.pid}`;
    fs.mkdirSync(part, { recursive: true });
    git(part, "init", "--quiet");
    git(part, "config", "core.autocrlf", "false");
    git(part, "config", "core.eol", "lf"); // The same files on every computer.
    git(part, "fetch", "--quiet", "--depth", "1", url, commit);
    git(part, "checkout", "--quiet", "--detach", "FETCH_HEAD");
    fs.renameSync(part, dir);
  }
  if (git(dir, "rev-parse", "HEAD") !== commit || git(dir, "status", "--porcelain")) throw new Error(`${dir} is not a clean checkout of ${commit}`);
}

// One real run: the arguments, everything printed, the exit code and the time. Output and
// errors go to one file, so they keep the order a terminal shows. The folders above `cwd`
// are this computer's, so they are cut, and nothing else is. `first` holds arguments that the
// page does not show, such as the script that node runs: run(process.execPath, ["a.txt"],
// { first: ["bin/name.js"], shown: "name", cwd }).
let runs = 0;
export function run(program, args, { cwd, env = {}, codes = [0], first = [], shown = path.basename(program).replace(/\.exe$/, "") } = {}) {
  return new Promise((resolve, reject) => {
    const log = path.join(cwd, `.output-${process.pid}-${++runs}`), into = fs.openSync(log, "w"), began = performance.now();
    const child = spawn(program, [...first, ...args], { cwd, stdio: ["ignore", into, into], env: { ...process.env, ...env } });
    child.on("error", err => { fs.closeSync(into); fs.rmSync(log); reject(err); });
    child.on("close", code => {
      const ms = Math.round(performance.now() - began);
      fs.closeSync(into);
      const text = fs.readFileSync(log, "utf8").replaceAll(path.resolve(cwd) + path.sep, "").replaceAll("\r\n", "\n");
      fs.rmSync(log);
      codes.includes(code) ? resolve({ command: [shown, ...args], text, code, ms }) : reject(new Error(`${shown} ${args.join(" ")} exited ${code}\n${text}`));
    });
  });
}

export async function pool(jobs, width) {
  const results = new Array(jobs.length);
  let next = 0;
  await Promise.all(Array.from({ length: width }, async () => { while (next < jobs.length) { const i = next++; results[i] = await jobs[i](); } }));
  return results;
}

export const readJSON = (...p) => JSON.parse(fs.readFileSync(path.join(...p), "utf8"));
export function save(file, value) { fs.mkdirSync(path.dirname(file), { recursive: true }); fs.writeFileSync(file, JSON.stringify(value)); }

// Stops the build when the data no longer shows what the page says.
export const need = (holds, what) => { if (!holds) throw new Error("the recorded data no longer shows: " + what); };

// Data for the page, compressed. core.js opens it by its id.
export const pack = (id, value) => `<script type="application/octet-stream" id="${id}">${gzipSync(Buffer.isBuffer(value) ? value : JSON.stringify(value), { level: 9 }).toString("base64")}</script>`;

// Fills the {{names}} of a template. Code must not be able to close its own script tag.
export function fill(template, parts) {
  for (const [name, text] of Object.entries(parts)) if (name !== "payloads" && /<\/script/i.test(text)) throw new Error(`${name} holds a closing script tag`);
  return template.replace(/{{(\w+)}}/g, (_, name) => { if (!(name in parts)) throw new Error(`nothing for {{${name}}}`); return parts[name]; });
}

const spaced = v => Array.isArray(v) ? `[${v.map(spaced).join(", ")}]` : v && typeof v === "object" ? `{${Object.entries(v).map(([k, x]) => `${JSON.stringify(k)}: ${spaced(x)}`).join(", ")}}` : JSON.stringify(v);
// JSON for a person: one short list or object to a line. The values are never changed.
export function pretty(value, width = 74, indent = "") {
  const line = spaced(value), inner = indent + "  ";
  if (line.length + indent.length <= width || !value || typeof value !== "object") return line;
  const parts = Array.isArray(value) ? value.map(v => inner + pretty(v, width, inner)) : Object.entries(value).map(([k, v]) => `${inner}${JSON.stringify(k)}: ${pretty(v, width - k.length - 4, inner)}`);
  const [open, close] = Array.isArray(value) ? "[]" : "{}";
  return `${open}\n${parts.join(",\n")}\n${indent}${close}`;
}

// Builds MCPstet with a few of its files replaced or added, without changing any of them.
// `files` maps a path in the repository to a file in program/.
export function goBuild(repo, to, { files = {}, env = {} } = {}) {
  const here = path.join(repo, "tools/demo/program"), overlay = `${to}.overlay.json`;
  fs.mkdirSync(path.dirname(to), { recursive: true });
  const replace = Object.fromEntries(Object.entries(files).map(([at, name]) => [path.join(repo, at), path.join(here, name)]));
  // The only line that is added to a file of MCPstet: a call at the start of main.
  if (Object.values(files).includes("session.go")) {
    const file = path.join(repo, "cmd/mcpstet/main.go"), before = fs.readFileSync(file, "utf8"), after = before.replace("\nfunc main() {", "$&\n\tdemoMain()");
    if (after === before) throw new Error("cmd/mcpstet/main.go has no main where this script expects it");
    fs.writeFileSync((replace[file] = `${to}.main.go`), after);
  }
  fs.writeFileSync(overlay, JSON.stringify({ Replace: replace }));
  // -buildvcs=false: the same source gives the same program, whatever Git says about other files.
  execFileSync("go", ["build", "-overlay", overlay, "-trimpath", "-buildvcs=false", "-ldflags=-s -w", "-o", to, "./cmd/mcpstet"], { cwd: repo, env: { ...process.env, CGO_ENABLED: "0", ...env }, stdio: ["ignore", "inherit", "inherit"] });
  for (const f of [overlay, `${to}.main.go`]) fs.rmSync(f, { force: true });
}

// MCPstet for the browser. A page has no file locks and starts no programs, so the files
// for that are replaced. bridge_js.go lets the page talk to a running review.
export const browserFiles = {
  "internal/files/lock_other.go": "lock_js.go",
  "internal/guard/launch_other.go": "launch_js.go",
  "cmd/mcpstet/discard_js.go": "discard_js.go",
  "cmd/mcpstet/demo_session.go": "session.go",
  "cmd/mcpstet/demo_bridge_js.go": "bridge_js.go",
};

// MCPstet for the recording, with the same reviews as in the page. The link to a review goes
// into a file instead of the default browser.
export const recordingFiles = {
  "internal/page/browser_windows.go": "browser_link.go",
  "cmd/mcpstet/demo_session.go": "session.go",
  "cmd/mcpstet/demo_answers.go": "answers.go",
  "cmd/mcpstet/demo_terminal_windows.go": "terminal_windows.go",
  "cmd/mcpstet/demo_terminal_other.go": "terminal_other.go",
};
