"use strict";
// The shared parts of a demo page. app.js says what each step shows.
const Demo = (() => {
  const $ = id => document.getElementById(id);
  const el = (tag, props = {}, ...children) => {
    const node = document.createElement(tag);
    for (const [k, v] of Object.entries(props)) k in node ? (node[k] = v) : node.setAttribute(k, v);
    node.append(...children);
    return node;
  };
  const calm = matchMedia("(prefers-reduced-motion: reduce)");
  const seconds = ms => (ms < 950 ? (ms / 1000).toFixed(2) : (ms / 1000).toFixed(1)) + " s";
  const size = n => (n < 1e6 ? Math.max(1, Math.round(n / 1000)) + " KB" : (n / 1e6).toFixed(1) + " MB");

  // demoBusy is true while the page works on something. The checks and the camera wait for it.
  let busy = 1;
  Object.defineProperty(window, "demoBusy", { get: () => busy > 0 });
  const work = async promise => { busy++; try { return await promise; } finally { busy--; } };

  // ---- Data. Everything the page needs is inside it, compressed. ----
  const opened = new Map();
  async function unpack(id) {
    const raw = atob($(id).textContent.trim()), bytes = new Uint8Array(raw.length);
    for (let i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i);
    return new Response(new Blob([bytes]).stream().pipeThrough(new DecompressionStream("gzip")));
  }
  const load = id => { if (!opened.has(id)) opened.set(id, unpack(id).then(r => r.json())); return work(opened.get(id)); };

  // ---- Terminals ----
  // One block for each line, so that a long one goes on under itself.
  const line = text => el("span", { className: "line", textContent: text + "\n" });
  const command = parts => parts.map(a => (/^[\w./:=@+#$-]+$/.test(a) ? a : `"${a}"`)).join(" ");
  const badge = (text, kind = "") => el("span", { className: "badge " + kind, textContent: text });
  const exit = code => badge("exit " + code, "exit" + (code ? " stop" : ""));
  const output = label => { const pre = el("pre", { className: "term-out", tabIndex: 0 }); pre.setAttribute("role", "region"); pre.setAttribute("aria-label", label); return pre; };

  // On a small screen an answer can come below the screen, where a visitor does not see it.
  const reveal = node => { const r = node.getBoundingClientRect(); if (r.top > innerHeight * 0.6 || r.bottom < 80) node.scrollIntoView({ block: "start", behavior: calm.matches ? "auto" : "smooth" }); };

  // A recorded run, played line by line after a press on `button`, or shown at once. `why`
  // says what keeps it from running in the page.
  function recorded(into, run, { why, button, idle = "Press Run to replay a real run of this command.", timed = true, done } = {}) {
    if (!why) throw new Error("say why this run is recorded, or run it in the page");
    const text = output("Program output"), foot = el("div", { className: "term-foot" }), head = el("div", { className: "term-head" }, el("span", { className: "term-command", textContent: command(run.command) }));
    const lines = run.text.trimEnd().split("\n"), add = l => text.append(line(l)), step = Math.ceil(lines.length / 100);
    const finish = () => { foot.replaceChildren(badge("Recorded"), exit(run.code), el("span", { textContent: (timed ? `Took ${seconds(run.ms)} when it was recorded. ` : "") + why })); done?.(); };
    let playing = 0;
    const play = () => {
      const turn = ++playing;
      let i = 0;
      text.textContent = "";
      reveal(into);
      foot.replaceChildren(el("span", { textContent: "Replaying the recorded output" }));
      if (calm.matches) { lines.forEach(add); return finish(); }
      const more = () => { if (turn !== playing || !text.isConnected) return; for (let n = 0; n < step && i < lines.length; n++) add(lines[i++]); i < lines.length ? setTimeout(more, 45) : finish(); };
      more();
    };
    if (button) { head.append(el("button", { textContent: button, onclick: play })); text.append(el("span", { className: "idle", textContent: idle })); foot.append(el("span", { textContent: why })); } else { lines.forEach(add); finish(); }
    into.replaceChildren(head, text, foot);
  }

  // The real program, in a worker. Each answer gets a fresh one, so its memory is given back.
  // `files` are the paths and texts it may read, and run() can add more or change one.
  // "program" is the id of a WebAssembly payload.
  const codeAddress = () => (codeAddress.is ??= URL.createObjectURL(new Blob([$("worker-code").textContent], { type: "text/javascript" })));
  let compiled;
  function program({ files = {} } = {}) {
    let next = null;
    function prepare() {
      if (next) return next;
      const worker = new Worker(codeAddress());
      compiled ??= $("program") ? unpack("program").then(r => r.arrayBuffer()).then(b => WebAssembly.compile(b)) : Promise.resolve(null);
      let settle;
      const answered = new Promise(resolve => (settle = resolve));
      worker.onmessage = e => settle(e.data);
      worker.onerror = e => settle({ failed: e.message || "it could not start" });
      const sent = compiled.then(module => worker.postMessage({ program: module, files }));
      return (next = { answered, asked: false, send: (args, more) => sent.then(() => worker.postMessage({ args, files: more }), err => settle({ failed: err.message })), stop() { worker.terminate(); settle({ stopped: true }); } });
    }
    return {
      prepare,
      stop() { if (next?.asked) { next.stop(); next = null; } },
      async run(args, more = {}) { const mine = prepare(); mine.asked = true; mine.send(args, more); const got = await mine.answered; mine.stop(); if (next === mine) next = null; return got; },
    };
  }

  // Live answers. A new question replaces one that still runs, and answers stay when the
  // visitor leaves the step. `about` adds words under an answer.
  function live({ program, shown, idle = "Pick an example, or type a question.", about = () => "" }) {
    const text = output("Answers"), foot = el("div", { className: "term-foot" }, el("span", { textContent: "Runs the real program, inside this page." }));
    text.setAttribute("role", "log");
    text.append(el("span", { className: "idle", textContent: idle }));
    let turn = 0;
    const last = () => { const e = text.querySelector(".entry:last-child"); if (e) { text.scrollTop = e.offsetTop - text.offsetTop - 10; text.scrollLeft = 0; } };
    return {
      show(into) { into.replaceChildren(text, foot); program.prepare(); last(); },
      say(message) { foot.replaceChildren(el("span", { textContent: message })); },
      async ask(args, more) {
        const mine = ++turn, began = performance.now(), status = el("span", { textContent: "Running" });
        program.stop();
        text.querySelector(".idle")?.remove();
        foot.replaceChildren(status);
        const clock = setInterval(() => (status.textContent = `Running, ${Math.round((performance.now() - began) / 1000)} s so far. Some browsers need longer.`), 1000);
        const got = await work(program.run(args, more));
        clearInterval(clock);
        if (mine !== turn) return;
        if (got.stopped) return this.say("Stopped. Ask again.");
        const lines = (got.failed ? "This browser could not run the program: " + got.failed : got.text.trimEnd()).split("\n"), most = 5000;
        text.append(el("div", { className: "entry" }, el("div", { className: "said", textContent: command([...shown, ...args]) }), el("div", {}, ...lines.slice(0, most).map(line))));
        last();
        reveal(text.parentElement);
        if (got.failed) return this.say("No answer");
        foot.replaceChildren(badge("Live", "live"), exit(got.code), el("span", { textContent: `Answered in this page in ${seconds(got.ms)}. ${lines.length > most ? `Showing the first ${most} of ${lines.length} lines. ` : ""}${about(got, args)}` }));
      },
    };
  }

  // ---- A file in a window over the page ----
  function view(title, note, text) {
    let shown = text.split("\n").slice(0, 600).join("\n").slice(0, 60000);
    $("viewer-title").textContent = title;
    $("viewer-note").textContent = note + (shown.length < text.length ? ` Showing the first ${size(shown.length)} of ${size(text.length)}.` : "");
    $("viewer-text").textContent = shown;
    $("viewer").showModal();
    $("viewer-text").scrollTop = 0;
  }

  // ---- A real HTML file the program wrote, unchanged, in the frame #view ----
  // srcdoc keeps it readable from here, also when the page is opened from a disk. Links to
  // files beside it open in the viewer. A link to a part of it stays in it.
  let framed = "", ready = null, back = null, replaced = null, fade = 0;
  // The framed file's own code may take the focus and scroll this page with it. The function
  // this returns puts both back where the visitor has them.
  function hold() {
    const frame = $("view"), at = [scrollX, scrollY], done = new AbortController();
    let had = document.activeElement, moved = false;
    const on = (kind, act) => addEventListener(kind, act, { capture: true, passive: true, signal: done.signal });
    on("focusin", e => { if (e.target !== frame) had = e.target; });
    for (const kind of ["wheel", "touchmove", "keydown", "pointerdown"]) on(kind, () => (moved = true));
    return () => {
      done.abort();
      if (had !== frame && document.activeElement === frame) {
        frame.blur();
        window.focus(); // WebKit leaves the focus in the frame otherwise.
        had?.focus({ preventScroll: true });
      }
      if (!moved) scrollTo({ left: at[0], top: at[1], behavior: "instant" });
    };
  }
  // Uses the framed file, such as pressing one of its buttons.
  function inside(act) {
    const release = hold();
    try { return act($("view").contentDocument); } finally { release(); }
  }
  function report(id, html, file = () => "") {
    if (framed === id) return ready;
    const frame = $("view");
    framed = id;
    back?.();
    back = hold();
    point(null);
    // A file that another one replaces never finishes, so the page must not stay busy for it.
    replaced?.();
    ready = new Promise(done => {
      frame.onload = () => {
        if (framed !== id) return;
        const doc = frame.contentDocument, follow = e => {
          const link = e.target.closest?.("a[href]");
          if (!link || link.hasAttribute("download") || e.button > 1) return;
          e.preventDefault();
          const name = link.getAttribute("href");
          name.startsWith("#") ? (frame.contentWindow.location.hash = name) : view(name, "Written beside the report.", file(name));
        };
        doc.addEventListener("click", follow, true);
        doc.addEventListener("auxclick", follow, true);
        frame.contentWindow.addEventListener("scroll", () => ($("ring").hidden = true), true);
        back?.();
        back = null;
        done(doc);
      };
      frame.srcdoc = html;
    });
    work(Promise.race([ready, new Promise(done => (replaced = done))]));
    return ready;
  }
  // Scrolls to a part of the framed file and draws a ring around it for a moment.
  function point(target) {
    const ring = $("ring"), frame = $("view");
    clearTimeout(fade);
    if (ring) ring.hidden = true;
    if (!target) return;
    const inner = target.ownerDocument.defaultView;
    inner.scrollTo({ top: Math.max(0, target.getBoundingClientRect().top + inner.scrollY - 70), behavior: "instant" });
    requestAnimationFrame(() => requestAnimationFrame(() => {
      const r = target.getBoundingClientRect(), top = Math.max(3, r.top - 6);
      Object.assign(ring.style, { left: r.left - 6 + "px", top: top + "px", width: r.width + 12 + "px", height: Math.min(r.height + 12, frame.clientHeight - 6 - top) + "px" });
      ring.hidden = false;
      fade = setTimeout(() => (ring.hidden = true), 3200);
    }));
  }

  // ---- Steps ----
  // Each step is [id, label, title, text, show]. The section with that id is shown.
  let steps = [], step = "";
  function render() {
    const at = steps.findIndex(s => s[0] === step), [id, , title, text, show] = steps[at], next = steps[at + 1];
    $("title").textContent = title;
    $("about").textContent = text;
    document.querySelectorAll(".steps button").forEach((b, i) => (i === at ? b.setAttribute("aria-current", "step") : b.removeAttribute("aria-current")));
    document.querySelector(".steps [aria-current]").scrollIntoView({ block: "nearest", inline: "nearest" });
    for (const s of document.querySelectorAll("main > section")) s.hidden = s.id !== id;
    $("next").textContent = next ? "Next: " + next[1] : "Back to the start";
    $("next").onclick = () => { scrollTo(0, 0); go(next ? next[0] : steps[0][0]); $("main").focus({ preventScroll: true }); };
    show();
  }
  function go(id) { step = id; location.hash = id; render(); }
  function start({ steps: all, sources, get }) {
    if (get === undefined) throw new Error("say how to get the product, or get: null");
    if (get === null) $("get").textContent = "Not released yet.";
    if (get?.command) $("get").append(el("code", { textContent: get.command }), " ");
    if (get?.link) $("get").append(el("a", { href: get.link, target: "_blank", rel: "noopener noreferrer", textContent: get.link.replace("https://", "") }));
    steps = all;
    step = steps.some(s => s[0] === location.hash.slice(1)) ? location.hash.slice(1) : steps[0][0];
    document.querySelector(".steps").append(...steps.map(([id, label], i) => el("button", { onclick: () => go(id) }, el("b", { textContent: i + 1 }), label)));
    addEventListener("hashchange", () => { const id = location.hash.slice(1); if (id !== step && steps.some(s => s[0] === id)) { step = id; render(); } });
    $("viewer-close").onclick = () => $("viewer").close();
    $("viewer").onclick = e => { if (e.target === $("viewer")) $("viewer").close(); };
    $("sources").onclick = () => view("Sources and licenses", "", sources);
    render();
    $("loading").hidden = true;
    busy--;
  }
  // Pressing Enter does not submit a form in every browser.
  function onAsk(form, input, ask) {
    input.onkeydown = e => { if (e.key === "Enter" && !e.isComposing) { e.preventDefault(); form.requestSubmit(); } };
    form.onsubmit = e => { e.preventDefault(); ask(input.value.trim()); };
  }
  const failed = err => { busy = 0; $("loading").textContent = "This browser could not open the demo: " + err.message; };

  return { $, el, seconds, size, work, load, recorded, program, live, view, report, inside, point, start, go, onAsk, failed, render: () => render() };
})();
