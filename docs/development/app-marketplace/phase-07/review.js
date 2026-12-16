"use strict";
const variant = document.body.dataset.design,
  shell = document.querySelector("#shell");
const paths = {
  box: "M12 2 2 7l10 5 10-5zM2 7v10l10 5 10-5V7M12 12v10",
  apps: "M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z",
  play: "M6 4v16l14-8z",
  search: "M18 10a8 8 0 1 1-16 0 8 8 0 1 1 16 0M16 16l6 6",
  doc: "M5 2h9l5 5v15H5zM14 2v6h5M9 12h6M9 16h5",
  folder: "M2 6h8l2 3h10v11H2zM2 9V5h7",
  gear: "M3 7h18M3 17h18M8 4v6M16 14v6",
  next: "M9 5l7 7-7 7",
  back: "M15 5l-7 7 7 7",
  moon: "M21 14A9 9 0 0 1 10 3a9 9 0 1 0 11 11z",
  done: "m4 12 5 5L20 6",
  clock: "M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0M12 6v6l4 2",
  shield: "m12 2 9 4v5q0 7-9 11-9-4-9-11V6zM8 12l3 3 5-6",
  menu: "M3 5h18M3 12h18M3 19h18",
  video: "M5 4h14v16H5zM9 8l6 4-6 4z",
  reset: "M4 5v6h6M4 11a8 8 0 1 1 1 6",
};
function icon(k) {
  return `<svg viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="${paths[k] || paths.apps}"/></svg>`;
}
const safe = (x) =>
  String(x)
    .replaceAll("&", "&amp;")
    .replaceAll('"', "&quot;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;");
const btn = (id, label, kind = "", disabled = false) =>
  `<button data-do="${id}" class="${kind}" ${disabled ? "disabled" : ""}>${label}</button>`;
const choice = (id, label, options, current) =>
  `<label class="field">${label}<select id="${id}">${options.map(([val, text]) => `<option value="${val}" ${val === current ? "selected" : ""}>${text}</option>`).join("")}</select></label>`;
const facts = (rows) =>
  `<dl>${rows.map(([key, val]) => `<div><dt>${key}</dt><dd>${val}</dd></div>`).join("")}</dl>`;
const logo = `<svg viewBox="0 0 32 36" aria-hidden="true"><path fill="#63d5eb" d="M1 9 16 0l15 9-15 9z"/><path fill="#29bad2" d="M1 13l13 8v15L1 28z"/><path fill="#0984aa" d="m31 13-13 8v15l13-8z"/></svg>`;
const names = [
  [
    "Jellyfin",
    "Media",
    "Stream films and music from your own library.",
    "play",
  ],
  ["Stirling PDF", "Documents", "Merge and organize documents locally.", "doc"],
  ["Plex", "Media", "Manage and stream your home videos.", "video"],
  ["Homarr", "Dashboards", "Organize links to your home services.", "apps"],
  ["Gitea", "Developer tools", "Manage private Git repositories.", "box"],
  ["Seerr", "Media", "Collect requests for your media library.", "play"],
  ["Gatus", "Monitoring", "Check availability of local services.", "clock"],
  ["Immich", "Media", "Browse a private photo collection.", "folder"],
];
const categories = [...new Set(names.map((n) => n[1]))];
const apps = names.concat(
  Array.from({ length: 492 }, (_, i) => [
    `Sample application ${i === 0 ? "with an unusually long display name for a private collection of home recordings " : ""}${String(i + 1).padStart(3, "0")}`,
    categories[i % categories.length],
    "Synthetic catalog entry for navigation tests.",
    "box",
  ]),
);
const defaults = {
  view: "Discover",
  step: "find",
  namespace: "",
  access: "private",
  claim: "",
  filter: "",
  category: "",
  page: 0,
  scenario: "failure",
  selected: 0,
  attempt: 0,
  installed: false,
  job: "",
  returnY: 0,
  notes: "",
  pending: false,
  confirm: "",
  replacement: false,
  chosen: false,
};
let s = { ...defaults },
  timer;
const b = variant === "B",
  c = variant === "C",
  a = variant === "A";
const ns = () =>
  choice(
    "namespace",
    "Namespace",
    [
      ["", "Choose a namespace"],
      ["media", "media"],
      ["research", "research · restricted"],
    ],
    s.namespace,
  );
const heading = () =>
  `<div class="line"><span class="symbol jelly">${icon("play")}</span><div><h2>Jellyfin</h2><p class="minor">Direct play · Chart 3.7.0 · ARM64 and AMD64</p></div></div>`;
function shellContent() {
  const views = ["Discover", "Installed", "Updates", "Repositories", "History"];
  return `<div class="shell"><aside><div class="brand">${logo}Cluster Desk</div><div class="target">${icon("box")}<div><small>Cluster</small><br><strong>Home lab</strong></div></div>
<div class="group">Workspace</div>${btn("view:Apps", icon("apps") + "Apps", s.view === "Apps" ? "navitem active" : "navitem")}${btn("view:Discover", icon("box") + "Marketplace", s.view === "Apps" || s.view === "History" ? "navitem" : "navitem active")}${btn("view:History", icon("clock") + "History", s.view === "History" ? "navitem active" : "navitem")}
<div class="group">Review</div><a class="navitem" href="../index.html">${icon("back")}All three designs</a><p style="padding:14px 10px;color:#bad3e2">Synthetic data. Nothing will be installed.</p></aside>
<header><div class="line"><a class="onlyMobile" href="../index.html">All designs</a><span>Home lab</span>${icon("next")}<strong>Marketplace</strong></div>
<div class="tools"><label><span class="optional">Scenario </span><select id="scenario" aria-label="Scenario">${[
    ["failure", "Failed install"],
    ["happy", "Success"],
    ["denied", "No write access"],
    ["stale", "Stale review"],
    ["offline", "Offline source"],
    ["disconnected", "Controller offline"],
    ["api", "Missing API"],
    ["conflict", "Name conflict"],
  ]
    .map(
      ([v, t]) =>
        `<option value="${v}" ${s.scenario === v ? "selected" : ""}>${t}</option>`,
    )
    .join("")}</select></label>
${btn("theme", icon("moon") + "<span>Theme</span>").replace("<button", '<button aria-label="Toggle theme"')}${btn("reset", "Reset")}</div></header>
<main id="main" tabindex="-1"><div class="line apart title"><h1>Marketplace</h1><small>Design ${variant} · Simulation only</small></div>
<nav class="tabs" aria-label="Marketplace views">${views
    .concat(["Apps"])
    .map((v) =>
      btn("view:" + v, v, v === "Apps" ? "onlyMobile" : "").replace(
        "<button",
        s.view === v ? '<button aria-current="page"' : "<button",
      ),
    )
    .join("")}</nav>
${s.notes ? `<div role="status" class="flag" style="margin-bottom:14px">${s.notes}</div>` : ""}
${s.view === "Discover" ? discover() : secondary()}</main></div>`;
}
function search() {
  return `<div class="tools searchbar"><label class="grow">Search apps<span class="search">${icon("search")}<input id="search" type="search" placeholder="Search 500 apps" value="${safe(s.filter)}"></span></label>
${s.job === "stream" ? "" : choice("category", "Category", [["", "All categories"], ...categories.map((v) => [v, v])], s.category)}</div>`;
}
function results() {
  if (s.scenario === "offline")
    return `<div class="flag warn" role="alert">The catalog is offline. Your installed apps are still available. ${btn("reload", "Retry")}</div>`;
  const matches = apps
    .map((app, id) => ({ app, id }))
    .filter(
      ({ app }) =>
        (s.job === "stream"
          ? app[1] === "Media"
          : !s.category || app[1] === s.category) &&
        app.join(" ").toLowerCase().includes(s.filter.toLowerCase().trim()),
    );
  const start = s.page * 10,
    total = matches.length;
  return `<div class="panel"><div class="line apart listtop"><strong role="status">${total === 1 ? "1 app" : total ? `${start + 1}–${Math.min(start + 10, total)} of ${total} apps` : "No results"}</strong>${s.filter || (s.category && s.job !== "stream") ? btn("clear", "Clear filters", "link") : "<small>Home lab collection</small>"}</div>
${
  total
    ? matches
        .slice(start, start + 10)
        .map(({ app, id }) =>
          btn(
            "pick:" + id,
            `<span class="symbol ${!id ? "jelly" : ""}">${icon(app[3])}</span><span class="grow"><strong>${app[0]}</strong><small>${!id && s.attempt ? "media · " + (s.pending ? "Pending" : s.installed ? "Ready for setup" : "Needs attention") : b ? app[1] : app[2]}</small></span>${!id && !b ? `<span class="end">${s.attempt ? "Inspect" : "View setup"}</span>` : ""}${icon("next")}`,
            "row " +
              (b && s.selected === id && s.step !== "find" ? "picked" : ""),
          ),
        )
        .join("")
    : '<p class="pad">Try another name or clear the category.</p>'
}
${total > 10 ? `<div class="line apart listtop">${btn("prev", "Previous", "", !start)}<small>Page ${s.page + 1}</small>${btn("next", "Next", "", start + 10 >= total)}</div>` : ""}</div>`;
}
const inventory = () =>
  `<section class="inventory stack">${search()}<div id="results">${results()}</div></section>`;
function discover() {
  if (c && s.step === "find" && !s.job)
    return `<div class="stack"><div><h2>What would you like to do?</h2><p>Check your media setup or browse a category.</p></div>
<section class="panel">${[
      [
        "Stream my media",
        "Check access and storage for a private library.",
        "play",
      ],
      [
        "Browse document tools",
        "Find tools for handling files at home.",
        "doc",
      ],
      [
        "Browse monitoring tools",
        "Find availability and health checks.",
        "clock",
      ],
    ]
      .map(([name, desc, iconName], i) =>
        btn(
          "goal:" + i,
          `<span class="symbol">${icon(iconName)}</span><span class="grow"><strong>${name}</strong><small>${desc}</small></span>${icon("next")}`,
          "row",
        ),
      )
      .join(
        "",
      )}</section>${btn("browse", "Browse all 500 apps", "link")}</div>`;
  if (c && s.job === "stream" && s.step !== "find") {
    return `<div class="task"><section class="panel"><div class="summary"><h2>Stream my media</h2><p>Home lab · ${s.namespace || "No namespace yet"}${valid() ? " · media-settings · cluster only" : ""}</p></div>${[
      ["setup", "Access and storage"],
      ["choose", "Choose an app"],
      ["review", "Review changes"],
      ["outcome", "Verify access"],
    ]
      .map(([id, label], i) =>
        btn(
          "task:" + id,
          icon(
            (i === 0 && valid()) ||
              (i === 1 && (s.chosen || s.attempt)) ||
              (i === 2 && s.attempt)
              ? "done"
              : i === 3
                ? "shield"
                : "next",
          ) + label,
          "row " +
            (s.step === id || (i === 3 && s.step === "open") ? "picked" : ""),
          s.attempt > 0
            ? i !== 3
            : i === 3 ||
                (i === 2 && (!s.chosen || !valid())) ||
                (i === 1 && !valid()),
        ),
      )
      .join("")}</section>
${s.step === "choose" ? `<section class="stack"><h2>Choose a media app</h2><p>Browsing Media. Only Jellyfin has a setup simulation.</p>${inventory()}${s.attempt ? "" : btn("back", "Back to storage", "link")}${btn("goals", "Return to tasks", "link")}</section>` : workspace()}</div>`;
  }
  if (b)
    return `<div class="columns library ${s.step === "find" ? "noDetail" : "hasDetail"}">${inventory()}${s.step === "find" ? `<section class="initial panel pad stack"><h2>Inspect an app</h2><p>Choose an app from the library to see its requirements, supported access and installation options here.</p></section>` : workspace()}</div>`;
  if (s.step === "find")
    return `<div class="stack">${c ? btn("goals", "Return to tasks", "link") : ""}<section class="heroSearch stack"><div><h2>Find an app for your home lab</h2><p>Check what each app needs before making a change.</p></div>${search()}</section><div id="results">${results()}</div></div>`;
  if (s.step === "review" || s.attempt)
    return `<div class="readback">${workspace()}</div>`;
  return `<div class="columns">${workspace()}<section class="panel summary rail"><h3>Installation target</h3>${facts(
    [
      ["Cluster", "Home lab"],
      ["Namespace", s.namespace || "Choose during setup"],
      ["Owner", "K3s Helm controller"],
      [
        "Exposure",
        s.access === "private"
          ? "Cluster only"
          : s.access === "lan"
            ? "Home network unavailable"
            : "Internet unavailable",
      ],
    ],
  )}<p class="minor">Existing storage stays in the namespace when the app is removed.</p></section></div>`;
}
function valid() {
  return (
    s.namespace === "media" &&
    s.access === "private" &&
    s.claim === "settings" &&
    !["denied", "api", "conflict", "offline"].includes(s.scenario)
  );
}
function settings() {
  return `<div class="stack"><h2>${c && s.job === "stream" ? "Check your media setup" : "Configure Jellyfin"}</h2>
${s.scenario === "api" ? '<div role="alert" class="flag warn">The HelmChart API is missing. Ask your administrator to enable the K3s Helm controller before installing.</div>' : s.scenario === "conflict" ? '<div role="alert" class="flag warn">Another release already owns this name. Ask the owner to resolve the conflict before installing.</div>' : ""}
<div class="fields">${choice(
    "access",
    "Who needs access?",
    [
      ["private", "Cluster only"],
      ["lan", "Home network"],
      ["public", "Internet"],
    ],
    s.access,
  )}${ns()}</div>
${s.access !== "private" ? `<div role="alert" class="flag warn"><strong>${s.access === "lan" ? "Home network access needs an approved route." : "Public access is disabled."}</strong><p>There is no approved route or trusted certificate. Choose cluster only or leave setup.</p></div>` : `<p><strong>Recommended for private setup</strong> · ClusterIP keeps the service on the cluster. No external address, DNS record or certificate will be created.</p>`}
${
  s.namespace === "research" || s.scenario === "denied"
    ? `<div class="flag warn" role="alert">You can inspect this namespace but cannot install here. Ask an administrator for access or leave setup.</div>`
    : s.namespace === "media"
      ? `<div class="prose"><h3>Persistent storage</h3>${s.replacement ? '<p role="status">media-settings changed from UID …52ac to …b81d. Verify the new 5 GiB claim before choosing it.</p>' : ""}
${choice(
  "claim",
  "Settings volume",
  [
    ["", "Select a writable claim"],
    [
      "settings",
      s.replacement
        ? "media-settings · new UID …b81d"
        : "media-settings · 5 GiB",
    ],
    ["library", "media-library · already in use"],
  ],
  s.claim,
)}
${s.claim !== "settings" ? `<div class="flag warn" role="alert"><strong>${s.claim ? "Use separate volumes." : "Settings volume missing."}</strong><p>Choose an existing writable claim for settings. Your media library stays read-only.</p></div>` : '<div role="status" class="flag ok">Settings volume verified. Jellyfin can write its settings here.</div>'}
${facts([
  ["Media library", "media-library · 1 TiB · read-only"],
  ["On removal", "Both claims are retained"],
])}</div>`
      : "<p>Select a namespace to check existing volumes and permissions.</p>"
}</div>`;
}
function breakdown() {
  return `<section class="prose"><h3>Review changes</h3>${facts([
    ["Target", "Home lab / media / jellyfin"],
    ["Owner", "K3s Helm controller"],
  ])}<h3>Access and storage</h3><p>Cluster only · HTTP 8096 · no LAN route. Open setup on this device through a temporary local session.</p>${facts(
    [
      [
        "Settings",
        "media-settings" +
          (s.replacement ? " (new UID …b81d)" : "") +
          " → /config · writable",
      ],
      ["Library", "media-library → /media · read-only"],
      ["Retained", "Both existing volumes survive removal"],
    ],
  )}
<div class="flag warn"><strong>Installer has cluster-wide access</strong><p>K3s uses cluster-admin to install Jellyfin. The app has no API token.</p></div>
<details><summary>Resources and permissions</summary><p>One Deployment, a private ClusterIP Service and one dedicated service account. The installer can create, update and remove these resources. This app needs no Kubernetes API access.</p><p>Effective Helm settings use ClusterIP with no ingress or TLS. The Pod requests 500 mCPU and 512 MiB of memory. Placement is an estimate. Check playback separately after setup.</p></details></section>`;
}
function workspace() {
  let stage = s.step,
    part = "",
    back = "Back",
    next = "",
    action = "advance",
    blocked = false;
  const byTask = c && s.job === "stream";
  if (stage === "other") {
    const [name, group, info] = apps[s.selected];
    return `<section class="panel pad stack"><h2>${name}</h2><p>${group} · ${info}</p><p>This review only simulates a Jellyfin installation.</p>${btn("back", "Back to results")}</section>`;
  }
  if (s.attempt) return status();
  if (stage === "about") {
    part = `<div class="prose"><h3>Stream your own library</h3><p>Play files directly from a mounted library. Hardware transcoding is excluded from this profile.</p>${facts(
      [
        ["Storage", "One writable volume and one read-only library"],
        ["Network", "Private Service on TCP 8096"],
        ["Permissions", "Tokenless app · privileged installer"],
      ],
    )}</div>`;
    next = "Configure Jellyfin";
    back = "Back to results";
  } else if (stage === "setup") {
    part =
      (b
        ? "<p>Selected draft · Jellyfin uses direct play with a read-only library and a writable settings volume. No hardware transcoding.</p>"
        : "") + settings();
    next = byTask ? "Browse media apps" : "Review installation";
    blocked = !valid();
  } else if (stage === "review") {
    part =
      breakdown() +
      `<label class="field">Type jellyfin to confirm<input autocomplete="off" spellcheck="false" autocapitalize="none" aria-describedby="match" id="confirm" value="${safe(s.confirm)}"></label><span id="match" role="status">${s.confirm && s.confirm !== "jellyfin" ? "Use the lowercase name jellyfin." : ""}</span>`;
    action = "install";
    next = "Install Jellyfin";
    blocked = !valid() || s.confirm !== "jellyfin";
  } else if (stage === "stale") {
    part = `<div class="flag warn" role="alert"><h3>Settings volume replaced</h3><p>media-settings changed from UID …52ac to …b81d. Review the replacement before continuing. Nothing was submitted.</p></div>`;
    next = "Check settings";
    action = "replan";
  }
  return `<article class="panel pad stack" id="detail" tabindex="-1">${!byTask || s.chosen ? heading() : ""}
${a ? `<ol class="steps">${["Details", "Setup", "Review"].map((label, i) => `<li ${stage === ["about", "setup", "review"][i] ? 'aria-current="step"' : ""}><b>${i + 1}</b>${label}</li>`).join("")}</ol>` : ""}
${part}<div class="actions">${btn(action, next, "primary", blocked)}${btn("back", icon("back") + back, "link")}${stage !== "about" ? btn("cancel", "Cancel", "link") : ""}</div></article>`;
}
function status() {
  let part = "";
  if (s.pending)
    part = `<h2 role="status">Waiting for the controller</h2><div class="loading"></div><p>One request accepted. It is safe to leave this page.</p>`;
  else if (s.step === "open")
    part = `<div class="flag ok">Simulated Jellyfin destination</div><h2>Welcome to Jellyfin</h2><p>Your private setup page opened through a temporary local session. Create an administrator before sharing access.</p>${btn("inspect", "Return to installation", "primary")}`;
  else if (s.installed)
    part = `<div class="flag ok" role="status"><strong>Ready for private setup</strong><p>The Deployment is available. The owned Service has a ready endpoint and the private health check returned HTTP 200.</p></div>
${facts([
  ["Access", "Temporary local session · only on this device"],
  ["Library", "media-library · read-only"],
  ["Next step", "Set up your administrator and test playback"],
])}${btn("open", "Open Jellyfin", "primary")}`;
  else if (s.scenario === "disconnected")
    part = `<div class="flag warn" role="alert"><h3>Lost the controller connection</h3><p>The outcome is unknown. Check the same operation before making another change.</p></div>${btn("retry", "Reconnect and check", "primary")}`;
  else
    part = `<div class="flag warn" role="alert"><h3>Installation failed</h3><p>The node timed out downloading the image. Both volumes are intact.</p></div>
<details open><summary>Failure evidence</summary><p>Jellyfin Pod · ImagePullBackOff<br>Registry connection timed out. The next image pull is scheduled automatically.</p></details><p>Recheck this release once the registry reconnects. No second install is needed.</p>${btn("retry", "Recheck after reconnect", "primary")}`;
  return `<article class="panel pad stack" id="detail" tabindex="-1">${heading()}<p>Home lab / media · K3s · Operation 0142</p>${part}
<div class="actions">${btn("return", "Return to results", "link")}${btn("view:History", "View history", "link")}</div></article>`;
}
function secondary() {
  if (s.view === "Updates" || s.view === "Repositories")
    return `<section class="panel pad stack"><h2>${s.view}</h2><p>${s.view === "Updates" ? "All installed apps are up to date in this simulation." : "Home lab collection · 500 example entries · " + (s.scenario === "offline" ? "Offline" : "Available")}</p>${btn("return", "Return to results")}</section>`;
  if (!s.attempt)
    return `<section class="panel pad stack"><h2>${s.view}</h2><p>No installations yet. Find Jellyfin to try the private setup.</p>${btn("return", "Discover apps", "primary")}</section>`;
  if (s.view === "Installed" || (s.view === "Apps" && s.step === "open"))
    return status();
  const report = s.pending
    ? "Accepted"
    : s.installed
      ? "Ready for setup"
      : s.scenario === "disconnected"
        ? "Unknown"
        : "Needs attention";
  return `<section class="panel pad stack"><h2>${s.view}</h2>${heading()}${facts(
    [
      ["Target", "Home lab / media"],
      ["Release", "jellyfin · K3s"],
      ["Operation", "0142 · " + report],
      ...(s.view === "History"
        ? [
            ["Requests", "1 installation submitted"],
            [
              "Recovery",
              s.attempt === 2
                ? "Existing operation rechecked"
                : "No further requests",
            ],
          ]
        : []),
    ],
  )}
<div class="actions">${btn("return", "Return to results", "link")}${s.view === "Apps" && s.installed ? btn("open", "Open Jellyfin", "primary") : btn("inspect", "Inspect installation", "primary")}</div></section>`;
}
function render(focus = "main") {
  shell.innerHTML = shellContent();
  const element =
    document.getElementById(focus) || document.getElementById("main");
  if (focus === "main") {
    scrollTo(0, 0);
    element.focus({ preventScroll: true });
  } else if (focus === "detail") {
    element.focus({ preventScroll: true });
    element.scrollIntoView({ block: "start" });
  } else if (focus) element.focus({ preventScroll: true });
}
function showResults() {
  s.view = "Discover";
  s.step =
    s.job === "stream" && valid()
      ? "choose"
      : s.job === "stream"
        ? "setup"
        : "find";
  s.chosen = false;
  s.confirm = "";
  render("");
  scrollTo(0, s.returnY);
  (
    document.querySelector('[data-do="pick:' + s.selected + '"]') ||
    document.querySelector("#search")
  )?.focus({ preventScroll: true });
}
function reset(scenario = s.scenario) {
  clearTimeout(timer);
  s = { ...defaults, scenario };
  render();
}
function settle(recheck) {
  s.pending = true;
  s.attempt = recheck ? 2 : 1;
  s.step = "outcome";
  render("detail");
  timer = setTimeout(() => {
    s.pending = false;
    s.installed = recheck || s.scenario === "happy" || s.scenario === "stale";
    const active = document.activeElement;
    if (document.querySelector("#detail") && s.step === "outcome") {
      if (active.closest("#detail") && active.id === "detail") render("detail");
      else {
        const button = active.dataset.do;
        const id = active.id;
        render("");
        (
          document.getElementById(id) ||
          [...document.querySelectorAll("button")].find(
            (el) => el.dataset.do === button && el.offsetWidth,
          )
        )?.focus({ preventScroll: true });
      }
    } else if (s.view !== "Discover") render();
  }, 1050);
}
function click(key) {
  const [act, value] = key.split(":");
  s.notes = "";
  if (act === "reset") return reset();
  if (act === "theme") {
    document.documentElement.classList.toggle("dark");
    return;
  }
  if (act === "view") {
    if (s.step === "open") s.step = "outcome";
    s.view = value;
    if (value === "Discover") return showResults();
    return render();
  }
  if (act === "reload") {
    s.scenario = "failure";
    s.notes = "Catalog refreshed. Your filters are unchanged.";
    return render("search");
  }
  if (act === "goals") {
    s.job = "";
    s.step = "find";
    return render();
  }
  if (act === "goal") {
    s.job = value === "0" ? "stream" : "browse";
    s.category = ["Media", "Documents", "Monitoring"][Number(value)];
    s.page = 0;
    s.filter = "";
    s.step = value === "0" ? "setup" : "find";
    if (s.attempt && value === "0") s.step = "outcome";
    return render();
  }
  if (act === "browse") {
    s.job = "browse";
    s.step = "find";
    s.page = 0;
    s.filter = s.category = "";
    return render("search");
  }
  if (act === "task") {
    if (
      (value === "review" && (!valid() || !s.chosen)) ||
      (value === "choose" && !valid())
    )
      return;
    s.step = value;
    s.confirm = "";
    return render();
  }
  if (["prev", "next", "clear"].includes(act)) {
    if (act === "clear") {
      s.page = 0;
      s.category = s.job === "stream" ? "Media" : "";
      s.filter = "";
    } else s.page += act === "next" ? 1 : -1;
    render("search");
    document.querySelector("#search")?.scrollIntoView({ block: "center" });
    return;
  }
  if (act === "pick") {
    if (s.scenario === "offline" || (s.job === "stream" && !valid())) return;
    if (s.step === "find" || s.step === "choose") s.returnY = scrollY;
    s.selected = Number(value);
    s.confirm = "";
    s.chosen = s.selected === 0;
    s.step = s.selected
      ? "other"
      : s.attempt
        ? "outcome"
        : s.job === "stream"
          ? "review"
          : b
            ? "setup"
            : "about";
    return render("detail");
  }
  if (act === "return") return showResults();
  if (act === "cancel") {
    s.claim = s.namespace = s.confirm = "";
    s.access = "private";
    s.notes = "Setup cancelled. No changes were made.";
    s.job = c ? "browse" : "";
    return showResults();
  }
  if (act === "back") {
    if (s.job === "stream" && s.step === "choose" && s.attempt) {
      s.job = "";
      s.step = "find";
      return render();
    }
    if (s.step === "choose") {
      s.step = "setup";
      return render();
    }
    if (s.step === "other" || s.step === "about" || (s.step === "setup" && b))
      return showResults();
    if (s.step === "setup" && s.job === "stream") {
      s.job = "";
      s.step = "find";
      return render();
    }
    if (s.step === "review" && s.job === "stream") return showResults();
    s.step = s.step === "setup" ? "about" : "setup";
    s.confirm = "";
    return render("detail");
  }
  if (act === "advance") {
    s.confirm = "";
    s.step =
      s.step === "about" ? "setup" : s.job === "stream" ? "choose" : "review";
    return render(s.step === "choose" ? "main" : "detail");
  }
  if (act === "replan") {
    s.claim = s.confirm = "";
    s.step = "setup";
    return render("detail");
  }
  if (act === "install" && valid() && s.confirm === "jellyfin" && !s.attempt) {
    if (s.scenario === "stale" && !s.replacement) {
      s.claim = "";
      s.replacement = true;
      s.chosen = false;
      s.step = "stale";
      s.confirm = "";
      return render("detail");
    }
    return settle(false);
  }
  if (act === "retry" && !s.pending) return settle(true);
  if (act === "open" || act === "inspect") {
    if (act !== "open" || s.view !== "Apps") s.view = "Installed";
    s.step = act === "open" ? "open" : "outcome";
    return render();
  }
}
shell.addEventListener("click", (e) => {
  const el = e.target.closest("button[data-do]");
  if (el && !el.disabled) click(el.dataset.do);
});
shell.addEventListener("input", (e) => {
  const field = e.target;
  if (field.id === "search") {
    s.filter = field.value;
    s.page = 0;
    document.querySelector("#results").innerHTML = results();
  }
  if (field.id === "confirm") {
    s.confirm = field.value;
    document.querySelector("#match").textContent =
      s.confirm && s.confirm !== "jellyfin"
        ? "Use the lowercase name jellyfin."
        : "";
    document.querySelector('[data-do="install"]').disabled = !(
      valid() && s.confirm === "jellyfin"
    );
  }
});
shell.addEventListener("change", (e) => {
  const el = e.target;
  if (el.tagName !== "SELECT") return;
  if (el.id === "scenario") return reset(el.value);
  s[el.id] = el.value;
  s.confirm = "";
  if (el.id === "namespace") s.claim = "";
  if (["namespace", "access", "claim"].includes(el.id)) s.chosen = false;
  if (el.id === "category") s.page = 0;
  render(el.id);
});
document.addEventListener("keydown", (e) => {
  if (e.key === "Enter" && e.target.id === "confirm" && !e.isComposing)
    document.querySelector('[data-do="install"]')?.click();
  if (e.key === "Escape") document.querySelector('[data-do="back"]')?.click();
  if (e.key === "/" && !["INPUT", "SELECT"].includes(e.target.tagName)) {
    e.preventDefault();
    document.querySelector("#search")?.focus();
  }
});
render("");
