"use strict";
// Runs MCPstet's own "guard review" in a worker and shows the page that it serves, unchanged,
// in a frame. The page's requests go to the server in the worker instead of the network.
const Guard = (() => {
  const { $, el, work } = Demo;
  let address, compiled;
  const start = () => new Worker((address ??= URL.createObjectURL(new Blob([$("worker-code").textContent], { type: "text/javascript" }))));
  async function program() {
    const raw = atob($("mcpstet").textContent.trim()), bytes = new Uint8Array(raw.length);
    for (let i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i);
    return WebAssembly.compile(await new Response(new Blob([bytes]).stream().pipeThrough(new DecompressionStream("gzip"))).arrayBuffer());
  }
  const module = () => (compiled ??= program());

  // A worker that answers calls by their number.
  function helper(review) {
    const worker = start(), open = new Map();
    let next = 0, over = false;
    const end = why => { over = true; for (const { reject } of open.values()) reject(new Error(why)); open.clear(); };
    worker.onmessage = ({ data: { id, value, error } }) => { const call = open.get(id); open.delete(id); if (call) error === undefined ? call.resolve(value) : call.reject(new Error(error)); };
    worker.onerror = e => end(e.message || "it could not start");
    const ready = module().then(m => { if (!over) worker.postMessage({ module: m, review }); });
    const ask = message => ready.then(() => new Promise((resolve, reject) => {
      if (over) return reject(new Error("stopped"));
      open.set(++next, { resolve, reject });
      worker.postMessage({ id: next, ...message });
    }));
    return { call: (call, ...args) => ask({ call, args }), command: command => ask({ command }), stop() { worker.terminate(); end("stopped"); } };
  }

  // Commands of the terminal, for Demo.live. Each one gets a fresh program.
  function commands() {
    let next = null, asked = null;
    const prepare = () => (next ??= helper(false));
    return {
      prepare,
      stop() { asked?.stop(); asked = null; },
      async run(args, files) {
        const mine = (asked = prepare());
        next = null;
        try { return await mine.command({ args, files }); } catch (err) { return err.message === "stopped" ? { stopped: true } : { failed: err.message }; } finally { mine.stop(); if (asked === mine) asked = null; prepare(); }
      },
    };
  }

  // Bytes as text that JSON can hold.
  const packed = bytes => { let s = ""; for (let i = 0; i < bytes.length; i += 32768) s += String.fromCharCode(...bytes.subarray(i, i + 32768)); return btoa(s); };
  const bytesOf = v => (typeof v === "string" ? new TextEncoder().encode(v) : v);

  // This part runs in the frame before the page's own script. A frame that takes the focus while
  // the visitor is elsewhere would scroll the whole page.
  const before = `const ask = frameElement.ask, focus = HTMLElement.prototype.focus;
window.fetch = (path, init) => ask(path, init);
HTMLElement.prototype.focus = function (options) { if (document.hasFocus()) focus.call(this, { ...options, preventScroll: true }); };`;

  // One review in one frame. `changed` is told what the app gets, at first and after a decision.
  function review(frame, changed) {
    let now = null;
    // A blank page with one sentence, for when there is nothing to review.
    const say = text => { frame.ask = null; frame.srcdoc = `<!doctype html><meta name="color-scheme" content="light dark"><style>body{margin:0;height:100vh;display:grid;place-content:center;text-align:center;font:16px/1.5 system-ui,sans-serif;padding:0 2rem;box-sizing:border-box}</style><p></p>`; frame.onload = () => (frame.contentDocument.querySelector("p").textContent = text); };
    async function open(change, { quiet } = {}) {
      now?.stop();
      const mine = (now = helper(true)), current = () => now === mine, seen = (frame.seen = { reviews: [] });
      const send = { ...change, approved: packed(bytesOf(change.approved)), sent: packed(bytesOf(change.sent)) };
      let gets;
      const slow = setTimeout(() => { if (current()) { say(""); changed({ waiting: true }); } }, 500);
      try { gets = JSON.parse(await mine.call("open", JSON.stringify(send))); } catch (err) {
        if (current()) { mine.stop(); now = null; say("MCPstet could not compare these lists."); changed({ error: err.message }); }
        return;
      } finally { clearTimeout(slow); }
      if (!current()) return;
      seen.gets = gets;
      changed({ gets });
      if (gets.state === "passed") { mine.stop(); now = null; return say(gets.gone.length ? "Nothing new came in, so there is nothing to review." : "Nothing changed, so there is nothing to review."); }

      // Whether the frame shows something to decide, or the end.
      let settled, wait = new Promise(done => (settled = done));
      const get = async path => (await mine.call("request", "GET", path, "")).body;
      frame.ask = async (path, init) => {
        const deciding = path === "api/decide";
        if (deciding) { wait = new Promise(done => (settled = done)); work(wait); }
        const { status, type, body } = await mine.call("request", init?.method ?? "GET", "/" + path, init?.body ?? "");
        if (deciding && status !== 200) settled();
        if (path.startsWith("api/review/") && status === 200) seen.reviews.push(body);
        if (path.startsWith("api/state") && status === 200 && JSON.parse(body).kind === "end") {
          seen.end = body;
          [seen.command, seen.after] = [await mine.call("ended"), JSON.parse(await mine.call("connect"))];
          if (current()) { changed({ gets: seen.after, decided: true }); mine.stop(); now = null; }
        }
        return new Response(body, { status, headers: { "Content-Type": type } });
      };
      const [page, code, cards, look, more] = await Promise.all(["/", "/page.js", "/cards.js", "/page.css", "/cards.css"].map(get));
      if (!current()) return;
      const file = (text, type) => URL.createObjectURL(new Blob([text], { type }));
      const shut = "<" + "/script>"; // The page's own code must not hold a closing tag.
      const parts = { '<link rel="stylesheet" href="page.css">': `<style>${look}</style>`, '<link rel="stylesheet" href="cards.css">': `<style>${more}</style>`, ['<script type="module" src="page.js">' + shut]: `<script>${before}${shut}<script type="importmap">${JSON.stringify({ imports: { "./cards.js": file(cards, "text/javascript") } })}${shut}<script type="module">${code}${shut}` };
      let html = page;
      for (const [link, inline] of Object.entries(parts)) { if (!html.includes(link)) throw new Error("the review page has changed: " + link); html = html.replace(link, () => inline); }
      frame.onload = () => {
        const doc = frame.contentDocument;
        let old = null, turn = 0;
        const look = () => {
          frame.dataset.turn = ++turn; // The camera watches this page, not the frame.
          const level = doc.querySelector("#level"), done = /You can close this tab/.test(doc.querySelector("#view")?.textContent);
          if ((level && level !== old) || done) { old = level; settled(); }
        };
        new MutationObserver(look).observe(doc.body, { subtree: true, childList: true, attributes: true, characterData: true });
        look();
      };
      frame.srcdoc = html;
      await wait;
    }
    return { open: (change, options) => work(open(change, options)), get running() { return now !== null; } };
  }
  return { review, commands, prepare: module, bytesOf };
})();
