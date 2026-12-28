/* PhilHealth YAKAP (formerly Konsulta) Claim Helper — the local interface.
 *
 * Every rule lives in the Go package behind /api, and the requirement set it
 * checks against lives in one editable JSON file that the Go side loads. This
 * file reads the answers and draws them; it decides nothing for itself, so
 * there is no second copy of a requirement, a digit count or a money
 * calculation in the browser to drift out of step with the one that is tested.
 *
 * Everything is built with createElement and textContent rather than innerHTML:
 * a member's name, a service description and a correction reason are whatever
 * somebody typed, and they go into the page as text and never as markup.
 *
 * The PhilHealth Identification Number appears in exactly two places here: the
 * member's own record form, and the masked last four digits in a list. */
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

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function plural(n, one, many) { return n + " " + (n === 1 ? one : many); }

  function pesos(centavos) {
    var negative = centavos < 0;
    var v = Math.abs(centavos);
    var whole = String(Math.floor(v / 100));
    var parts = [];
    while (whole.length > 3) { parts.unshift(whole.slice(-3)); whole = whole.slice(0, -3); }
    parts.unshift(whole);
    var fraction = String(v % 100);
    if (fraction.length < 2) fraction = "0" + fraction;
    return (negative ? "-₱" : "₱") + parts.join(",") + "." + fraction;
  }

  /* ---------- state the page keeps ---------- */

  var state = null;        // the last /api/state payload
  var openMember = null;   // the last /api/member payload
  var editing = null;      // the record reference being corrected, or null for a new one
  var correctingService = null;

  function rules() { return state ? state.rules : { requirements: [], serviceCategories: [] }; }

  function perEncounter(req) {
    return req.kind === "encounter_one_of" || req.kind === "encounter_date";
  }

  function requirementsForMember() {
    return rules().requirements.filter(function (req) { return req.kind !== "service_in" && !perEncounter(req); });
  }

  function requirementsForEncounter() {
    return rules().requirements.filter(perEncounter);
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
    if (name === "trail") drawTrail();
    if (name === "service") drawServiceForm();
    if (name === "claims") drawClaimForm();
  }

  tabs.forEach(function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab")); });
  });
  Array.prototype.slice.call(document.querySelectorAll("[data-tab-jump]")).forEach(function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab-jump")); });
  });

  /* ---------- badges, used wherever a requirement is shown ---------- */

  // A requirement is either backed by a named instrument or it is this tool's
  // assumption, and it says which every single time it appears on screen.
  function standingBadge(req) {
    if (req.status === "cited" && req.source) return el("span", "badge cited", "sourced");
    return el("span", "badge unverified", "unverified");
  }

  function sourceLine(req) {
    var line = el("p", "where");
    if (req.status === "cited" && req.source) {
      line.appendChild(el("b", null, "Where this comes from: "));
      line.appendChild(document.createTextNode(req.source));
      return line;
    }
    line.appendChild(el("b", null, "Unverified: "));
    line.appendChild(document.createTextNode(
      "this tool could not source this requirement. It is this tool's working interpretation of the YAKAP (formerly Konsulta) package — check it against PhilHealth Circulars 2025-0017 and 2026-0025, and edit the requirement set if it is wrong."));
    return line;
  }

  /* ---------- members ---------- */

  function drawMembers() {
    var body = byId("members-table").querySelector("tbody");
    clear(body);
    var members = state.members || [];
    byId("members-empty").hidden = members.length > 0;
    byId("members-table").hidden = members.length === 0;

    members.forEach(function (member) {
      var row = el("tr");
      row.appendChild(el("td", "wrap-cell", member.name));
      row.appendChild(el("td", "mono", member.maskedPin || "—"));
      row.appendChild(el("td", "num", member.birthDate ? member.age : "—"));
      row.appendChild(el("td", "mono", member.registeredOn || "—"));
      row.appendChild(el("td", "num", member.services));

      var profiling = el("td");
      if (member.profileGaps === 0) {
        profiling.appendChild(el("span", "badge ok", "nothing outstanding"));
      } else {
        profiling.appendChild(el("span", "badge bad", plural(member.profileGaps, "item", "items") + " outstanding"));
      }
      if (member.profileAdvisories > 0) {
        profiling.appendChild(document.createTextNode(" "));
        profiling.appendChild(el("span", "badge", plural(member.profileAdvisories, "advisory", "advisories")));
      }
      row.appendChild(profiling);

      var actions = el("td");
      var open = el("button", "btn ghost small", "Open");
      open.type = "button";
      open.addEventListener("click", function () { openMemberRecord(member.ref); });
      actions.appendChild(open);
      row.appendChild(actions);

      body.appendChild(row);
    });
  }

  byId("new-member").addEventListener("click", function () {
    editing = null;
    openMember = null;
    drawMemberForm(null);
    show("member");
  });

  function openMemberRecord(ref) {
    api("GET", "/api/member?ref=" + encodeURIComponent(ref)).then(function (payload) {
      openMember = payload;
      editing = payload.ref;
      drawMemberForm(payload.member);
      drawMemberReport(payload.report);
      drawMemberServices(payload);
      drawHistory(byId("member-history"), payload.history, "This record's entries");
      show("member");
    }).catch(fail);
  }

  /* ---------- the member form, drawn from the requirement set ---------- */

  function valueFor(member, req) {
    if (!member) return "";
    if (req.field) return member[req.field] === undefined ? "" : String(member[req.field]);
    return (member.answers && member.answers[req.id]) || "";
  }

  // A history answer is a sentence or three, so it gets a textarea. The group
  // says so rather than the field id, so a clinic that renames or regroups its
  // own requirements gets the same behaviour without editing this file.
  function isLongAnswer(req) {
    return req.kind === "present" && /history/i.test(req.group || "");
  }

  function drawMemberForm(member) {
    var host = byId("member-fields");
    clear(host);

    byId("member-heading").textContent = member ? "Member record" : "Register a member";
    byId("member-sub").textContent = member
      ? "Saving a change appends a correction: the entry you are replacing stays in the register, with your reason against it."
      : "Every field below comes from the requirement set, and says whether it is sourced or whether it is this tool's own reading of the package.";
    byId("correction-field").hidden = !member;
    byId("member-withdraw").hidden = !member;
    byId("member-reason").value = "";

    var groups = [];
    requirementsForMember().forEach(function (req) {
      if (groups.indexOf(req.group) < 0) groups.push(req.group);
    });

    groups.forEach(function (groupName) {
      var group = el("div", "group");
      group.appendChild(el("h3", null, groupName));

      requirementsForMember().forEach(function (req) {
        if (req.group !== groupName) return;

        var field = el("div", "reqfield " + (req.status === "cited" && req.source ? "cited" : "unverified"));

        var meta = el("div", "meta");
        meta.appendChild(standingBadge(req));
        if (req.severity === "advisory") meta.appendChild(el("span", "badge skip", "advisory"));
        if (req.minAge) meta.appendChild(el("span", "badge skip", "from age " + req.minAge));
        if (req.from) meta.appendChild(el("span", "badge skip", "encounters from " + req.from));
        field.appendChild(meta);

        var label = el("label", null, req.label);
        label.setAttribute("for", "req-" + req.id);
        field.appendChild(label);

        var input;
        if (req.kind === "one_of") {
          input = el("select");
          input.appendChild(el("option", null, ""));
          (req.options || []).forEach(function (option) {
            var node = el("option", null, option);
            node.value = option;
            input.appendChild(node);
          });
        } else if (req.kind === "date_not_future" || req.kind === "date_in_encounter_year") {
          input = el("input");
          input.type = "date";
        } else if (isLongAnswer(req)) {
          input = el("textarea");
          input.rows = 2;
        } else {
          input = el("input");
          input.type = "text";
          if (req.kind === "digits") {
            input.inputMode = "numeric";
            input.placeholder = req.digits + " digits, however your copy writes them";
          }
        }
        input.id = "req-" + req.id;
        input.value = valueFor(member, req);
        if (!(req.kind === "one_of" || input.type === "date")) {
          var holder = el("div", "inp");
          holder.appendChild(input);
          field.appendChild(holder);
        } else {
          field.appendChild(input);
        }

        if (req.help) field.appendChild(el("p", "why", req.help));
        // The badge on every field already says whether the requirement is
        // sourced; only the ones that are get the instrument printed under
        // them. The full standing of each requirement, in words, is in the
        // Requirement set tab, and the bar above the form carries the warning.
        if (req.status === "cited" && req.source) {
          field.appendChild(el("p", "why", "Source: " + req.source));
        }
        group.appendChild(field);
      });

      host.appendChild(group);
    });
  }

  function readMemberForm() {
    // Start from the record as it stands, so any field this form does not draw
    // — because the clinic removed its requirement — is carried over untouched
    // rather than blanked.
    var member = openMember && editing
      ? JSON.parse(JSON.stringify(openMember.member))
      : { pin: "", familyName: "", givenName: "", middleName: "", suffix: "", sex: "",
          birthDate: "", registeredOn: "", membershipCategory: "", contact: "", address: "",
          privacyConsent: "", answers: {} };
    if (!member.answers) member.answers = {};

    requirementsForMember().forEach(function (req) {
      var input = byId("req-" + req.id);
      if (!input) return;
      if (req.field) member[req.field] = input.value;
      else member.answers[req.id] = input.value;
    });
    return member;
  }

  byId("member-form").addEventListener("submit", function (event) {
    event.preventDefault();
    var body = { member: readMemberForm() };
    if (editing) {
      body.corrects = openMember.entryId;
      body.reason = byId("member-reason").value;
    }
    api("POST", "/api/member", body).then(function (saved) {
      flash(editing ? "Correction appended as entry " + saved.id + "." : "Registered as record " + saved.ref + ".", "good");
      return refresh().then(function () { openMemberRecord(saved.ref); });
    }).catch(fail);
  });

  byId("member-cancel").addEventListener("click", function () {
    editing = null;
    openMember = null;
    show("members");
  });

  byId("member-withdraw").addEventListener("click", function () {
    if (!editing) return;
    var reason = window.prompt("Withdrawing a record leaves every entry behind it in the register. Why is it being withdrawn?");
    if (reason === null) return;
    if (!reason.trim()) { flash("A withdrawal has to say why it was made.", "bad"); return; }
    api("POST", "/api/withdraw", { ref: editing, reason: reason }).then(function () {
      flash("Record " + editing + " withdrawn. Its entries stay in the register trail.", "good");
      editing = null;
      openMember = null;
      return refresh().then(function () { show("members"); });
    }).catch(fail);
  });

  /* ---------- a completeness report ---------- */

  // A finding that failed carries its whole explanation: what failed, where the
  // requirement comes from, and the note that says it is unverified. A finding
  // that passed carries the head line and what was recorded — repeating the
  // provenance of twenty satisfied requirements buries the one that failed.
  function findingNode(finding, compact) {
    var cls = "finding ";
    if (!finding.applicable) cls += "skipped";
    else if (finding.satisfied) cls += finding.warning ? "advisory" : "passed";
    else cls += (finding.severity === "blocking" ? "failed" : "advisory");

    var node = el("div", cls);

    var head = el("div", "head");
    head.appendChild(el("span", "what", finding.requirement));
    if (!finding.applicable) head.appendChild(el("span", "badge skip", "does not apply"));
    else if (finding.satisfied && finding.warning) head.appendChild(el("span", "badge", "recorded, with a note — does not block"));
    else if (finding.satisfied) head.appendChild(el("span", "badge ok", "recorded"));
    else if (finding.severity === "blocking") head.appendChild(el("span", "badge bad", "missing — blocks the claim"));
    else head.appendChild(el("span", "badge", "advisory"));
    head.appendChild(standingBadge(finding));
    node.appendChild(head);

    // Never a bare cross: what exactly failed, in words.
    node.appendChild(el("p", "detail", finding.detail));
    if (finding.warning) node.appendChild(el("p", "detail", "Note: " + finding.warning));
    if (!compact) {
      node.appendChild(sourceLine(finding));
      if (finding.help) node.appendChild(el("p", "where", finding.help));
    } else if (finding.status === "cited" && finding.source) {
      node.appendChild(el("p", "where", finding.source));
    }
    return node;
  }

  function reportNode(report, heading) {
    var host = el("div");

    var verdict = el("div", "verdict " + (report.complete ? "yes" : "no"));
    verdict.appendChild(el("h3", null, report.complete
      ? heading + ": nothing blocking is outstanding"
      : heading + ": " + plural(report.counts.blockingFailed, "requirement is", "requirements are") + " outstanding"));
    verdict.appendChild(el("p", null, report.complete
      ? "Every requirement in this set that can block a claim is satisfied. That is a statement about this requirement set, not about what PhilHealth will accept."
      : "This claim is incomplete against this requirement set. Every outstanding requirement is named below, with what is missing and where the requirement comes from."));

    var standing = el("p", "standing");
    standing.appendChild(document.createTextNode(
      report.counts.blockingUnverified + " of the " + report.counts.applicable +
      " requirements checked here could block a claim and are ones this tool could not source. "));
    standing.appendChild(el("b", null, "Verify this set against PhilHealth Circulars 2025-0017 and 2026-0025. From 1 January 2027 the claim is the upload of each encounter through your PhilHealth-certified EMR; this tool submits nothing."));
    verdict.appendChild(standing);
    if (report.sources && report.sources.length) {
      verdict.appendChild(el("p", "standing", "Instruments quoted in this set: " + report.sources.join("; ") + "."));
    }
    host.appendChild(verdict);

    var buckets = [
      { title: "Outstanding — these block the claim", open: true,
        pick: function (f) { return f.applicable && !f.satisfied && f.severity === "blocking"; } },
      { title: "Recorded, with a note — these do not block", open: true,
        pick: function (f) { return f.applicable && f.satisfied && f.warning; } },
      { title: "Worth filling in — these do not block", open: true,
        pick: function (f) { return f.applicable && !f.satisfied && f.severity === "advisory"; } },
      { title: "Satisfied", open: false,
        pick: function (f) { return f.applicable && f.satisfied && !f.warning; } },
      { title: "Does not apply to this member", open: false,
        pick: function (f) { return !f.applicable; } }
    ];
    buckets.forEach(function (bucket) {
      var items = (report.findings || []).filter(bucket.pick);
      if (!items.length) return;
      var group = el("div", "findings-group");
      if (bucket.open) {
        group.appendChild(el("h4", null, bucket.title + " (" + items.length + ")"));
        items.forEach(function (finding) { group.appendChild(findingNode(finding, false)); });
      } else {
        var fold = el("details");
        fold.appendChild(el("summary", null, bucket.title + " (" + items.length + ")"));
        items.forEach(function (finding) { fold.appendChild(findingNode(finding, true)); });
        group.appendChild(fold);
      }
      host.appendChild(group);
    });

    var notice = el("div", "note");
    notice.appendChild(el("p", null, report.notice));
    host.appendChild(notice);
    return host;
  }

  function drawMemberReport(report) {
    var host = byId("member-report");
    clear(host);
    host.appendChild(el("h3", "sub", "Profiling completeness"));
    host.appendChild(reportNode(report, "This member's record"));
  }

  /* ---------- services ---------- */

  function categoryLabel(id) {
    var found = null;
    (rules().serviceCategories || []).forEach(function (c) { if (c.id === id) found = c.label; });
    return found || id;
  }

  // One services table, used on the member's record and inside a claim. A
  // withdrawn entry is struck through rather than dropped: a claim that was
  // assembled from five services and now stands on four has to show the hole.
  function servicesTable(rows, withActions) {
    var wrap = el("div", "tablewrap");
    var table = el("table", "breakdown");
    var head = el("thead");
    var headRow = el("tr");
    var titles = ["Entry", "Date", "Kind", "Description", "Qty", "Your amount"];
    if (withActions) titles.push("");
    titles.forEach(function (title, i) {
      headRow.appendChild(el("th", i === 4 || i === 5 ? "num" : null, title));
    });
    head.appendChild(headRow);
    table.appendChild(head);

    var body = el("tbody");
    rows.forEach(function (row) {
      var tr = el("tr", row.withdrawn ? "gone" : null);
      tr.appendChild(el("td", "mono", row.ref));
      tr.appendChild(el("td", "mono", row.service.date));
      tr.appendChild(el("td", null, categoryLabel(row.service.category)));
      tr.appendChild(el("td", "wrap-cell", row.service.description));
      tr.appendChild(el("td", "num", row.service.quantity));
      tr.appendChild(el("td", "num", pesos(row.service.amountCentavos)));

      if (withActions) {
        var actions = el("td");
        if (!row.withdrawn) {
          var correct = el("button", "btn ghost small", "Correct");
          correct.type = "button";
          correct.addEventListener("click", function () { startServiceCorrection(row); });
          actions.appendChild(correct);

          var withdraw = el("button", "btn ghost small danger", "Withdraw");
          withdraw.type = "button";
          withdraw.addEventListener("click", function () { withdrawRecord(row.ref, "service"); });
          actions.appendChild(withdraw);
        }
        tr.appendChild(actions);
      }
      body.appendChild(tr);
    });
    table.appendChild(body);
    wrap.appendChild(table);
    return wrap;
  }

  function drawMemberServices(payload) {
    var host = byId("member-services");
    clear(host);
    host.appendChild(el("h3", "sub", "Services recorded for this member"));

    if (!payload.services.length) {
      host.appendChild(el("p", "empty", "Nothing recorded yet."));
    } else {
      host.appendChild(servicesTable(payload.services, true));
    }

    var add = el("button", "btn primary", "Record a service for this member");
    add.type = "button";
    add.addEventListener("click", function () {
      correctingService = null;
      drawServiceForm();
      byId("service-member").value = payload.ref;
      show("service");
    });
    var row = el("div", "btnrow");
    row.appendChild(add);
    host.appendChild(row);
  }

  function withdrawRecord(ref, what) {
    var reason = window.prompt("Withdrawing this " + what + " leaves its entries in the register. Why?");
    if (reason === null) return;
    if (!reason.trim()) { flash("A withdrawal has to say why it was made.", "bad"); return; }
    api("POST", "/api/withdraw", { ref: ref, reason: reason }).then(function () {
      flash(ref + " withdrawn.", "good");
      return refresh().then(function () { if (editing) openMemberRecord(editing); });
    }).catch(fail);
  }

  function memberOptions(select, selected) {
    clear(select);
    (state.members || []).forEach(function (member) {
      var option = el("option", null, member.name + " · " + (member.maskedPin || member.ref));
      option.value = member.ref;
      select.appendChild(option);
    });
    if (!state.members.length) {
      var none = el("option", null, "no members registered yet");
      none.value = "";
      select.appendChild(none);
    }
    if (selected) select.value = selected;
  }

  function drawServiceForm() {
    memberOptions(byId("service-member"), openMember ? openMember.ref : null);

    var categories = byId("service-category");
    clear(categories);
    (rules().serviceCategories || []).forEach(function (category) {
      var option = el("option", null, category.label);
      option.value = category.id;
      categories.appendChild(option);
    });

    drawEncounterChecks(correctingService ? correctingService.service.checks : null);

    if (!byId("service-date").value) byId("service-date").value = state.today;
    byId("service-date").max = state.today;
    byId("service-correction-field").hidden = !correctingService;
    byId("service-cancel").hidden = !correctingService;
  }

  // The requirements checked on each encounter (PCU check, EMR upload date)
  // are answered on the service itself, so the form draws them from the set.
  function drawEncounterChecks(values) {
    var host = byId("service-checks");
    clear(host);
    requirementsForEncounter().forEach(function (req) {
      var field = el("div", "reqfield " + (req.status === "cited" && req.source ? "cited" : "unverified"));
      var meta = el("div", "meta");
      meta.appendChild(standingBadge(req));
      meta.appendChild(el("span", "badge skip", req.severity));
      if (req.from) meta.appendChild(el("span", "badge skip", "encounters from " + req.from));
      field.appendChild(meta);
      var label = el("label", null, req.label);
      label.setAttribute("for", "check-" + req.id);
      field.appendChild(label);
      var input;
      if (req.kind === "encounter_one_of") {
        input = el("select");
        var blank = el("option", null, "— not recorded —");
        blank.value = "";
        input.appendChild(blank);
        (req.options || []).forEach(function (option) {
          var node = el("option", null, option);
          node.value = option;
          input.appendChild(node);
        });
      } else {
        input = el("input");
        input.type = "date";
        input.max = state.today;
      }
      input.id = "check-" + req.id;
      input.value = (values && values[req.id]) || "";
      field.appendChild(input);
      if (req.help) field.appendChild(el("p", "why", req.help));
      if (req.status === "cited" && req.source) field.appendChild(el("p", "why", "Source: " + req.source));
      host.appendChild(field);
    });
  }

  function readEncounterChecks() {
    var checks = {};
    requirementsForEncounter().forEach(function (req) {
      var input = byId("check-" + req.id);
      if (input && input.value) checks[req.id] = input.value;
    });
    return checks;
  }

  function startServiceCorrection(row) {
    correctingService = row;
    drawServiceForm();
    byId("service-member").value = row.service.memberRef;
    byId("service-date").value = row.service.date;
    byId("service-category").value = row.service.category;
    byId("service-description").value = row.service.description;
    byId("service-code").value = row.service.code;
    byId("service-quantity").value = row.service.quantity;
    byId("service-amount").value = (row.service.amountCentavos / 100).toFixed(2);
    byId("service-notes").value = row.service.notes;
    byId("service-reason").value = "";
    show("service");
    flash("Correcting entry " + row.entryId + ". The entry you are replacing stays in the register.");
  }

  byId("service-cancel").addEventListener("click", function () {
    correctingService = null;
    drawServiceForm();
    flash("");
  });

  byId("service-form").addEventListener("submit", function (event) {
    event.preventDefault();
    var body = {
      memberRef: byId("service-member").value,
      date: byId("service-date").value,
      category: byId("service-category").value,
      code: byId("service-code").value,
      description: byId("service-description").value,
      quantity: parseInt(byId("service-quantity").value, 10) || 1,
      amount: byId("service-amount").value,
      notes: byId("service-notes").value,
      checks: readEncounterChecks()
    };
    if (correctingService) {
      body.corrects = correctingService.entryId;
      body.reason = byId("service-reason").value;
    }
    api("POST", "/api/service", body).then(function (saved) {
      var ref = body.memberRef;
      correctingService = null;
      byId("service-description").value = "";
      byId("service-code").value = "";
      byId("service-amount").value = "";
      byId("service-notes").value = "";
      drawEncounterChecks(null);
      flash("Entry " + saved.id + " added to the register.", "good");
      return refresh().then(function () { openMemberRecord(ref); });
    }).catch(fail);
  });

  /* ---------- claims ---------- */

  function drawClaimForm() {
    memberOptions(byId("claim-member"), openMember ? openMember.ref : null);
    byId("claim-to").max = state.today;
    byId("claim-from").max = state.today;
    drawClaims();
    refreshClaimServices();
  }

  function refreshClaimServices() {
    var host = byId("claim-services");
    clear(host);
    var ref = byId("claim-member").value;
    if (!ref) { host.appendChild(el("p", "none", "Register a member first.")); return; }

    api("GET", "/api/member?ref=" + encodeURIComponent(ref)).then(function (payload) {
      clear(host);
      var from = byId("claim-from").value;
      var to = byId("claim-to").value;
      var shown = 0;
      payload.services.forEach(function (row) {
        if (row.withdrawn) return;
        if (from && row.service.date < from) return;
        if (to && row.service.date > to) return;
        shown++;
        var label = el("label");
        var box = el("input");
        box.type = "checkbox";
        box.value = row.ref;
        box.checked = true;
        label.appendChild(box);
        label.appendChild(document.createTextNode(
          row.service.date + " · " + categoryLabel(row.service.category) + " · " +
          row.service.description + " · " + pesos(row.service.amountCentavos)));
        host.appendChild(label);
      });
      if (!shown) {
        host.appendChild(el("p", "none", from || to
          ? "Nothing recorded for this member inside that period."
          : "Nothing recorded for this member yet."));
      }
    }).catch(fail);
  }

  ["claim-member", "claim-from", "claim-to"].forEach(function (id) {
    byId(id).addEventListener("change", refreshClaimServices);
  });

  byId("claim-form").addEventListener("submit", function (event) {
    event.preventDefault();
    var refs = [];
    Array.prototype.slice.call(byId("claim-services").querySelectorAll("input[type=checkbox]"))
      .forEach(function (box) { if (box.checked) refs.push(box.value); });

    api("POST", "/api/claim", { claim: {
      memberRef: byId("claim-member").value,
      periodFrom: byId("claim-from").value,
      periodTo: byId("claim-to").value,
      serviceRefs: refs,
      note: byId("claim-note").value
    } }).then(function (saved) {
      flash("Claim " + saved.ref + " assembled.", "good");
      return refresh().then(function () { openClaim(saved.ref); });
    }).catch(fail);
  });

  function drawClaims() {
    var body = byId("claims-table").querySelector("tbody");
    clear(body);
    var claims = state.claims || [];
    byId("claims-empty").hidden = claims.length > 0;
    byId("claims-table").hidden = claims.length === 0;

    claims.forEach(function (claim) {
      var row = el("tr", claim.withdrawn ? "gone" : null);
      row.appendChild(el("td", "mono", claim.ref));
      row.appendChild(el("td", "wrap-cell", claim.memberName));
      row.appendChild(el("td", "mono", claim.periodFrom + " → " + claim.periodTo));
      row.appendChild(el("td", "num", claim.services));
      row.appendChild(el("td", "num", pesos(claim.totalCentavos)));

      var verdict = el("td");
      if (claim.withdrawn) {
        verdict.appendChild(el("span", "badge skip", "withdrawn"));
      } else if (claim.complete) {
        verdict.appendChild(el("span", "badge ok", "nothing outstanding"));
      } else {
        verdict.appendChild(el("span", "badge bad", plural(claim.blockingFailed, "requirement", "requirements") + " outstanding"));
      }
      row.appendChild(verdict);

      var actions = el("td");
      if (!claim.withdrawn) {
        var open = el("button", "btn ghost small", "Check it");
        open.type = "button";
        open.addEventListener("click", function () { openClaim(claim.ref); });
        actions.appendChild(open);
      }
      row.appendChild(actions);
      body.appendChild(row);
    });
  }

  function openClaim(ref) {
    api("GET", "/api/claim?ref=" + encodeURIComponent(ref)).then(function (payload) {
      var host = byId("claim-detail");
      clear(host);

      host.appendChild(el("h3", "sub", "Claim " + payload.ref + " · " + payload.memberName + " · " + payload.maskedPin));
      var withdrawn = payload.services.filter(function (row) { return row.withdrawn; }).length;
      host.appendChild(el("p", "hint",
        payload.claim.periodFrom + " to " + payload.claim.periodTo + " · " +
        plural(payload.services.length - withdrawn, "service", "services") +
        (withdrawn ? " (" + withdrawn + " withdrawn since it was assembled)" : "") +
        " · your total " + pesos(payload.totalCentavos)));
      if (payload.services.length) host.appendChild(servicesTable(payload.services, false));

      host.appendChild(reportNode(payload.report, "This claim package"));

      var actions = el("div", "btnrow");
      var download = el("a", "btn primary", "Export the claim package");
      download.href = "api/claim/export?ref=" + encodeURIComponent(payload.ref);
      download.setAttribute("download", payload.exportName);
      actions.appendChild(download);

      var withdraw = el("button", "btn ghost danger", "Withdraw this claim");
      withdraw.type = "button";
      withdraw.addEventListener("click", function () { withdrawRecord(payload.ref, "claim"); });
      actions.appendChild(withdraw);
      host.appendChild(actions);

      host.appendChild(el("p", "hint", "The export is named " + payload.exportName +
        " — the claim's register reference and today's date, and no part of the member's identity. " +
        "It is this tool's own format and not a PhilHealth submission file."));

      drawHistory(host, payload.history, "This claim's entries");
      show("claims");
      host.scrollIntoView({ block: "nearest" });
    }).catch(fail);
  }

  /* ---------- the register trail ---------- */

  function drawHistory(host, entries, heading) {
    if (!entries || entries.length < 1) return;
    host.appendChild(el("h3", "sub", heading));
    var wrap = el("div", "tablewrap");
    var table = el("table", "breakdown");
    var head = el("thead");
    var headRow = el("tr");
    ["Entry", "Recorded", "What", "Correction"].forEach(function (title) {
      headRow.appendChild(el("th", null, title));
    });
    head.appendChild(headRow);
    table.appendChild(head);

    var body = el("tbody");
    entries.forEach(function (entry) {
      var row = el("tr", entry.withdrawn ? "gone" : null);
      row.appendChild(el("td", "mono", entry.id));
      row.appendChild(el("td", "mono", entry.recordedAt));
      row.appendChild(el("td", "wrap-cell", entry.subject));
      var correction = el("td", "wrap-cell");
      if (entry.withdrawn) correction.appendChild(el("span", "badge skip", "withdrew " + entry.corrects));
      else if (entry.corrects) correction.appendChild(el("span", "badge", "corrects " + entry.corrects));
      if (entry.reason) {
        correction.appendChild(document.createTextNode(" "));
        correction.appendChild(document.createTextNode(entry.reason));
      }
      row.appendChild(correction);
      body.appendChild(row);
    });
    table.appendChild(body);
    wrap.appendChild(table);
    host.appendChild(wrap);
  }

  function drawTrail() {
    api("GET", "/api/ledger").then(function (payload) {
      var body = byId("trail-table").querySelector("tbody");
      clear(body);
      byId("trail-empty").hidden = payload.entries.length > 0;
      byId("trail-table").hidden = payload.entries.length === 0;

      payload.entries.forEach(function (entry) {
        var row = el("tr", entry.withdrawn ? "gone" : null);
        row.appendChild(el("td", "mono", entry.id));
        row.appendChild(el("td", "mono", entry.ref));
        row.appendChild(el("td", null, entry.kind));
        row.appendChild(el("td", "mono", entry.recordedAt));
        row.appendChild(el("td", "wrap-cell", entry.subject));
        var correction = el("td", "wrap-cell");
        if (entry.withdrawn) correction.appendChild(el("span", "badge skip", "withdrew " + entry.corrects));
        else if (entry.corrects) correction.appendChild(el("span", "badge", "corrects " + entry.corrects));
        if (entry.reason) {
          correction.appendChild(document.createTextNode(" "));
          correction.appendChild(document.createTextNode(entry.reason));
        }
        row.appendChild(correction);
        body.appendChild(row);
      });
    }).catch(fail);
  }

  /* ---------- the requirement set, shown in full ---------- */

  function drawRules() {
    var notice = byId("rules-notice");
    clear(notice);
    var box = el("div", "note");
    box.appendChild(el("p", null, rules().notice));
    box.appendChild(el("p", null, "Loaded from: " + state.rulesSource +
      ". Edit that file, or point the tool at your own with -rules, and these checks change with it."));
    if (rules().reviewedOn) {
      box.appendChild(el("p", null, "Last checked against a circular on " + rules().reviewedOn +
        (rules().reviewedBy ? " by " + rules().reviewedBy : "") + "."));
    } else {
      box.appendChild(el("p", null, "Nobody has recorded checking this set against a circular: reviewedOn in the file is empty."));
    }
    notice.appendChild(box);

    var host = byId("rules-body");
    clear(host);

    var counts = state.ruleCounts;
    host.appendChild(el("p", "hint",
      counts.total + " requirements · " + counts.cited + " quoting a named instrument · " +
      counts.unverified + " this tool could not source · " + counts.blocking + " can block a claim, " +
      counts.blockingUnverified + " of those unverified."));

    var groups = [];
    rules().requirements.forEach(function (req) {
      if (groups.indexOf(req.group) < 0) groups.push(req.group);
    });

    groups.forEach(function (groupName) {
      host.appendChild(el("h3", "sub", groupName));
      rules().requirements.forEach(function (req) {
        if (req.group !== groupName) return;
        var node = el("div", "rule");
        var head = el("div", "head");
        head.appendChild(el("span", "what", req.label));
        head.appendChild(standingBadge(req));
        head.appendChild(el("span", "badge skip", req.severity));
        var kind = req.kind;
        if (req.kind === "digits") kind += " (" + req.digits + ")";
        if (req.kind === "one_of") kind += " (" + (req.options || []).join(", ") + ")";
        if (req.kind === "service_in") kind += " (" + (req.categories || []).map(categoryLabel).join(", ") + ")";
        if (req.kind === "encounter_one_of") kind += " (" + (req.options || []).join(", ") + ")";
        if (req.minAge) kind += " · from age " + req.minAge;
        if (req.from) kind += " · encounters from " + req.from;
        if (req.withinDays) kind += " · within " + req.withinDays + " calendar days";
        if (req.renewalFrom) kind += " · renewal counts from " + req.renewalFrom + " of the year before";
        head.appendChild(el("span", "kind", kind));
        node.appendChild(head);
        if (req.help) node.appendChild(el("p", null, req.help));
        node.appendChild(sourceLine(req));
        host.appendChild(node);
      });
    });

    host.appendChild(el("h3", "sub", "What this tool deliberately does not hold"));
    var absent = el("ul");
    [
      "No circular text beyond what each sourced requirement quotes: PhilHealth Circulars 2024-0013, 2025-0017 and 2026-0025 and Advisory 2025-0077 are named, read them yourself.",
      "No capitation rate. PhilHealth pays YAKAP clinics a yearly capitation per empanelled member, not a fee per visit; any amount in this tool is a figure the clinic typed in.",
      "No benefit schedule: no list of which laboratory tests, which medicines or which screenings the package covers.",
      "No submission route. From 1 January 2027 PhilHealth takes encounter data only through a PhilHealth-certified EMR (eKonsulta takes no new data after 31 December 2026); the export is this tool's own format and is not accepted in its place.",
      "No connection to PhilHealth or to anything else. The tool makes no outbound network request of any kind."
    ].forEach(function (line) { absent.appendChild(el("li", null, line)); });
    host.appendChild(absent);
  }

  /* ---------- the clinic ---------- */

  byId("facility-form").addEventListener("submit", function (event) {
    event.preventDefault();
    api("PUT", "/api/facility", {
      name: byId("facility-name").value,
      accreditationNumber: byId("facility-accreditation").value,
      address: byId("facility-address").value,
      notes: byId("facility-notes").value
    }).then(function (payload) {
      state = payload;
      flash("Saved.", "good");
      paint();
    }).catch(fail);
  });

  /* ---------- boot ---------- */

  function paint() {
    var file = state.dataFile || "";
    byId("data-file").textContent = file.split("/").pop();
    byId("data-file").title = file;
    byId("data-file-full").textContent = file;

    byId("rulebar-counts").textContent =
      "Of its " + state.ruleCounts.total + " requirements, " + state.ruleCounts.cited +
      (state.ruleCounts.cited === 1 ? " quotes" : " quote") + " a named instrument and " +
      state.ruleCounts.unverified + " could not be sourced. " +
      "Verify against PhilHealth Circulars 2025-0017 and 2026-0025 before relying on it.";
    drawRulesBehind();

    byId("facility-name").value = state.facility.name || "";
    byId("facility-accreditation").value = state.facility.accreditationNumber || "";
    byId("facility-address").value = state.facility.address || "";
    byId("facility-notes").value = state.facility.notes || "";

    drawMembers();
    drawClaims();
    drawRules();
  }

  // A clinic running its own requirement file made from an older release does
  // not get new requirements by itself. Say which, since when, and offer to
  // add them; never change the file without being asked.
  function drawRulesBehind() {
    var host = byId("rules-behind");
    clear(host);
    var behind = state.rulesBehind || [];
    host.hidden = !behind.length;
    if (!behind.length) return;
    host.appendChild(el("strong", null, "Your own requirement set (" + state.rulesSource + ", version " +
      rules().version + ") lacks " + plural(behind.length, "requirement", "requirements") +
      " that the built-in set (" + state.shippedVersion + ") has. Claims are being checked without them."));
    var list = el("ul");
    behind.forEach(function (req) {
      list.appendChild(el("li", null, req.label + (req.from ? " — applies to encounters from " + req.from : "") +
        (req.source ? ". Source: " + req.source : "")));
    });
    host.appendChild(list);
    var button = el("button", "btn primary small", "Add these to my requirement set");
    button.type = "button";
    button.addEventListener("click", function () {
      api("POST", "/api/rules/adopt").then(function (result) {
        flash("Added " + plural(result.added, "requirement", "requirements") + ". Your file as it was is kept at " + result.backup + ".", "good");
        return refresh();
      }).catch(fail);
    });
    host.appendChild(button);
    host.appendChild(el("p", "hint", "Nothing already in your file changes, and a copy of the file as it is now is kept beside it."));
  }

  function refresh() {
    return api("GET", "/api/state").then(function (payload) {
      state = payload;
      paint();
    });
  }

  refresh().then(function () {
    if (!byId("claim-to").value) byId("claim-to").value = state.today;
    drawMemberForm(null);
  }).catch(function (err) {
    fail(err);
    flash("Could not reach the tool. Is it still running?", "bad");
  });
})();
