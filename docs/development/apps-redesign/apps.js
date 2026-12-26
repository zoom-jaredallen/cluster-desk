"use strict";
const $ = (s) => document.querySelector(s);
const esc = (s) =>
  String(s).replace(
    /[&<>"']/g,
    (c) =>
      ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[
        c
      ],
  );
const i = (n) => icons[n] || "";
const logo = `<svg width="26" height="30" viewBox="0 0 28 32" aria-hidden="true"><path fill="#5ad6ef" d="M14 0 27 7.5 14 15 1 7.5z"/><path fill="#26abc7" d="M1 11l11.5 6.5V31L1 24.5z"/><path fill="#0e819d" d="m15.5 17.5 11.5-6.5v13.5L15.5 31z"/></svg>`;
const ctl = (action, icon, label, kind = "plain", arg = "", only = false) =>
  `<button class="${kind}${only ? " square" : ""}" data-do="${action}" data-id="${esc(arg)}" ${only ? `title="${esc(label)}" aria-label="${esc(label)}"` : ""}>${i(icon)}${only ? "" : `<span>${esc(label)}</span>`}</button>`;
const iconBtn = (a, icon, label, id = "", kind = "plain") =>
  ctl(a, icon, label, kind, id, true);
const dlg = $("#dialog"),
  popup = $("#popup");
const options = { a: "Sections", b: "Folders", c: "Directory" };
const types = {
  full: "Full library",
  lab: "Seerr only",
  empty: "Empty library",
};
const choose = () =>
  Object.keys(options).includes(location.hash[1]) ? location.hash[1] : "a";
let mode = choose(),
  q = "",
  scope = "",
  view = "all",
  section = "groups",
  list = false,
  order = "default",
  collapsed = new Set(),
  timer,
  focusBack;
let sample = new URLSearchParams(location.search).get("sample") || "full";
if (!Object.hasOwn(types, sample)) sample = "full";
const names = {
  seerr: "Seerr",
  jellyfin: "Jellyfin",
  "home-assistant": "Home Assistant",
  pihole: "Pi-hole",
  memos: "Memos",
  vikunja: "Vikunja",
  gitea: "Gitea",
  "code-server": "code-server",
  pgadmin4: "pgAdmin 4",
  nginx: "NGINX",
  qdrant: "Qdrant",
  longhorn: "Longhorn",
  zot: "zot",
  flux: "Flux",
  "cert-manager": "cert-manager",
  grafana: "Grafana",
  headlamp: "Headlamp",
  "open-webui": "Open WebUI",
  renovate: "Renovate",
  rustfs: "RustFS",
  "stirling-pdf": "Stirling PDF",
  emqx: "EMQX",
  valkey: "Valkey",
  "victoria-logs-single": "VictoriaLogs",
  "victoria-metrics-single": "VictoriaMetrics",
};
const art = {
  "home-assistant": "home",
  pihole: "pi",
  nginx: "nginx",
  longhorn: "long",
  flux: "flux",
  "cert-manager": "cert",
};
const standins = {
  grafana: "ChartNoAxesCombined",
  headlamp: "ScanEye",
  "open-webui": "MessageSquareText",
  renovate: "CalendarClock",
  rustfs: "HardDrive",
  "stirling-pdf": "FileText",
  emqx: "Radio",
  valkey: "Database",
  "victoria-logs-single": "List",
  "victoria-metrics-single": "Activity",
};
const picture = (id) =>
  art[id]
    ? `<span class="mark app-emblem" data-icon="${id}"><img src="assets/${art[id]}.svg" alt=""></span>`
    : Object.hasOwn(names, id) && !standins[id]
      ? `<img class="mark ${id}" src="assets/${id}.${["seerr", "jellyfin"].includes(id) ? "svg" : "png"}" alt="">`
      : `<span class="mark app-emblem fallback">${i(standins[id] || "Globe")}</span>`;
const key = () => `clusterdesk-demo-4-${sample}`;
function initial() {
  const ready = [
    "seerr",
    "jellyfin",
    "home-assistant",
    "memos",
    "vikunja",
    "pihole",
    "gitea",
    "code-server",
    "pgadmin4",
    "longhorn",
    "nginx",
    "qdrant",
  ];
  const wait = [
    "emqx",
    "grafana",
    "headlamp",
    "jellyfin",
    "open-webui",
    "renovate",
    "rustfs",
    "stirling-pdf",
    "valkey",
    "victoria-logs-single",
    "victoria-metrics-single",
  ];
  const group = (id, name, ids) => ({ id, name, ids });
  return {
    ids: sample === "empty" ? [] : sample === "lab" ? ["seerr"] : ready,
    wait:
      sample === "empty"
        ? []
        : sample === "lab"
          ? wait
          : ["grafana", "open-webui", "renovate"],
    groups:
      sample === "full"
        ? [
            group("home", "Home & media", ready.slice(0, 6)),
            group("dev", "Lab tools", ready.slice(6)),
          ]
        : [],
    recent: (sample === "full"
      ? ["jellyfin", "home-assistant", "gitea", "seerr", "memos", "pihole"]
      : sample === "lab"
        ? ["seerr"]
        : []
    ).map((id, j) => ({
      id,
      t: Date.now() - [2, 18, 43, 130, 245, 420][j] * 60000,
    })),
    pins: [],
    links: {},
    landing: false,
  };
}
function read() {
  try {
    return JSON.parse(localStorage.getItem(key())) || initial();
  } catch {
    return initial();
  }
}
let db = read();
function save() {
  try {
    localStorage.setItem(key(), JSON.stringify(db));
  } catch {
    toast("Changes last until this tab closes.");
  }
}
function toast(msg) {
  clearTimeout(timer);
  $("#notice").textContent = msg;
  timer = setTimeout(() => ($("#notice").textContent = ""), 2900);
}
const name = (id) => db.links[id]?.name || names[id];
const ns = (id) => db.links[id]?.ns || id;
const addr = (id) => db.links[id]?.url || `https://${id}.kubelab.example`;
const groupBy = (id) => db.groups.find((g) => g.id === id);
const matches = (id) =>
  (!scope || ns(id) === scope) &&
  `${name(id)} ${ns(id)} ${addr(id)}`
    .toLowerCase()
    .includes(q.trim().toLowerCase());
function age(t) {
  const min = Math.max(0, Math.floor((Date.now() - t) / 60000));
  return min < 1
    ? "Just now"
    : min < 60
      ? `${min} min ago`
      : min < 1440
        ? `${Math.floor(min / 60)} hr ago`
        : `${Math.floor(min / 1440)} d ago`;
}
function sorted(ids) {
  let a = ids.filter(matches);
  if (order === "abc") a.sort((a, b) => name(a).localeCompare(name(b)));
  if (order === "recent") {
    let r = db.recent.map((x) => x.id);
    a.sort(
      (a, b) =>
        (r.includes(a) ? r.indexOf(a) : 999) -
        (r.includes(b) ? r.indexOf(b) : 999),
    );
  }
  return a;
}
function nav() {
  const lines = {
    Workspace: [
      ["LayoutDashboard", "Dashboard"],
      ["LayoutGrid", "Apps"],
      ["Star", "Favourites"],
      ["Clock3", "Recent"],
      ["Activity", "Activity"],
    ],
    Compute: [
      ["Monitor", "Virtual machines"],
      ["Boxes", "Workloads"],
      ["ListRestart", "Rollouts"],
      ["Server", "Host nodes"],
      ["KeyRound", "SSH keys"],
    ],
    Storage: [
      ["HardDrive", "Disks"],
      ["Database", "Volumes and claims"],
      ["Camera", "Volume snapshots"],
      ["ChartColumn", "Longhorn"],
    ],
    Networking: [
      ["Network", "Virtual networks"],
      ["Scale", "Load balancers"],
      ["Waypoints", "Ingresses"],
      ["Globe", "DNS"],
      ["Lock", "Security groups"],
      ["ShieldCheck", "Certificates"],
    ],
    Applications: [
      ["Boxes", "Helm releases"],
      ["FileText", "ConfigMaps"],
      ["LockKeyhole", "Secrets"],
    ],
  };
  $("#nav").innerHTML =
    `<div class="brand">${logo}Cluster Desk</div><div class="cluster">${i("Boxes")}<div><small>Cluster</small>Kubelab</div></div><div class="links">${Object.entries(
      lines,
    )
      .map(
        ([k, ls]) =>
          `<h3>${k}</h3>${ls.map(([ico, n]) => (["Apps", "Recent", "Favourites"].includes(n) ? ctl("nav", ico, n, "navitem " + (n === "Apps" ? "current" : ""), n) : `<div class="navitem">${i(ico)}${n}</div>`)).join("")}`,
      )
      .join(
        "",
      )}</div><div class="profile">${i("LockKeyhole")}<div>operator<small>administrator</small></div></div>`;
}
function head() {
  $("#header").innerHTML =
    `${iconBtn("sidebar", "PanelLeft", "Toggle navigation")}<div class="crumb">${i("LayoutGrid")}Kubelab ${i("ChevronRight")}<strong>Apps</strong></div><label class="search">${i("Search")}<input id="query" type="search" placeholder="Search apps" aria-label="Search apps" value="${esc(q)}"><kbd>/</kbd></label><label class="select"><select id="scope" aria-label="Namespace"><option value="">All namespaces</option>${[
      ...new Set([...db.ids, ...db.wait].map(ns)),
    ]
      .sort()
      .map((n) => `<option ${scope === n ? "selected" : ""}>${esc(n)}</option>`)
      .join(
        "",
      )}</select>${i("ChevronDown")}</label>${iconBtn("refresh", "RefreshCw", "Refresh apps")}`;
  $("#query").oninput = (e) => {
    q = e.target.value;
    view = "all";
    render();
  };
  $("#scope").onchange = (e) => {
    scope = e.target.value;
    view = "all";
    render();
  };
}
function review() {
  $("#review").innerHTML =
    `<div class="demo">Apps demo</div><nav aria-label="Design">${Object.entries(
      options,
    )
      .map(
        ([l, title]) =>
          `<a href="#${l}" aria-label="${l.toUpperCase()} ${title}" ${l === mode ? 'aria-current="page"' : ""}>${l.toUpperCase()}<span>${title}</span></a>`,
      )
      .join(
        "",
      )}</nav><label class="select"><select id="sample" aria-label="Sample data">${Object.entries(
      types,
    )
      .map(
        ([k, n]) =>
          `<option value="${k}" ${k === sample ? "selected" : ""}>${n}</option>`,
      )
      .join(
        "",
      )}</select>${i("ChevronDown")}</label>${iconBtn("theme", document.documentElement.classList.contains("vm-dark") ? "Sun" : "Moon", "Switch theme")}${iconBtn("reset", "TimerReset", "Reset demo")}`;
  $("#sample").onchange = (e) => {
    sample = e.target.value;
    db = read();
    resetView();
    try {
      history.replaceState(null, "", `?sample=${sample}#${mode}`);
    } catch {}
  };
}
function resetView() {
  q = scope = "";
  view = "all";
  section = "groups";
  order = "default";
  list = false;
  collapsed.clear();
  head();
  render();
  review();
  $("#main").scrollTo(0, 0);
}
function recent() {
  return db.recent.filter((x) => matches(x.id));
}
function recentRow(vertical = false) {
  const rows = recent();
  if (!rows.length || q.trim() || scope || db.ids.length < 2) return "";
  return `<section class="recent ${vertical ? "vertical" : ""}"><div class="heading">${ctl("collapse", collapsed.has("recent") ? "ChevronRight" : "ChevronDown", "Recently used", "fold", "recent")}${ctl("recent", "", "View all", "text")}</div>${
    collapsed.has("recent")
      ? ""
      : `<div class="recentrow">${rows
          .slice(0, vertical ? 5 : 6)
          .map(
            ({ id, t }) =>
              `<button data-do="launch" data-id="${id}" class="quick">${picture(id)}<span><b>${esc(name(id))}</b><small>${age(t)}</small></span></button>`,
          )
          .join("")}</div>`
  }</section>`;
}
function tile(id) {
  const pinned = db.pins.includes(id);
  return `<article class="tile" data-tile="${id}"><button class="launch" data-do="launch" data-id="${id}" aria-label="Open ${esc(name(id))}">${picture(id)}<span><b>${esc(name(id))}</b><small>${esc(ns(id) || "Shortcut")}</small></span>${i("ArrowUpRight")}</button>${pinned ? `<span class="pin" title="Pinned">${i("Pin")}</span>` : ""}${iconBtn("more", "Ellipsis", `Options for ${name(id)}`, id, "more")}</article>`;
}
function grid(ids) {
  return `<div class="grid ${list ? "rows" : ""}">${ids.map(tile).join("")}</div>`;
}
function block(title, ids, key, editable = false) {
  if (!ids.length && !editable) return "";
  return `<section class="block" id="group-${key}"><div class="heading">${ctl("collapse", collapsed.has(key) ? "ChevronRight" : "ChevronDown", title, "fold", key)}<span class="count">${ids.length}</span>${editable ? iconBtn("groupMenu", "Ellipsis", `Manage ${title}`, key) : ""}</div>${collapsed.has(key) ? "" : ids.length ? grid(ids) : ctl("editGroup", "Plus", "Add apps", "addempty", key)}</section>`;
}
function folder(g) {
  const ids = g.ids.filter(matches);
  return `<div class="folder"><button data-do="show" data-id="${g.id}"><span class="mosaic">${ids.slice(0, 4).map(picture).join("")}</span><span><b>${esc(g.name)}</b><small>${ids.length} ${ids.length === 1 ? "app" : "apps"}</small></span></button>${iconBtn("groupMenu", "Ellipsis", `Manage ${g.name}`, g.id, "more")}</div>`;
}
function rail(ids) {
  const item = (id, icon, n, count) =>
    `<button class="side ${view === id ? "active" : ""}" data-do="show" data-id="${id}">${i(icon)}<span>${esc(n)}</span><small>${count}</small></button>`;
  return `<aside class="rail"><div class="railnav">${item("all", "LayoutGrid", "All apps", ids.length)}${item("pins", "Pin", "Pinned", db.pins.filter(matches).length)}<h3>Groups</h3>${db.groups.map((g) => item(g.id, "Folder", g.name, g.ids.filter(matches).length)).join("")}${ctl("newGroup", "Plus", "New group", "text")}</div>${recentRow(true)}</aside>`;
}

function unavailable(items) {
  if (!items.length) return "";
  return `<section class="pending"><div class="heading">${ctl("collapse", collapsed.has("pending") ? "ChevronRight" : "ChevronDown", "Other installations", "fold", "pending")}<span class="count">${items.length}</span></div>${collapsed.has("pending") ? "" : `<div class="wait">${items.map((id) => `<button data-do="access" data-id="${id}">${picture(id)}<span><b>${esc(name(id))}</b><small>${id === "renovate" ? "Schedule suspended" : id === "valkey" ? "TCP service" : "Check access"}</small></span>${i("ChevronRight")}</button>`).join("")}</div>`}</section>`;
}
function tabsVisible() {
  return mode === "a" && (db.groups.length || db.pins.length);
}
function render() {
  document.body.dataset.mode = mode;
  document.title = `${options[mode]} · Apps · Cluster Desk`;
  const ids = sorted(db.ids),
    other = sorted(db.wait),
    g = groupBy(view);
  const filtered = Boolean(q.trim() || scope),
    zero = !ids.length && !other.length;
  const tools = `<div class="tools">${iconBtn("sort", "ArrowDownUp", "Sort apps")}${iconBtn("list", list ? "LayoutGrid" : "List", list ? "Grid view" : "List view")}</div>`;
  const titleBar = `<div class="titlebar"><h1>Apps</h1><div class="actions">${ctl("shortcut", "Link2", "Add shortcut", "quiet")}${ctl("market", "Store", "Marketplace", "outline")}${mode !== "c" || !db.ids.length ? ctl("newGroup", "FolderPlus", "New group", "primary") : ""}</div></div>`;
  let body = "";
  const pins = sorted(db.pins);
  const groupView =
    mode === "a" &&
    section === "groups" &&
    !filtered &&
    view === "all" &&
    (db.groups.length || db.pins.length);
  const otherIds = ids.filter(
    (id) => !db.groups.some((gr) => gr.ids.includes(id)),
  );
  if (zero && (filtered || !db.groups.length)) {
    body = `<div class="empty">${i(filtered ? "Search" : "LayoutGrid")}<h2>${filtered ? "No matching apps" : "Your apps will appear here"}</h2><p>${filtered ? "Try another name or namespace." : "Add a web shortcut or browse the Marketplace."}</p>${filtered ? ctl("clear", "", "Clear search and filters", "outline") : ctl("shortcut", "Plus", "Add shortcut", "primary")}</div>`;
  } else {
    if (mode === "b" && !filtered && view === "all" && db.groups.length)
      body += `<section><div class="heading"><h2>Groups</h2></div><div class="folders">${db.groups.map(folder).join("")}</div></section>`;
    if (view === "all" && mode !== "c" && !filtered) body += recentRow();
    if (
      ids.length ||
      view !== "all" ||
      (!filtered && db.groups.length && mode === "a")
    ) {
      let shown = g ? sorted(g.ids) : view === "pins" ? pins : ids;
      let label = g
        ? g.name
        : view === "pins"
          ? "Pinned"
          : filtered
            ? "Results"
            : "All apps";
      const tabs = tabsVisible() && !filtered && view === "all";
      if (view !== "all" && mode !== "c")
        body += ctl("back", "ArrowLeft", "All apps", "text back");
      body += `<div class="toolbar">${tabs ? `<div class="tabs">${["groups", "all", "pins"].map((v, j) => ctl("tab", "", ["My groups", "All apps", "Pinned"][j], section === v ? "selected" : "", v)).join("")}</div>` : `<h2>${esc(label)}</h2><span class="count">${shown.length}</span>${g ? iconBtn("groupMenu", "Ellipsis", "Manage group", g.id) : ""}`}${tools}</div>`;
      if (groupView) {
        body +=
          block("Pinned", pins, "pins") +
          db.groups
            .map((gr) => block(gr.name, sorted(gr.ids), gr.id, true))
            .join("") +
          block("Ungrouped", otherIds, "other");
      } else {
        if (tabs && section === "pins") shown = pins;
        if (mode === "b" && view === "all" && pins.length && !filtered)
          shown = [...pins, ...ids.filter((id) => !pins.includes(id))];
        body += shown.length
          ? grid(shown)
          : `<div class="empty">${i(g ? "FolderOpen" : "Pin")}<h2>${g ? "This group is empty" : "No pinned apps"}</h2>${g ? ctl("editGroup", "Plus", "Add apps", "outline", g.id) : "<p>Choose Pin from an app’s options.</p>"}</div>`;
      }
    }
    if (view === "all" && (section !== "pins" || filtered || !tabsVisible()))
      body += unavailable(other);
  }
  const useRail = mode === "c" && (db.ids.length || db.groups.length);
  $("#main").innerHTML =
    `${titleBar}<div class="${useRail ? "split" : ""}">${useRail ? rail(ids) : ""}<div class="content">${body}<label class="landing"><input type="checkbox" ${db.landing ? "checked" : ""} id="landing">Use Apps as my start page</label></div></div>`;
  $("#landing").onchange = (e) => {
    db.landing = e.target.checked;
    save();
    toast(
      db.landing ? "Demo start page set to Apps" : "Demo start page restored",
    );
  };
  document
    .querySelectorAll('[data-do="collapse"]')
    .forEach((el) =>
      el.setAttribute("aria-expanded", String(!collapsed.has(el.dataset.id))),
    );
}
function menu(el, html) {
  focusBack = el;
  popup.innerHTML = html;
  popup.showPopover();
  const pos = el.getBoundingClientRect(),
    w = popup.offsetWidth,
    h = popup.offsetHeight;
  popup.style.left = `${Math.max(8, Math.min(window.innerWidth - w - 8, pos.right - w))}px`;
  popup.style.top = `${Math.max(8, Math.min(window.innerHeight - h - 8, pos.bottom + h + 10 > innerHeight ? pos.top - h - 5 : pos.bottom + 5))}px`;
  popup.querySelector("button")?.focus({ preventScroll: true });
}
function show(title, html, actions = "", onSubmit = null) {
  $("#notice").textContent = "";
  if (
    !dlg.open &&
    !popup.contains(document.activeElement) &&
    document.activeElement !== document.body
  )
    focusBack = document.activeElement;
  dlg.innerHTML = `<form><div class="dialoghead"><h2 id="title">${esc(title)}</h2>${iconBtn("close", "X", "Close")}</div><div class="formbody">${html}</div><div id="error" role="alert"></div>${actions ? `<div class="formactions">${actions}</div>` : ""}</form>`;
  dlg.querySelectorAll("button[data-do]").forEach((b) => (b.type = "button"));
  dlg.querySelector("form").onsubmit = (e) => {
    e.preventDefault();
    if (onSubmit) onSubmit(new FormData(e.currentTarget));
  };
  if (!dlg.open) dlg.showModal();
  (
    dlg.querySelector("[autofocus]") ||
    dlg.querySelector(".formbody button") ||
    dlg.querySelector("button")
  ).focus();
}
const submit = (title, style = "primary") =>
  ctl("close", "", "Cancel", "quiet") +
  `<button type="submit" class="${style}">${esc(title)}</button>`;
function restoreFocus() {
  const el = focusBack?.isConnected
    ? focusBack
    : [...document.querySelectorAll("[data-do]")].find(
        (x) =>
          x.dataset.do === focusBack?.dataset.do &&
          x.dataset.id === focusBack?.dataset.id &&
          x.offsetWidth,
      );
  if (el) el.focus({ preventScroll: true });
}
function close() {
  if (dlg.open) dlg.close();
}
dlg.addEventListener("close", () => {
  if (!dlg.open) restoreFocus();
});
function update(msg) {
  close();
  save();
  render();
  if (msg) toast(msg);
}
function error(msg) {
  $("#error").textContent = msg;
}
const field = (label, key, val = "", placeholder = "", attrs = "") =>
  `<label class="field">${esc(label)}<input name="${key}" value="${esc(val)}" placeholder="${esc(placeholder)}" required ${attrs}></label>`;
function pick(id, checked) {
  return `<label class="pick">${picture(id)}<span>${esc(name(id))}</span><input name="members" type="checkbox" value="${id}" ${checked ? "checked" : ""}></label>`;
}
function groupForm(g, pre = "") {
  const sel = g?.ids || [pre];
  show(
    g ? "Edit group" : "New group",
    field(
      "Group name",
      "group",
      g?.name || "",
      "e.g. Monitoring",
      'maxlength="48" autofocus',
    ) +
      `<div class="sub"><b>Apps</b><small id="selected"></small></div><div class="picker">${db.ids.map((id) => pick(id, sel.includes(id))).join("") || "<p>You can add apps later.</p>"}</div>`,
    submit(g ? "Save changes" : "Create group"),
    (f) => {
      const val = f.get("group").trim();
      if (
        !val ||
        db.groups.some(
          (x) => x.id !== g?.id && x.name.toLowerCase() === val.toLowerCase(),
        )
      )
        return error("Choose a unique group name.");
      const group = {
        id: g?.id || `g${Date.now()}`,
        name: val,
        ids: f.getAll("members"),
      };
      if (g) Object.assign(g, group);
      else db.groups.unshift(group);
      q = scope = "";
      head();
      section = "groups";
      view = mode === "a" ? "all" : group.id;
      collapsed.delete(group.id);
      update(g ? "Group updated" : "Group created");
      $("#main").scrollTo(0, 0);
    },
  );
  const count = () =>
    ($("#selected").textContent =
      `${dlg.querySelectorAll(":checked").length} selected`);
  $(".picker").onchange = count;
  count();
}
function assign(id) {
  show(
    `Groups for ${name(id)}`,
    `<div class="picker">${db.groups.map((g) => `<label class="pick">${i("Folder")}<span>${esc(g.name)}</span><input name="groups" type="checkbox" value="${g.id}" ${g.ids.includes(id) ? "checked" : ""}></label>`).join("")}</div>${ctl("newGroup", "Plus", "New group", "text", id)}`,
    submit("Save"),
    (f) => {
      const choices = f.getAll("groups");
      for (const g of db.groups) {
        if (choices.includes(g.id)) {
          if (!g.ids.includes(id)) g.ids.push(id);
        } else g.ids = g.ids.filter((x) => x !== id);
      }
      update("Groups updated");
    },
  );
}
const summary = (id, text) =>
  `<div class="summary">${picture(id)}<div><strong>${esc(name(id))}</strong><small>${esc(text)}</small></div></div>`;
function shortcut(id) {
  const pending = db.wait.includes(id);
  const val = id ? name(id) : "";
  show(
    pending ? "Set web address" : id ? "Edit shortcut" : "Add shortcut",
    `${pending ? summary(id, ns(id)) : field("Name", "name", val, "e.g. Lab dashboard", 'maxlength="56" autofocus')}${field("Web address", "url", id && !pending ? addr(id) : "", "https://app.example", 'type="url" ' + (pending ? "autofocus" : ""))}<p>Use an existing address. This saves a shortcut without changing network access.</p>${pending ? ctl("example", "Link2", "Use sample address", "text", id) : ""}`,
    submit("Review"),
    (f) => {
      let url;
      try {
        url = new URL(f.get("url"));
      } catch {}
      if (
        !url ||
        !["http:", "https:"].includes(url.protocol) ||
        url.username ||
        url.password
      )
        return error("Enter an HTTP or HTTPS address without credentials.");
      const label = pending ? val : f.get("name").trim();
      if (!label) return error("Enter a name.");
      const key = id || `link${Date.now()}`;
      show(
        "Review shortcut",
        `<strong>${esc(label)}</strong><p class="url">${esc(url.href)}</p><p>Only this demo will remember the address.</p>`,
        submit("Save shortcut"),
        () => {
          db.links[key] = {
            name: label,
            url: url.href,
            ns: id ? ns(id) : scope,
          };
          if (!db.ids.includes(key)) db.ids.push(key);
          db.wait = db.wait.filter((x) => x !== key);
          q = "";
          view = "all";
          section = "all";
          head();
          update("Shortcut saved");
          $("#main").scrollTo(0, 0);
        },
      );
    },
  );
}
function launch(id) {
  db.recent = [
    { id, t: Date.now() },
    ...db.recent.filter((x) => x.id !== id),
  ].slice(0, 50);
  save();
  show(
    `Open ${name(id)}`,
    `<div class="destination">${picture(id)}<h2>${esc(name(id))}</h2><p class="url">${esc(addr(id))}</p><p>Simulated launch · No connection made</p></div>`,
    ctl("close", "ArrowLeft", "Back to Apps", "primary"),
  );
  render();
}
function historyList() {
  show(
    "Recently used",
    `<div class="history">${
      recent()
        .map(
          ({ id, t }) =>
            `<button data-do="launch" data-id="${id}">${summary(id, age(t))}${i("ArrowUpRight")}</button>`,
        )
        .join("") || "<p>Open an app to see it here.</p>"
    }</div>`,
    recent().length ? ctl("clearRecent", "", "Clear recent apps", "quiet") : "",
  );
}
function access(id) {
  const schedule = id === "renovate",
    tcp = id === "valkey";
  show(
    schedule ? "Schedule suspended" : tcp ? "TCP service" : "Check access",
    summary(id, `Namespace · ${ns(id)}`) +
      `<p>${schedule ? "Renovate runs on a schedule and has no web interface. The schedule is currently paused." : tcp ? "Valkey accepts connections from a database client. It has no web interface." : "Cluster Desk has no verified web address for this installation. Add an existing URL to open it from Apps."}</p>`,
    ctl("close", "", "Close", "quiet") +
      (schedule || tcp
        ? ""
        : ctl("shortcut", "Link2", "Add address", "primary", id)),
  );
}
function marketplace() {
  show(
    "Marketplace",
    `<p>Sample catalogue · Add an app to the demo library.</p><div class="history">${
      Object.keys(names)
        .filter(
          (id) =>
            !standins[id] && !db.ids.includes(id) && !db.wait.includes(id),
        )
        .map(
          (id) =>
            `<button data-do="add" data-id="${id}">${summary(id, "Add to Apps")}${i("Plus")}</button>`,
        )
        .join("") || "<p>All sample apps have been added.</p>"
    }</div>`,
  );
}

function handle(e) {
  const btn = e.target.closest("[data-do]");
  if (!btn) return;
  const { do: a, id } = btn.dataset,
    g = groupBy(id);
  if (popup.matches(":popover-open")) popup.hidePopover();
  switch (a) {
    case "sidebar":
      document.body.classList.toggle("hideNav");
      return;
    case "theme":
      document.documentElement.classList.add("switching");
      document.documentElement.classList.toggle("vm-dark");
      review();
      requestAnimationFrame(() =>
        requestAnimationFrame(() =>
          document.documentElement.classList.remove("switching"),
        ),
      );
      $('[data-do="theme"]').focus({ preventScroll: true });
      return;
    case "reset":
      db = initial();
      save();
      resetView();
      toast("Sample data restored");
      return;
    case "refresh":
      db = read();
      head();
      render();
      toast("Sample apps refreshed");
      return;
    case "clear":
      q = scope = "";
      head();
      break;
    case "show":
      view = id;
      section = "groups";
      q = "";
      head();
      $("#main").scrollTo(0, 0);
      break;
    case "back":
      view = "all";
      break;
    case "tab":
      section = id;
      break;
    case "list":
      list = !list;
      break;
    case "collapse":
      if (collapsed.has(id)) collapsed.delete(id);
      else collapsed.add(id);
      break;
    case "nav":
      if (innerWidth <= 900) document.body.classList.remove("hideNav");
      if (id === "Recent") return historyList();
      resetView();
      if (id === "Favourites") view = "pins";
      break;
    case "sort":
      return menu(
        btn,
        ["default", "abc", "recent"]
          .map((v, j) =>
            ctl(
              "order",
              order === v ? "Check" : "",
              ["Default order", "Name (A–Z)", "Recently used"][j],
              "option",
              v,
            ),
          )
          .join(""),
      );
    case "order":
      order = id;
      break;
    case "more":
      return menu(
        btn,
        ctl("launch", "ArrowUpRight", "Open app", "", id) +
          ctl(
            "pin",
            db.pins.includes(id) ? "PinOff" : "Pin",
            db.pins.includes(id) ? "Unpin" : "Pin",
            "",
            id,
          ) +
          ctl("assign", "Folders", "Manage groups", "", id) +
          ctl("shortcut", "Link2", "Edit shortcut", "", id) +
          (id.startsWith("link")
            ? ctl("remove", "Trash2", "Remove shortcut", "danger", id)
            : ""),
      );
    case "remove":
      return show(
        "Remove shortcut?",
        summary(id, addr(id)),
        submit("Remove", "remove"),
        () => {
          db.ids = db.ids.filter((x) => x !== id);
          db.groups.forEach((g) => (g.ids = g.ids.filter((x) => x !== id)));
          db.pins = db.pins.filter((x) => x !== id);
          db.recent = db.recent.filter((x) => x.id !== id);
          delete db.links[id];
          update("Shortcut removed");
        },
      );
    case "pin": {
      const pinned = db.pins.includes(id);
      db.pins = pinned ? db.pins.filter((x) => x !== id) : [id, ...db.pins];
      save();
      toast(pinned ? "Unpinned" : `${name(id)} pinned`);
      collapsed.delete("pins");
      break;
    }
    case "groupMenu":
      return menu(
        btn,
        ctl("editGroup", "Pencil", "Edit group", "", id) +
          ctl("delete", "Trash2", "Delete group", "danger", id),
      );
    case "delete":
      return show(
        "Delete group?",
        `<p>Remove “${esc(g.name)}”? Its apps will remain in All apps.</p>`,
        submit("Delete group", "remove"),
        () => {
          db.groups = db.groups.filter((x) => x.id !== id);
          view = "all";
          update("Group deleted");
        },
      );
    case "launch":
      return launch(id);
    case "newGroup":
      return groupForm(null, id);
    case "editGroup":
      return groupForm(g);
    case "shortcut":
      return shortcut(id);
    case "example":
      return (dlg.querySelector("[name=url]").value = addr(id));
    case "assign":
      return assign(id);
    case "access":
      return access(id);
    case "recent":
      return historyList();
    case "clearRecent":
      db.recent = [];
      return update("Recent apps cleared");
    case "close":
      return close();
    case "market":
      return marketplace();
    case "add":
      db.ids.push(id);
      save();
      close();
      resetView();
      section = "all";
      toast(`${name(id)} added to the demo`);
      break;
  }
  render();
  if (["list", "collapse", "tab", "show"].includes(a))
    $(`[data-do="${a}"][data-id="${id}"]`)?.focus({ preventScroll: true });
}
document.addEventListener("click", handle);
document.addEventListener("keydown", (e) => {
  if (dlg.open) return;
  if (e.key === "Escape" && !popup.matches(":popover-open")) {
    if (document.body.classList.contains("hideNav") && innerWidth <= 900)
      document.body.classList.remove("hideNav");
    else if (q) {
      q = "";
      head();
      render();
    } else if (view !== "all") {
      view = "all";
      render();
    }
  }
  if (e.key === "/" && !e.target.matches("input,select")) {
    e.preventDefault();
    $("#query").focus();
  }
  if (e.key === "Enter" && e.target.id === "query" && q.trim()) {
    const first = sorted(db.ids)[0];
    if (first) launch(first);
  }
  if (
    popup.matches(":popover-open") &&
    ["ArrowDown", "ArrowUp"].includes(e.key)
  ) {
    e.preventDefault();
    const l = [...popup.querySelectorAll("button")];
    l[
      (l.indexOf(document.activeElement) +
        (e.key === "ArrowDown" ? 1 : -1) +
        l.length) %
        l.length
    ].focus();
  }
});
dlg.addEventListener("click", (e) => {
  if (e.target === dlg) close();
});
window.onhashchange = () => {
  mode = choose();
  close();
  resetView();
};
window.onresize = () => {
  if (popup.matches(":popover-open")) popup.hidePopover();
};
nav();
resetView();
