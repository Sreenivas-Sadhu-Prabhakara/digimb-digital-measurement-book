/* DigiMB — the local interface.
 *
 * Every rule and every figure comes from the Go package behind /api. This file
 * reads the answers and draws them; it works nothing out for itself. In
 * particular it does NO arithmetic on a quantity: nos × L × B × D is done in
 * exact integers on the server, and a copy of it here in binary floating point
 * would be a second, wrong answer.
 *
 * Everything is built with createElement and textContent rather than innerHTML:
 * a location or a remark is whatever the measurer typed, and it goes into the
 * page as text and never as markup. */
(function () {
  "use strict";

  /* ---------- helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      }, function () {
        throw new Error("the tool returned " + response.status + " and nothing readable");
      });
    });
  }

  function cell(row, text, className) {
    var td = el("td", className, text);
    row.appendChild(td);
    return td;
  }

  /* ---------- state ---------- */

  var state = null;          // the last /api/state
  var unitsByCode = {};      // unit code -> UnitInfo

  function refresh() {
    return api("GET", "/api/state").then(function (payload) {
      state = payload;
      unitsByCode = {};
      (payload.units || []).forEach(function (unit) { unitsByCode[unit.code] = unit; });
      paintChainBar();
      paintStaticNotices();
      paintItemSelects();
      paintWorkForm();
      paintItemsTable();
      byId("record-page").textContent = String(payload.currentPage);
      byId("record-no-items").hidden = (payload.items || []).length > 0;
      byId("record-form").hidden = (payload.items || []).length === 0;
      byId("abstract-empty").hidden = (payload.items || []).length > 0;
      updateDimFields();
    });
  }

  function paintChainBar() {
    var bar = byId("chainbar");
    var line = byId("chain-state");
    bar.setAttribute("data-state", state.verified ? "ok" : "bad");
    if (state.records === 0) {
      bar.setAttribute("data-state", "");
      line.textContent = "No measurements recorded. This book is empty — it is not a book of noughts.";
    } else if (state.verified) {
      line.textContent = "The chain verifies: every record is as it was written.";
    } else {
      line.textContent = "THE CHAIN DOES NOT VERIFY — " + state.problems.length +
        " problem" + (state.problems.length === 1 ? "" : "s") + ". Open “Verify the chain”.";
    }
    byId("chain-records").textContent = state.records + " record" + (state.records === 1 ? "" : "s");
    byId("chain-head").textContent = state.head;
    byId("data-file").textContent = state.dataFile;
    byId("data-file").title = state.dataFile;
    byId("data-file-full").textContent = state.dataFile;
  }

  var noticesPainted = false;
  function paintStaticNotices() {
    if (noticesPainted) return;
    noticesPainted = true;
    byId("layout-note").appendChild(el("p", null, state.layoutNotice));
    byId("abstract-note").textContent = state.abstractNote;
    byId("verify-limit").appendChild(el("p", null, state.unprotected));
    byId("rabill-link").textContent =
      "RAbill — Running-Account Bill Generator\n  " + state.raBillTool +
      "\n\nThis is a link for you to open, not a connection. DigiMB sends nothing anywhere.";
    var unitSelect = byId("i-unit");
    clear(unitSelect);
    (state.units || []).forEach(function (unit) {
      unitSelect.appendChild(new Option(unit.label + " — " + unit.formula, unit.code));
    });
  }

  function paintItemSelects() {
    [byId("r-item"), byId("t-item")].forEach(function (select) {
      var previous = select.value;
      clear(select);
      (state.items || []).forEach(function (item) {
        select.appendChild(new Option(item.code + " — " + item.description + " (" + item.unit + ")", item.code));
      });
      if (previous) select.value = previous;
    });
  }

  function paintWorkForm() {
    var work = state.work || {};
    byId("w-name").value = work.name || "";
    byId("w-agreement").value = work.agreementNo || "";
    byId("w-department").value = work.department || "";
    byId("w-mb").value = work.mbNo || "";
    byId("w-recorded-by").value = work.recordedBy || "";
    if (!byId("r-measured-by").value) byId("r-measured-by").value = work.recordedBy || "";
  }

  function measuredCodes() {
    // Which items have records against them, for the items table. Taken from
    // the abstract so there is one answer to the question, not two.
    return api("GET", "/api/abstract").then(function (abstract) {
      var out = {};
      (abstract.rows || []).forEach(function (row) { out[row.item.code] = row.recorded ? row.quantity : null; });
      return out;
    });
  }

  function paintItemsTable() {
    var body = byId("items-table").querySelector("tbody");
    clear(body);
    var items = state.items || [];
    byId("items-empty").hidden = items.length > 0;
    byId("items-table").hidden = items.length === 0;
    if (items.length === 0) return;

    measuredCodes().then(function (quantities) {
      clear(body);
      items.forEach(function (item) {
        var unit = unitsByCode[item.unit] || { formula: item.unit, symbol: item.unit };
        var row = el("tr");
        cell(row, item.code, "mono");
        cell(row, item.description);
        cell(row, unit.symbol, "mono");
        cell(row, unit.formula, "mono");
        var quantity = quantities[item.code];
        if (quantity) {
          cell(row, quantity, "num mono");
        } else {
          cell(row, state.noMeasurement, "none");
        }
        var actions = el("td");
        if (!quantity) {
          var remove = el("button", "linkish", "Remove");
          remove.type = "button";
          remove.addEventListener("click", function () {
            api("DELETE", "/api/item?code=" + encodeURIComponent(item.code))
              .then(function () { flash("Item " + item.code + " removed.", "ok"); return refresh(); })
              .catch(function (err) { flash(err.message, "bad"); });
          });
          actions.appendChild(remove);
        } else {
          actions.appendChild(el("span", "hint", "has entries — cannot be removed"));
        }
        row.appendChild(actions);
        body.appendChild(row);
      });
    }).catch(function (err) { flash(err.message, "bad"); });
  }

  /* ---------- recording ---------- */

  function currentUnit() {
    var code = byId("r-item").value;
    var item = (state.items || []).filter(function (i) { return i.code === code; })[0];
    return item ? unitsByCode[item.unit] : null;
  }

  function updateDimFields() {
    var kind = byId("r-kind").value;
    var unit = currentUnit();
    var dims = byId("r-dims");
    var formula = byId("r-formula");
    var cancelling = kind === "cancellation";

    dims.hidden = cancelling;
    byId("r-location").closest(".row2").hidden = cancelling;
    byId("r-supersedes-field").hidden = false;

    if (cancelling) {
      formula.textContent = "A cancellation withdraws an earlier entry and measures nothing. Name the record it withdraws and say why.";
      return;
    }
    if (!unit) { formula.textContent = ""; return; }

    ["l", "b", "d"].forEach(function (key) {
      var field = dims.querySelector('[data-dim="' + key + '"]');
      var needed = unit["needs" + key.toUpperCase()];
      field.hidden = !needed;
      if (!needed) byId("r-" + key).value = "";
    });
    formula.textContent = "Quantity = " + unit.formula + " in " + unit.symbol +
      " · dimensions in metres to " + state.dimensionDecimals + " places (millimetres)" +
      " · quantity exact to " + state.quantityDecimals + " places, shown on a bill to " + state.billingDecimals +
      (kind === "deduction" ? " · recorded as a negative quantity" : "");
  }

  function typedLine() {
    var parts = [byId("r-nos").value.trim()];
    ["l", "b", "d"].forEach(function (key) {
      var value = byId("r-" + key).value.trim();
      if (value) parts.push(value);
    });
    return parts.join(" × ");
  }

  function submitEntry(event) {
    event.preventDefault();
    var kind = byId("r-kind").value;
    var supersedes = byId("r-supersedes").value.trim();
    var draft = {
      kind: kind,
      page: 0,
      itemCode: byId("r-item").value,
      nos: byId("r-nos").value.trim(),
      l: byId("r-l").value.trim(),
      b: byId("r-b").value.trim(),
      d: byId("r-d").value.trim(),
      location: byId("r-location").value.trim(),
      measuredOn: byId("r-measured-on").value,
      measuredBy: byId("r-measured-by").value.trim(),
      remark: byId("r-remark").value.trim(),
      supersedes: supersedes ? Number(supersedes) : 0
    };
    if (kind === "cancellation") { draft.nos = ""; draft.l = ""; draft.b = ""; draft.d = ""; draft.location = ""; }

    // There is no draft and no edit. Read the line back before it is written.
    var echo = kind === "cancellation"
      ? "Withdraw record " + draft.supersedes + "?"
      : "Write " + kind + " " + typedLine() + " against item " + draft.itemCode + " on page " + state.currentPage + "?";
    if (!window.confirm(echo + "\n\nOnce written it cannot be changed or removed. A mistake can only be answered by a later entry that supersedes it.")) return;

    var button = byId("r-submit");
    button.disabled = true;
    api("POST", "/api/entry", draft).then(function (payload) {
      showWritten(payload);
      byId("r-nos").value = "";
      byId("r-l").value = "";
      byId("r-b").value = "";
      byId("r-d").value = "";
      byId("r-remark").value = "";
      byId("r-supersedes").value = "";
      flash("", null);
      return refresh();
    }).catch(function (err) {
      flash(err.message, "bad");
    }).then(function () { button.disabled = false; });
  }

  function showWritten(payload) {
    var record = payload.record;
    var box = byId("record-last");
    clear(box);
    var panel = el("div", "written");
    panel.appendChild(el("div", "k", "Written into the book"));
    if (record.kind === "cancellation") {
      panel.appendChild(el("div", "v", "record " + record.seq + " — cancellation"));
      panel.appendChild(el("div", "sub", "Entry " + record.entry + " on page " + record.page +
        " withdraws record " + record.supersedes + ". It adds no quantity."));
    } else {
      panel.appendChild(el("div", "v", record.quantityText + " " + record.unitSymbol));
      panel.appendChild(el("div", "sub", "Record " + record.seq + " · entry " + record.entry + " on page " + record.page +
        " · item " + record.itemCode + " · " + record.line +
        (record.supersedes ? " · supersedes record " + record.supersedes : "")));
    }
    panel.appendChild(el("div", "sub", "Measured on " + record.measuredOn + ", written at " + record.recordedAt + "."));
    var head = el("div", "sub");
    head.appendChild(el("span", null, "The book's fingerprint is now "));
    head.appendChild(el("code", null, payload.head));
    head.appendChild(el("span", null, ". Note it on the signed page or in the site diary."));
    panel.appendChild(head);
    box.appendChild(panel);
  }

  /* ---------- the book ---------- */

  function paintBook() {
    return api("GET", "/api/book").then(function (payload) {
      var host = byId("book-pages");
      clear(host);
      byId("book-empty").hidden = payload.records.length > 0;
      if (payload.records.length === 0) return;

      var byPage = {};
      payload.records.forEach(function (record) {
        if (!byPage[record.page]) byPage[record.page] = [];
        byPage[record.page].push(record);
      });

      payload.pages.forEach(function (page) {
        var block = el("div", "pageblock");
        var head = el("div", "pagehead");
        head.appendChild(el("span", "n", "Page " + page.number));
        var right = el("span");
        right.appendChild(el("span", "s " + (page.sealed ? "sealed" : "open"),
          page.sealed ? "sealed " + page.sealedAt : page.entries + " entr" + (page.entries === 1 ? "y" : "ies") + ", open"));
        if (!page.sealed) {
          var seal = el("button", "linkish", "Seal this page");
          seal.type = "button";
          seal.style.marginLeft = "12px";
          seal.addEventListener("click", function () {
            if (!window.confirm("Seal page " + page.number + "?\n\nNothing can be added to a sealed page afterwards. A mistake found later is corrected on a later page by an entry that supersedes the one that was wrong.")) return;
            api("POST", "/api/seal", { page: page.number })
              .then(function (payload) {
                flash("Page " + page.number + " sealed; " + payload.record.sealEntries + " entries, page total " + payload.record.sealTotalText + ". Note the fingerprint " + payload.head + ".", "ok");
                return refresh().then(paintBook);
              })
              .catch(function (err) { flash(err.message, "bad"); });
          });
          right.appendChild(seal);
        }
        head.appendChild(right);
        block.appendChild(head);

        var wrap = el("div", "tablewrap");
        var table = el("table", "breakdown");
        var thead = el("thead");
        var headRow = el("tr");
        ["Entry", "Rec.", "", "Item", "nos × L × B × D", "Quantity", "Where", "Measured on", "Written at", "Note"].forEach(function (title, index) {
          headRow.appendChild(el("th", index === 5 ? "num" : null, title));
        });
        thead.appendChild(headRow);
        table.appendChild(thead);

        var body = el("tbody");
        (byPage[page.number] || []).forEach(function (record) {
          var row = el("tr");
          if (record.supersededBy) row.className = "gone";
          else if (record.kind === "deduction") row.className = "deduct";

          if (record.kind === "seal") {
            cell(row, "—");
            cell(row, record.seq, "mono");
            cell(row, "").appendChild(el("span", "kindtag seal", "page seal"));
            var sealNote = cell(row, "Page closed: " + record.sealEntries + " entries, page total " + record.sealTotalText);
            sealNote.colSpan = 6;
            cell(row, record.recordedAt, "mono");
            body.appendChild(row);
            return;
          }

          cell(row, record.entry, "mono");
          cell(row, record.seq, "mono");
          cell(row, "").appendChild(el("span", "kindtag " + record.kind, record.kind));
          cell(row, record.itemCode, "mono");
          cell(row, record.line, "mono");
          if (record.kind === "cancellation") {
            cell(row, "withdraws record " + record.supersedes, "why");
          } else {
            cell(row, record.quantityText + " " + record.unitSymbol, "num mono");
          }
          cell(row, record.location || "—");
          cell(row, record.measuredOn, "mono");
          cell(row, record.recordedAt, "mono");
          var note = [];
          if (record.supersedes) note.push("supersedes record " + record.supersedes);
          if (record.supersededBy) note.push("superseded by record " + record.supersededBy);
          if (record.remark) note.push(record.remark);
          cell(row, note.join(" · ") || "—", "why");
          body.appendChild(row);
        });
        table.appendChild(body);
        wrap.appendChild(table);
        block.appendChild(wrap);
        host.appendChild(block);
      });
    });
  }

  /* ---------- the abstract ---------- */

  function upToOf(id) {
    var raw = byId(id).value.trim();
    return raw ? "?upTo=" + encodeURIComponent(raw) : "";
  }

  function paintAbstract() {
    var suffix = upToOf("a-upto");
    byId("dl-abstract").href = "/api/abstract.csv" + suffix;
    byId("dl-ra").href = "/api/ra-quantities.csv" + suffix;
    byId("dl-trace").href = "/api/trace.csv" + suffix;

    return api("GET", "/api/abstract" + suffix).then(function (abstract) {
      var body = byId("abstract-table").querySelector("tbody");
      clear(body);
      byId("abstract-table").hidden = abstract.rows.length === 0;
      abstract.rows.forEach(function (row) {
        var tr = el("tr");
        cell(tr, row.item.code, "mono");
        cell(tr, row.item.description);
        cell(tr, row.item.unit, "mono");
        if (!row.recorded) {
          var none = cell(tr, abstract.rows.length ? (state.noMeasurement) : "", "none");
          none.colSpan = 4;
          cell(tr, "—");
          cell(tr, "");
          body.appendChild(tr);
          return;
        }
        cell(tr, row.additions, "num mono");
        cell(tr, row.deductions === "0.000000" ? "—" : "−" + row.deductions, "num mono");
        cell(tr, row.quantity, "num mono");
        cell(tr, row.billing, "num mono");
        cell(tr, row.counted + " entr" + (row.counted === 1 ? "y" : "ies") +
          " on page" + (row.pages.length === 1 ? " " : "s ") + row.pages.join(", ") +
          (row.superseded ? " · " + row.superseded + " superseded" : ""), "why");
        var actions = el("td");
        var trace = el("button", "linkish", "Trace");
        trace.type = "button";
        trace.addEventListener("click", function () {
          byId("t-item").value = row.item.code;
          byId("t-upto").value = byId("a-upto").value;
          showTab("trace");
        });
        actions.appendChild(trace);
        tr.appendChild(actions);
        body.appendChild(tr);
      });
      if (abstract.items > 0 && abstract.measured === 0) {
        flash("Nothing has been measured yet: every item reads “" + state.noMeasurement + "”.", null);
      }
    });
  }

  /* ---------- the trace ---------- */

  function paintTrace() {
    var code = byId("t-item").value;
    var host = byId("trace-result");
    clear(host);
    if (!code) {
      host.appendChild(el("p", "empty", "No items yet."));
      return Promise.resolve();
    }
    var suffix = upToOf("t-upto");
    var query = "/api/trace?item=" + encodeURIComponent(code) + (suffix ? "&" + suffix.slice(1) : "");
    return api("GET", query).then(function (row) {
      if (!row.recorded) {
        host.appendChild(el("p", "empty", "Item " + row.item.code + ": " + state.noMeasurement +
          ". There is no quantity to trace — and this is not a quantity of nought."));
        return;
      }
      var panel = el("div", "written");
      panel.appendChild(el("div", "k", "Item " + row.item.code + " — " + row.item.description));
      panel.appendChild(el("div", "v", row.quantity + " " + row.item.unit));
      panel.appendChild(el("div", "sub", "For a bill: " + row.billing + " " + row.item.unit +
        " · measured " + row.additions + ", deducted " + row.deductions +
        " · from " + row.counted + " counted entr" + (row.counted === 1 ? "y" : "ies") +
        (row.superseded ? " and " + row.superseded + " superseded" : "") + "."));
      host.appendChild(panel);

      var wrap = el("div", "tablewrap");
      var table = el("table", "breakdown");
      var thead = el("thead");
      var headRow = el("tr");
      ["Rec.", "Page", "Entry", "", "nos × L × B × D", "Quantity", "Counted", "Where", "Measured on", "Written at"].forEach(function (title, index) {
        headRow.appendChild(el("th", index === 5 ? "num" : null, title));
      });
      thead.appendChild(headRow);
      table.appendChild(thead);
      var body = el("tbody");
      row.trace.forEach(function (line) {
        var tr = el("tr");
        if (!line.counted) tr.className = "gone";
        else if (line.kind === "deduction") tr.className = "deduct";
        cell(tr, line.seq, "mono");
        cell(tr, line.page + (line.sealed ? " (sealed)" : ""), "mono");
        cell(tr, line.entry, "mono");
        cell(tr, "").appendChild(el("span", "kindtag " + line.kind, line.kind));
        cell(tr, line.line || "—", "mono");
        cell(tr, line.quantity ? line.quantity + " " + line.unit : "—", "num mono");
        cell(tr, line.counted ? "yes" : (line.why || "no"), "why");
        cell(tr, line.location || "—");
        cell(tr, line.measuredOn || "—", "mono");
        cell(tr, line.recordedAt, "mono");
        body.appendChild(tr);
      });
      table.appendChild(body);
      wrap.appendChild(table);
      host.appendChild(wrap);
    }).catch(function (err) {
      host.appendChild(el("p", "empty", err.message));
    });
  }

  /* ---------- verification ---------- */

  function runVerify() {
    var host = byId("verify-result");
    return api("GET", "/api/verify").then(function (result) {
      clear(host);
      var panel = el("div", "vresult");
      panel.setAttribute("data-ok", String(result.ok));
      panel.appendChild(el("h3", null, result.ok
        ? "The chain verifies — " + result.records + " record" + (result.records === 1 ? "" : "s") + " are as they were written"
        : "The chain does not verify"));
      var head = el("p");
      head.appendChild(el("span", null, "Fingerprint "));
      head.appendChild(el("code", null, result.head));
      panel.appendChild(head);
      if (!result.ok) {
        var list = el("ul");
        result.problems.forEach(function (problem) {
          list.appendChild(el("li", null, "Record " + problem.seq +
            (problem.page ? " (page " + problem.page + (problem.entry ? ", entry " + problem.entry : "") + ")" : "") +
            " — " + problem.what + ": " + problem.why));
        });
        panel.appendChild(list);
      }
      host.appendChild(panel);
    }).catch(function (err) {
      clear(host);
      host.appendChild(el("p", "empty", err.message));
    });
  }

  /* ---------- tabs ---------- */

  var painters = {
    book: paintBook,
    abstract: paintAbstract,
    trace: paintTrace,
    verify: runVerify
  };

  function showTab(name) {
    var buttons = document.querySelectorAll("[data-tab]");
    for (var i = 0; i < buttons.length; i++) {
      var active = buttons[i].getAttribute("data-tab") === name;
      buttons[i].setAttribute("aria-pressed", active ? "true" : "false");
      byId("panel-" + buttons[i].getAttribute("data-tab")).hidden = !active;
    }
    if (painters[name]) {
      painters[name]().catch(function (err) { flash(err.message, "bad"); });
    }
  }

  /* ---------- wiring ---------- */

  function wire() {
    var buttons = document.querySelectorAll("[data-tab]");
    for (var i = 0; i < buttons.length; i++) {
      (function (button) {
        button.addEventListener("click", function () { showTab(button.getAttribute("data-tab")); });
      })(buttons[i]);
    }

    byId("record-form").addEventListener("submit", submitEntry);
    byId("r-kind").addEventListener("change", updateDimFields);
    byId("r-item").addEventListener("change", updateDimFields);
    byId("v-run").addEventListener("click", function () { runVerify(); });
    byId("a-upto").addEventListener("change", function () { paintAbstract().catch(function (e) { flash(e.message, "bad"); }); });
    byId("t-item").addEventListener("change", function () { paintTrace(); });
    byId("t-upto").addEventListener("change", function () { paintTrace(); });

    byId("work-form").addEventListener("submit", function (event) {
      event.preventDefault();
      api("PUT", "/api/work", {
        name: byId("w-name").value.trim(),
        agreementNo: byId("w-agreement").value.trim(),
        department: byId("w-department").value.trim(),
        mbNo: byId("w-mb").value.trim(),
        recordedBy: byId("w-recorded-by").value.trim()
      }).then(function () { flash("Heading saved.", "ok"); return refresh(); })
        .catch(function (err) { flash(err.message, "bad"); });
    });

    byId("item-form").addEventListener("submit", function (event) {
      event.preventDefault();
      api("POST", "/api/item", {
        code: byId("i-code").value.trim(),
        description: byId("i-desc").value.trim(),
        unit: byId("i-unit").value
      }).then(function (item) {
        flash("Item " + item.code + " added, measured in " + item.unit + ".", "ok");
        byId("i-code").value = "";
        byId("i-desc").value = "";
        return refresh();
      }).catch(function (err) { flash(err.message, "bad"); });
    });
  }

  wire();
  refresh().then(function () {
    byId("r-measured-on").value = state.today;
    byId("r-recorded-at").value = "set when you write the entry";
  }).catch(function (err) {
    flash("Could not load the book: " + err.message, "bad");
  });
})();
