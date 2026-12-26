// The page of a review. It shows what the program sends, and sends back one
// decision. Every text of a server is only ever set as text.
import { draw, el, mark, name } from "./cards.js";

const $ = id => document.getElementById(id);
const main = document.querySelector("main"), dialog = document.querySelector("dialog");
// Where the second value stays, so that a reload works.
const place = "mcpstet-session";
// batch is how many cards are drawn at once.
const batch = 200;

let review, cards, timer, over = false;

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
    } else if (now.kind === "list") {
      await list(now.review);
    } else if (now.kind === "end") {
      over = true;
      const [first, ...others] = now.results;
      const only = !now.title && first && !others.length;
      say(now.title || (only ? first.title : first ? "Done for now" : "The review ended"), only ? first.lines : now.lines,
        ...(only ? [] : results(now.results)), el("p", { class: "soft" }, "You can close this tab."));
    } else if (now.title) {
      $("step").textContent = "";
      say(now.title, now.lines, el("progress", { "aria-label": "Working" }));
    } else if (review) {
      // The next one often comes right away. This one is over.
      review.sent = true;
      stop();
      timer = setTimeout(() => say("One moment", [], el("progress", { "aria-label": "Working" })), 400);
    }
  }
}

function stop() {
  for (const id of ["yes", "no", "off", "anyway"]) if ($(id)) $(id).disabled = true;
  for (const b of $("view").querySelectorAll(".pick")) b.disabled = true;
}

// words writes a fixed sentence with the names of a server in it.
const words = s => s.text.split("%q").flatMap((t, i) => [t, i < s.names.length ? name(s.names[i]) : ""]);
const names = list => list.flatMap((n, i) => [i ? ", " : "", name(n)]);
const note = n => el("p", { class: "tell" }, n.label && !n.tools.length ? `${n.label}: ` : n.label ? `${n.label}. ` : "", ...names(n.tools), n.tools.length ? " " : "", `${n.text}${/[.!?]$/.test(n.text) ? "" : "."}`);
const button = (id, text, onclick) => el("button", { type: "button", id, class: review.main === id ? "main" : "", onclick }, text);

// start shows the summary. The cards are drawn once somebody opens them.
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
  cards = undefined;
  $("step").textContent = r.step;
  document.title = `${r.title} - MCPstet`;
  const title = $("view").querySelector("h1"), acts = {
    yes: button("yes", r.yes, () => { if (review && !review.sent) review.needsName ? certain() : decide(true); }),
    no: button("no", r.no, () => { if (review && !review.sent) decide(false); }),
    off: button("off", r.off, () => { if (review && !review.sent) decide(false, "", true); }),
    show: button("show", r.show, () => details($("details").hidden)),
  };
  acts.show.setAttribute("aria-expanded", "false");
  acts.show.setAttribute("aria-controls", "details");
  title.setAttribute("aria-describedby", "level");
  const head = el("div", {});
  title.replaceWith(el("p", { id: "level", class: `level ${r.level}` }, r.label), head);
  head.append(title, ...(r.version ? [el("p", { class: "lead" }, r.version)] : []), ...(r.lead.text ? [el("p", { class: "lead" }, ...words(r.lead))] : []));
  $("view").append(...r.notes.map(note),
    el("dl", { class: r.level === "high" ? "answers high" : "answers" }, ...r.answers.map(a => el("div", {}, el("dt", {}, a.question),
      // The new words look as on the cards. They are text of the server.
      el("dd", { class: a.places.length ? "review" : "" }, ...a.lines.map(l => el("p", { class: l.level }, ...words(l))),
        ...a.places.map(p => el("div", { class: "part" }, el("h3", {}, ...words(p.label)), p.pieces.length ? el("div", { class: "server", dir: "auto" }, ...p.pieces.map(mark)) : null)),
        a.more ? el("button", { type: "button", class: "link", onclick: () => details(true) }, a.more) : null)))),
    el("div", { class: "acts" }, ...{ yes: ["yes", "show", "no"], show: ["show", "yes", "no"], no: ["no", "show", "off", "yes"] }[r.main].filter(b => r[b]).map(b => acts[b])),
    el("div", { id: "details", hidden: true }));
  title.focus();
  hold();
}

// list shows everything that waits, the most urgent first. Only the rows where
// nothing unusual was found can be approved together.
async function list(id) {
  let l;
  try {
    l = await call(`api/review/${id}`);
  } catch (e) {
    if (e instanceof Refused) return; // Another state follows.
    return end("The review ended", "If you had not approved it, nothing was written.", "The terminal says what happened.");
  }
  say(l.title, []);
  review = { id, main: "" };
  cards = undefined;
  $("step").textContent = "";
  document.title = `${l.title} - MCPstet`;
  const title = $("view").querySelector("h1"), head = el("div", {});
  title.replaceWith(head);
  head.append(title, el("p", { class: "lead" }, l.lead));
  const pick = body => () => { if (review && !review.sent) choose(body); };
  // checked is a group of rows about what an AI checked, or what is off.
  const checked = (label, say, rows) => rows.length ? el("section", { class: "bucket" },
    el("div", {}, el("h2", {}, label)),
    say ? el("p", { class: "soft" }, say) : null,
    el("ul", { class: "waits" }, ...rows.map(r => el("li", {}, name(r.server),
      r.decided ? el("span", { class: "soft" }, r.decided) : el("span", { id: `row-${r.id}` }, ...words(r.text)),
      r.decided ? null : el("span", { class: "do" },
        r.look ? el("button", { type: "button", class: "pick", "aria-label": `${r.look}: ${r.server}`, "aria-describedby": `row-${r.id}`, onclick: pick({ look: { row: r.id, version: r.version } }) }, r.look) : null,
        el("button", { type: "button", class: "pick", "aria-label": `${r.turn}: ${r.server}`, "aria-describedby": `row-${r.id}`, onclick: pick({ turn: { row: r.id, version: r.version } }) }, r.turn)))))) : "";
  $("view").append(...l.groups.filter(g => g.rows.length).map(g => {
    const all = g.all.length ? el("button", { type: "button", id: "yes", class: "pick", "aria-describedby": "together", onclick: pick({ all: g.all }) }, `Approve all ${g.all.length}`) : null;
    const together = g.rows.filter(r => g.all.some(a => a.row === r.id)).map(r => r.server);
    return el("section", { class: "bucket" },
      el("div", {}, el("h2", { class: `level ${g.level}` }, `${g.label} (${g.rows.filter(r => !r.decided).length})`), all),
      all ? el("p", { class: "soft", id: "together" }, "Approves the changes of ", ...names(together), ". What arrives from now on still waits.") : null,
      el("ul", { class: `waits ${g.level}` }, ...g.rows.map(r => el("li", {}, name(r.server),
        r.decided ? el("span", { class: "soft" }, r.decided) : el("span", { id: `row-${r.id}` }, ...words(r.text)),
        r.decided ? null : el("button", { type: "button", class: g.level === "high" ? "main pick" : "pick", "aria-label": `Look at it: ${r.server}, ${g.label}`, "aria-describedby": `row-${r.id}`, onclick: pick({ look: { row: r.id, version: r.version } }) }, "Look at it")))));
  }), checked("Your AI already uses these", "An AI checked them, you did not. It can be fooled.", l.uses), l.versions.length ? el("section", { class: "bucket" },
    el("div", {}, el("h2", {}, "New versions")),
    el("p", { class: "soft" }, "They wait 14 days, so that others can find a bad one first."),
    el("ul", { class: "waits" }, ...l.versions.map(v => el("li", {}, name(v.server),
      v.decided ? el("span", { class: "soft" }, v.decided) : el("span", { id: `row-${v.id}` }, name(v.name), ` ${v.text}`),
      !v.waits ? null : el("button", { type: "button", class: "pick", "aria-label": `Update now: ${v.server}`, "aria-describedby": `row-${v.id}`, onclick: pick({ update: { row: v.id, version: v.version } }) }, "Update now"))))) : "",
  checked("Turned off by you", "", l.off),
  el("div", { class: "acts" }, el("button", { type: "button", class: "pick", onclick: pick({}) }, "Done for now")));
  title.focus();
  hold();
}

// choose sends what was picked on the list.
async function choose(body) {
  const { id } = review;
  review.sent = true;
  stop();
  try {
    await call("api/pick", { review: id, ...body });
  } catch (e) {
    if (over) return;
    if (!(e instanceof Refused)) return end("The review ended", "The program did not confirm your choice. The terminal says what happened.");
    if (e.message === "over" || e.message === "old") return; // Another state follows.
    // The list is not the one that the program has, or it cannot read the
    // choice. Nothing was approved.
    review.sent = false;
    broken();
  }
}

// details opens or closes the cards. Opening goes to the first one, which is
// what matters most.
function details(open) {
  const box = $("details"), show = $("show");
  // The buttons can move, and the second click of two must not approve.
  hold();
  show.style.minWidth = `${show.getBoundingClientRect().width}px`;
  box.hidden = !open;
  show.setAttribute("aria-expanded", String(open));
  show.textContent = open ? "Hide the details" : review.show;
  if (!open) {
    main.scrollTop = 0;
    return;
  }
  if (!cards) {
    const r = review;
    cards = { all: draw(r.cards, r.questions), box: el("div", { class: "review" }) };
    box.append(cards.box, ...r.later.map(note),
      ...(r.digest ? [el("div", {}, el("p", { class: "soft" }, "Digest of this list, to compare with CI:"), el("p", { class: "digest" }, r.digest))] : []));
    more();
  }
  const first = cards.box.querySelector("h2, summary");
  first?.focus({ preventScroll: true });
  (first ? cards.box.firstElementChild : box).scrollIntoView();
  fill();
}

// more draws the next cards.
function more() {
  for (let i = 0; i < batch; i++) {
    const { value, done } = cards.all.next();
    if (done) {
      cards.done = true;
      return;
    }
    if (value) cards.box.append(value);
  }
}

// fill draws more cards before the reader gets to the end of those there are.
function fill() {
  if (!review || !cards || $("details").hidden) return;
  const view = main.getBoundingClientRect();
  while (!cards.done && cards.box.getBoundingClientRect().bottom < view.bottom + view.height) more();
}

// hold keeps the button for a moment, so that neither a click meant for the
// page before nor a second one approves something nobody saw.
function hold() {
  if (!review || review.sent || !$("yes")) return;
  clearTimeout(timer);
  $("yes").disabled = true;
  const held = review;
  timer = setTimeout(() => { if (review === held && !review.sent && !document.hidden) $("yes").disabled = false; }, 1000);
}

async function decide(approve, typed = "", off = false) {
  const { id } = review;
  review.sent = true;
  stop();
  try {
    await call("api/decide", { review: id, approve, name: typed, off });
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

$("back").addEventListener("click", () => dialog.close());
$("name").addEventListener("input", () => { $("anyway").disabled = !review || review.sent || $("name").value.trim() !== review.server; });
$("name").addEventListener("keydown", e => { if (e.key === "Enter" && !$("anyway").disabled) $("anyway").click(); });
$("anyway").addEventListener("click", () => { if (review && !review.sent) decide(true, $("name").value.trim()); });
main.addEventListener("scroll", fill, { passive: true });
addEventListener("resize", fill);
document.addEventListener("visibilitychange", hold);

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
