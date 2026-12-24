// Runs a command in a real terminal and reads its screen. guard on asks a person at a terminal
// and shows its reviews in the browser. Here, `answers` types what a person would type, and the
// reviews are approved through the page's own server, as its button does.
import { spawn } from "node:child_process";
import fs from "node:fs";

// The text that a terminal shows after these codes. The screen is so high that nothing scrolls.
export function screen(codes) {
  const rows = [[]];
  let y = 0, x = 0;
  const row = () => { while (rows.length <= y) rows.push([]); return rows[y]; };
  for (const [part, params, kind] of codes.matchAll(/\x1b\[([\d;?]*)([A-Za-z])|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[=>()][0B]?|[\s\S]/g)) {
    if (kind) {
      const [a, b] = params.split(";").map(Number);
      if (kind === "H") { y = (a || 1) - 1; x = (b || 1) - 1; } else if (kind === "C") x += a || 1;
      else if (kind === "K") row().length = Math.min(row().length, x);
      else if (kind === "J" && a === 2) { rows.length = 0; }
      else if (kind === "X") for (let i = 0; i < (a || 1); i++) row()[x + i] = " ";
      else if (!"mhl".includes(kind)) throw new Error("the terminal used a code that this script does not know: " + JSON.stringify(part));
    } else if (part === "\n") y++; else if (part === "\r") x = 0; else if (part === "\b") x = Math.max(0, x - 1);
    else if (part >= " " && part.length === 1) row()[x++] = part;
  }
  return Array.from(rows, r => Array.from(r ?? [], c => c ?? " ").join("").trimEnd()).join("\n").trimEnd() + "\n";
}

// Waits for a text on the screen and types what `answers` has for it. Resolves with the screen,
// the exit code and the time.
export function terminal(helper, exe, args, { cwd, env, answers = [], approve }) {
  return new Promise((resolve, reject) => {
    const began = performance.now(), link = env.MCPSTET_DEMO_LINK, left = [...answers];
    const child = spawn(helper, ["demo-terminal", "118", "300", exe, ...args], { cwd, env, stdio: ["pipe", "pipe", "inherit"] });
    let codes = "", from = 0;
    child.stdout.setEncoding("utf8");
    child.stdout.on("data", d => {
      codes += d;
      const [want, say] = left[0] ?? [], at = want ? codes.indexOf(want, from) : -1;
      if (at >= 0) { from = at + want.length; left.shift(); setTimeout(() => child.stdin.write(say + "\r"), 150); }
    });
    child.on("error", reject);
    child.on("close", code => { clearInterval(watch); resolve({ text: screen(codes), code, ms: Math.round(performance.now() - began) }); });
    const watch = setInterval(() => {
      if (!approve || !link || !fs.existsSync(link)) return;
      const at = fs.readFileSync(link, "utf8");
      if (!at) return;
      fs.rmSync(link);
      decide(at, approve).catch(err => { child.kill(); reject(err); });
    }, 50);
  });
}

// What the page does when a person approves everything that it shows.
async function decide(link, seen) {
  const [site, key] = link.split("/#"), headers = { Origin: site };
  const call = async (path, body) => {
    const r = await fetch(site + path, body ? { method: "POST", headers, body: JSON.stringify(body) } : { headers });
    if (!r.ok) throw new Error(`${path} answered ${r.status} ${await r.text()}`);
    return r.json();
  };
  headers["X-Mcpstet"] = (await call("/api/open", { key })).session;
  for (let after = 0; ;) {
    const now = await call(`/api/state?after=${after}`);
    after = now.version;
    if (now.kind === "end") return;
    if (now.kind !== "review") continue;
    const review = await call(`/api/review/${now.review}`);
    seen(review);
    await call("/api/decide", { review: now.review, approve: true, name: review.needsName ? review.server : "" });
  }
}
