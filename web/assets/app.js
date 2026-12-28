/* BIR 2307 Withholding Tracker — the local interface.
 *
 * Every rule lives in the Go package behind /api: the quarters, the deadlines,
 * the reconciliation and the chase letter all come back worked out. This file
 * reads those answers and draws them, so there is no second copy of the rules
 * here to drift out of step with the one that is tested. The only arithmetic it
 * does is splitting a whole number of centavos into pesos and centavos for
 * display; no peso figure is ever held in a float.
 *
 * Everything is built with createElement and textContent rather than innerHTML:
 * a customer name or a note is whatever the owner typed, and it goes into the
 * page as text and never as markup. */
(function () {
  "use strict";

  /* ---------- small helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) {
    while (node.firstChild) node.removeChild(node.firstChild);
  }

  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message;
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (key) {
      var value = params[key];
      if (value === undefined || value === null || value === "") return;
      parts.push(encodeURIComponent(key) + "=" + encodeURIComponent(value));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(method, path, body, raw) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = raw ? "text/csv" : "application/json";
      options.body = raw ? body : JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      var type = response.headers.get("Content-Type") || "";
      if (type.indexOf("application/json") < 0) {
        if (!response.ok) throw new Error("the tool returned " + response.status);
        return response.text();
      }
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  // pesos renders a whole number of centavos as pesos and centavos with
  // thousands separators, in integer arithmetic only.
  function pesos(centavos) {
    var n = Number(centavos) || 0;
    var sign = n < 0 ? "-" : "";
    n = Math.abs(n);
    var whole = String(Math.floor(n / 100));
    var cents = String(n % 100);
    if (cents.length < 2) cents = "0" + cents;
    var grouped = "";
    for (var i = 0; i < whole.length; i++) {
      if (i > 0 && (whole.length - i) % 3 === 0) grouped += ",";
      grouped += whole.charAt(i);
    }
    return sign + "₱" + grouped + "." + cents;
  }

  // percent renders basis points as a percentage: 200 -> "2%".
  function percent(bps) {
    var n = Number(bps) || 0;
    var out = Math.floor(n / 100) + "." + (n % 100 < 10 ? "0" : "") + (n % 100);
    out = out.replace(/0+$/, "").replace(/\.$/, "");
    return out + "%";
  }

  function fillSelect(select, options, keep) {
    var was = keep ? select.value : null;
    clear(select);
    options.forEach(function (pair) {
      var option = el("option", null, pair[1]);
      option.value = pair[0];
      select.appendChild(option);
    });
    if (was !== null) select.value = was;
    if (select.selectedIndex < 0 && select.options.length) select.selectedIndex = 0;
  }

  function num(id) {
    var raw = byId(id).value;
    return raw === "" ? 0 : Number(raw);
  }

  function named(form, name) { return form.elements.namedItem(name); }

  function field(form, name) {
    var node = named(form, name);
    return node ? node.value : "";
  }

  function emptyRow(host, message) {
    clear(host);
    host.appendChild(el("p", "empty", message));
  }

  /* ---------- what the page keeps ---------- */

  var state = null;         // the last /api/state payload
  var lastRecon = null;     // the last /api/reconcile payload

  function asOf() { return byId("asof").value || undefined; }
  function year() { return byId("year").value || undefined; }
  function viewParams() { return { asOf: asOf(), year: year() }; }

  function customerName(id) {
    if (!state) return "";
    for (var i = 0; i < state.customers.length; i++) {
      if (state.customers[i].id === id) return state.customers[i].name;
    }
    return "";
  }

  /* ---------- urgency and match, as words ---------- */

  var URGENCY = {
    "": ["green", "In hand"],
    open: ["", "Quarter still open"],
    due: ["amber", "Due from customer"],
    overdue: ["amber", "Overdue from customer"],
    urgent: ["red", "Return is close"],
    late: ["red", "Return has passed"],
    lapsed: ["red", "Taxable year closed"]
  };

  var MATCH = {
    matched: "Certificate covers it",
    missing: "No certificate",
    short: "Partly certified",
    over: "Certificate shows more",
    unexpected: "Certificate with no sale"
  };

  function chip(urgency) {
    var pair = URGENCY[urgency || ""] || ["", urgency];
    return el("span", "chip " + pair[0], pair[1]);
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));

  function show(name) {
    tabs.forEach(function (button) {
      var on = button.getAttribute("data-tab") === name;
      button.setAttribute("aria-pressed", on ? "true" : "false");
      var panel = byId("panel-" + button.getAttribute("data-tab"));
      if (panel) panel.hidden = !on;
    });
    flash("");
    if (name === "chase") loadChase().catch(fail);
  }

  tabs.forEach(function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab")); });
  });

  /* ---------- what is missing ---------- */

  function drawVerdict(rec) {
    var host = byId("verdict");
    clear(host);
    var totals = rec.totals;
    var nothing = totals.expectedTax === 0 && totals.receivedTax === 0;
    var tone = nothing ? "unknown" : (totals.chase > 0 ? "no" : "yes");
    var box = el("div", "verdict " + tone);

    box.appendChild(el("p", "k", "As of " + rec.asOf + (rec.year ? " · taxable year " + rec.year : " · all taxable years")));
    if (nothing) {
      box.appendChild(el("p", "v", "Nothing logged yet"));
      box.appendChild(el("p", "sub", "Add the customers that withhold from you and the invoices they withheld on, "
        + "then log each Form 2307 as it arrives. Or load the sample data from “Deadlines & data” to see how it reads."));
      host.appendChild(box);
      return;
    }
    if (totals.chase > 0) {
      box.appendChild(el("p", "v", pesos(totals.chase) + " of tax credit has no certificate"));
      box.appendChild(el("p", "sub", "This is tax already withheld from you in quarters that have closed. "
        + "Without the Form 2307 it cannot go into your return."));
    } else if (totals.shortfall > 0) {
      box.appendChild(el("p", "v", "Nothing to chase yet"));
      box.appendChild(el("p", "sub", pesos(totals.shortfall) + " is uncertified, but all of it is in a quarter still running: "
        + "the customers' time to furnish has not started."));
    } else {
      box.appendChild(el("p", "v", "Every peso withheld is certified"));
      box.appendChild(el("p", "sub", "The certificates logged cover all the tax your sales say was withheld."));
    }

    var list = el("dl");
    [
      ["Tax withheld", pesos(totals.expectedTax)],
      ["Certificates in hand", pesos(totals.receivedTax)],
      ["Uncertified", pesos(totals.shortfall)],
      ["Unexplained excess", pesos(totals.excess)]
    ].forEach(function (pair) {
      var cell = el("div");
      cell.appendChild(el("dt", null, pair[0]));
      cell.appendChild(el("dd", null, pair[1]));
      list.appendChild(cell);
    });
    box.appendChild(list);
    host.appendChild(box);
  }

  function drawAlerts(rec) {
    var host = byId("alerts");
    clear(host);
    rec.alerts.forEach(function (alert) {
      var item = el("li", alert.level);
      item.appendChild(el("span", "lvl", (URGENCY[alert.level] || ["", alert.level])[1]));
      item.appendChild(document.createTextNode(alert.message));
      host.appendChild(item);
    });
  }

  function table(headers) {
    var node = el("table", "board");
    var head = el("thead");
    var tr = el("tr");
    headers.forEach(function (header) {
      var th = el("th", header[1] ? "num" : null, header[0]);
      tr.appendChild(th);
    });
    head.appendChild(tr);
    node.appendChild(head);
    node.appendChild(el("tbody"));
    return node;
  }

  function cell(tr, className, text) {
    tr.appendChild(el("td", className, text));
    return tr.lastChild;
  }

  function drawPeriods(rec) {
    var host = byId("periods");
    if (!rec.periods.length) { emptyRow(host, "No quarter has anything in it yet."); return; }
    clear(host);
    var node = table([["Status"], ["Quarter"], ["2307s due by"], ["Return"], ["Return due"],
      ["Tax withheld", 1], ["Certified", 1], ["Uncertified", 1], ["Certified this year", 1]]);
    var body = node.querySelector("tbody");
    rec.periods.forEach(function (p) {
      var tr = el("tr", p.shortfall > 0 && p.urgency !== "open" ? "hot" : null);
      cell(tr, null).appendChild(chip(p.urgency));
      var quarter = cell(tr, null, p.periodLabel);
      quarter.appendChild(el("span", "sub2", "ends " + p.end));
      cell(tr, "mono", p.furnishDue);
      cell(tr, "say", p.return);
      var due = cell(tr, "mono", p.filingDue);
      due.appendChild(el("span", "sub2", p.daysToFiling >= 0 ? "in " + p.daysToFiling + " days" : Math.abs(p.daysToFiling) + " days ago"));
      cell(tr, "num", pesos(p.expectedTax));
      cell(tr, "num", pesos(p.receivedTax));
      cell(tr, "num" + (p.shortfall > 0 ? " neg" : ""), pesos(p.shortfall));
      cell(tr, "num", pesos(p.yearToDate));
      body.appendChild(tr);
    });
    host.appendChild(node);
  }

  function drawRows(rec) {
    var host = byId("rows");
    if (!rec.rows.length) { emptyRow(host, "Nothing to reconcile in this view."); return; }
    clear(host);
    var node = table([["Status"], ["Customer"], ["Quarter"], ["Sales", 1], ["Tax withheld", 1],
      ["2307s", 1], ["Certified", 1], ["Difference", 1], ["What it means"]]);
    var body = node.querySelector("tbody");
    rec.rows.forEach(function (row) {
      var tr = el("tr", row.shortfall > 0 && row.urgency !== "open" ? "hot" : null);
      var status = cell(tr, null);
      status.appendChild(chip(row.urgency));
      status.appendChild(el("span", "sub2", MATCH[row.match] || row.match));
      var who = cell(tr, null, row.customer);
      if (row.tin) who.appendChild(el("span", "sub2", "TIN " + row.tin));
      var quarter = cell(tr, null, row.periodLabel);
      quarter.appendChild(el("span", "sub2", "return due " + row.filingDue));
      cell(tr, "num", row.sales);
      cell(tr, "num", pesos(row.expectedTax));
      cell(tr, "num", row.certificates);
      cell(tr, "num", pesos(row.receivedTax));
      var variance = cell(tr, "num" + (row.shortfall > 0 ? " neg" : row.excess > 0 ? " pos" : ""),
        row.variance === 0 ? "—" : pesos(row.variance));
      if (row.timingWith) variance.appendChild(el("span", "sub2", "cf. " + row.timingWith));
      cell(tr, "say", row.advice);
      body.appendChild(tr);
    });
    host.appendChild(node);
  }

  function drawPending(rec) {
    var host = byId("pending");
    var p = rec.pending, law = rec.lawDated;
    var say = [];
    if (p.sales) say.push(p.sales + (p.sales === 1 ? " sale is" : " sales are")
      + " left out of the reconciliation: " + pesos(p.tax)
      + " of withholding on invoices dated before " + law.from + " that a pay-basis customer has not paid yet; under the rule for those dates no certificate is owed until payment. "
      + "Fill in “Paid on” once the payment lands.");
    if (law.sales) say.push(law.sales + (law.sales === 1 ? " invoice" : " invoices") + " dated from " + law.from
      + " (" + pesos(law.tax) + " of withholding) " + (law.sales === 1 ? "is" : "are") + " to " + law.customers.join(", ")
      + ", set to withhold when " + (law.customers.length === 1 ? "it pays" : "they pay")
      + ". From that date the law has the customer withhold when it books your bill or you issue the invoice, whichever comes first, so the tool expects the 2307 in the invoice quarter, paid or not. "
      + "If the customer dates its certificate by payment, ask it for one covering the invoice quarter.");
    host.textContent = say.join(" ");
    host.hidden = !say.length;
  }

  function loadRecon() {
    return api("GET", "api/reconcile" + query(viewParams())).then(function (rec) {
      lastRecon = rec;
      drawYears(rec.years);
      drawVerdict(rec);
      drawAlerts(rec);
      drawPeriods(rec);
      drawRows(rec);
      drawPending(rec);
      byId("export-recon").setAttribute("href", "api/reconciliation.csv" + query(viewParams()));
      byId("export-certs").setAttribute("href", "api/certificates.csv" + query({ year: year() }));
      return rec;
    });
  }

  function drawYears(years) {
    var select = byId("year");
    var options = [["", "All taxable years"]];
    years.forEach(function (y) { options.push([String(y), String(y)]); });
    fillSelect(select, options, true);
  }

  /* ---------- the chase list ---------- */

  function drawChase(list) {
    var host = byId("chase-list");
    if (!list.length) {
      emptyRow(host, "Nobody to chase. Every closed quarter is covered by the certificates logged.");
      return;
    }
    clear(host);
    list.forEach(function (ch) {
      var card = el("div", "chase " + (ch.urgency || ""));
      var head = el("div", "head");
      head.appendChild(el("span", "name", ch.customer));
      head.appendChild(chip(ch.urgency));
      head.appendChild(el("span", "amt", pesos(ch.total)));
      card.appendChild(head);

      var reach = [ch.contact, ch.reach].filter(Boolean).join(" · ");
      card.appendChild(el("p", "reach", reach || "No contact on file — add one on the Customers tab."));

      var lines = el("ul", "lines");
      ch.lines.forEach(function (row) {
        var item = el("li");
        item.appendChild(el("span", "q", row.periodLabel));
        item.appendChild(document.createTextNode(" — " + pesos(row.shortfall) + " uncertified of "
          + pesos(row.expectedTax) + " withheld across " + row.sales + (row.sales === 1 ? " invoice" : " invoices")
          + ". Return due " + row.filingDue + "."));
        lines.appendChild(item);
      });
      card.appendChild(lines);

      var details = el("details");
      details.appendChild(el("summary", null, "The letter to send"));
      details.appendChild(el("pre", "letter", ch.letter));
      var row = el("div", "btnrow");
      var copy = el("button", "btn ghost", "Copy the letter");
      copy.type = "button";
      copy.addEventListener("click", function () {
        if (!navigator.clipboard) { flash("This browser will not copy for me — select the text and copy it.", "bad"); return; }
        navigator.clipboard.writeText(ch.letter).then(function () {
          flash("The letter for " + ch.customer + " is on the clipboard. Read it before you send it.", "ok");
        }).catch(function () {
          flash("This browser would not copy — select the text and copy it.", "bad");
        });
      });
      row.appendChild(copy);
      details.appendChild(row);
      card.appendChild(details);
      host.appendChild(card);
    });
  }

  function loadChase() {
    return api("GET", "api/chase" + query({ asOf: asOf() })).then(drawChase);
  }

  /* ---------- customers ---------- */

  function drawCustomerSelects() {
    var options = state.customers.length
      ? state.customers.map(function (c) { return [String(c.id), c.name]; })
      : [["", "— add a customer first —"]];
    fillSelect(byId("sale-customer"), options, true);
    fillSelect(byId("cert-customer"), options, true);
  }

  function drawRatePresets() {
    var list = byId("rates");
    clear(list);
    var words = [];
    state.ratePresets.forEach(function (preset) {
      var option = document.createElement("option");
      option.value = String(preset.rate / 100);
      option.label = preset.label;
      list.appendChild(option);
      words.push(preset.label);
    });
    byId("rate-guide").textContent = "Rates met most often: " + words.join("; ")
      + ". These are indicative only — section 2.57.2 of Revenue Regulations No. 2-98 as amended "
      + "lists many more, and the rate and ATC printed on the certificate are what govern. Check current rules.";
  }

  function drawCustomers() {
    var host = byId("customers-table");
    if (!state.customers.length) { emptyRow(host, "No customer on file yet."); return; }
    clear(host);
    var node = table([["Customer"], ["TIN"], ["Usual rate", 1], ["Withholds when it"], ["Who to ask"], ["Note"], [""]]);
    var body = node.querySelector("tbody");
    state.customers.forEach(function (c) {
      var tr = el("tr");
      cell(tr, null, c.name);
      cell(tr, "mono", c.tin || "—");
      cell(tr, "num", percent(c.defaultRate));
      var basis = cell(tr, null, c.basis === "payment" ? "pays the invoice" : "books the invoice");
      if (c.basis === "payment") basis.appendChild(el("span", "sub2", "decides invoices dated before " + state.payableRuleFrom + " only"));
      var reach = cell(tr, null, c.contact || "—");
      if (c.reach) reach.appendChild(el("span", "sub2", c.reach));
      cell(tr, "say", c.note || "");
      var acts = cell(tr, "acts");
      acts.appendChild(action("Edit", function () { editCustomer(c); }));
      acts.appendChild(document.createTextNode(" "));
      acts.appendChild(action("Remove", function () { removeThing("customer", c.id, c.name); }, true));
      body.appendChild(tr);
    });
    host.appendChild(node);
  }

  function action(label, handler, danger) {
    var button = el("button", danger ? "danger" : null, label);
    button.type = "button";
    button.addEventListener("click", handler);
    return button;
  }

  function editCustomer(c) {
    var form = byId("customer-form");
    named(form, "id").value = c.id;
    named(form, "name").value = c.name;
    named(form, "tin").value = c.tin;
    named(form, "ratePercent").value = c.defaultRate ? String(c.defaultRate / 100) : "";
    named(form, "basis").value = c.basis || "invoice";
    named(form, "contact").value = c.contact;
    named(form, "reach").value = c.reach;
    named(form, "note").value = c.note;
    show("customers");
    window.scrollTo(0, 0);
    flash("Changing " + c.name + ". Clear the form to add somebody new instead.");
  }

  byId("customer-form").addEventListener("submit", function (event) {
    event.preventDefault();
    var form = event.target;
    api("PUT", "api/customer", {
      id: Number(field(form, "id")) || 0,
      name: field(form, "name"),
      tin: field(form, "tin"),
      ratePercent: field(form, "ratePercent"),
      basis: field(form, "basis"),
      contact: field(form, "contact"),
      reach: field(form, "reach"),
      note: field(form, "note")
    }).then(function (saved) {
      form.reset();
      named(form, "id").value = "0";
      return refresh().then(function () { flash(saved.name + " saved.", "ok"); });
    }).catch(fail);
  });

  byId("customer-form").addEventListener("reset", function () {
    var form = byId("customer-form");
    window.setTimeout(function () { named(form, "id").value = "0"; }, 0);
    flash("");
  });

  /* ---------- sales ---------- */

  function drawSales() {
    var host = byId("sales-table");
    if (!state.sales.length) { emptyRow(host, "No sale logged yet."); return; }
    clear(host);
    var node = table([["Invoice"], ["Customer"], ["Quarter"], ["Income payment", 1], ["Rate", 1],
      ["Tax withheld", 1], ["Note"], [""]]);
    var body = node.querySelector("tbody");
    state.sales.forEach(function (s) {
      var tr = el("tr");
      var invoice = cell(tr, null, s.invoice);
      invoice.appendChild(el("span", "sub2", "billed " + s.invoiceDate + (s.paidOn ? ", paid " + s.paidOn : ", unpaid")));
      cell(tr, null, s.customer);
      var quarter = cell(tr, null, s.pending ? "not yet expected" : s.periodLabel);
      if (s.pending) quarter.appendChild(el("span", "sub2", "this customer withholds on payment"));
      if (s.paidAhead) quarter.appendChild(el("span", "sub2", "paid before the invoice, so dated by the payment: the rule since " + state.payableRuleFrom));
      else if (s.lawDated) quarter.appendChild(el("span", "sub2", "by the invoice, the rule since " + state.payableRuleFrom + ", not this customer's payment setting"));
      cell(tr, "num", pesos(s.base));
      cell(tr, "num", percent(s.rate));
      var tax = cell(tr, "num", pesos(s.expected));
      if (s.withheld !== null && s.withheld !== undefined) tax.appendChild(el("span", "sub2", "as advised"));
      cell(tr, "say", s.note || "");
      var acts = cell(tr, "acts");
      acts.appendChild(action("Edit", function () { editSale(s); }));
      acts.appendChild(document.createTextNode(" "));
      acts.appendChild(action("Remove", function () { removeThing("sale", s.id, "invoice " + s.invoice); }, true));
      body.appendChild(tr);
    });
    host.appendChild(node);
  }

  function editSale(s) {
    var form = byId("sale-form");
    named(form, "id").value = s.id;
    named(form, "customerId").value = String(s.customerId);
    named(form, "invoice").value = s.invoice;
    named(form, "invoiceDate").value = s.invoiceDate;
    named(form, "paidOn").value = s.paidOn || "";
    named(form, "basePesos").value = (s.base / 100).toFixed(2);
    named(form, "ratePercent").value = String(s.rate / 100);
    named(form, "withheldPesos").value = (s.withheld === null || s.withheld === undefined) ? "" : (s.withheld / 100).toFixed(2);
    named(form, "note").value = s.note;
    show("sales");
    window.scrollTo(0, 0);
    flash("Changing invoice " + s.invoice + ". Clear the form to log a new sale instead.");
  }

  byId("sale-form").addEventListener("submit", function (event) {
    event.preventDefault();
    var form = event.target;
    api("PUT", "api/sale", {
      id: Number(field(form, "id")) || 0,
      customerId: Number(field(form, "customerId")) || 0,
      invoice: field(form, "invoice"),
      invoiceDate: field(form, "invoiceDate"),
      paidOn: field(form, "paidOn"),
      basePesos: field(form, "basePesos"),
      ratePercent: field(form, "ratePercent"),
      withheldPesos: field(form, "withheldPesos"),
      note: field(form, "note")
    }).then(function (saved) {
      form.reset();
      named(form, "id").value = "0";
      return refresh().then(function () { flash("Invoice " + saved.invoice + " saved.", "ok"); });
    }).catch(fail);
  });

  byId("sale-form").addEventListener("reset", function () {
    var form = byId("sale-form");
    window.setTimeout(function () { named(form, "id").value = "0"; }, 0);
    flash("");
  });

  byId("sales-import").addEventListener("click", function () {
    var picker = byId("sales-file");
    var file = picker.files && picker.files[0];
    if (!file) { flash("Choose a CSV file first.", "bad"); return; }
    var reader = new FileReader();
    reader.onerror = function () { flash("That file could not be read.", "bad"); };
    reader.onload = function () {
      api("POST", "api/sales.csv", String(reader.result), true).then(function (result) {
        picker.value = "";
        drawImportReport(result);
        return refresh();
      }).catch(function (err) {
        drawImportReport(null);
        fail(err);
      });
    };
    reader.readAsText(file);
  });

  function drawImportReport(result) {
    var host = byId("import-report");
    clear(host);
    if (!result) return;
    var summary = result.added + (result.added === 1 ? " sale added" : " sales added")
      + ", " + result.updated + " updated.";
    if (result.newCustomers.length) {
      summary += " New customers created: " + result.newCustomers.join(", ")
        + ". Set each one's usual rate and whether it withholds on the invoice or on payment.";
    }
    host.appendChild(el("p", null, summary));
    if (result.warnings.length) {
      host.appendChild(el("p", null, "These lines were skipped:"));
      var list = el("ul", "warn-list");
      result.warnings.forEach(function (warning) { list.appendChild(el("li", null, warning)); });
      host.appendChild(list);
    }
  }

  /* ---------- certificates ---------- */

  function drawCertificates() {
    var host = byId("certs-table");
    if (!state.certificates.length) { emptyRow(host, "No certificate logged yet."); return; }
    clear(host);
    var node = table([["Quarter"], ["From customer"], ["Period on the form"], ["ATC"],
      ["Income payment", 1], ["Tax withheld", 1], ["Received"], ["Where it is kept"], [""]]);
    var body = node.querySelector("tbody");
    state.certificates.forEach(function (c) {
      var tr = el("tr");
      cell(tr, null, c.periodLabel);
      cell(tr, null, c.customer);
      cell(tr, "mono", c.from + " → " + c.to);
      cell(tr, "mono", c.atc || "—");
      cell(tr, "num", pesos(c.base));
      cell(tr, "num", pesos(c.tax));
      cell(tr, "mono", c.receivedOn);
      var kept = cell(tr, "say", c.whereKept || "—");
      if (c.note) kept.appendChild(el("span", "sub2", c.note));
      var acts = cell(tr, "acts");
      acts.appendChild(action("Edit", function () { editCertificate(c); }));
      acts.appendChild(document.createTextNode(" "));
      acts.appendChild(action("Remove", function () {
        removeThing("certificate", c.id, "the " + c.periodLabel + " certificate from " + c.customer);
      }, true));
      body.appendChild(tr);
    });
    host.appendChild(node);
  }

  function editCertificate(c) {
    var form = byId("cert-form");
    named(form, "id").value = c.id;
    named(form, "customerId").value = String(c.customerId);
    named(form, "from").value = c.from;
    named(form, "to").value = c.to;
    named(form, "basePesos").value = (c.base / 100).toFixed(2);
    named(form, "taxPesos").value = (c.tax / 100).toFixed(2);
    named(form, "atc").value = c.atc;
    named(form, "receivedOn").value = c.receivedOn;
    named(form, "whereKept").value = c.whereKept;
    named(form, "note").value = c.note;
    show("certs");
    window.scrollTo(0, 0);
    flash("Changing the certificate from " + c.customer + " for " + c.periodLabel + ".");
  }

  byId("cert-form").addEventListener("submit", function (event) {
    event.preventDefault();
    var form = event.target;
    api("PUT", "api/certificate", {
      id: Number(field(form, "id")) || 0,
      customerId: Number(field(form, "customerId")) || 0,
      from: field(form, "from"),
      to: field(form, "to"),
      basePesos: field(form, "basePesos"),
      taxPesos: field(form, "taxPesos"),
      atc: field(form, "atc"),
      receivedOn: field(form, "receivedOn"),
      whereKept: field(form, "whereKept"),
      note: field(form, "note")
    }).then(function () {
      form.reset();
      named(form, "id").value = "0";
      return refresh().then(function () { flash("Certificate saved.", "ok"); });
    }).catch(fail);
  });

  byId("cert-form").addEventListener("reset", function () {
    var form = byId("cert-form");
    window.setTimeout(function () { named(form, "id").value = "0"; }, 0);
    flash("");
  });

  /* ---------- removal ---------- */

  function removeThing(kind, id, what) {
    if (!window.confirm("Remove " + what + "? This cannot be undone.")) return;
    api("DELETE", "api/" + kind + query({ id: id }))
      .then(function () { return refresh(); })
      .then(function () { flash(what + " removed.", "ok"); })
      .catch(fail);
  }

  /* ---------- settings ---------- */

  var MONTHS = ["January", "February", "March", "April", "May", "June",
    "July", "August", "September", "October", "November", "December"];

  function drawMonthSelect() {
    fillSelect(byId("set-start"), MONTHS.map(function (name, i) { return [String(i + 1), name]; }), true);
  }

  function setMonthDay(form, name, value) {
    named(form, name + ".month").value = value.month;
    named(form, name + ".day").value = value.day;
  }

  function monthDay(form, name) {
    return { month: Number(field(form, name + ".month")) || 0, day: Number(field(form, name + ".day")) || 0 };
  }

  function drawSettings(settings) {
    var form = byId("settings-form");
    named(form, "businessName").value = settings.businessName;
    named(form, "tin").value = settings.tin;
    named(form, "signOff").value = settings.signOff;
    named(form, "taxpayer").value = settings.taxpayer;
    named(form, "fiscalStartMonth").value = String(settings.fiscalStartMonth || 1);
    named(form, "alertDays").value = settings.alertDays;
    named(form, "furnishDays").value = settings.furnishDays;
    named(form, "tolerancePesos").value = (settings.tolerance / 100).toFixed(2);
    setMonthDay(form, "individualQ1", settings.individualQ1);
    setMonthDay(form, "individualQ2", settings.individualQ2);
    setMonthDay(form, "individualQ3", settings.individualQ3);
    setMonthDay(form, "individualAnnual", settings.individualAnnual);
    named(form, "corporateQuarterDays").value = settings.corporateQuarterDays;
    named(form, "corporateAnnualMonths").value = settings.corporateAnnualMonths;
    named(form, "corporateAnnualDay").value = settings.corporateAnnualDay;
    showTaxpayerFields();
  }

  function showTaxpayerFields() {
    var individual = byId("set-taxpayer").value === "individual";
    byId("individual-fields").hidden = !individual;
    byId("corporate-fields").hidden = individual;
    // Individuals are on the calendar year by law, so the fiscal start is not
    // theirs to set.
    byId("set-start").disabled = individual;
    if (individual) byId("set-start").value = "1";
  }

  byId("set-taxpayer").addEventListener("change", showTaxpayerFields);

  byId("settings-form").addEventListener("submit", function (event) {
    event.preventDefault();
    var form = event.target;
    api("PUT", "api/settings", {
      businessName: field(form, "businessName"),
      tin: field(form, "tin"),
      signOff: field(form, "signOff"),
      taxpayer: field(form, "taxpayer"),
      fiscalStartMonth: num("set-start"),
      furnishDays: num("set-furnish"),
      alertDays: num("set-alert"),
      tolerancePesos: field(form, "tolerancePesos"),
      individualQ1: monthDay(form, "individualQ1"),
      individualQ2: monthDay(form, "individualQ2"),
      individualQ3: monthDay(form, "individualQ3"),
      individualAnnual: monthDay(form, "individualAnnual"),
      corporateQuarterDays: num("set-cq"),
      corporateAnnualMonths: num("set-cm"),
      corporateAnnualDay: num("set-cd")
    }).then(function () {
      return refresh().then(function () { flash("Settings saved. Every date in the tool follows them.", "ok"); });
    }).catch(fail);
  });

  byId("settings-defaults").addEventListener("click", function () {
    if (!state) return;
    var keep = state.settings;
    var fresh = JSON.parse(JSON.stringify(state.defaults));
    fresh.businessName = keep.businessName;
    fresh.tin = keep.tin;
    fresh.signOff = keep.signOff;
    fresh.taxpayer = keep.taxpayer;
    fresh.fiscalStartMonth = keep.fiscalStartMonth;
    drawSettings(fresh);
    flash("The default figures are back in the form. Save to keep them.");
  });

  byId("load-sample").addEventListener("click", function () {
    api("POST", "api/sample" + query({ asOf: asOf() }))
      .then(function () { return refresh(); })
      .then(function () {
        flash("Invented sample data loaded. Every name is marked “Sample”; no company is real.", "ok");
        show("missing");
      })
      .catch(fail);
  });

  /* ---------- loading and refreshing ---------- */

  function drawState(fresh) {
    state = fresh;
    byId("data-file").textContent = fresh.dataFile;
    document.querySelectorAll(".rule-from").forEach(function (n) { n.textContent = fresh.payableRuleFrom; });
    byId("customer-basis").options[1].textContent = "pays the invoice (decides invoices dated before " + fresh.payableRuleFrom + " only)";
    byId("sales-columns").textContent = fresh.salesColumns.join(", ");
    byId("sample-row").hidden = !!(fresh.customers.length || fresh.sales.length || fresh.certificates.length);
    drawCustomerSelects();
    drawRatePresets();
    drawSettings(fresh.settings);
    drawCustomers();
    drawSales();
    drawCertificates();
  }

  function refresh() {
    return api("GET", "api/state").then(function (fresh) {
      drawState(fresh);
      return loadRecon();
    }).then(function () {
      if (!byId("panel-chase").hidden) return loadChase();
      return null;
    });
  }

  function reView() {
    loadRecon().then(function () {
      if (!byId("panel-chase").hidden) return loadChase();
      return null;
    }).catch(fail);
  }

  byId("asof").addEventListener("change", reView);
  byId("year").addEventListener("change", reView);

  api("GET", "api/state")
    .then(function (fresh) {
      byId("asof").value = fresh.today;
      drawMonthSelect();
      drawState(fresh);
      return loadRecon();
    })
    .catch(function (err) {
      flash("The tool could not be reached: " + (err.message || err), "bad");
    });
})();
