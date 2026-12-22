// Runs the built demo checker in Node, with the wasm_exec.js that ships.
//
//   node run.mjs call <program.wasm>           answers calls from standard input
//   node run.mjs pack <program.wasm> <folder>  writes the other files of the release
import { execFileSync } from "node:child_process";
import { copyFileSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { runInThisContext } from "node:vm";

const [mode, program, folder] = process.argv.slice(2);
const goroot = execFileSync("go", ["env", "GOROOT"], { encoding: "utf8" }).trim();
const support = join(goroot, "lib", "wasm", "wasm_exec.js");

runInThisContext(readFileSync(support, "utf8"));
const go = new Go();
const { instance } = await WebAssembly.instantiate(readFileSync(program), go.importObject);
go.run(instance); // it ends only with this process
const demo = globalThis.mcpstetDemo;

if (mode === "call") {
  // A list of [function, ...arguments]. The answers come back in one list.
  const calls = JSON.parse(readFileSync(0, "utf8"));
  const answers = calls.map(([name, ...args]) => demo[name](...args));
  writeFileSync(1, JSON.stringify(answers));
} else if (mode === "pack") {
  mkdirSync(folder, { recursive: true });
  copyFileSync(support, join(folder, "wasm_exec.js"));
  copyFileSync(join(goroot, "LICENSE"), join(folder, "wasm_exec.LICENSE.txt"));
  const change = demo.changes().find(({ id }) => id === "attack");
  const results = [40, 80].map((width) => ({ width, ...demo.check(change.id, null, width) }));
  writeFileSync(join(folder, "example.json"), JSON.stringify({ change, results }, null, 2) + "\n");
} else {
  throw new Error("use call or pack");
}
process.exit(0);
