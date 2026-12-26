// Compiles the two programs of the demo, as build.mjs and record.mjs do, and keeps neither.
// CI runs this, because go vet and go test skip program/.
// Usage: node compile.mjs
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { browserFiles, goBuild, recordingFiles } from "./kit.mjs";

const repo = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const out = fs.mkdtempSync(path.join(os.tmpdir(), "mcpstet-demo-"));
try {
  goBuild(repo, path.join(out, "page.wasm"), { files: browserFiles, env: { GOOS: "js", GOARCH: "wasm" } });
  // The recording needs Windows, but its program compiles on any system.
  goBuild(repo, path.join(out, "record.exe"), { files: recordingFiles, env: { GOOS: "windows" } });
} finally {
  fs.rmSync(out, { recursive: true, force: true });
}
