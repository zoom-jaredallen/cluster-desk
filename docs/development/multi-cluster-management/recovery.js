(() => {
  const app = document.querySelector("#app"),
    modal = document.querySelector("dialog");
  const button = (id, text, cl = "", attrs = "") =>
    `<button type="button" class="${cl}" data-do="${id}" ${attrs}>${text}</button>`;
  const link = (id, text) => button(id, text, "link");
  const action = (id, text) => button(id, text, "primary");
  const announce = (text) => (document.querySelector("#announce").textContent = text);
  const icon = (name, size = 17) =>
    `<svg width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">${deskSymbols[name]}</svg>`;
  const logo = `<div class="brand"><svg width="26" height="30" viewBox="0 0 28 32" aria-hidden="true"><path fill="#5ad6ef" d="M14 0 27 7.5 14 15 1 7.5z"/><path fill="#26abc7" d="M1 11l11.5 6.5V31L1 24.5z"/><path fill="#0e819d" d="m15.5 17.5 11.5-6.5v13.5L15.5 31z"/></svg>Cluster Desk</div>`;
  const tool = (id, i, label, cl = "") =>
    button(id, icon(i, 18), "tool " + cl, `title="${label}" aria-label="${label}"`);
  const theme = () => tool("theme", dark ? "Sun" : "Monitor", dark ? "Light mode" : "Dark mode");
  const mark = (text, tone = "info") => `<span class="status ${tone}">${text}</span>`;
  const details = (items) =>
    `<dl class="facts">${items.map(([key, val]) => `<div><dt>${key}</dt><dd>${val}</dd></div>`).join("")}</dl>`;
  const right = icon("ChevronRight", 15);
  const options = (values, current) =>
    Object.entries(values)
      .map(([k, v]) => `<option value="${k}" ${k === current ? "selected" : ""}>${v}</option>`)
      .join("");
  const cases = {
    normal: "Normal delivery",
    platform: "Missing ARM64",
    failure: "HTTP check fails",
    lost: "Lost acknowledgement",
    source: "Source changes",
    viewer: "Destination viewer",
    git: "Git and Flux",
    revoked: "Access revoked",
    changed: "Identity changed",
  };
  const digest = (v) =>
    ({ "1.7.9": "724b9ace", "1.7.10": "2a9fbd10", "1.7.11": "611bc04d", "1.7.12": "195ad2e3" })[v];
  const hash = (v) => (v === "Pending" ? "" : `<code>sha256:${digest(v)}…</code>`);
  const query = new URLSearchParams(location.search);
  let dark = query.has("dark"),
    s,
    collapsed = false;
  const target = "East · EA-73",
    scope = "EA-73/garden";
  const last = () => s.records.at(-1);
  const hidden = () => s.removed || ["revoked", "changed"].includes(s.mode);
  const git = () => s.mode === "git";
  const owner = () => (git() ? "Git and Flux" : "Standalone");
  const restoring = () => s.version === "1.7.9";
  const waiting = () => !!last() && !last().http;
  const done = () => last()?.http === 200;
  const failed = () => last()?.http === 503;
  const unknown = () => last()?.stage === "lost";
  const running = () => (unknown() ? "Pending" : s.running);
  const check = () => (waiting() ? "Verification pending" : done() ? "HTTP 200" : "HTTP 503");
  const tone = () => (waiting() ? "pending" : done() ? "ok" : "bad");
  const time = () => `10:${24 + s.records.length}:${String(s.tick % 60).padStart(2, "0")}`;
  const peer = () => (s.westUpdated ? "1.7.12" : "1.7.11");
  const limits = () =>
    s.version === "1.7.12"
      ? "West’s 1.7.12 only runs on AMD64. Choose 1.7.11 or restore 1.7.9."
      : !restoring() && !s.binding
        ? "Choose east-auth to keep East’s sign-in working."
        : "";
  function start(mode) {
    announce("");
    s = {
      mode: Object.hasOwn(cases, mode) ? mode : "normal",
      running: "1.7.10",
      version: mode === "platform" ? "1.7.12" : "1.7.11",
      binding: "east-auth",
      records: [],
      tick: 0,
      removed: false,
      westUpdated: false,
      signed: false,
    };
    render();
  }
  const glyph = (name, text) => icon(name) + text;
  const nav = (id, name, label) => button(id, glyph(name, label), id === "home" ? "active" : "");
  function rail() {
    return `<button class="skip" data-do="skip">Skip to current decision</button><aside class="rail">${logo}${button("clusters", icon("Network", 20) + `<div><small>Installations</small>${hidden() ? "1" : "2"} of 3 reporting</div>` + icon("ChevronDown", 15), "cluster")}
 <nav aria-label="Workspace"><h3>Fieldnotes</h3>${hidden() ? "" : nav("home", "Boxes", "Recovery")}${nav("find", "Search", "Find application")}
 <h3>Installations</h3>${hidden() ? "" : nav("identity", "Server", "East · EA-73")}${nav("west", "Server", "West · WE-41")}${nav("orchard", "Server", "Orchard · OR-06")}
 <h3>Review</h3>${nav("help", "FileCode2", "Recovery guide")}<a href="index.html${dark ? "?dark" : ""}">${glyph("LayoutGrid", "Compare designs")}</a></nav>
 <div class="session">${icon("LockKeyhole")}<div>Offline simulation<small>D · Recovery workspace</small></div></div></aside>`;
  }
  function header() {
    return `<header><div class="crumbs">${tool("clusters", "Network", "View installations", "mobile")}${tool("rail", "PanelLeft", "Toggle sidebar", "desktop")}
 <div class="trail">${link("clusters", "Clusters")}${hidden() ? "" : right + "Harbour · East" + right + "garden" + right + "<b>Fieldnotes</b>"}</div><b class="compact">${hidden() ? "Clusters" : target}</b></div>
 <div class="tools">${button("find", icon("Search") + "<span>Find application</span><kbd>/</kbd>", "search", 'aria-label="Find application"')}${theme()}${tool("refresh", "RefreshCw", "Refresh observations")}</div></header>`;
  }
  function heading() {
    return `<div class="context">${link("clusters", glyph("Network", "2 of 3 reporting · Orchard offline"))}${link("help", glyph("FileCode2", "Guide"))}</div>
 <div class="line heading"><div class="identity">${icon("Boxes", 44)}<div><div class="line"><h1>Fieldnotes</h1>${mark(check(), tone())}</div><p>Harbour · <b>${target}</b> · garden · ARM64</p></div></div>
 <div class="commands" role="group" aria-label="Fieldnotes tools"><div>${button("identity", glyph("PanelRight", "Inspector"))}${button("settings", glyph("SlidersHorizontal", "Settings"))}</div><div>${button("history", glyph("History", "History"))}${button("records", glyph("ListChecks", unknown() ? "Requests" : "Receipts"))}</div></div></div>`;
  }
  const bindings = () =>
    details([
      ["Replicas", "3"],
      ["Storage", "fast-ssd · notes-data"],
      ["Hostname", "east.example.test"],
      ["Certificate", "east-tls"],
      ["Secret reference", "east-auth"],
      ["Delivery", owner()],
    ]);
  function choice() {
    const restore = restoring(),
      bad = s.version === "1.7.12",
      missing = !restore && !s.binding;
    const reason = bad
      ? limits()
      : restore
        ? "Last healthy on East at 09:42. Restores the web image and keeps East’s data."
        : s.westUpdated
          ? "Use the pinned ARM64 image verified before West changed."
          : "West served 1.7.11 at 10:21. Its image also supports East’s ARM64 workers.";
    return `<section class="panel plan"><div class="pad">
 <div class="line"><h2 id="plan" tabindex="-1">${restore ? "Restore on East" : "Change release"}</h2>${link("proof", "Image details")}</div>
 <div class="vers"><div><small>Running on East</small><strong>${running()}</strong>${hash(running())}</div>${icon("ChevronRight", 22)}
 <div><label for="version">${restore ? "East · revision 41" : "From West · WE-41"}<span class="sr"> · Proposed release</span></label><select id="version" ${s.reversing ? "disabled" : ""} aria-describedby="compat" aria-invalid="${bad}"><optgroup label="West · WE-41">${options({ "1.7.11": "1.7.11", "1.7.12": "1.7.12" }, s.version)}</optgroup><optgroup label="Restore on East">${options({ "1.7.9": "1.7.9" }, s.version)}</optgroup></select>${hash(s.version)}</div></div>
 <div class="hint ${bad ? "bad" : "ok"}" id="compat">${icon(bad ? "TriangleAlert" : "CircleCheck", 18)}<div><b>${bad ? "ARM64 unavailable" : restore ? "Verified on East" : "ARM64 available"}</b><p>${reason}</p></div></div>
 <details class="retain" ${missing || s.open ? "open" : ""}><summary>${restore ? "Use East’s saved settings" : "Keep East’s settings"}<small>3 replicas · notes-data · ${missing ? "Secret required" : "east-auth"}</small></summary>
 ${restore ? bindings() : `<label for="binding">Local Secret reference</label><select id="binding" aria-describedby="local" aria-invalid="${missing}">${options({ "east-auth": "east-auth", "": "No binding" }, s.binding)}</select><p id="local" class="${missing ? "bad" : ""}">${missing ? limits() : "Only the reference is used. Values stay on East."}</p>${link("settings", "All running settings")}`}</details>
 </div><div class="actions">${s.reversing ? link("return", "Back to result") : link(restore ? "promote" : "restore", restore ? "Use West 1.7.11" : "Restore 1.7.9")}${button("review", restore ? "Review restore" : git() ? "Review proposal" : "Review promotion", "primary", limits() ? "disabled" : "")}</div></section>`;
  }
  function route() {
    const status = waiting()
      ? "Awaiting verification"
      : done()
        ? "Fieldnotes is available"
        : failed()
          ? "Route still unavailable"
          : "Fieldnotes is unavailable";
    return `<section class="panel pad route">
 <div class="line"><h2>${status}</h2>${link("identity", "Inspect East")}</div>
 <div class="evidence">${icon("Activity", 21)}<div><b>east.example.test</b><p>${waiting() ? "Check the route after rollout." : done() ? `Serving ${running()} · HTTP 200` : failed() ? "HTTP 503 after rollout · no version served" : "HTTP 503 since 10:18 · two minutes after revision 42"}</p></div></div>
 ${details([
   ["Ready Pods", unknown() ? "Unknown" : s.records.some((r) => r.rolled) ? "3 of 3" : "1 of 3"],
   ["Deployment", `garden / fieldnotes · 7bc1`],
   ["CPU available", "2.56 cores · 250m needed"],
   ["Delivery", owner()],
 ])}</section>`;
  }
  function history() {
    const events = [...s.records]
      .reverse()
      .map((r) => [
        r.when,
        r.http ? `${r.v} · HTTP ${r.http}` : `${r.v} requested`,
        link(r.id, (r.stage === "lost" ? "Request " : "Receipt ") + r.id),
        r.http === 200 ? "CircleCheck" : r.http ? "TriangleAlert" : "Clock3",
      ]);
    events.push(
      ["10:18", "HTTP 503", "First failed route check", "TriangleAlert"],
      ["10:16", "1.7.10 deployed", "Revision 42 · web image", "Layers"],
      ["09:42", "1.7.9 healthy", "Revision 41 · HTTP 200", "CircleCheck"],
    );
    return `<ol class="railtime">${events.map(([t, name, info, i], n) => `<li><time>${t}</time>${icon(i, 18)}<div><b class="${n === 0 && !waiting() ? tone() : ""}">${name}</b><small>${info}</small></div></li>`).join("")}</ol>`;
  }
  const stages = {
    lost: [
      "Acknowledgement lost",
      "Look up the original request on East. Sending it again could duplicate the change.",
      "Find receipt",
      "rollout",
    ],
    draft: [
      "Draft opened",
      "East still runs the previous release. The change needs a repository reviewer.",
      "Simulate approval",
      "approved",
    ],
    approved: [
      "Approved · awaiting merge",
      "The branch is approved. East has not changed.",
      "Simulate merge",
      "merged",
    ],
    merged: [
      "Merged · waiting for Flux",
      "Check whether Flux has applied the merged commit.",
      "Observe Flux",
      "rollout",
    ],
    rollout: [
      "Rollout pending",
      "Wait for three ready Pods before checking the public route.",
      "Check rollout",
      "route",
    ],
    route: [
      "3 of 3 Pods ready",
      "Verify the response and the version served by east.example.test.",
      "Check HTTP response",
      "result",
    ],
  };
  function receipt(r) {
    return details([
      ["Destination", scope],
      [r.stage === "lost" ? "Requested image" : "Web image", r.before + " → " + r.v],
      ["Delivery", r.git ? `PR #${r.pr} · ${r.commit || "Unmerged"}` : "Standalone"],
      ...(r.git ? [["Flux", r.synced ? "Applied " + r.commit : "Waiting"]] : []),
      ["Rollout", r.rolled ? "3 of 3 ready" : "Unverified"],
      ["Route", r.http ? `HTTP ${r.http} · ${r.http === 200 ? r.v : "no version served"}` : "Unchecked"],
    ]);
  }
  function result() {
    const r = last(),
      [text, body, next] = stages[r.stage] || [
        done() ? `${r.restore ? "Restored" : "Verified"} · HTTP 200` : "HTTP 503 · Restore available",
        done()
          ? `East is serving Fieldnotes ${r.v}. West and East’s data are unchanged.`
          : "The Pods are ready, but the route failed. Return to 1.7.9 with East’s saved settings.",
      ];
    return `<section class="panel pad result"><div class="line"><h2 id="result" tabindex="-1" class="${r.http ? tone() : ""}">${text}</h2>${link(r.id, (unknown() ? "Request " : "") + r.id)}</div><p>${target} · garden · ${r.v}</p><p>${body}</p>
 <div class="actions">${waiting() ? action("advance", next) : failed() ? action("reverse", "Review restore 1.7.9") : button("records", "View receipts")}${done() && !r.restore ? link("reverse", "Review restore 1.7.9") : ""}</div>${receipt(r)}</section>`;
  }
  function render(focus) {
    if (modal.open) modal.close();
    modal.replaceChildren();
    document.documentElement.classList.toggle("vm-dark", dark);
    app.classList.toggle("collapsed", collapsed);
    app.innerHTML =
      rail() +
      `<div class="page">${header()}<main>${
        hidden()
          ? `<section class="panel pad"><h1 tabindex="-1" id="blocked">${s.removed ? "East disconnected" : s.mode === "revoked" ? "Access revoked" : "Installation identity changed"}</h1><p>East’s observations and drafts have been cleared. ${s.mode === "changed" ? "Verify the replacement with the administrator before reconnecting." : "Ask the East administrator to restore access."}</p>${link("clusters", "View remaining clusters")}</section>`
          : `${heading()}<div class="split">${last() && !s.reversing ? result() : choice()}<div class="support">${route()}
 <section class="panel pad log"><div class="line"><h2>Release history</h2>${link("history", "View all")}</div>${history()}</section></div></div>
 <div class="line stamp"><small>${glyph("Clock3", "Observed " + time() + " · simulation time")}</small>${link("clusters", "Compare installations")}</div>`
      }</main>
 <footer><a href="index.html${dark ? "?dark" : ""}">${icon("LayoutGrid")} Designs</a><span>Offline simulation · ${cases[s.mode]}</span>${button("scenario", glyph("SlidersHorizontal", "Scenario"), "scenario")}${button("reset", glyph("RotateCcw", "Reset"))}</footer></div>`;
    if (focus) {
      const el = document.querySelector(focus);
      el?.focus({ preventScroll: true });
      el?.scrollIntoView({ block: focus === "#result" || focus === "#plan" ? "start" : "nearest" });
    }
  }
  function dialog(title, body, buttons = "", focus = "#title") {
    modal.innerHTML = `<h2 id="title" tabindex="-1">${title}</h2>${body}<div class="actions">${button("close", buttons ? "Cancel" : "Close")}${buttons}</div>`;
    if (!modal.open) modal.showModal();
    modal.scrollTop = 0;
    modal.querySelector(focus)?.focus({ preventScroll: true });
  }
  function fleet(search = false) {
    dialog(
      search ? "Find application" : "Installations",
      `<p>${hidden() ? 1 : 2} of 3 reporting. Orchard is offline. Only authorized results appear.</p>
 <label for="filter">Application, namespace, cluster or ID</label><input type="text" role="searchbox" id="filter" placeholder="Search installations">
 <div class="matches">${hidden() ? "" : button("east", `<b>Harbour · East · EA-73</b><small>garden / Fieldnotes · ${running()} · ${check()}</small><small>ARM64 · K3s 1.37.3 · 68% CPU requested</small>`)}
 ${button("west", `<b>Harbour · West · WE-41</b><small>garden / Fieldnotes · ${peer()} · HTTP 200</small><small>AMD64 · K3s 1.37.3 · 42% CPU requested</small>`)}
 ${button("orchard","<b>Orchard · OR-06</b><small>Offline since 09:51</small>")}</div><p id="empty" hidden>No matches. Clear the search to see all installations.</p>`,
      "",
      search ? "#filter" : "#title",
    );
  }
  function review() {
    if (limits() || waiting() || hidden() || (last() && !s.reversing)) return;
    if (!s.signed)
      return dialog(
        "Sign in to East",
        `<p>Harbour · EA-73 · east.example.test</p><p>West’s permissions stay on West. Use a separate simulated East session to review this ${restoring() ? "restore" : "promotion"}. No changes yet.</p>`,
        action("login", "Sign in to East"),
      );
    const verb = git() ? "Open proposal" : restoring() ? "Restore" : "Promote";
    dialog(
      verb + " " + s.version + " on East?",
      `<p>Fieldnotes · garden · EA-73 · Deployment 7bc1</p>
 <div class="reviewPair"><div><small>Running on East</small><b>${running()}</b></div>${right}<div><small>${restoring() ? "East · revision 41" : "From West · WE-41"}</small><b>${s.version}</b></div></div>
 <p>Only the web image changes. ARM64 · ${hash(s.version)}. ${git() ? "A draft requires approval, merge and Flux before rollout." : "This starts a rolling update. The route may be interrupted."}</p>
 <details><summary>Keep 3 replicas, notes-data and east-auth</summary>${bindings()}</details>
 <label for="confirm">Type <b>${scope}</b> to confirm the destination</label><input id="confirm" autocomplete="off" autocapitalize="off" spellcheck="false" aria-describedby="confirmHint"><p id="confirmHint" aria-live="polite">Check the installation ID and namespace.</p>`,
      (s.reversing ? "" : button("edit", "Edit")) +
        button("submit", verb + " " + s.version, "primary", "disabled"),
    );
  }
  function showResult() {
    render("#result");
    announce(`${last().id} · ${scope} · ${last().v} · ${document.querySelector("#result").textContent}`);
  }
  function submit() {
    if (!s.signed || modal.querySelector("#confirm")?.value !== scope || limits() || waiting() || hidden())
      return;
    s.signed = false;
    if (s.mode === "source" && !s.westUpdated && !restoring()) {
      s.westUpdated = true;
      render("#version");
      return dialog(
        "West changed during review",
        "<p>No change was sent. West now runs 1.7.12, which lacks ARM64 support. Review the pinned 1.7.11 image again or restore East’s last healthy release.</p>",
        action("retry", "Review pinned image"),
      );
    }
    const n = s.records.length;
    s.records.push({
      id: "P-" + (844 + n),
      pr: 81 + n,
      when: "10:" + (25 + n),
      git: git(),
      before: s.running,
      v: s.version,
      restore: restoring(),
      stage: git() ? "draft" : s.mode === "lost" && !n ? "lost" : "rollout",
    });
    s.reversing = false;
    s.tick = 0;
    showResult();
  }
  function advance() {
    const r = last();
    r.stage = stages[r.stage][3];
    if (r.stage === "merged") r.commit = "8fa31b" + s.records.length;
    if (r.stage === "rollout" && r.git) r.synced = true;
    if (r.stage === "route") {
      r.rolled = true;
      s.running = r.v;
    }
    if (r.stage === "result") r.http = s.mode === "failure" && !r.restore ? 503 : 200;
    showResult();
  }
  function act(key) {
    const record = s.records.find((r) => r.id === key);
    if (record)
      return dialog(
        (record.stage === "lost" ? "Request " : "Receipt ") +
          key +
          " · " +
          (record.restore ? "Restore" : "Promotion"),
        `<p>Fieldnotes · ${target} · ${record.when}</p>${receipt(record)}<p>${record.stage === "lost" ? "Acceptance unknown. Find the receipt on East before retrying. Requested settings" : record.rolled ? "Retained settings" : "Planned settings"} · 3 replicas, notes-data and east-auth.</p>`,
      );
    switch (key) {
      case "close":
        return modal.close();
      case "rail":
        collapsed = !collapsed;
        return render('[data-do="rail"]');
      case "theme":
        dark = !dark;
        document.documentElement.classList.toggle("vm-dark", dark);
        document.querySelector('[data-do="theme"]').outerHTML = theme();
        document.querySelectorAll("a").forEach((a) => (a.href = dark ? "index.html?dark" : "index.html"));
        return document.querySelector('[data-do="theme"]').focus();
      case "refresh":
        s.tick++;
        if (!hidden())
          document.querySelector(".stamp small").innerHTML = glyph(
            "Clock3",
            "Observed " + time() + " · simulation time",
          );
        return announce("Observations refreshed at " + time());
      case "find":
        return fleet(true);
      case "clusters":
        return fleet();
      case "east":
      case "home":
      case "skip":
        modal.close();
        return (
          document.querySelector("#version:enabled") ?? document.querySelector("#result,#plan,#blocked")
        ).focus();
      case "orchard":
        return dialog(
          "Orchard · OR-06",
          "<p>Offline since 09:51. Its applications and capacity are excluded until it reconnects. Refresh observations to check again.</p>",
          button("clusters", "All installations"),
        );
      case "west":
        return dialog(
          "Harbour · West · WE-41",
          `<p>Read-only source · west.example.test</p>${details([
            ["Fieldnotes", "garden / 92ae"],
            ["Running", peer()],
            ["Route", "HTTP 200 · 2 of 2 ready"],
            ["Host", "AMD64"],
            ["Images", "1.7.11 · AMD64 and ARM64<br>1.7.12 · AMD64 only"],
          ])}<p>Inspecting West keeps any local draft on its original installation.</p>`,
          button("clusters", "All installations"),
        );
      case "settings":
        return dialog(
          "Running settings · East",
          bindings() +
            "<p>Only the image changes. No storage contents or Secret values move between installations.</p>",
        );
      case "identity":
        return dialog(
          "Harbour · East · EA-73",
          details([
            ["Verified origin", "east.example.test"],
            ["Deployment", "garden / fieldnotes · 7bc1"],
            ["Workers", "ARM64 · 2 of 3 ready"],
            ["Observed", time()],
            ["Access", s.signed ? "East administrator" : "Read only"],
          ]),
          button("disconnect", "Disconnect East"),
        );
      case "disconnect":
        return dialog(
          "Disconnect East?",
          "<p>Remove its observations, draft and receipt copies here. Accepted operations continue on East.</p>",
          action("forget", "Disconnect"),
        );
      case "forget":
        announce("");
        s = { mode: s.mode, removed: true, records: [], tick: 0, westUpdated: s.westUpdated };
        return render("#blocked");
      case "help":
        return dialog(
          "Recovery guide",
          `<h3>Which version should I use?</h3><p>Promote a release tested on another installation when the image supports the destination’s workers. Restore a previously healthy local version to undo an image change. Neither action restores data.</p>
 <h3>How do I verify recovery?</h3><p>Sign in separately at the destination. Check the installation ID and namespace before confirming. Wait for ready Pods, then verify HTTP 200 and the served version. If the response is lost, look up the receipt before retrying.</p>
 <h3>Keyboard and simulation</h3><p>Use the first Tab stop to skip to the current decision. Press / to search, Tab to move and Escape to close. Scenario starts a fresh rehearsal. This study uses fictional data and never contacts a cluster.</p>`,
        );
      case "history":
        return dialog("Release history · East", history());
      case "records":
        return dialog(
          unknown() ? "Pending request · East" : "Receipts · East",
          s.records.length
            ? [...s.records]
                .reverse()
                .map((r) =>
                  button(r.id, `${r.id} · ${r.v} · ${r.http ? "HTTP " + r.http : stages[r.stage][0]}`),
                )
                .join("")
            : "<p>No requests yet. Accepted changes and their HTTP checks will appear here.</p>",
        );
      case "proof":
        return dialog(
          "Image details",
          details([
            ["Web image", s.version],
            ["Source", restoring() ? "EA-73 · revision 41" : "WE-41 · 92ae"],
            ["Index", hash(s.version)],
            [
              "ARM64 image",
              s.version === "1.7.12" ? "Unavailable" : restoring() ? "sha256:438af832…" : "sha256:22817bed…",
            ],
          ]) +
            `<p>Shortened example digests. The index identifies the release. ${s.version === "1.7.12" ? "East cannot run this release. Choose 1.7.11 or restore 1.7.9." : "East would use the ARM64 image."}</p>`,
        );
      case "promote":
      case "restore":
        s.version = key === "restore" ? "1.7.9" : "1.7.11";
        s.signed = false;
        render("#version");
        return announce(document.querySelector("#compat").textContent);
      case "reverse":
        s.signed = false;
        s.version = "1.7.9";
        s.reversing = true;
        render("#plan");
        return review();
      case "edit":
        modal.close();
        return document.querySelector(s.reversing ? "#plan" : "#version")?.focus();
      case "review":
      case "retry":
        return review();
      case "login":
        if (s.mode === "viewer")
          return dialog(
            "Viewer access on East",
            "<p>Only an East administrator can approve this change. Ask the administrator of EA-73 to review it. Nothing was sent.</p>",
          );
        s.signed = true;
        return review();
      case "submit":
        return submit();
      case "advance":
        return advance();
      case "scenario":
        return dialog(
          "Scenario",
          `<label for="case">Rehearsal</label><select id="case">${options(cases, s.mode)}</select><p>Starting a scenario clears this draft and all simulated receipts.</p>`,
          action("start", "Start scenario"),
        );
      case "reset":
        return dialog(
          "Reset rehearsal?",
          "<p>Clear the draft and receipts and restart normal delivery.</p>",
          action("normal", "Reset rehearsal"),
        );
      case "start":
      case "normal":
        start(key === "start" ? modal.querySelector("#case").value : "normal");
        return document.querySelector("#plan,#blocked").focus();
      case "return":
        s.reversing = false;
        s.signed = false;
        return showResult();
    }
  }
  document.addEventListener("click", (e) => {
    const key = e.target.closest("button")?.dataset.do;
    if (key) act(key);
  });
  document.addEventListener("keydown", (e) => {
    if (
      e.key === "/" &&
      !modal.open &&
      !e.metaKey &&
      !e.ctrlKey &&
      !e.altKey &&
      !e.target.matches("select,input")
    ) {
      e.preventDefault();
      fleet(true);
    }
  });
  document.addEventListener("change", (e) => {
    const id = e.target.id;
    if (id !== "version" && id !== "binding") return;
    s[id] = e.target.value;
    s.open = !!document.querySelector(".retain[open]");
    s.signed = false;
    render("#" + id);
    announce(limits() || document.querySelector("#compat").textContent);
  });
  modal.addEventListener("input", (e) => {
    const { id, value } = e.target;
    if (id === "filter") {
      const rows = modal.querySelectorAll(".matches>*");
      rows.forEach(
        (row) => (row.hidden = !row.textContent.toLowerCase().includes(value.trim().toLowerCase())),
      );
      modal.querySelector("#empty").hidden = [...rows].some((row) => !row.hidden);
    }
    if (id === "confirm") {
      const valid = value === scope;
      modal.querySelector('[data-do="submit"]').disabled = !valid;
      const hint = modal.querySelector("#confirmHint");
      hint.textContent = valid
        ? "East · garden confirmed."
        : scope.startsWith(value)
          ? "Check the installation ID and namespace."
          : "Wrong destination. Enter EA-73/garden.";
      hint.className = valid ? "ok" : scope.startsWith(value) ? "" : "bad";
    }
  });
  start(query.get("case"));
})();
