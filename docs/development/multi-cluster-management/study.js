// These stand-alone studies share one synthetic incident. Navigation never replays a task.
(() => {
  const app = document.querySelector("#app"),
    modal = document.querySelector("dialog");
  const entry = document.body.dataset.view;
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
  const studies = {
    recovery: [
      "D",
      "Recovery workspace",
      "Activity",
      "Recover Fieldnotes on East",
      "See the failing route beside the proposed fix. Verify delivery and reopen either receipt after a restore.",
    ],
    fleet: [
      "A",
      "Cluster overview",
      "Server",
      "Find the affected installation",
      "Start with availability, architecture and capacity. Select the unhealthy cluster and inspect its incident.",
    ],
    compare: [
      "B",
      "Application comparison",
      "Boxes",
      "Compare two installations",
      "See both copies of Fieldnotes together. Check what changes on East and what stays local.",
    ],
    history: [
      "C",
      "Release history",
      "History",
      "Recover from a failed release",
      "Trace the outage to a rollout. Choose a verified fix from West or restore the last healthy release on East.",
    ],
  };
  const cfg = new URLSearchParams(location.search);
  let dark = cfg.has("dark"),
    s,
    opener;
  const title = (text, extra = "") => `<div class="line"><h2>${text}</h2>${extra}</div>`;
  const mark = (text, tone = "info") => `<span class="status ${tone}">${text}</span>`;
  const note = (head, desc, control = "", tone = "warn") =>
    `<div class="message ${tone}">${icon(tone === "good" ? "CircleCheck" : tone === "neutral" ? "Activity" : "TriangleAlert", 19)}<div><strong>${head}</strong><div>${desc}</div></div>${control}</div>`;
  const details = (items) =>
    `<dl class="facts">${items.map(([key, val]) => `<div><dt>${key}</dt><dd>${val}</dd></div>`).join("")}</dl>`;
  const pane = (head, body, control = "") =>
    `<section class="panel pad">${title(head, control)}${body}</section>`;
  const right = icon("ChevronRight", 15);
  const tabs = {
    fleet: ["Server", "Clusters"],
    compare: ["Boxes", "Compare"],
    history: ["History", "History"],
  };
  const sites = [
    ["East", "EA-73", "ARM64", "east.example.test", "Deployment 7bc1"],
    ["West", "WE-41", "AMD64", "west.example.test", "Deployment 92ae"],
    ["Orchard", "OR-06", "Unknown", "orchard.example.test", ""],
  ];
  const locationName = (i) => (i === 2 ? "Orchard" : "Harbour · " + sites[i][0]);
  const full = (i) => locationName(i) + " · " + sites[i][1];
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
  function init(mode = "normal") {
    s = {
      view: entry,
      site: 0,
      mode,
      prior: [],
      version: mode === "platform" ? "1.7.12" : "1.7.11",
      binding: "east-auth",
      phase: "incident",
      refresh: 0,
      scope: "all",
      reverse: false,
      signed: false,
      removed: false,
      records: [],
      filter: "",
      id: 0,
    };
    paint();
  }
  const hidden = () => s.removed || ["revoked", "changed"].includes(s.mode);
  const healthy = () => ["verified", "restored"].includes(s.phase);
  const problem = () => s.phase === "incident" || s.phase === "failed";
  const latest = () => s.records.at(-1);
  const installed = () =>
    s.phase === "lost"
      ? "Pending"
      : ["verify", "failed", "verified", "restored"].includes(s.phase)
        ? latest().v
        : latest()?.before || "1.7.10";
  const owner = () => (s.mode === "git" ? "Flux" : "Standalone");
  const chosen = () => (s.reverse ? "1.7.9" : s.version);
  const stamp = () => (s.refresh ? "10:24:" + String(s.refresh % 60).padStart(2, "0") : "10:24:00");
  const state = () =>
    healthy()
      ? mark(s.phase === "restored" ? "Restored" : "Healthy", "ok")
      : problem()
        ? mark("Degraded", "bad")
        : mark("In progress", "pending");
  const badge = (i) => (i === 2 ? mark("Offline", "pending") : i ? mark("Healthy", "ok") : state());
  const goText = (key) =>
    tabs[key]?.[1] || { adjust: "Destination", review: "Review", receipt: "Delivery" }[key];
  const digest = (v) =>
    ({ "1.7.9": "724b9ace", "1.7.10": "2a9fbd10", "1.7.11": "611bc04d", "1.7.12": "195ad2e3" })[v];
  const hash = (v) => (v === "Pending" ? "" : `<code>sha256:${digest(v)}…</code>`);
  const trail = (...words) => words.join(" " + right + " ");
  function gallery() {
    document.title = "Milestone 8 · Compare designs";
    return `<div class="book"><header>${logo}${theme()}</header><main>
 <div class="intro"><h1>Multi-cluster management</h1><p>Fieldnotes is returning HTTP 503. Two clusters share the name Harbour. Find the failing copy, choose a compatible release and verify the response.</p></div>
 <div class="studies">${Object.entries(studies)
   .map(
     ([k, [letter, name, , prompt, body]]) =>
       `<a class="panel choice" href="${k}.html${dark ? "?dark" : ""}"><img src="${k}.png" alt=""><div><h2>${letter} · ${name}</h2><h3>${prompt}</h3><p>${body}</p><strong>Open design ${letter} ${right}</strong></div></a>`,
   )
   .join("")}</div>
 <section class="panel pad"><h2>Try the same incident in each design</h2>
 <ol><li>Identify the failing installation by region and ID. Orchard is offline. The other two installations remain available.</li>
 <li>Compare the running image with West’s verified release. Select 1.7.12 to see the architecture conflict, then choose 1.7.11. Keep East’s bindings.</li>
 <li>Review and confirm at the destination. Check the served version. Use <b>Scenario</b> to practise a failed HTTP check and restore the known-good release.</li></ol>
 <p>Offline simulation with fictional data. Opening a design starts a fresh session. Reset clears its draft and history.</p></section></main></div>`;
  }
  function rail() {
    const group = (name, items) =>
      `<h3>${name}</h3>` +
      items
        .map(([ico, label, key]) =>
          key
            ? button(key, icon(ico, 15) + label, key === s.view ? "active" : "")
            : `<span aria-disabled="true" title="Outside this study">${icon(ico, 15)}${label}</span>`,
        )
        .join("");
    return (
      logo +
      button(
        "switch",
        icon("Network", 20) +
          `<div><small>Installation</small>${s.scope === "all" ? "All clusters" : full(+s.scope)}</div>` +
          icon("ChevronDown", 14),
        "cluster",
      ) +
      `<nav aria-label="Workspace">` +
      group("Workspace", [
        ["LayoutDashboard", "Dashboard"],
        ["LayoutGrid", "Apps"],
        ["Server", "Clusters", "fleet"],
        ["Star", "Favourites"],
        ["History", "Activity", "history"],
      ]) +
      group("Compute", [
        ["Monitor", "Virtual machines"],
        ["Boxes", "Workloads"],
        ["Layers", "Application stacks", "compare"],
        ["Workflow", "Promotions", "log"],
        ["Server", "Host nodes"],
      ]) +
      group("Storage", [
        ["HardDrive", "Disks"],
        ["Database", "Volumes and claims"],
        ["Camera", "Volume snapshots"],
        ["ChartNoAxesCombined", "Longhorn"],
      ]) +
      `</nav><div class="session">${icon("LockKeyhole")}<div>Offline simulation<small>${studies[entry][0]} · ${studies[entry][1]}</small></div></div>`
    );
  }
  function shell() {
    const work = !tabs[s.view],
      current = hidden()
        ? "Clusters"
        : work
          ? "Fieldnotes"
          : s.view === "fleet"
            ? "Clusters"
            : s.view === "history"
              ? "Release history"
              : "Fieldnotes";
    const context = hidden()
      ? "East unavailable"
      : s.scope !== "all" && s.view === "fleet"
        ? full(s.site)
        : work
          ? "Harbour · East · EA-73 / garden"
          : s.view === "fleet"
            ? "2 of 3 reporting · Updated " + stamp()
            : s.view === "history"
              ? "Fieldnotes · garden · East · EA-73"
              : "Deployment · garden · Two installations";
    const titleIcon = work ? "Workflow" : tabs[s.view][0];
    const back = s.prior.at(-1);
    return `<aside class="rail">${rail()}</aside><div class="page">
 <header><div class="crumbs">${tool("collapse", "PanelLeft", "Toggle navigation", "desktop")}${tool("menu", "PanelLeft", "Navigation", "mobile")}${tool("designs", "Ellipsis", "Compare designs", "desktop")}<div class="trail">${icon("LayoutDashboard", 15)} ${trail("Clusters", work ? "East · EA-73" : "Workspace", "<b>" + (work ? goText(s.view) : current) + "</b>")}</div></div>
 <div class="tools">${button("search", icon("Search") + "<span>Search</span><kbd>⌘ K</kbd>", "search", 'aria-label="Search"')}${theme()}${button("switch", (s.scope === "all" ? "All clusters" : sites[+s.scope][0]) + icon("ChevronDown", 15), "scope")}${tool("refresh", "RefreshCw", "Refresh status")}</div></header>
 <main tabindex="-1"><div class="context">${link(back ? "back" : "designs", icon("ArrowLeft", 16) + (back ? "Back to " + goText(back) : "Compare designs"))}${link("inspect", icon("PanelRight", 16) + " Inspector")}</div>
 <div class="line heading"><div class="identity">${icon(titleIcon, 45)}<div><div class="line"><h1>${current}</h1>${hidden() ? "" : s.view === "fleet" ? (s.scope === "all" ? mark("Partial", "pending") : badge(s.site)) : work ? mark(goText(s.view)) : state()}</div><p>${context}</p></div></div>
 <div class="commands" role="group" aria-label="Cluster actions"><div>${tool("switch", "Network", "Switch cluster")}${tool("log", "ListChecks", "Promotion receipts")}</div><div>${tool("settings", "SlidersHorizontal", "Simulation settings")}${tool("more", "Ellipsis", "More actions")}</div></div></div>
 ${
   work
     ? `<div class="steps">${trail(...["adjust", "review", "receipt"].map((k) => (k === s.view ? "<strong>" + goText(k) + "</strong>" : goText(k))))}</div>`
     : `<div class="sections" role="tablist" aria-label="Workspace views">${Object.entries(tabs)
         .map(([key, [ico, n]]) =>
           button(
             key,
             icon(ico) + n,
             "",
             `id="tab-${key}" role="tab" aria-controls="view" aria-selected="${s.view === key}" tabindex="${s.view === key ? 0 : -1}" ${key === s.view ? 'aria-current="page"' : ""}`,
           ),
         )
         .join("")}</div>`
 }
 <div id="view" ${work ? "" : 'role="tabpanel" aria-labelledby="tab-' + s.view + '"'}>${content()}</div></main>
 <footer>${button("log", icon("ListChecks") + `Receipts · ${hidden() ? 0 : s.records.length}`, "recent")}<span>Design ${studies[entry][0]} · Simulation</span>${button("settings", "Scenario" + icon("ChevronUp", 15), "scenario")}${button("reset", icon("RotateCcw", 15) + "Reset")}</footer></div>`;
  }
  function content() {
    if (hidden())
      return (
        note(
          s.removed
            ? "East disconnected"
            : s.mode === "revoked"
              ? "East access revoked"
              : "East installation ID changed",
          "East’s results, drafts and local receipts are cleared. Its workloads continue independently.",
          button("settings", "Choose scenario"),
        ) +
        pane("Available installations", locationRows([1, 2])) +
        (s.site ? siteDetail(s.site) : "")
      );
    if (s.scope !== "all" && s.view === "fleet") return locationRows([s.site]) + siteDetail(s.site);
    if (!tabs[s.view]) return s.view === "receipt" ? receipt() : plan();
    return { fleet, compare, history }[s.view]();
  }
  function meter(v) {
    return `<div class="meter"><span style="width:${v}%"></span></div>`;
  }
  function locationRows(ids) {
    return `<div class="peers"><div class="labels"><span>Installation</span><span>Health</span><span>Platform</span><span>Ready nodes</span><span>CPU requested</span><span>Last contact</span></div>${ids
      .map((i) => {
        const offline = i === 2;
        return button(
          "site-" + i,
          `<span class="siteName">${icon(i === 2 ? "Server" : "Boxes", 22)}<span><b>${locationName(i)}</b><small>${sites[i][1]} · ${sites[i][3]}</small></span></span><span>${badge(i)}</span><span>${offline ? "—" : sites[i][2]}<small>${offline ? "Unavailable" : "K3s 1.37.3"}</small></span><span data-label="Ready nodes">${offline ? "—" : i ? "3 of 3" : "2 of 2"}</span><span data-label="CPU requested">${offline ? "—" : (i ? "42%" : "68%") + meter(i ? 42 : 68)}</span><span data-label="Last contact">${offline ? "09:51" : stamp()}</span>`,
          "peer",
          `aria-pressed="${i === s.site}"`,
        );
      })
      .join("")}</div>`;
  }
  function siteDetail(i) {
    if (i === 2)
      return note(
        "Orchard is offline",
        "Last contact at 09:51. No resource counts or actions are available.",
        button("retry", "Retry connection"),
      );
    const live = i || healthy(),
      pending = !i && !problem() && !healthy();
    return `<div class="parts selectedSite" tabindex="-1" role="region" aria-label="Selected installation">${pane(
      locationName(i),
      details([
        ["Installation ID", sites[i][1]],
        ["Available CPU", i ? "6.96 cores" : "2.56 cores"],
        ["Free memory", i ? "12.8 GiB" : "4.2 GiB"],
        ["Visible scope", "garden · Read only"],
      ]),
      link("identity", "View identity"),
    )}
 ${pane(
   "Fieldnotes",
   `<div class="line summary"><div><b>${i ? "1.7.11" : installed()}</b><small>garden · ${sites[i][4]}</small></div>${badge(i)}</div>
 <p>${pending ? phases[s.phase][1] : live ? "All replicas are ready. The route returned HTTP 200." : failureText()}</p>
 <div class="actions finish">${link("history", "East history")}${action("compare", "Compare releases")}</div>`,
   pending ? mark("Checking") : mark(live ? "HTTP 200" : "HTTP 503", live ? "ok" : "bad"),
 )}</div>`;
  }
  function failureText() {
    if (s.phase === "failed") return "The new Pods are ready, but the route still returns HTTP 503.";
    return "One of three Pods is ready. The public route started returning HTTP 503 after the 10:16 rollout.";
  }
  function fleet() {
    return `<section class="panel pad fleet">${title("Installations", button("search", icon("Search", 16) + " Find application"))}
 ${locationRows([0, 1, 2])}<div class="footnote">${icon("Clock3", 15)} Orchard is offline. Results cover East and West only.</div></section>${siteDetail(s.site)}`;
  }
  const rows = (data, heads) =>
    `<table><thead><tr>${heads.map((a) => `<th scope="col">${a}</th>`).join("")}</tr></thead><tbody>${data.map(([n, a, b]) => `<tr><th scope="row">${n}</th><td>${a}</td><td>${b}</td></tr>`).join("")}</tbody></table>`;
  const values = () =>
    rows(
      [
        [
          "Version",
          `<b class="version">${installed()}</b>${hash(installed())}`,
          `<b class="version">${chosen()}</b>${hash(chosen())}`,
        ],
        [
          "Platform",
          "ARM64",
          chosen() === "1.7.12" ? mark("AMD64 only", "bad") : s.reverse ? "ARM64" : "AMD64 + ARM64",
        ],
        ["Replicas", "3", "3 · retained"],
        ["Storage", "fast-ssd", "fast-ssd · retained"],
        ["Host", "east.example.test", "east.example.test"],
        ["Secret", "east-auth", s.binding || mark("Missing", "bad")],
      ],
      ["Field", "East · Running", s.reverse ? "East · Restore" : "East · Proposed"],
    );
  function nextAction() {
    return s.phase === "incident" ? action("fix", "Prepare promotion") : action("receipt", "View receipt");
  }
  function compare() {
    const good = healthy(),
      live = good || s.phase === "failed",
      pending = !problem() && !good;
    return `<div class="parts wide comparison">
 ${pane(
   "Fieldnotes in garden",
   rows(
     [
       [
         "Release",
         `<b class="version">1.7.11</b>${hash("1.7.11")}<small>AMD64 + ARM64</small>`,
         `<b class="version">${installed()}</b>${hash(installed())}`,
       ],
       ["Health", badge(1), state()],
       ["Ready Pods", "2 of 2", pending ? "Checking" : live ? "3 of 3" : "1 of 3"],
       ["Route", "HTTP 200", pending ? "Checking" : good ? "HTTP 200" : mark("HTTP 503", "bad")],
       ["Node type", "AMD64", "ARM64"],
       ["Owner", "Standalone", owner()],
       ["Revision", "r38", pending ? "Checking" : s.phase === "incident" ? "r42" : "r" + (42 + s.id)],
     ],
     ["Field", "West · WE-41", "East · EA-73"],
   ),
   link("identity", "Identities"),
 )}
 <div class="stack">${pane(
   good ? "Verified on East" : "Harbour · East",
   `<p class="lead">${good ? "Fieldnotes is serving the verified version." : pending ? phases[s.phase][1] : failureText()}</p>
 <div class="proposal"><div>Running<strong>${installed()}</strong></div>${icon("ChevronRight", 22)}<div>${good ? "Served" : pending ? "Requested" : s.phase === "failed" ? "Recovery" : "Verified on West"}<strong>${good ? installed() : pending ? latest().v : s.phase === "failed" ? "1.7.9" : "1.7.11"}</strong></div></div>
 <p>${good ? "Both the image and route checks passed." : "Only the web image changes. East keeps its local settings."}</p><div class="finish actions">${link("history", "View rollout")}${nextAction()}</div>`,
   mark("EA-73"),
 )}
 ${pane(
   "Destination settings",
   details([
     ["Storage", "fast-ssd · notes-data"],
     ["Host", "east.example.test"],
     ["Certificate", "east-tls"],
     ["Secret reference", "east-auth"],
   ]),
 )}</div></div>
 <div class="footnote">${icon("Clock3", 16)} East and West checked at ${stamp()}. Orchard is offline.</div>`;
  }
  const event = (time, head, desc, tone = "") =>
    `<li class="event"><time>${time}</time>${icon(tone === "bad" ? "TriangleAlert" : tone === "ok" ? "CircleCheck" : "Clock3", 18)}<div><strong class="${tone}">${head}</strong><p>${desc}</p></div></li>`;
  function history() {
    return `<div class="parts">${pane(
      "Harbour · East",
      `<ol class="events">
 ${s.records
   .slice()
   .reverse()
   .map((x) => event(x.at, x.v + " · " + x.result, "Receipt " + x.id, x.result === "Verified" ? "ok" : ""))
   .join("")}
 ${event("10:18", "Route returned HTTP 503", "Only one of three endpoints was ready.", "bad")}
 ${event("10:16", "1.7.10 deployed", "Revision 42 changed the web image.")}
 ${event("09:42", "1.7.9 verified", "Revision 41 served HTTP 200 with three ready endpoints.", "ok")}</ol>`,
      mark("EA-73"),
    )}
 <div class="stack">${pane(
   healthy() ? "Recovery verified" : "Recovery options",
   `<p class="lead">${healthy() ? "Fieldnotes is serving " + installed() + " on East." : "East · EA-73 / garden / Fieldnotes"}</p>
 <div class="releaseOption"><div><b>${latest() ? latest().v + " · " + (latest().reverse ? "Restore on East" : "Promotion from West") : "1.7.11 · Promote from West"}</b><small>${latest() ? latest().id + " · " + latest().result : "Verified at 10:21 · AMD64 + ARM64"}</small></div>${nextAction()}</div>
 ${!healthy() && problem() ? `<div class="releaseOption"><div><b>1.7.9 · Restore on East</b><small>Last healthy release · Data compatible</small></div>${button("restore", "Review restore")}</div>` : ""}
 <p class="footnote">East keeps its local settings.</p>`,
 )}
 ${pane(
   "Delivery owner",
   details([
     ["Installation", "Harbour · East · EA-73"],
     ["Owner", owner()],
     ["Traffic", "east.example.test"],
   ]),
   link("compare", "Compare with West"),
 )}</div></div>`;
  }
  function reason() {
    if (s.mode === "viewer")
      return "Your session on East is read-only. A source administrator cannot approve a destination change.";
    if (s.mode === "source" && !s.reverse)
      return "West has a newer revision. Refresh the source and review again.";
    if (chosen() === "1.7.12") return "1.7.12 only runs on AMD64. Choose 1.7.11 for East’s ARM64 workers.";
    if (!s.binding) return "Choose an existing Secret on East. Source credentials cannot be copied.";
    return "";
  }
  function plan() {
    const review = s.view === "review",
      why = reason(),
      v = chosen();
    return `${why ? note("Change blocked", why, s.mode === "source" && !s.reverse ? button("renew", "Refresh source") : "") : ""}
 <div class="parts wide">${pane("Fieldnotes · web", values(), link("hash", "Image digests"))}
 <div class="stack">${pane(
   review ? "Confirm on East" : s.reverse ? "Restore on East" : "Promote to East",
   `<p class="lead"><strong>Harbour · East · EA-73</strong><br>east.example.test / garden / Fieldnotes</p>
 ${!review && !s.reverse ? `<label>Verified release on West<select id="version">${options({ "1.7.11": "1.7.11 · AMD64 + ARM64", "1.7.12": "1.7.12 · AMD64 only" }, s.version)}</select></label><label>Secret on East<select id="binding">${options({ "east-auth": "east-auth", "": "Choose a binding" }, s.binding)}</select></label>` : ""}
 ${details([
   ["Source", s.reverse ? "East · Revision 41" : "West · WE-41"],
   [
     "Authority",
     s.signed ? (s.mode === "viewer" ? "East viewer" : "East administrator") : "Sign-in required",
   ],
   ["Delivery", owner()],
   ["ARM64 manifest", v === "1.7.12" ? mark("Missing", "bad") : mark("Verified", "ok")],
 ])}
 <p class="footnote">${s.reverse ? "Only the image will be restored. Application data will remain unchanged." : "Only the image will change. No credentials or volume contents move between clusters."}</p>
 ${review ? `<label>Type <b>EA-73/garden</b> to confirm<input id="confirm" autocomplete="off" spellcheck="false"></label>` : ""}
 <div class="actions finish">${button("cancel", "Cancel")}${review ? button("adjust", "Edit") : ""}${!s.signed ? action("login", "Sign in to East") : button(review ? "submit" : "review", review ? (s.mode === "git" ? "Create draft PR" : s.reverse ? "Restore image" : "Promote release") : "Review change", "primary", review || why ? "disabled" : "")}</div>`,
 )}
 ${pane(
   "Destination checks",
   details([
     ["Available CPU", "2.56 cores"],
     ["Required for rollout", "250m"],
     ["Registry access", "Verified"],
     ["Data compatibility", "Verified"],
   ]),
 )}</div></div>`;
  }
  const phases = {
    draft: ["Draft PR opened", "Approval is still required.", "Approve and merge", "merged"],
    merged: [
      "Merged · Waiting for Flux",
      "The cluster has not observed the commit yet.",
      "Observe Flux",
      "flux",
    ],
    flux: ["Flux observed the change", "Check the Deployment separately.", "Check rollout", "verify"],
    lost: [
      "Acknowledgement lost",
      "Check the existing request before trying anything else.",
      "Find existing receipt",
      "verify",
    ],
    verify: [
      "Rollout complete",
      "Three endpoints are ready. The served release still needs verification.",
      "Check HTTP response",
      "verified",
    ],
    failed: [
      "HTTP 503 after rollout",
      "The web image changed but the route is failing. Restore East’s last healthy release.",
    ],
    restored: ["Previous release restored", "HTTP 200 · Fieldnotes 1.7.9 served on East."],
    verified: ["Release verified", "HTTP 200 · Fieldnotes 1.7.11 served on East."],
  };
  function receipt() {
    const [head, body, cta] = phases[s.phase];
    return (
      note(
        head,
        body,
        cta
          ? action("advance", cta)
          : s.phase === "failed"
            ? action("restore", "Review restore")
            : button("history", "View history"),
        healthy() ? "good" : s.phase === "failed" ? "warn" : "neutral",
      ) +
      `<div class="parts">
 ${pane(
   "Fieldnotes · East",
   details([
     ["Installation", full(0)],
     ["Namespace", "garden"],
     ["Requested", latest().v],
     ["Running", installed()],
     ["Owner", owner()],
     ["Operation", s.records.at(-1).id],
   ]),
   link("log", "All receipts"),
 )}
 ${pane(
   "Verification",
   `<ol class="events">${(s.mode === "git" ? ["Approval", "Merge", "Flux"] : [])
     .concat(["Image", "Endpoints", "HTTP route"])
     .map((label, i) => {
       let stage = ["draft", "merged", "flux"].indexOf(s.phase),
         done =
           healthy() || (label !== "HTTP route" && s.phase !== "lost" && (stage < 0 || i < [0, 2, 3][stage]));
       return event(
         done ? "Passed" : s.phase === "failed" ? "Failed" : "Pending",
         label,
         label === "HTTP route"
           ? healthy()
             ? "200 · " + installed()
             : s.phase === "failed"
               ? "503 · No healthy response"
               : "Verify at east.example.test"
           : label === "Image" && done
             ? "ARM64 · " + installed()
             : "",
         done ? "ok" : s.phase === "failed" ? "bad" : "",
       );
     })
     .join("")}</ol>`,
 )}
 </div>`
    );
  }
  function show(name, body) {
    opener = document.activeElement;
    modal.innerHTML = `<div class="line"><h2 id="title">${name}</h2>${button("close", "Close")}</div>${body}`;
    if (!modal.open) modal.showModal();
  }
  function paint(focus) {
    document.documentElement.classList.toggle("vm-dark", dark);
    app.innerHTML = entry === "index" ? gallery() : shell();
    if (entry !== "index") document.title = studies[entry][0] + " · " + studies[entry][1] + " · Cluster Desk";
    if (focus) {
      const target = app.querySelector(focus) || app.querySelector("main");
      target?.focus({ preventScroll: true });
      if (focus === "main") window.scrollTo(0, 0);
    }
  }
  function go(view) {
    if (s.view !== view) s.prior.push(s.view);
    s.view = view;
    paint(tabs[view] ? "#tab-" + view : "main");
    window.scrollTo(0, 0);
  }
  function abandon() {
    s.prior = [];
    s.reverse = false;
    s.signed = false;
    s.binding = "east-auth";
    s.version = s.mode === "platform" ? "1.7.12" : "1.7.11";
  }
  function commit() {
    if (
      s.view !== "review" ||
      !s.signed ||
      reason() ||
      document.querySelector("#confirm")?.value !== "EA-73/garden"
    )
      return;
    const before = installed();
    s.id++;
    s.phase = s.mode === "git" ? "draft" : s.mode === "lost" && !s.reverse ? "lost" : "verify";
    s.records.push({
      before,
      reverse: s.reverse,
      id: "P-" + (843 + s.id),
      v: chosen(),
      result: phases[s.phase][0],
      at: "10:" + (24 + s.id),
    });
    s.prior = [entry];
    s.view = "receipt";
    paint("main");
  }
  function displaySearch() {
    const q = document.querySelector("#find").value.toLowerCase().trim();
    const hits = [0, 1].filter(
      (i) =>
        (!hidden() || i) &&
        s.scope !== "2" &&
        (s.scope === "all" || +s.scope === i) &&
        ("fieldnotes garden " + full(i) + " " + sites[i][4]).toLowerCase().includes(q),
    );
    document.querySelector("#matches").innerHTML =
      hits
        .map((i) => button("site-" + i, "Fieldnotes · garden<br>" + full(i) + " · " + sites[i][4]))
        .join("") || "<p>No matching applications in this scope.</p>";
  }
  function act(key) {
    if (key === "theme") {
      dark = !dark;
      paint('[data-do="theme"]');
      return;
    }
    if (modal.open) modal.close();
    if (key === "close") return;
    if (key === "designs") {
      location.href = "index.html" + (dark ? "?dark" : "");
      return;
    }
    if (key === "collapse") {
      app.classList.toggle("collapsed");
      return;
    }
    if (key === "menu") return show("Navigation", `<div class="rail">${rail()}</div>`);
    if (key === "more")
      return show(
        "Actions",
        `<div class="pick">${button("switch", "Switch installation")}${button("log", "Promotion receipts")}${button("settings", "Simulation settings")}${button("designs", "Compare designs")}</div>`,
      );
    if (key === "settings")
      return show(
        "Simulation settings",
        `<p>Start a fresh practice session. This clears simulated changes.</p><label>Scenario<select id="scenario">${options(cases, s.mode)}</select></label><div class="actions">${button("close", "Cancel")}${action("start", "Start scenario")}</div>`,
      );
    if (key === "start" || key === "reset") {
      init(key === "reset" ? "normal" : modal.querySelector("#scenario").value);
      window.scrollTo(0, 0);
      announce("Study reset");
      return;
    }
    if (key === "search") {
      show(
        "Find an application",
        `<label>Application, namespace or installation ID<input id="find" type="search" autofocus placeholder="Fieldnotes"></label><div class="pick" id="matches"></div><p>Orchard is offline. Only results in your scope are shown.</p>`,
      );
      displaySearch();
      return;
    }
    if (key === "log")
      return show(
        "Promotion receipts",
        !hidden() && s.records.length
          ? `<div class="pick">${s.records
              .map((r, i) =>
                i === s.records.length - 1
                  ? button("receipt", r.id + " · East · " + r.v + " · " + r.result)
                  : `<p>${r.id} · East · ${r.v} · ${r.result}</p>`,
              )
              .reverse()
              .join("")}</div>`
          : "<p>No visible receipts in this session.</p>",
      );
    if (key === "refresh" || key === "retry") {
      s.refresh++;
      paint('[data-do="refresh"]');
      announce("East and West checked. Orchard is offline.");
      return show(
        "Connection status",
        note("Orchard is offline", "Retry later. Its applications are excluded from the results.") +
          `<p>Last refresh at ${stamp()}.</p>`,
      );
    }
    if (key === "switch")
      return show(
        "Switch installation",
        `<p>Switching clears pending reviews. Accepted changes continue on their original installation.</p><div class="pick">${button("scope-all", "All clusters")}${sites.map((a, i) => (hidden() && !i ? "" : button("scope-" + i, full(i) + " · " + a[3]))).join("")}</div>`,
      );
    if (key.startsWith("scope-")) {
      abandon();
      s.scope = key.slice(6);
      s.site = +s.scope || 0;
      s.view = "fleet";
      paint("main");
      return;
    }
    if (key === "inspect" || key === "identity") {
      const i = hidden() ? 1 : s.view === "fleet" ? s.site : 0;
      return show(
        "Installation identity",
        details([
          ["Installation", full(i)],
          ["Origin", "https://" + sites[i][3]],
          ["Trust", "Pinned · HTTPS"],
          ["Access", i === 2 ? "Unavailable" : "Read only · garden"],
          ["Protocol", "Federation v1"],
        ]) +
          (!hidden() && i !== 2
            ? details([
                ["Other installation", full(1 - i)],
                ["Origin", sites[1 - i][3]],
              ])
            : "") +
          (!i ? button("disconnect", "Disconnect East") : ""),
      );
    }
    if (key === "disconnect")
      return show(
        "Disconnect East?",
        `<p>Clear local projections and pending actions for EA-73. Its running applications will stay in place.</p><div class="actions">${button("close", "Cancel")}${action("remove", "Disconnect")}</div>`,
      );
    if (key === "remove") {
      init();
      s.removed = true;
      s.view = "fleet";
      paint("main");
      return;
    }
    if (key === "hash")
      return show(
        "Image digests",
        details([
          ["Running index", hash(installed())],
          ["Proposed index", hash(chosen())],
          [
            "ARM64 manifest",
            chosen() === "1.7.12" ? "Unavailable" : "sha256:" + (s.reverse ? "114a8d09" : "22817bed") + "…",
          ],
        ]) +
          "<p>Abbreviated fixture identifiers. The parent index and the platform manifest are checked separately.</p>",
      );
    if (key.startsWith("site-")) {
      s.site = +key.slice(5);
      if (s.view !== "fleet") {
        abandon();
        s.scope = "all";
        s.view = "fleet";
      }
      paint('[data-do="' + key + '"]');
      const section = document.querySelector(".selectedSite") || document.querySelector(".message");
      if (section) {
        section.tabIndex = -1;
        section.focus({ preventScroll: true });
        section.scrollIntoView({ block: "start" });
      }
      return;
    }
    if (key === "back") {
      s.view = s.prior.pop() || entry;
      if (tabs[s.view]) {
        s.signed = false;
        s.reverse = false;
      }
      paint("main");
      return;
    }
    if (key === "cancel") {
      s.view = s.prior.findLast((k) => tabs[k]) || entry;
      abandon();
      paint("main");
      return;
    }
    if (key === "fix" || key === "restore") {
      s.reverse = key === "restore";
      s.signed = false;
      s.scope = "all";
      go("adjust");
      return;
    }
    if (key === "login")
      return show(
        "Sign in to Harbour · East",
        `<p>EA-73 · east.example.test</p><p>This simulation opens a separate East session. Access from West does not transfer.</p><div class="actions">${button("close", "Cancel")}${action("authorize", s.mode === "viewer" ? "Continue as viewer" : "Continue as East admin")}</div>`,
      );
    if (key === "authorize") {
      s.signed = true;
      paint("main");
      return;
    }
    if (key === "renew") {
      s.mode = "normal";
      s.refresh++;
      paint("main");
      return;
    }
    if (key === "receipt") {
      s.scope = "all";
      s.signed = false;
      s.reverse = false;
      s.prior = [];
      s.view = "receipt";
      paint("main");
      return;
    }
    if (key === "review" && (!s.signed || reason())) return;
    if (key === "submit") return commit();
    if (key === "advance") {
      const next = phases[s.phase][3];
      s.phase =
        next === "verified"
          ? latest().reverse
            ? "restored"
            : s.mode === "failure"
              ? "failed"
              : "verified"
          : next;
      s.records.at(-1).result = healthy() ? "Verified" : phases[s.phase][0];
      paint("main");
      return;
    }
    if (tabs[key]) {
      s.scope = "all";
      if (!tabs[s.view]) {
        abandon();
      }
    }
    go(key);
  }
  document.addEventListener("click", (e) => {
    const b = e.target.closest("button[data-do]");
    if (b && !b.disabled) act(b.dataset.do);
  });
  modal.addEventListener("close", () => {
    if (!modal.open) {
      modal.replaceChildren();
      if (opener?.isConnected) opener.focus({ preventScroll: true });
    }
  });
  document.addEventListener("input", (e) => {
    if (e.target.id === "confirm")
      app.querySelector('[data-do="submit"]').disabled = e.target.value !== "EA-73/garden" || !!reason();
    if (e.target.id === "find") displaySearch();
  });
  document.addEventListener("change", (e) => {
    const field = e.target.id;
    if (["version", "binding"].includes(field)) {
      s[field] = e.target.value;
      paint("#" + field);
      announce(reason() || "Review updated");
    }
  });
  document.addEventListener("keydown", (e) => {
    if (modal.open || entry === "index") return;
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
      e.preventDefault();
      act("search");
      return;
    }
    if (e.target.getAttribute("role") !== "tab") return;
    const keys = Object.keys(tabs),
      i = keys.indexOf(s.view),
      next = { ArrowRight: (i + 1) % 3, ArrowLeft: (i + 2) % 3, Home: 0, End: 2 }[e.key];
    if (next !== undefined) {
      e.preventDefault();
      act(keys[next]);
    }
  });
  init(Object.hasOwn(cases, cfg.get("case")) ? cfg.get("case") : "normal");
})();
