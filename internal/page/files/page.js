// The page of a review. It shows what the program sends, and sends back one
// decision. Every text of a server is only ever set as text.
import { draw, el, name } from "./cards.js";

const $ = id => document.getElementById(id);
const main = document.querySelector("main"), footer = document.querySelector("footer"), dialog = document.querySelector("dialog");
// Where the second value stays, so that a reload works.
const place = "mcpstet-session";
// batch is how many cards are drawn at once.
const batch = 200;

let review, cards, units, timer, over = false;

const plural = (n, one) => `${n.toLocaleString("en")} ${one}${n === 1 ? "" : "s"}`;

class Refused extends Error {}

async function call(path, body) {
  const headers = { "X-Mcpstet": sessionStorage.getItem(place) ?? "" };
  const answer = await fetch(path, body ? { method: "POST", headers, body: JSON.stringify(body) } : { headers });
  if (!answer.ok) throw new Refused((await answer.text()).trim());
  return answer.json();
}

// say shows a page without a decision.
function say(title, lines, ...rest) {
  clearTimeout(timer);
  review = undefined;
  footer.hidden = true;
  if (dialog.open) dialog.close();
  $("view").replaceChildren(el("h1", { tabindex: "-1" }, title), ...lines.map(l => el("p", {}, l)), ...rest);
  main.scrollTop = 0;
  document.querySelector("h1").focus();
}

function end(title, ...lines) {
  over = true;
  say(title, [...lines, "You can close this tab."]);
}

const results = list => list.map(m => el("section", { class: "result" }, el("h2", {}, m.title), ...m.lines.map(l => el("p", {}, l))));

// follow shows each new state of the program, until the last one.
async function follow() {
  let after = 0;
  while (!over) {
    let now;
    try {
      now = await call(`api/state?after=${after}`);
    } catch (e) {
      if (over) return;
      if (e instanceof Refused) return end("This page is no longer in use", "The review is open in a newer tab, or the program was started again.", "Closed that tab? Type o in the terminal.");
      return end("The review ended", "If you had not approved it, nothing was written.", "The terminal says what happened.");
    }
    if (now.version === after) continue;
    after = now.version;
    clearTimeout(timer);
    if (now.kind === "review") {
      await start(now.review);
    } else if (now.kind === "end") {
      over = true;
      const [first, ...others] = now.results;
      const only = !now.title && first && !others.length;
      say(now.title || (only ? first.title : first ? "All servers are reviewed" : "The review ended"), only ? first.lines : now.lines,
        ...(only ? [] : results(now.results)), el("p", { class: "soft" }, "You can close this tab."));
    } else if (now.title) {
      $("step").textContent = "";
      say(now.title, now.lines, el("progress", { "aria-label": "Working" }));
    } else if (review) {
      // The next one often comes right away.
      stop();
      timer = setTimeout(() => say("One moment", [], el("progress", { "aria-label": "Working" })), 400);
    }
  }
}

function stop() {
  for (const id of ["yes", "no", "anyway"]) $(id).disabled = true;
}

async function start(id) {
  let r;
  try {
    r = await call(`api/review/${id}`);
  } catch (e) {
    if (e instanceof Refused) return; // Another state follows.
    return end("The review ended", "If you had not approved it, nothing was written.", "The terminal says what happened.");
  }
  say(r.title, []);
  review = { ...r, id };
  units = [];
  cards = { all: draw(r.cards, r.questions), box: el("div", { class: "review" }), drawn: 0, left: r.cards.reduce((sum, c) => sum + Math.max(c.tools.length, 1), 0) };
  $("step").textContent = r.step;
  document.title = `${r.title} - MCPstet`;
  $("view").querySelector("h1").after(el("div", {}, el("p", { class: "lead" }, r.lead), el("p", { class: "counts" }, r.counts)),
    ...r.notes.map(n => el("p", { class: "tell" }, n.label && !n.tools.length ? `${n.label}: ` : n.label ? `${n.label}. ` : "", ...names(n.tools), n.tools.length ? " " : "", `${n.text}${/[.!?]$/.test(n.text) ? "" : "."}`)),
    cards.box,
    r.digest ? el("div", {}, el("p", { class: "soft" }, "Digest of this list, to compare with CI:"), el("p", { class: "digest" }, r.digest)) : "");
  $("no").textContent = r.no;
  $("no").className = r.needsName ? "main" : "";
  $("no").disabled = false;
  $("sum").replaceChildren(...r.found.flatMap(f => [el("span", { class: f.high ? "high" : "" }, f.label, ": ", ...names(f.names), f.more ? ` and ${f.more} more` : "", "."), " "]), r.sum);
  footer.hidden = false;
  review.ready = undefined;
  more();
  watch();
}

const names = list => list.flatMap((n, i) => [i ? ", " : "", name(n)]);

// more draws the next cards.
function more() {
  for (let i = 0; i < batch; i++) {
    const { value, done } = cards.all.next();
    if (done) {
      cards.done = true;
      break;
    }
    if (value) cards.box.append(value);
  }
  const all = [...cards.box.querySelectorAll("[data-n]")];
  for (const box of all.slice(units.length)) {
    const n = Number(box.dataset.n);
    units.push({ box, n, seen: 0 });
    cards.drawn += n;
  }
}

// watch notes what is on screen. Everything has to have been there once before
// it can be approved, from its top to its end without a jump over a part. That
// proves that it was shown, not that it was read.
function watch() {
  if (!review || document.hidden || dialog.open) return;
  const view = main.getBoundingClientRect();
  if (view.height < 40) return;
  while (!cards.done && cards.box.getBoundingClientRect().bottom < view.bottom + view.height) more();
  for (const u of units) {
    if (u.done) continue;
    const box = u.box.getBoundingClientRect();
    if (!box.height || box.top > view.bottom) continue;
    if (box.top + u.seen >= view.top - 1) u.seen = Math.max(u.seen, Math.min(view.bottom - box.top, box.height));
    u.done = u.seen >= box.height - 1;
  }
  const open = units.filter(u => !u.done).reduce((sum, u) => sum + u.n, 0) + cards.left - cards.drawn;
  const ready = open === 0, first = review.ready === undefined, yes = $("yes");
  yes.textContent = ready ? review.yes : review.unit ? `Next: ${open.toLocaleString("en")} more ${review.unit}${open === 1 ? "" : "s"}` : `Next: ${open.toLocaleString("en")} more`;
  if (ready === review.ready) return;
  review.ready = ready;
  yes.className = review.needsName ? "" : "main";
  // Neither a second click on Next nor Enter on it may approve.
  if (ready && document.activeElement === yes) $("sum").focus();
  if (ready || first) hold();
}

function hold() {
  clearTimeout(timer);
  $("yes").disabled = true;
  const held = review;
  timer = setTimeout(() => { if (review === held && !review.sent) $("yes").disabled = false; }, 1000);
}

function next() {
  const u = units.find(u => !u.done);
  if (!u) {
    more();
    return watch();
  }
  const closed = u.box.parentElement.closest("details:not([open])");
  if (closed) closed.open = true;
  const view = main.getBoundingClientRect();
  // To where it was not seen yet, with a little of what comes before.
  main.scrollBy(0, u.box.getBoundingClientRect().top + u.seen - view.top - (u.seen ? 48 : 16));
  watch();
}

async function decide(approve, typed = "") {
  const { id } = review;
  review.sent = true;
  stop();
  try {
    await call("api/decide", { review: id, approve, name: typed });
  } catch (e) {
    if (over) return;
    if (!(e instanceof Refused)) return end("The review ended", "The program did not confirm your decision. The terminal says what happened.");
    if (e.message !== "name") return; // It is over, and another state follows.
    review.sent = false;
    $("no").disabled = $("yes").disabled = false;
    $("fault").textContent = `Type ${review.server} exactly as it is written here.`;
    $("fault").hidden = false;
    return;
  }
  if (dialog.open) dialog.close();
}

// certain asks again for a dangerous change, and shows all of it once more.
function certain() {
  const high = review.cards.filter(c => c.high), others = review.cards.filter(c => !c.high);
  const called = c => c.title ? [c.title.toLowerCase(), ...c.tools.map(t => t.name)].slice(c.tools.length ? 1 : 0) : c.tools.map(t => t.name);
  $("again").replaceChildren(...[...draw(high.map(c => ({ ...c, raw: "", group: "" })), review.questions)].filter(Boolean),
    ...(others.length ? [el("p", {}, high.length ? "You also approve: " : "You approve: ", ...names(others.flatMap(called)), ".")] : []));
  $("typed").replaceChildren("If you are sure, type ", name(review.server), ` to approve ${review.all}.`);
  $("name").value = "";
  $("fault").hidden = true;
  $("anyway").disabled = true;
  dialog.showModal();
  dialog.scrollTop = 0;
  $("back").focus({ preventScroll: true });
}

$("yes").addEventListener("click", () => {
  if (!review || review.sent) return;
  if (!review.ready) return next();
  if (review.needsName) return certain();
  decide(true);
});
$("no").addEventListener("click", () => { if (review && !review.sent) decide(false); });
$("back").addEventListener("click", () => dialog.close());
$("name").addEventListener("input", () => { $("anyway").disabled = !review || review.sent || $("name").value.trim() !== review.server; });
$("name").addEventListener("keydown", e => { if (e.key === "Enter" && !$("anyway").disabled) $("anyway").click(); });
$("anyway").addEventListener("click", () => { if (review && !review.sent) decide(true, $("name").value.trim()); });
main.addEventListener("scroll", watch, { passive: true });
// A row that opens or closes moves the others.
main.addEventListener("toggle", watch, true);
addEventListener("resize", watch);
document.addEventListener("visibilitychange", watch);

// A page with a fault must not approve.
function broken() {
  if (over) return;
  end("This page has a problem", review?.sent ? "The terminal says whether your decision arrived." : "Press Enter in the terminal to go on there.");
}
addEventListener("error", broken);
addEventListener("unhandledrejection", broken);

const key = location.hash.slice(1);
if (key) {
  history.replaceState(null, "", "/");
  sessionStorage.removeItem(place);
  try {
    sessionStorage.setItem(place, (await call("api/open", { key })).session);
    follow();
  } catch (e) {
    if (e.message === "twice") end("The review was stopped", "This link was opened twice, so another program may have it. Nothing more was approved.", "Run the command again to go on. With --terminal, the review stays in the terminal.");
    else if (e instanceof Refused) end("This link is old", "The review is open in a newer tab. Closed it? Type o in the terminal.");
    else end("The review ended", "If you had not approved it, nothing was written.");
  }
} else {
  follow();
}
