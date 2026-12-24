// Runs MCPstet in a worker. One worker runs one command, or one review until it ends.
"use strict";
const HOME = "/home/you";
globalThis.process = { getuid: () => 0, getgid: () => 0, geteuid: () => 0, getegid: () => 0, getgroups: () => [], pid: 1, ppid: 1, umask: () => 0, cwd: () => HOME, chdir() {} };
globalThis.path = { resolve: (...parts) => parts.reduce((at, p) => (p.startsWith("/") ? p : at + "/" + p), HOME) };

// Starts the program. Its folder is the home folder, so "a.json" is a file in it.
async function startProgram(module, files, args, onWrite) {
  const texts = new TextEncoder(), all = new Map([[HOME + "/.keep", new Uint8Array(0)]]);
  for (const [name, text] of Object.entries(files)) all.set(HOME + "/" + name, texts.encode(text));
  const disk = memoryDisk(all, onWrite);
  // Go gives relative paths as they are, from the folder that it runs in.
  const place = p => (typeof p === "string" && !p.startsWith("/") ? HOME + "/" + p : p);
  for (const name of ["open", "stat", "lstat", "readdir", "mkdir", "unlink", "rmdir", "truncate", "readlink", "rename"]) {
    const act = disk[name];
    disk[name] = (...a) => act(...a.map(place));
  }
  globalThis.fs = disk;
  const go = new Go();
  go.argv = ["mcpstet", ...args];
  go.env = { PWD: HOME, HOME, NO_COLOR: "1", LANG: "en_US.UTF-8" };
  let code = 0;
  go.exit = c => (code = c);
  const instance = await WebAssembly.instantiate(module, go.importObject);
  return { ended: go.run(instance).then(() => { for (const timer of go._scheduledTimeouts.values()) clearTimeout(timer); return code; }) };
}

// One command, as in a terminal.
async function runCommand({ module, files, args }) {
  const pieces = [], began = performance.now();
  const { ended } = await startProgram(module, files, args, (_fd, data) => pieces.push(data));
  const code = await ended, all = new Uint8Array(pieces.reduce((n, p) => n + p.length, 0));
  let at = 0;
  for (const p of pieces) { all.set(p, at); at += p.length; }
  return { text: new TextDecoder().decode(all), code, ms: Math.round(performance.now() - began) };
}

// A review. Each question of the page is a call with a number, and gets one answer.
const reviewReady = module => new Promise((resolve, reject) => {
  const said = [];
  globalThis.mcpstetReady = resolve;
  startProgram(module, {}, ["demo-page"], (_fd, data) => said.push(new TextDecoder().decode(data)))
    .then(({ ended }) => ended.then(code => reject(new Error(`the program ended with ${code}: ${said.join("").slice(0, 300)}`))), reject);
});

let module, ready;
if (typeof postMessage === "function") onmessage = async ({ data }) => {
  const answer = (value, error) => postMessage({ id: data.id, value, error });
  try {
    if (data.module) { module = data.module; if (data.review) ready = reviewReady(module); }
    if (data.command) answer(await runCommand({ module, ...data.command }));
    if (data.call) { await ready; answer(await globalThis.mcpstetDemo[data.call](...(data.args ?? []))); }
  } catch (err) {
    answer(undefined, String(err?.message ?? err));
  }
};
