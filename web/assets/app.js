/* Export FX Margin & Realisation Planner: the local interface.
 *
 * Every sum and every rule is worked out by the Go package behind /api. This
 * file sends what was typed, as typed, and draws the answer. It never parses
 * or formats an amount itself, so there is no second copy of the rounding to
 * drift. Everything goes into the page with textContent, never innerHTML. */
(function () {
  "use strict";

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }
  function val(id) { return byId(id).value; }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
    if (message) box.scrollIntoView({ block: "nearest" });
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().catch(function () { return {}; }).then(function (payload) {
        if (!response.ok) throw new Error(payload.error || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  var state = null;
  // true only when the user picked another day: a page left open overnight must not keep judging as of yesterday
  var asOfPicked = false;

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
  tabs.forEach(function (b) { b.addEventListener("click", function () { show(b.getAttribute("data-tab")); }); });

  /* ---------- state ---------- */
  function load() {
    var asOf = asOfPicked ? val("asof") : "";
    return api("GET", "api/state" + (asOf ? "?asOf=" + encodeURIComponent(asOf) : "")).then(function (s) {
      state = s;
      if (!asOfPicked) byId("asof").value = s.today;
      byId("market").value = s.settings.market;
      byId("resident").checked = !!s.settings.residentIndividual;
      byId("business").value = s.settings.business || "";
      byId("data-file").textContent = s.dataFile;
      byId("data-file-full").textContent = s.dataFile;
      byId("soon-days").textContent = s.dueSoonDays;
      byId("checked-on").textContent = s.rulesCheckedOn;
      byId("ph-rule").textContent = s.phRule + ". Source: " + s.phSource;
      Array.prototype.forEach.call(document.querySelectorAll(".home-ccy"), function (n) { n.textContent = s.home; });
      drawRules(s);
      drawShipments(s);
      shapeForm();
    }).catch(fail);
  }

  /* ---------- margin planner ---------- */
  var BE_TEXT = {
    above: function (r) { return "at " + r + " and above"; },
    below: function (r) { return "only at " + r + " and below"; },
    always: function () { return "at every rate (the margin is never negative)"; },
    never: function () { return "at no rate: this price never covers its costs"; }
  };

  function cell(row, text, label, cls) {
    var td = el("td", cls, text);
    td.setAttribute("data-label", label);
    row.appendChild(td);
    return td;
  }

  function drawPlan(p) {
    var host = byId("plan-body");
    clear(host);
    host.appendChild(el("p", "plan-inputs", p.inputs));
    var head = el("div", "result-primary");
    head.appendChild(el("p", "k", "Breakeven spot rate, " + p.home + " per " + p.invoice + ", with no cover"));
    head.appendChild(el("p", "v", p.unhedged.rate || "none"));
    head.appendChild(el("p", "sub", "Profitable " + BE_TEXT[p.unhedged.kind](p.unhedged.rate) + "."));
    if (p.hasCover) {
      head.appendChild(el("p", "k gap-top", "With the forward cover at " + p.forward));
      head.appendChild(el("p", "v", p.hedged.rate || "none"));
      head.appendChild(el("p", "sub", "Profitable " + BE_TEXT[p.hedged.kind](p.hedged.rate) + "."));
    }
    host.appendChild(head);
    if (p.truncated) host.appendChild(el("p", "cycle-warn", "The range has more than " + p.rows.length + " steps; only the first " + p.rows.length + " are shown. Use a larger step."));

    var wrap = el("div", "tablewrap");
    wrap.setAttribute("tabindex", "0");
    var table = el("table", "breakdown stack plan");
    var thead = el("thead"), hr = el("tr");
    var cols = ["Spot rate (" + p.home + " per " + p.invoice + ")", "Revenue (" + p.home + ")", "Cost (" + p.home + ")", "Margin, no cover (" + p.home + ")", "Margin %"];
    if (p.hasCover) cols.push("Margin with cover (" + p.home + ")", "Cover vs spot (" + p.home + ")");
    cols.forEach(function (c, i) { hr.appendChild(el("th", i ? "num" : "", c)); });
    thead.appendChild(hr);
    table.appendChild(thead);
    var tb = el("tbody");
    p.rows.forEach(function (r) {
      var tr = el("tr", r.margin < 0 ? "loss" : "");
      cell(tr, r.rate, cols[0], "mono");
      cell(tr, r.text.Revenue, cols[1], "num");
      cell(tr, r.text.Cost, cols[2], "num");
      cell(tr, r.text.Margin + (r.margin < 0 ? " loss" : ""), cols[3], "num" + (r.margin < 0 ? " neg" : ""));
      cell(tr, r.marginPct === "" ? "—" : r.marginPct + "%", cols[4], "num");
      if (p.hasCover) {
        cell(tr, r.text.HedgedMargin + (r.hedgedMargin < 0 ? " loss" : ""), cols[5], "num" + (r.hedgedMargin < 0 ? " neg" : ""));
        cell(tr, (r.coverResult > 0 ? "+" : "") + r.text.CoverResult, cols[6], "num");
      }
      tb.appendChild(tr);
    });
    table.appendChild(tb);
    wrap.appendChild(table);
    host.appendChild(wrap);
    if (p.hasCover) host.appendChild(el("p", "hint", "\"Cover vs spot\" compares the cover with selling the same amount at that spot rate on the day: + means the cover earned more, − means you would have done better uncovered. It is not cash the bank pays or takes."));
  }

  byId("plan-form").addEventListener("submit", function (e) {
    e.preventDefault();
    api("POST", "api/plan", {
      invoice: val("pl-ccy"), price: val("pl-price"), homeCost: val("pl-home"), foreignCost: val("pl-foreign"),
      cover: val("pl-cover"), forward: val("pl-fwd"), from: val("pl-from"), to: val("pl-to"), step: val("pl-step")
    }).then(function (p) { flash(""); drawPlan(p); }).catch(function (err) { clear(byId("plan-body")); fail(err); });
  });
  byId("plan-print").addEventListener("click", function () { window.print(); });

  /* ---------- shipments ---------- */
  var STATUS = {
    caution: ["red", "Over a year late"], overdue: ["red", "Overdue"], "due-soon": ["amber", "Due soon"],
    "no-deadline": ["amber", "No due date"], "not-started": ["amber", "Not started"], open: ["green", "On time so far"],
    "realised-late": ["grey", "Realised late"], realised: ["grey", "Realised"]
  };

  function drawShipments(s) {
    var counts = byId("counts"), list = byId("ship-list");
    clear(counts); clear(list);
    byId("ship-empty").hidden = s.rows.length > 0;
    if (!s.rows.length) return;
    Object.keys(STATUS).forEach(function (k) {
      if (!s.counts[k]) return;
      var c = el("div", "c " + STATUS[k][0]);
      c.appendChild(el("div", "n", s.counts[k]));
      c.appendChild(el("div", "l", STATUS[k][1]));
      counts.appendChild(c);
    });
    var cur = Object.keys(s.outstanding);
    if (cur.length) {
      list.appendChild(el("p", "hint", "Outstanding as of " + s.asOf + ": " + cur.map(function (k) { return s.outstanding[k]; }).join(" · ")));
    }
    s.rows.forEach(function (a) {
      var st = STATUS[a.status] || ["grey", a.status];
      var card = el("article", "ship " + st[0]);
      var head = el("div", "head");
      head.appendChild(el("span", "chip " + st[0], st[1]));
      head.appendChild(el("span", "name", a.ref));
      if (a.buyer) head.appendChild(el("span", "order", a.buyer));
      card.appendChild(head);
      card.appendChild(el("p", "headline", a.headline));
      var dl = el("dl");
      function item(k, v, cls) { if (!v) return; var d = el("div"); d.appendChild(el("dt", "", k)); d.appendChild(el("dd", cls || "", v)); dl.appendChild(d); }
      item("Value", a.text.Value);
      item("Received", a.text.Received);
      item("Outstanding", a.text.Outstanding, a.outstanding > 0 && (a.status === "overdue" || a.status === "caution") ? "late" : "");
      item(a.kind === "services" ? "Invoice date" : "Shipment date", a.exportDate);
      item("Sold from warehouse", a.saleDate);
      item("Due date", a.due ? a.due + (a.extended ? " (extended)" : "") : "none", a.due ? "" : "soon");
      if (a.extended) item("Due before extension", a.baseDue);
      item("EDF due, if one is needed", a.edfDue);
      item("Paperwork", a.paperwork ? "marked done" : "not marked", a.paperwork ? "" : "soon");
      card.appendChild(dl);
      if (a.rule) {
        var basis = el("p", "basis-line");
        basis.appendChild(el("span", "basis " + (a.primary ? "statute" : "convention"), a.primary ? "regulator's text" : "secondary source or check current rules"));
        basis.appendChild(document.createTextNode(" " + a.rule + " "));
        basis.appendChild(el("span", "src", a.source));
        card.appendChild(basis);
      }
      if (a.notes) card.appendChild(el("p", "own-note", "Your note: " + a.notes));
      if (a.advice.length) {
        var ul = el("ul", "notes");
        a.advice.forEach(function (n) { ul.appendChild(el("li", "", n)); });
        card.appendChild(ul);
      }
      var row = el("div", "btnrow");
      var edit = el("button", "btn ghost", "Edit or record money received");
      edit.type = "button";
      edit.setAttribute("aria-label", "Edit shipment " + a.ref);
      edit.addEventListener("click", function () { openShipment(a); });
      row.appendChild(edit);
      card.appendChild(row);
      list.appendChild(card);
    });
  }

  byId("ship-print").addEventListener("click", function () { window.print(); });

  /* ---------- the shipment form ---------- */
  var editing = null;

  function shapeForm() {
    if (!state) return;
    var ph = (editing ? editing.market : state.settings.market) === "PH";
    var kind = byId("s-kind");
    Array.prototype.forEach.call(kind.options, function (o) {
      var hide = ph && (o.value === "warehouse" || o.value === "project");
      o.hidden = hide; o.disabled = hide;
    });
    if (kind.selectedOptions[0] && kind.selectedOptions[0].disabled) kind.value = "goods";
    var k = kind.value;
    byId("s-inr-wrap").hidden = ph;
    if (ph) byId("s-inr").checked = false;
    byId("s-date-label").textContent = k === "services" ? "Invoice date" : "Shipment date";
    byId("s-sale-field").hidden = k !== "warehouse";
    if (k !== "warehouse") byId("s-sale").value = "";
    var own = byId("s-own-label");
    clear(own);
    own.appendChild(document.createTextNode(ph ? "Collection date " : k === "project" ? "Contract due date " : "Due date "));
    own.appendChild(el("span", "hint", ph ? "from your contract or bank; BSP sets no period in the source checked" :
      k === "project" ? "the payment terms of the contract" : "only where the rules give none: exports before 2025, or warehouse goods sent before October 2026"));
    byId("s-paper-label").textContent = ph ? "Export Declaration done (you mark this yourself)" :
      k === "services" ? "EDF filed, or receipt information given to the bank (you mark this yourself)" : "Export declaration filed with the shipping bill (you mark this yourself)";
  }
  byId("s-kind").addEventListener("change", function () {
    // a due date typed for one kind does not carry over to another
    byId("s-own").value = "";
    shapeForm();
  });

  function resetForm() {
    editing = null;
    byId("ship-form").reset();
    byId("s-id").value = "";
    byId("add-title").textContent = "Add a shipment";
    byId("receipts-box").hidden = true;
    shapeForm();
  }
  byId("s-clear").addEventListener("click", resetForm);

  function openShipment(a) {
    editing = a;
    byId("s-id").value = a.id;
    byId("s-ref").value = a.ref;
    byId("s-buyer").value = a.buyer || "";
    byId("s-kind").value = a.kind;
    byId("s-ccy").value = a.currency;
    byId("s-value").value = a.text.Value.replace(/^\S+ /, "");
    byId("s-date").value = a.exportDate;
    byId("s-sale").value = a.saleDate || "";
    byId("s-inr").checked = !!a.settledINR;
    byId("s-own").value = a.ownDue || "";
    byId("s-ext").value = a.extendedTo || "";
    byId("s-paper").checked = !!a.paperwork;
    byId("s-notes").value = a.notes || "";
    byId("add-title").textContent = "Edit shipment " + a.ref;
    shapeForm();
    drawReceipts(a);
    byId("receipts-box").hidden = false;
    show("add");
  }

  function drawReceipts(a) {
    var ul = byId("receipt-list");
    clear(ul);
    byId("r-on").value = "";
    byId("r-amt").value = "";
    byId("r-note").value = "";
    if (!a.receipts.length) { ul.appendChild(el("li", "empty", "Nothing recorded as received yet.")); return; }
    a.receipts.forEach(function (r, i) {
      var li = el("li");
      li.appendChild(el("span", "mono", r.on));
      li.appendChild(el("span", "amt", a.text.Receipts[i]));
      if (r.note) li.appendChild(el("span", "why2", r.note));
      var del = el("button", "", "Remove");
      del.type = "button";
      del.setAttribute("aria-label", "Remove the receipt of " + r.on);
      del.addEventListener("click", function () {
        if (!window.confirm("Remove the receipt of " + a.text.Receipts[i] + " on " + r.on + "?")) return;
        api("DELETE", "api/receipt?id=" + encodeURIComponent(a.id) + "&index=" + i).then(refreshEditing).catch(fail);
      });
      li.appendChild(del);
      ul.appendChild(li);
    });
  }

  function refreshEditing(saved) {
    return load().then(function () {
      var id = saved && saved.id ? saved.id : editing && editing.id;
      var found = state.rows.filter(function (r) { return r.id === id; })[0];
      if (found) { editing = found; drawReceipts(found); byId("receipts-box").hidden = false; }
    });
  }

  byId("ship-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var wasNew = !val("s-id");
    api("PUT", "api/shipment", {
      id: val("s-id"), ref: val("s-ref"), buyer: val("s-buyer"), kind: val("s-kind"), currency: val("s-ccy"),
      value: val("s-value"), settledINR: byId("s-inr").checked, exportDate: val("s-date"), saleDate: val("s-sale"),
      ownDue: val("s-own"), extendedTo: val("s-ext"), paperwork: byId("s-paper").checked, notes: val("s-notes")
    }).then(function (saved) {
      return refreshEditing(saved).then(function () {
        var found = state.rows.filter(function (r) { return r.id === saved.id; })[0];
        if (found) openShipment(found);
        flash((wasNew ? "Saved. " : "Updated. ") + (found ? found.headline : ""), "ok");
      });
    }).catch(fail);
  });

  byId("r-add").addEventListener("click", function () {
    if (!editing) return;
    api("POST", "api/receipt", { id: editing.id, on: val("r-on"), amount: val("r-amt"), note: val("r-note") })
      .then(function (saved) { return refreshEditing(saved).then(function () { flash("Receipt recorded. " + editing.headline, "ok"); }); })
      .catch(fail);
  });

  byId("s-delete").addEventListener("click", function () {
    if (!editing || !window.confirm("Delete shipment " + editing.ref + " and its receipts?")) return;
    api("DELETE", "api/shipment?id=" + encodeURIComponent(editing.id)).then(function () {
      resetForm(); return load();
    }).then(function () { show("shipments"); flash("Deleted.", "ok"); }).catch(fail);
  });

  /* ---------- rules and settings ---------- */
  function drawRules(s) {
    var tb = byId("rules-table").querySelector("tbody");
    clear(tb);
    var cols = ["Export dated", "Months", "If in INR", "Rule", "Source"];
    s.periods.forEach(function (p) {
      var tr = el("tr");
      cell(tr, p.from + " to " + (p.to || "now"), cols[0], "mono");
      cell(tr, p.months, cols[1], "num");
      cell(tr, p.inrMonths || "no separate figure", cols[2], "num");
      cell(tr, p.rule + (p.primary ? "" : " · secondary source"), cols[3]);
      cell(tr, p.source, cols[4], "src");
      tb.appendChild(tr);
    });
  }

  function saveSettings(message) {
    return api("PUT", "api/settings", { business: val("business"), market: val("market"), residentIndividual: byId("resident").checked })
      .then(function () { return load(); }).then(function () { flash(message, "ok"); }).catch(fail);
  }
  byId("settings-save").addEventListener("click", function () { saveSettings("Saved."); });
  byId("resident").addEventListener("change", function () { saveSettings("Saved. The services EDF notes now reflect it."); });
  byId("market").addEventListener("change", function () {
    clear(byId("plan-body")); // a table worked in the old home currency no longer applies
    saveSettings("New shipments and the margin planner now use " + (val("market") === "PH" ? "PHP" : "INR") + ". Shipments already entered keep the market they were recorded under.");
  });
  byId("asof").addEventListener("change", function () {
    asOfPicked = val("asof") !== "" && (!state || val("asof") !== state.today);
    load();
  });
  document.addEventListener("visibilitychange", function () { if (!document.hidden) load(); });

  load();
})();
