/* PDC & Cheque Register: the local interface.
 *
 * Every rule lives in the Go package behind /api. This file asks for the
 * answers and draws them; it works no date or amount out itself, so there is
 * no second copy of a deadline to drift from the tested one. Amounts are sent
 * as typed and parsed on the server.
 *
 * Everything is built with createElement and textContent, never innerHTML: a
 * party name is whatever the user typed and goes in as text. */
(function () {
  "use strict";

  function el(tag, cls, text) {
    var n = document.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined && text !== null) n.textContent = String(text);
    return n;
  }
  function byId(id) { return document.getElementById(id); }
  function clear(n) { while (n.firstChild) n.removeChild(n.firstChild); return n; }
  function opt(value, label) { var o = el("option", null, label); o.value = value; return o; }
  function flash(msg, level) {
    var b = byId("flash");
    b.textContent = msg || "";
    if (level) b.setAttribute("data-level", level); else b.removeAttribute("data-level");
    b.hidden = !msg;
    if (msg) b.scrollIntoView({ block: "nearest" });
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function api(method, path, body) {
    var o = { method: method, headers: {} };
    if (body !== undefined) { o.headers["Content-Type"] = "application/json"; o.body = JSON.stringify(body); }
    return fetch(path, o).then(function (res) {
      return res.json().then(function (p) {
        if (!res.ok) { var e = new Error((p && p.error) || ("the tool answered " + res.status)); e.status = res.status; e.payload = p; throw e; }
        return p;
      });
    });
  }

  var state = null;
  var correcting = null; // the cheque id being corrected, or null
  var openSheet = null;  // {cheque, bounce}

  var STATUS = { pending: ["not presented", ""], deposited: ["deposited, awaiting result", "warn"], cleared: ["cleared", "ok"],
    bounced: ["bounced", "bad"], settled: ["paid after bounce", "ok"], closed: ["closed", ""], voided: ["voided: entered in error", ""] };
  var KINDS = {
    deposit: "Deposited it", cleared: "It cleared (money moved)", bounced: "It bounced (bank's return memo)",
    "notice-sent": "Sent or attempted the written notice", "notice-delivered": "The notice was received",
    paid: "Paid after the bounce", closed: "Replaced, cancelled, stopped or returned", handoff: "Handed to an advocate or lawyer",
    correct: "Correct its details", void: "An entry was made in error: void it"
  };
  var KIND_ORDER = { received: ["deposit", "cleared", "bounced", "notice-sent", "notice-delivered", "paid", "closed", "handoff", "correct", "void"],
    issued: ["cleared", "bounced", "notice-delivered", "paid", "closed", "handoff", "correct", "void"] };
  var DATE_LABEL = { deposit: "Deposited on", cleared: "Cleared on", bounced: "Return memo dated", "notice-sent": "Sent or attempted on",
    "notice-delivered": "Received on", paid: "Paid on", closed: "On", handoff: "Handed over on" };
  var HELP = {
    deposit: "Deposit on or after the date written on the cheque.",
    bounced: "Use the date printed on the bank's return memo. Its notice clock starts here.",
    "notice-sent": "Log every attempt. In India send by Speed Post with delivery to the addressee only and an acknowledgement. In the Philippines try personal service first.",
    "notice-delivered": "The day the notice actually reached the person it was for, from the proof of delivery.",
    paid: "Only the whole cheque amount settles a bounce; a part-payment is recorded and the cheque stays open.",
    closed: "Replaced by a new cheque, cancelled by agreement, stopped, or handed back.",
    void: "The entry stays on the register, struck through, with your reason beside it.",
    handoff: "Records that the case went to an advocate or lawyer. Open the hand-off sheet under Bounces & notices."
  };

  function cheque(id) {
    for (var i = 0; i < state.cheques.length; i++) if (state.cheques[i].id === id) return state.cheques[i];
    return null;
  }
  function local(iso) { var d = new Date(iso); return isNaN(d) ? iso : d.toLocaleString(); }
  function chip(status) { var s = STATUS[status] || [status, ""]; return el("span", "chip " + s[1], s[0]); }
  function money(v) { return v.details ? fmt(v.details.amount, v.currency) : ""; }
  function fmt(minor, cur) {
    // display only: the server sends Format()ed strings wherever it matters
    var neg = minor < 0, m = Math.abs(minor), whole = String(Math.floor(m / 100)), c = String(m % 100);
    if (c.length < 2) c = "0" + c;
    if (cur === "INR" && whole.length > 3) {
      var head = whole.slice(0, -3), tail = whole.slice(-3);
      head = head.replace(/\B(?=(\d{2})+(?!\d))/g, ",");
      whole = head + "," + tail;
    } else {
      whole = whole.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
    }
    return (neg ? "-" : "") + (cur === "INR" ? "₹" : "₱") + whole + "." + c;
  }

  /* ---------- tabs ---------- */
  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + b.getAttribute("data-tab")).hidden = !on;
    });
    flash("");
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { show(b.getAttribute("data-tab")); load(); }); });

  /* ---------- load and draw ---------- */
  function load() {
    var asOf = byId("asof").value;
    return api("GET", "api/state" + (asOf ? "?asOf=" + encodeURIComponent(asOf) : "")).then(function (s) {
      state = s;
      draw();
    }).catch(fail);
  }

  function draw() {
    byId("data-file").textContent = state.dataFile;
    byId("data-file-full").textContent = state.dataFile;
    byId("today-line").textContent = state.asOf === state.today ? "Showing today, " + state.today + "." :
      "Showing " + state.asOf + " (today is " + state.today + "). Entries are still dated as you enter them.";
    var dl = clear(byId("accounts"));
    state.accounts.forEach(function (a) { dl.appendChild(opt(a, a)); });
    drawAlerts(); drawCalendar(); drawRegister(); drawRecordForm(); drawLog(); drawCover(); drawBounces(); drawSettings();
    if (openSheet) showSheet(openSheet.cheque, openSheet.bounce, false);
  }

  function drawAlerts() {
    var a = state.alerts, box = clear(byId("alerts")), counts = el("div", "counts");
    function c(n, label, cls) {
      var d = el("div", "c " + (n ? cls : "green"));
      d.appendChild(el("div", "n", n)); d.appendChild(el("div", "l", label)); counts.appendChild(d);
    }
    c(a.depositOverdue, "to deposit now", "red");
    c(a.depositToday + a.awaiting, "due today or awaiting result", "amber");
    c(a.shortAccounts + a.unchecked, "accounts short or not checked", "red");
    c(a.bounceDue + a.bounceMissed, "bounce dates soon or passed", "red");
    box.appendChild(counts);
    if (a.lines.length) {
      var ul = el("ul", "alert-lines");
      a.lines.forEach(function (l) { ul.appendChild(el("li", null, l)); });
      box.appendChild(ul);
    }
  }

  var GROUPS = { overdue: "Needs action now", bounced: "Bounced, not settled", today: "Today", awaiting: "Deposited, waiting for the result", soon: "Coming up", later: "Later" };

  function drawCalendar() {
    var box = clear(byId("calendar")), last = null;
    byId("calendar-empty").hidden = state.calendar.length > 0;
    state.calendar.forEach(function (it) {
      if (it.group !== last) { box.appendChild(el("h3", "group " + it.group, GROUPS[it.group])); last = it.group; }
      var card = el("div", "item " + it.group), head = el("div", "head");
      head.appendChild(el("span", "chip " + (it.direction === "received" ? "ok" : "warn"), it.direction === "received" ? "in" : "out"));
      head.appendChild(el("span", "who", it.party));
      head.appendChild(el("span", "amt", it.amount));
      card.appendChild(head);
      card.appendChild(el("div", "meta", "Cheque " + it.chequeNo + " · " + it.bank + " · dated " + it.chequeDate + (it.account ? " · your account " + it.account : "") + " · " + it.cheque));
      card.appendChild(el("p", "act", it.action));
      if (it.flags.length) {
        var ul = el("ul", "flags");
        it.flags.forEach(function (f) { ul.appendChild(el("li", null, f)); });
        card.appendChild(ul);
      }
      var row = el("div", "btnrow"), b = el("button", "btn ghost", "Record what happened");
      b.type = "button";
      b.addEventListener("click", function () { startRecord(it.cheque); });
      row.appendChild(b); card.appendChild(row);
      box.appendChild(card);
    });
  }

  function matches(v) {
    var f = byId("reg-filter").value, q = byId("reg-search").value.toLowerCase().replace(/[^a-z0-9]/g, "");
    if (f === "open" && ["pending", "deposited", "bounced"].indexOf(v.status) < 0) return false;
    if ((f === "received" || f === "issued") && v.details.direction !== f) return false;
    if (q) {
      var hay = (v.details.party + v.details.bank + v.details.chequeNo + v.id).toLowerCase().replace(/[^a-z0-9]/g, "");
      if (hay.indexOf(q) < 0) return false;
    }
    return true;
  }

  function drawRegister() {
    var box = clear(byId("register")), shown = 0;
    state.cheques.slice().reverse().forEach(function (v) {
      if (!matches(v)) return;
      shown++;
      var d = v.details, card = el("div", "item " + v.status), head = el("div", "head");
      head.appendChild(chip(v.status));
      head.appendChild(el("span", "who", (d.direction === "received" ? "From " : "To ") + d.party));
      head.appendChild(el("span", "amt", money(v)));
      card.appendChild(head);
      card.appendChild(el("div", "meta", v.id + " · cheque " + d.chequeNo + " · " + d.bank + (d.branch ? ", " + d.branch : "") +
        " · dated " + d.chequeDate + " · " + (d.jurisdiction === "IN" ? "India" : "Philippines") + (d.account ? " · your account " + d.account : "") +
        (v.statusDate ? " · " + v.status + " " + v.statusDate : "") + (v.closedReason ? " (" + v.closedReason + ")" : "")));
      if (v.voidReason) card.appendChild(el("p", "act", "Voided: " + v.voidReason));
      if (v.warnings.length) {
        var ul = el("ul", "flags");
        v.warnings.forEach(function (w) { ul.appendChild(el("li", null, w)); });
        card.appendChild(ul);
      }
      if (v.corrections.length) {
        var det = el("details");
        det.appendChild(el("summary", null, v.corrections.length + " correction(s), shown beside the original"));
        v.corrections.forEach(function (c) {
          var p = el(c.voided ? "del" : "p", null, c.eventId + " (written " + local(c.recordedAt) + "): " + c.reason + ". " + c.changes.join("; "));
          det.appendChild(p);
        });
        card.appendChild(det);
      }
      if (v.status !== "voided") {
        var row = el("div", "btnrow"), b = el("button", "btn ghost", "Record what happened");
        b.type = "button";
        b.addEventListener("click", function () { startRecord(v.id); });
        row.appendChild(b); card.appendChild(row);
      }
      box.appendChild(card);
    });
    byId("register-empty").hidden = shown > 0;
  }
  byId("reg-filter").addEventListener("change", drawRegister);
  byId("reg-search").addEventListener("input", drawRegister);

  /* ---------- record an entry ---------- */
  function drawRecordForm() {
    var sel = byId("r-cheque"), keep = sel.value;
    clear(sel);
    sel.appendChild(opt("", "Choose a cheque"));
    state.cheques.forEach(function (v) {
      if (v.status === "voided") return;
      sel.appendChild(opt(v.id, v.id + " · " + (v.details.direction === "received" ? "from " : "to ") + v.details.party + " · " + v.details.chequeNo + " · " + money(v)));
    });
    if (keep && cheque(keep)) sel.value = keep;
    drawKinds();
    var closed = clear(byId("r-closed"));
    state.closedReasons.forEach(function (r) { closed.appendChild(opt(r, r)); });
  }

  function drawKinds() {
    var v = cheque(byId("r-cheque").value), sel = byId("r-kind"), keep = sel.value;
    clear(sel);
    if (!v) { sel.appendChild(opt("", "Choose a cheque first")); fieldsFor(""); return; }
    KIND_ORDER[v.details.direction].forEach(function (k) {
      var label = KINDS[k];
      if (k === "notice-delivered") label = v.details.direction === "received" ? "The drawer received my notice" : "I received the payee's notice";
      if (k === "paid") label = v.details.direction === "received" ? "The drawer paid after the bounce" : "I paid after the bounce";
      sel.appendChild(opt(k, label));
    });
    if (keep && KIND_ORDER[v.details.direction].indexOf(keep) >= 0) sel.value = keep;
    var modes = byId("r-mode"), keepMode = modes.value, list = state.noticeModes[v.details.jurisdiction];
    clear(modes);
    list.forEach(function (m) { modes.appendChild(opt(m, m.replace(/-/g, " "))); });
    if (list.indexOf(keepMode) >= 0) modes.value = keepMode; // a redraw must not change a choice already made
    var tgt = clear(byId("r-target")), voided = {};
    state.events.forEach(function (e) { if (e.kind === "void") voided[e.target] = true; });
    state.events.forEach(function (e) {
      if (e.cheque === v.id && e.kind !== "void" && !voided[e.id]) tgt.appendChild(opt(e.id, e.id + " · " + e.kind + " · " + e.date));
    });
    fieldsFor(sel.value);
  }

  function fieldsFor(kind) {
    Array.prototype.forEach.call(document.querySelectorAll("#record-form [data-for]"), function (f) {
      f.hidden = f.getAttribute("data-for").split(" ").indexOf(kind) < 0;
    });
    byId("r-date-label").textContent = DATE_LABEL[kind] || "On";
    byId("r-reason-label").textContent = kind === "void" ? "Why it was a mistake" : "Reason on the memo";
    byId("r-help").textContent = HELP[kind] || "";
    var v = cheque(byId("r-cheque").value);
    if (kind === "deposit" && v && !byId("r-account").value) byId("r-account").value = v.details.account || "";
    if (kind === "paid" && v && !byId("r-amount").value) byId("r-amount").value = "";
    if (kind === "bounced" && v && !byId("r-presented").value && v.presentations.length) byId("r-presented").value = v.presentations[v.presentations.length - 1].date;
  }
  byId("r-cheque").addEventListener("change", function () {
    // a value typed for one cheque must not carry over to another
    ["r-date", "r-presented", "r-account", "r-amount", "r-tracking", "r-proof", "r-reason", "r-note"].forEach(function (id) { byId(id).value = ""; });
    byId("r-sworn").checked = false;
    drawKinds();
  });
  byId("r-kind").addEventListener("change", function () {
    if (byId("r-kind").value === "correct") { startCorrect(byId("r-cheque").value); return; }
    fieldsFor(byId("r-kind").value);
  });

  function startRecord(id) {
    show("register");
    byId("r-cheque").value = id;
    byId("r-cheque").dispatchEvent(new Event("change"));
    byId("record-title").scrollIntoView({ block: "start" });
    byId("r-kind").focus();
  }

  byId("record-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var kind = byId("r-kind").value, id = byId("r-cheque").value;
    if (!id || !kind) { flash("Choose a cheque and what happened.", "bad"); return; }
    var body = { kind: kind, cheque: id, date: byId("r-date").value, note: byId("r-note").value };
    if (kind === "bounced") { body.presented = byId("r-presented").value; body.reason = byId("r-reason").value; }
    if (kind === "deposit") body.account = byId("r-account").value;
    if (kind === "paid") body.amount = byId("r-amount").value;
    if (kind === "notice-sent") { body.mode = byId("r-mode").value; body.tracking = byId("r-tracking").value; body.sworn = byId("r-sworn").checked; }
    if (kind === "notice-delivered") body.proof = byId("r-proof").value;
    if (kind === "closed") body.reason = byId("r-closed").value;
    if (kind === "void") { body.target = byId("r-target").value; body.reason = byId("r-reason").value; }
    api("POST", "api/events", body).then(function (e) {
      ["r-date", "r-presented", "r-amount", "r-tracking", "r-proof", "r-reason", "r-note"].forEach(function (f) { byId(f).value = ""; });
      byId("r-sworn").checked = false;
      return load().then(function () { flash("Recorded as " + e.id + ".", "ok"); });
    }).catch(fail);
  });

  function drawLog() {
    var box = clear(byId("log")), voided = {};
    byId("log").className = "log";
    state.events.forEach(function (e) { if (e.kind === "void") voided[e.target] = e.id; });
    state.events.slice().reverse().forEach(function (e) {
      var row = el("div", "e" + (voided[e.id] ? " void" : ""));
      row.appendChild(el("span", "id", e.id));
      var t = el("span", "t", describe(e));
      t.appendChild(el("span", "w", "written " + local(e.recordedAt) + " · happened " + e.date + (voided[e.id] ? " · voided by " + voided[e.id] : "")));
      row.appendChild(t);
      box.appendChild(row);
    });
    if (!state.events.length) box.appendChild(el("p", "empty", "No entries yet."));
  }

  function describe(e) {
    var who = "";
    var v = e.cheque ? cheque(e.cheque) : null;
    if (v) who = " · " + v.id + " " + v.details.party + " " + v.details.chequeNo;
    switch (e.kind) {
      case "cheque": return "Cheque entered: " + e.details.direction + ", " + e.details.party + ", " + e.details.chequeNo + ", " + fmt(e.details.amount, e.details.jurisdiction === "IN" ? "INR" : "PHP") + ", dated " + e.details.chequeDate;
      case "correct": return "Correction" + who + ": " + e.reason;
      case "balance": return "Balance " + e.account + ": " + fmt(e.amount, e.jurisdiction === "IN" ? "INR" : "PHP");
      case "void": return "Void of " + e.target + ": " + e.reason;
      case "bounced": return "Bounced" + who + (e.reason ? " (" + e.reason + ")" : "") + ", presented " + e.presented;
      case "notice-sent": return "Notice " + e.mode + who + (e.tracking ? ", tracking " + e.tracking : "") + (e.sworn ? ", sworn statement" : "");
      case "paid": return "Paid " + (v ? fmt(e.amount, v.currency) : e.amount) + who;
      case "refigure": return "Bounce " + e.target + " re-read under the current figures" + who;
      default: return e.kind + who + (e.reason ? " (" + e.reason + ")" : "") + (e.account ? " into " + e.account : "");
    }
  }

  /* ---------- add or correct a cheque ---------- */
  function setDirectionLabels() {
    var rec = byId("a-direction").value === "received";
    byId("a-party-label").textContent = rec ? "Who gave it to you (the drawer)" : "Who it is made out to (the payee)";
    byId("a-account-label").firstChild.textContent = rec ? "Your account to deposit it into " : "Your account it is drawn on ";
    byId("a-account-label").lastChild.textContent = rec ? "optional" : "needed for the bounce check";
    byId("a-cur").textContent = byId("a-jur").value === "IN" ? "in rupees" : "in pesos";
  }
  byId("a-direction").addEventListener("change", setDirectionLabels);
  byId("a-jur").addEventListener("change", setDirectionLabels);

  function addBody(allowDuplicate) {
    var body = { kind: correcting ? "correct" : "cheque", cheque: correcting || "", allowDuplicate: !!allowDuplicate,
      reason: byId("a-reason").value,
      details: { direction: byId("a-direction").value, jurisdiction: byId("a-jur").value, party: byId("a-party").value,
        bank: byId("a-bank").value, branch: byId("a-branch").value, chequeNo: byId("a-no").value, amount: byId("a-amount").value,
        chequeDate: byId("a-date").value, account: byId("a-account").value, note: byId("a-note").value } };
    return body;
  }

  function submitAdd(allowDuplicate) {
    byId("a-dup").hidden = true; byId("a-dup-ok").hidden = true;
    api("POST", "api/events", addBody(allowDuplicate)).then(function (e) {
      var was = correcting;
      stopCorrect();
      byId("add-form").reset();
      setDefaults();
      return load().then(function () { flash(was ? "Correction recorded as " + e.id + "; the original stays beside it." : "Added as " + e.cheque + ".", "ok"); });
    }).catch(function (err) {
      if (err.status === 409) {
        byId("a-dup").textContent = err.message;
        byId("a-dup").hidden = false; byId("a-dup-ok").hidden = false;
        return;
      }
      fail(err);
    });
  }
  byId("add-form").addEventListener("submit", function (ev) { ev.preventDefault(); submitAdd(false); });
  byId("a-dup-ok").addEventListener("click", function () { submitAdd(true); });
  byId("a-cancel").addEventListener("click", function () { stopCorrect(); byId("add-form").reset(); setDefaults(); });

  function startCorrect(id) {
    var v = cheque(id);
    if (!v) return;
    correcting = id;
    var d = v.details;
    byId("a-direction").value = d.direction; byId("a-jur").value = d.jurisdiction;
    byId("a-direction").disabled = true; byId("a-jur").disabled = true;
    byId("a-party").value = d.party; byId("a-bank").value = d.bank; byId("a-branch").value = d.branch;
    byId("a-no").value = d.chequeNo; byId("a-amount").value = Math.floor(d.amount / 100) + "." + String(100 + d.amount % 100).slice(1);
    byId("a-date").value = d.chequeDate; byId("a-account").value = d.account; byId("a-note").value = d.note;
    byId("a-reason").value = "";
    byId("add-title").textContent = "Correct cheque " + id;
    var bounces = v.bounces.length, notices = v.bounces.reduce(function (n, b) { return n + b.sent.length; }, 0);
    byId("add-correcting").textContent = "The original entry stays on the register and this correction is shown beside it." +
      (bounces ? " This cheque has " + bounces + " bounce(s) and " + notices + " notice(s) recorded at the current details: a notice already sent keeps what it said." : "");
    byId("add-correcting").hidden = false; byId("a-reason-field").hidden = false; byId("a-cancel").hidden = false;
    byId("a-submit").textContent = "Record this correction";
    setDirectionLabels();
    show("add");
  }
  function stopCorrect() {
    correcting = null;
    byId("a-direction").disabled = false; byId("a-jur").disabled = false;
    byId("add-title").textContent = "Add a cheque";
    byId("add-correcting").hidden = true; byId("a-reason-field").hidden = true; byId("a-cancel").hidden = true;
    byId("a-submit").textContent = "Add to the register";
  }
  function setDefaults() {
    if (state) { byId("a-jur").value = state.settings.defaultJurisdiction; byId("b-jur").value = state.settings.defaultJurisdiction; }
    setDirectionLabels();
  }

  /* ---------- cover ---------- */
  var VERDICT = { short: ["Short", "bad"], "if-receipts": ["Covered only if receipts clear", "warn"], unchecked: ["Not checked", "warn"], covered: ["Covered on recorded money", "ok"] };

  function drawCover() {
    var box = clear(byId("cover"));
    byId("cover-empty").hidden = state.cover.length > 0;
    state.cover.forEach(function (c) {
      var card = el("div", "item " + c.verdict), head = el("div", "head");
      head.appendChild(el("span", "chip " + VERDICT[c.verdict][1], VERDICT[c.verdict][0]));
      head.appendChild(el("span", "who", c.name + " (" + c.currency + ")"));
      if (c.balance) head.appendChild(el("span", "amt", c.balance));
      card.appendChild(head);
      if (c.spellings && c.spellings.length) card.appendChild(el("div", "meta", "Typed as: " + c.spellings.join(" / ") + ". Treated as one account."));
      card.appendChild(el("p", "act", c.headline));
      if (c.basis && c.basis.length) {
        var ul = el("ul", "basis");
        c.basis.forEach(function (b) { ul.appendChild(el("li", null, b)); });
        card.appendChild(ul);
      }
      if (c.days.length) {
        var days = el("div", "days"), hr = el("div", "day headrow");
        ["Date", "Cheques", "Lowest that day", "Hopeful"].forEach(function (h, i) { hr.appendChild(el("span", i > 1 ? "v" : "", h)); });
        days.appendChild(hr);
        c.days.forEach(function (d) {
          var row = el("div", "day" + (d.short ? " neg" : ""));
          row.appendChild(el("span", "d", d.date));
          var m = el("span", "m");
          d.moves.forEach(function (mv, i) {
            if (i) m.appendChild(document.createElement("br"));
            m.appendChild(document.createTextNode((mv.amount < 0 ? "− " : "+ ") + mv.label + " (" + mv.cheque + ")"));
            if (mv.note) m.appendChild(el("span", "why", mv.note));
          });
          row.appendChild(m);
          var s = el("span", "v safe"); s.appendChild(el("span", "k", "Lowest that day")); s.appendChild(document.createTextNode(c.verdict === "unchecked" ? "unknown" : d.safeFmt));
          var h = el("span", "v"); h.appendChild(el("span", "k", "Hopeful")); h.appendChild(document.createTextNode(c.verdict === "unchecked" ? "unknown" : d.hopefulFmt));
          row.appendChild(s); row.appendChild(h);
          days.appendChild(row);
        });
        card.appendChild(days);
      }
      box.appendChild(card);
    });
  }

  byId("balance-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("POST", "api/events", { kind: "balance", account: byId("b-account").value, jurisdiction: byId("b-jur").value,
      amount: byId("b-amount").value, date: byId("b-date").value }).then(function (e) {
      byId("b-amount").value = ""; byId("b-date").value = "";
      return load().then(function () { flash("Balance recorded as " + e.id + ".", "ok"); });
    }).catch(fail);
  });

  /* ---------- bounces ---------- */
  function draftBox(tl) {
    if (!tl.draft) return null;
    var d = el("div", "draft");
    d.appendChild(el("strong", null, "DRAFT. "));
    d.appendChild(document.createTextNode("Do not rely on these dates until every figure below is checked under Figures & data."));
    var ul = el("ul");
    tl.unconfirmed.forEach(function (u) { ul.appendChild(el("li", null, "Not yet confirmed by you: " + u)); });
    tl.differ.forEach(function (u) { ul.appendChild(el("li", null, u)); });
    d.appendChild(ul);
    return d;
  }

  function steps(list) {
    var ol = el("ol", "steps2");
    list.forEach(function (st) {
      var li = el("li", st.state);
      li.appendChild(el("span", "when", st.date || (st.state === "pending" ? "waiting" : "")));
      var w = el("span", "what", st.label);
      w.appendChild(el("span", "rule", st.rule));
      if (st.note) w.appendChild(el("span", "nt", st.note));
      li.appendChild(w);
      ol.appendChild(li);
    });
    return ol;
  }

  function drawBounces() {
    var box = clear(byId("bounces"));
    byId("bounces-empty").hidden = state.bounces.length > 0;
    state.bounces.forEach(function (row) {
      var v = row.cheque, tl = row.timeline, card = el("div", "item " + v.status), head = el("div", "head");
      head.appendChild(chip(v.status));
      head.appendChild(el("span", "who", (v.details.direction === "received" ? "From " : "Your cheque to ") + v.details.party));
      head.appendChild(el("span", "amt", tl.amount));
      card.appendChild(head);
      card.appendChild(el("div", "meta", v.id + " · cheque " + v.details.chequeNo + " · " + v.details.bank + " · " +
        (tl.jurisdiction === "IN" ? "India, NI Act s.138" : "Philippines, BP 22") + " · you are the " + tl.role + " · figures from " + tl.paramsFrom));
      var dbox = draftBox(tl);
      if (dbox) card.appendChild(dbox);
      card.appendChild(el("p", "act", tl.next ? "Next: " + tl.next + (tl.nextDate ? " " + tl.nextDate : "") : "Nothing pending on this timeline."));
      card.appendChild(steps(tl.steps));
      if (tl.warnings.length) {
        var ul = el("ul", "warns");
        tl.warnings.forEach(function (w) { ul.appendChild(el("li", null, w)); });
        card.appendChild(ul);
      }
      var btns = el("div", "btnrow"), open = el("button", "btn primary", "Open the hand-off sheet");
      open.type = "button";
      open.addEventListener("click", function () { showSheet(v.id, tl.bounce, true); });
      btns.appendChild(open);
      var rec = el("button", "btn ghost", "Record a notice or payment");
      rec.type = "button";
      rec.addEventListener("click", function () { startRecord(v.id); });
      btns.appendChild(rec);
      if (tl.differ.length) {
        var re = el("button", "btn ghost", "Use the current figures for this bounce");
        re.type = "button";
        re.addEventListener("click", function () {
          api("POST", "api/events", { kind: "refigure", cheque: v.id, target: tl.bounce }).then(function (e) {
            return load().then(function () { flash("Recorded as " + e.id + ": this bounce now uses the current figures.", "ok"); });
          }).catch(fail);
        });
        btns.appendChild(re);
      }
      card.appendChild(btns);
      box.appendChild(card);
    });
  }

  function showSheet(id, bounce, focus) {
    var asOf = byId("asof").value;
    api("GET", "api/timeline?cheque=" + encodeURIComponent(id) + "&bounce=" + encodeURIComponent(bounce) + (asOf ? "&asOf=" + asOf : "")).then(function (r) {
      openSheet = { cheque: id, bounce: bounce };
      var sh = r.sheet, box = clear(byId("sheet"));
      box.hidden = false;
      if (sh.draft) box.appendChild(el("div", "stamp", "DRAFT"));
      box.appendChild(el("h3", null, sh.title));
      if (sh.draft) {
        var d = el("div", "draft", "Figures not confirmed or changed since the bounce: " + sh.draftWhy.join("; ") + ".");
        box.appendChild(d);
      }
      var dl = el("dl");
      sh.rows.forEach(function (rw) { dl.appendChild(el("dt", null, rw[0])); dl.appendChild(el("dd", null, rw[1])); });
      box.appendChild(dl);
      box.appendChild(steps(sh.steps));
      if (sh.warnings.length) { var wl = el("ul", "warns"); sh.warnings.forEach(function (w) { wl.appendChild(el("li", null, w)); }); box.appendChild(wl); }
      var ul = el("ul", "basis");
      sh.notes.forEach(function (n) { ul.appendChild(el("li", null, n)); });
      box.appendChild(ul);
      box.appendChild(el("p", "hint", "Prepared " + state.today + ", dates as of " + state.asOf + "."));
      var btns = el("div", "btnrow"), pr = el("button", "btn primary", "Print this sheet"), ho = el("button", "btn ghost", "Record that it was handed over today");
      pr.type = "button"; ho.type = "button";
      pr.addEventListener("click", function () {
        document.body.classList.add("print-sheet");
        window.print();
        document.body.classList.remove("print-sheet");
      });
      ho.addEventListener("click", function () {
        api("POST", "api/events", { kind: "handoff", cheque: id, target: bounce }).then(function (e) {
          return load().then(function () { flash("Hand-off recorded as " + e.id + ".", "ok"); });
        }).catch(fail);
      });
      btns.appendChild(pr); btns.appendChild(ho);
      box.appendChild(btns);
      if (focus) box.focus();
    }).catch(fail);
  }

  /* ---------- settings ---------- */
  function drawSettings() {
    var s = state.settings, p = state.params, conf = p.confirmed || {};
    byId("s-business").value = s.business; byId("s-jur").value = s.defaultJurisdiction;
    byId("s-warn").value = s.warnDays; byId("s-stale").value = s.balanceStaleDays; byId("s-lead").value = s.fundsLeadDays;
    var box = clear(byId("figures"));
    state.figures.forEach(function (f) {
      var card = el("div", "fig"), top = el("div", "top"), lab = el("label", "lab", (f.jurisdiction === "IN" ? "India · " : "Philippines · ") + f.label + " … " + f.unit);
      lab.htmlFor = "fig-" + f.key;
      var inp = el("input"); inp.type = "number"; inp.min = "1"; inp.max = "400"; inp.step = "1"; inp.id = "fig-" + f.key; inp.value = p[f.key];
      top.appendChild(lab); top.appendChild(inp); card.appendChild(top);
      card.appendChild(el("div", "src", f.rule + ". Default " + f.default + ". Source: " + f.source + ". " + f.sourceNote));
      var ok = el("label", "ok"), cb = el("input"); cb.type = "checkbox"; cb.id = "ok-" + f.key; cb.checked = !!conf[f.key];
      ok.htmlFor = cb.id;
      ok.appendChild(cb);
      ok.appendChild(document.createTextNode(" I have checked this figure against the current rules"));
      if (!conf[f.key]) ok.appendChild(el("span", "unv", " · not yet checked"));
      card.appendChild(ok);
      inp.addEventListener("input", function () { cb.checked = false; });
      box.appendChild(card);
    });
    byId("s-holidays").value = (p.phHolidays || []).join("\n");
    byId("s-holidays-ok").checked = !!conf.phHolidays;
  }
  byId("s-holidays").addEventListener("input", function () { byId("s-holidays-ok").checked = false; });

  byId("settings-save").addEventListener("click", function () {
    var p = { confirmed: {}, phHolidays: [] }, bad = null;
    state.figures.forEach(function (f) {
      var n = Number(byId("fig-" + f.key).value);
      if (!Number.isInteger(n)) bad = f.label + ": enter a whole number";
      p[f.key] = n;
      if (byId("ok-" + f.key).checked) p.confirmed[f.key] = true;
    });
    byId("s-holidays").value.split(/\s+/).forEach(function (d) { if (d) p.phHolidays.push(d); });
    if (byId("s-holidays-ok").checked) p.confirmed.phHolidays = true;
    if (bad) { flash(bad, "bad"); return; }
    var s = { business: byId("s-business").value, defaultJurisdiction: byId("s-jur").value,
      warnDays: Number(byId("s-warn").value), balanceStaleDays: Number(byId("s-stale").value), fundsLeadDays: Number(byId("s-lead").value) };
    api("PUT", "api/settings", { settings: s, params: p }).then(function () {
      return load().then(function () { flash("Saved. Bounces already recorded keep their own figures until you choose to re-read them.", "ok"); });
    }).catch(fail);
  });

  byId("asof").addEventListener("change", load);

  load().then(setDefaults);
})();
