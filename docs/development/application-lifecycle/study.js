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
  const facts = (...rows) =>
    `<dl>${rows.map(([k, v]) => `<div><dt>${k}</dt><dd>${v}</dd></div>`).join("")}</dl>`;
  const tag = (text, kind = "info") => `<span class="status ${kind}">${text}</span>`;
  const heading = (name, control = "") => `<div class="line"><h2>${name}</h2>${control}</div>`;

  const variants = {
    updates: [
      "A",
      "Update queue",
      "Compare all three running images with their patches. Choose the batch and recover the failed row.",
    ],
    stack: [
      "B",
      "Stack detail",
      "Pick a component in Fieldnotes. Inspect its release, storage and health beside the rest of the stack.",
    ],
    path: [
      "C",
      "Service path",
      "Trace a request from Web to Database. Find where traffic stops and restore the affected service.",
    ],
  };
  const params = new URLSearchParams(location.search);
  let dark = params.has("dark") || (!params.has("light") && matchMedia("(prefers-color-scheme: dark)").matches);
  const labs = {
    ready: "Image updates",
    import: "Compose import",
    failed: "Paused rollout",
    missing: "Missing ARM64",
    moved: "Tag moved",
    git: "Git-managed API",
    unsafe: "Restore unavailable",
  };
  let start = Object.hasOwn(labs, params.get("start")) ? params.get("start") : "ready";
  const url = (k) => k + ".html?" + (dark ? "dark" : "light") + "&start=" + start;
  const esc = (s) => String(s).replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll('"', "&quot;");
  const names = ["Web", "API", "Database"],
    ids = ["web", "api", "db"],
    glyphs = ["Monitor", "Container", "Database"],
    ports = [8080, 3000, 5432];
  const versions = [
    ["2.3.4", "2.3.5"],
    ["1.7.9", "1.7.10"],
    ["16.4.1", "16.4.2"],
  ];
  const hashes = [
    ["431d99bc", "72ec14aa"],
    ["c970a1b5", "a38650fe"],
    ["aa59b4e3", "90baa058"],
  ];
  const digest = (i, next = false) => "sha256:" + (next && i === 1 && s.moved ? "e48f015b" : hashes[i][+next]);
  const full = (i, next) => digest(i, next) + "4a8ba48e71f3c145dc20d31e6e1ad476c9a74523b20b93ded462c943";
  const each = (f) => names.map((n, i) => f(i, n)).join("");
  const list = (xs) => xs.map((i) => names[i]).join(" → ");
  const volume = () => (s.deploy === "live" ? s.volume : "db-data");
  const secret = () => (s.deploy === "live" ? s.binding : "fieldnotes-db");
  const desired = (i) => (s.deploy === "live" ? s.replicas[i] : [2, 2, 1][i]);
  const dataNotice = () =>
    s.volume === "db-data"
      ? "Create an empty 20 GiB claim. Files from ./data will not be copied."
      : "Use garden-postgres in place. Its contents can change. No host files will be copied.";
  const proofTime = () => (s.deploy === "live" ? "After deployment" : "08:15");
  const canRestore = () => s.mode !== "unsafe";
  const row = (name, desc, kind = "ok") =>
    `<div class="evidence ${kind}">${icon(kind === "ok" ? "CircleCheck" : kind === "bad" ? "TriangleAlert" : "Clock3", 17)}<div><b>${name}</b><small>${desc}</small></div></div>`;
  const banner = (title, body, control = "", tone = "warn") =>
    `<div class="flash ${tone}">${icon(tone === "good" ? "CircleCheck" : tone === "plain" ? "Activity" : "TriangleAlert", 20)}<div><b>${title}</b><div>${body}</div></div>${control}</div>`;
  const options = (values, current) =>
    Object.entries(values)
      .map(([key, label]) => `<option value="${key}" ${key === current ? "selected" : ""}>${label}</option>`)
      .join("");
  const segment = (group, values, current) =>
    `<div class="switch" role="group" aria-label="${group}">${Object.entries(values)
      .map(([k, label]) => button(k, label, "", `aria-pressed="${current === k}"`))
      .join("")}</div>`;
  let resize,
    trail = [],
    s,
    opener,
    notice,
    priorSelection;
  const views = {
    updates: ["Layers", "Updates"],
    stack: ["Boxes", "Components"],
    path: ["Workflow", "Service path"],
    import: ["FileCode2", "Compose"],
    history: ["History", "History"],
  };
  const initial = (mode) => ({
    mode,
    view: mode === "import" ? "import" : entry,
    focus: 1,
    chosen: [0, 1, 2],
    done: [],
    phase: "ready",
    moved: false,
    log: [],
    binding: "",
    volume: "",
    replicas: [2, 2, 1],
    draftMode: "visual",
    deploy: "draft",
    skip: false,
  });
  function reset(mode) {
    start = mode;
    s = initial(mode);
    trail = [];
    if (mode === "failed" || mode === "unsafe") pause();
  }
  function pause() {
    s.phase = "failed";
    s.focus = 1;
    s.done = s.chosen.filter((i) => i === 0);
    s.log.unshift(
      ...[
        "API · Readiness probe returned HTTP 503",
        ...(s.done.length ? ["Web · 2.3.5 verified on all replicas"] : []),
      ],
    );
  }
  const failed = () => s.phase === "failed";
  const git = () => s.mode === "git";
  const frozen = () => s.phase !== "ready";
  const missing = (i) => s.mode === "missing" && i === 1;
  const changed = (i) => s.done.includes(i) || (failed() && i === 1);
  const running = (i) => versions[i][+changed(i)];
  const health = (i) =>
    failed() && i === 1 ? "0/" + desired(1) + " ready" : desired(i) + "/" + desired(i) + " ready";
  const owner = (i) => (git() && i === 1 ? "Flux · main" : "Direct");
  function state(i) {
    if (missing(i)) return ["Missing ARM64", "bad"];
    if (s.done.includes(i)) return ["Verified", "ok"];
    if (i === 1) {
      if (failed()) return ["Probe failed", "bad"];
      if (s.phase === "restored") return ["Restored", "ok"];
      if (s.phase === "draft") return ["In review", "info"];
      if (s.phase === "merged") return ["Awaiting Flux", "pending"];
      if (s.phase === "stale") return ["Digest changed", "pending"];
    }
    if (!s.chosen.includes(i)) return ["Excluded", "muted"];
    if (s.phase === "stale") return ["Unchanged", "muted"];
    if (frozen())
      return [s.phase === "complete" || s.phase === "restored" || s.skip ? "Unchanged" : "On hold", "muted"];
    return ["Compatible", "ok"];
  }
  const controls = () =>
    `<label class="sim">Simulation <select aria-label="Simulation" data-key="scenario">${options(labs, start)}</select></label>`;
  function gallery() {
    app.innerHTML = `<header class="galleryBar">${logo}<div class="tools">Milestone 7 · Offline study ${theme()}</div></header>
 <main class="gallery"><h1>Which Fieldnotes updates are safe to apply?</h1>
 <div class="line"><p>Compare three ways to deploy a stack and recover from a partial update. Each opens the same simulated cluster.</p>${controls()}</div>
 <div class="previews">${Object.entries(variants)
   .map(
     ([k, [letter, title, copy]]) =>
       `<a href="${url(k)}"><div class="preview"><iframe inert title="${title} preview" tabindex="-1" src="${url(k)}&preview"></iframe></div><h2>${letter} · ${title}</h2><p>${copy}</p><strong>Open design ${letter} ${icon("ChevronRight", 15)}</strong></a>`,
   )
   .join("")}</div>
 <section class="panel pad">${heading("Try the same task in each design", link("reset", "Reset comparison"))}
 <ol><li>Choose <b>Compose import</b>. Replace the host folder with a claim, bind a Secret and deploy privately.</li><li>Review the three patches. Check the API digest and both architectures before applying.</li><li>When the API fails, restore just that image. Check that Web kept its update and Database kept its data.</li></ol>
 <p>Use Simulation to try a moved tag, a missing platform or a Git review. Changing the scenario resets the rehearsal. Nothing connects to a cluster.</p></section></main>`;
    resize?.disconnect();
    resize = new ResizeObserver((items) =>
      items.forEach(
        ({ target }) => (target.firstChild.style.transform = "scale(" + target.clientWidth / 1440 + ")"),
      ),
    );
    document.querySelectorAll(".preview").forEach((x) => resize.observe(x));
  }
  function rail() {
    return `${logo}<div class="cluster">${icon("Boxes", 21)}<div><small>Cluster</small>Garden lab</div></div><nav aria-label="Workspace">${[
      [
        "Workspace",
        [
          ["LayoutDashboard", "Dashboard"],
          ["LayoutGrid", "Apps"],
          ["History", "Activity", "history"],
        ],
      ],
      [
        "Compute",
        [
          ["Monitor", "Virtual machines"],
          ["Boxes", "Workloads"],
          ["Layers", "Application stacks", "stack"],
          ["Container", "Image updates", "updates"],
          ["FileCode2", "Import Compose", "import"],
          ["Workflow", "Service path", "path"],
          ["Server", "Host nodes"],
        ],
      ],
      [
        "Storage",
        [
          ["HardDrive", "Disks"],
          ["Database", "Volumes and claims", "storage"],
          ["Camera", "Recovery points", "storage"],
          ["ChartNoAxesCombined", "Longhorn"],
        ],
      ],
    ]
      .map(
        ([g, items]) =>
          `<h3>${g}</h3>${items.map(([symbol, n, id]) => (id ? button(id, icon(symbol, 15) + n, s.view === id ? "active" : "") : `<span aria-disabled="true" title="Outside this simulation">${icon(symbol, 15)}${n}</span>`)).join("")}`,
      )
      .join("")}</nav>
 <div class="session">${icon("LockKeyhole")}<div>Cluster session<small>Offline simulation</small></div>${tool("options", "Ellipsis", "Simulation options")}</div>`;
  }
  function shell() {
    const draft = s.view === "import",
      name =
        draft && s.deploy === "live"
          ? "Deployment"
          : draft
            ? "Import Compose"
            : s.view === "updates"
              ? "Image updates"
              : "Fieldnotes";
    const titleState = draft
      ? [
          s.deploy === "live" ? "Deployed" : s.deploy === "blocked" ? "Paused" : "Draft",
          s.deploy === "live" ? "ok" : "info",
        ]
      : failed()
        ? ["Rollout paused", "bad"]
        : s.phase === "restored"
          ? ["Recovered", "ok"]
          : s.phase === "complete"
            ? ["Verified", "ok"]
            : s.phase === "merged"
              ? ["Awaiting Flux", "pending"]
              : s.phase === "draft"
                ? ["Draft PR", "info"]
                : s.phase === "stale" || s.mode === "missing"
                  ? ["Review needed", "pending"]
                  : [s.view === "updates" ? "3 patches" : "Running", s.view === "updates" ? "info" : "ok"];
    const tabs = [entry, ...Object.keys(views).filter((x) => x !== entry)]
      .map((k) =>
        button(
          k,
          icon(views[k][0]) + views[k][1],
          "",
          `role="tab" id="tab-${k}" aria-controls="area" aria-selected="${s.view === k}" tabindex="${s.view === k ? 0 : -1}" ${s.view === k ? 'aria-current="page"' : ""}`,
        ),
      )
      .join("");
    return `<aside class="rail">${rail()}</aside><div class="page">
<header><div class="crumbs">${tool("collapse", "PanelLeft", app.classList.contains("collapsed") ? "Show navigation" : "Hide navigation", "desktop")}${tool("menu", "PanelLeft", "Navigation", "mobile")}<span class="phoneLabel">Simulation</span>${tool("designs", "Ellipsis", "Compare designs", "desktop")}<div class="trail">${icon("LayoutDashboard", 15)} Garden lab ${icon("ChevronRight", 14)} Stacks ${icon("ChevronRight", 14)} garden ${icon("ChevronRight", 14)} <b>Fieldnotes</b></div></div>
<div class="tools">${button("search", icon("Search") + "<span>Search</span><kbd>⌘ K</kbd>", "search", 'aria-label="Search"')}${theme()}${button("scope", "garden" + icon("ChevronDown", 14), "scope")}${tool("refresh", "RefreshCw", "Refresh evidence")}${tool("options", "Ellipsis", "Simulation options", "mobile")}</div></header>
<main tabindex="-1"><div class="context">${link(trail.length ? "back" : "designs", icon("ArrowLeft", 16) + (trail.length ? "Back to " + views[trail.at(-1)][1] : "Compare designs"))}${link("inspect", icon("PanelRight", 16) + " Inspector")}</div>
<div class="line heading"><div class="identity">${icon(views[s.view][0], 46)}<div><div class="line"><h1>${name}</h1>${tag(...titleState)}</div><p>${name === "Fieldnotes" ? "Application stack" : "Fieldnotes"} · garden · ${draft ? "compose.yaml" : "3 components"}</p></div></div>
<div class="commands" role="group" aria-label="Stack actions"><div>${tool("import", "FileCode2", "Import Compose")}${tool("storage", "Database", "Data protection")}</div><div>${tool("tasks", "ListChecks", "Task history")}${tool("rules", "SlidersHorizontal", "Update policy")}</div><div>${tool("options", "Ellipsis", "More actions")}</div></div></div>
<div role="tablist" class="sections" aria-label="Stack views">${tabs}</div>
<div id="area" role="tabpanel" aria-labelledby="tab-${s.view}">${draft ? importView() : s.view === "history" ? historyView() : alerts() + { stack: stackView, path: pathView, updates: updatesView }[s.view]()}</div>
</main><footer>${button("tasks", icon("ListChecks") + " Recent tasks · " + s.log.length, "recent")}<span>${variants[entry].slice(0, 2).join(" · ")}</span>${button("options", "Simulation · " + labs[start] + icon("ChevronUp", 14), "eventMenu")}${link("reset", "Reset")}<a href="${url("index")}">Compare designs</a></footer></div>`;
  }

  const patches = () => s.chosen.filter((i) => !missing(i));
  const statusTone = (i) => (state(i)[1] === "muted" ? "dim" : state(i)[1]);
  const focusLabel = (i) =>
    s.done.includes(i)
      ? "Previous"
      : failed() && i === 1
        ? canRestore()
          ? "Restore to"
          : "Previous · unavailable"
        : s.phase === "restored" && i === 1
          ? "Rejected"
          : "Proposed";
  function alerts() {
    const left = s.done.includes(0) ? "Web 2.3.5 verified." : "Web unchanged.";
    if (failed() && !canRestore())
      return banner(
        "API restore blocked",
        "The previous digest is unavailable. Database stays on hold. Inspect recovery points before choosing a compatible release.",
        button("storage", "Check recovery"),
        "fault",
      );
    if (failed() && s.pr)
      return banner(
        s.pr === "merged" ? "Reverse change merged · Awaiting Flux" : "Reverse PR #43 awaits review",
        "API still returns HTTP 503. Web and Database are unchanged.",
        action(
          s.pr === "merged" ? "reverse" : "revmerge",
          s.pr === "merged" ? "Simulate reconciliation" : "Simulate merge",
        ),
      );
    if (failed())
      return banner(
        "API failed its readiness check",
        `${left} 0 of ${desired(1)} new API Pods ready. Database ${s.chosen.includes(2) && !s.skip ? "on hold" : "unchanged"}.`,
        action("restore", "Review API restore"),
        "fault",
      );
    if (s.phase === "restored")
      return banner(
        "API 1.7.9 restored",
        left +
          " Database unchanged. API endpoints ready · " +
          desired(1) +
          "/" +
          desired(1) +
          ". GET /notes returned HTTP 200.",
        link("proof", "View checks"),
        "good",
      );
    if (s.phase === "complete")
      return banner(
        "Update verified",
        list(s.done) + " · Replicas and endpoints ready. /notes returned HTTP 200.",
        link("proof", "View checks"),
        "good",
      );
    if (s.phase === "stale")
      return banner(
        "The API tag moved after review",
        "1.7.10 now resolves to e48f015b. Nothing was applied. Check the new digest before reviewing again.",
        action("resolve", "Refresh digest"),
      );
    if (s.phase === "draft")
      return banner(
        "Draft #42 awaits review",
        "No live image has changed. A reviewer must approve and merge the change in Git.",
        action("merge", "Simulate merge"),
        "plain",
      );
    if (s.phase === "merged")
      return banner(
        "Merged · Flux has not reconciled",
        "Commit 8c21be4 is on main. The cluster still runs API 1.7.9.",
        action("reconcile", "Simulate reconciliation"),
      );
    if (s.mode === "missing")
      return banner(
        "API 1.7.10 is missing Linux ARM64",
        "Keep the current API image. Only compatible components can be reviewed.",
        link("platform", "Check platforms"),
      );
    if (s.mode === "moved" && !s.moved)
      return banner(
        "Simulation · Moving tag",
        "The registry will change the API digest between review and apply.",
        "",
        "plain",
      );
    if (git())
      return banner(
        "Flux manages the API",
        "Prepare a separate pull request. Direct changes to this Deployment are blocked.",
        "",
        "plain",
      );
    return "";
  }
  const selection = () => `<span class="numbers">${patches().length} of 3 selected</span>`;
  function reviewControl() {
    if (failed())
      return `<div class="actions">${!s.skip && s.chosen.includes(2) ? button("skip", "Skip remaining") : ""}${button("recheck", "Recheck API")}</div>`;
    if (frozen()) return link("history", "View activity " + icon("ChevronRight", 14));
    return button(
      "review",
      git()
        ? "Review Git change"
        : patches().length === 1
          ? "Review " + names[patches()[0]] + " update"
          : "Review " + patches().length + " updates",
      "primary",
      patches().length ? "" : "disabled",
    );
  }
  const pick = (i) =>
    `<input type="checkbox" data-check="${i}" aria-label="Include ${names[i]}" ${s.chosen.includes(i) ? "checked" : ""} ${frozen() || missing(i) || git() ? "disabled" : ""}>`;
  function identity(i) {
    return `<span class="unit">${icon(glyphs[i], 21)}<span><b>${names[i]}</b><small>${owner(i)} · ${health(i)}</small></span></span>`;
  }
  const version = (i, proposal) =>
    `<div class="version"><small>${proposal ? focusLabel(i) : "Running"}</small><strong>${proposal ? versions[i][+!changed(i)] : running(i)}</strong><code>${digest(i, proposal ? !changed(i) : changed(i))}</code></div>`;
  const diff = (i) =>
    `<div class="delta">${version(i, false)}${icon("ChevronRight", 19)}${version(i, true)}</div>`;
  function evidence(i) {
    const failure = failed() && i === 1;
    return `<div class="checks">${failure ? row("GET /ready · HTTP 503", "0 ready endpoints · Readiness probe failed", "bad") : row("Linux · AMD64", "Digest verified")}
 ${failure && !canRestore() ? row("Restore unavailable", "The registry no longer has 1.7.9.", "bad") : missing(i) ? row("Linux · ARM64 missing", "Keep 1.7.9 on this cluster.", "bad") : row(failure ? "Previous image available" : "Linux · ARM64", failure ? "Both Linux platforms verified" : "Digest verified")}
 ${i === 2 ? row("Restore verified", volume() + " · 20 GiB · " + proofTime()) : row(i === 0 ? "API contract unchanged" : "No schema change", i === 0 ? "Uses /api/v1" : "Database volume retained")}</div>`;
  }
  function updatesView() {
    return `<section class="panel queue"><div class="line qhead"><h2>Fieldnotes</h2><div class="actions">${link("rules", icon("SlidersHorizontal", 16) + " Patch only")}${button("refresh", icon("RefreshCw", 15) + " Check images")}</div></div>
<div class="qrow qlabels"><span>Component</span><span>Running</span><span>${frozen() ? "Compared with" : "Proposed"}</span><span>Linux platforms</span><span>${frozen() ? "Result" : "Review"}</span></div>
${each((i, n) => `<div class="qrow ${s.focus === i ? "picked" : ""}"><div class="who">${pick(i)}${button("focus" + i, identity(i), "quiet", `aria-pressed="${s.focus === i}"`)}</div>${version(i, false)}${version(i, true)}<span class="arch">${icon("Cpu", 15)} ${missing(i) ? "AMD64 only" : "AMD64 + ARM64"}</span>${button("focus" + i, `<span class="${statusTone(i)}">${state(i)[0]}</span>` + icon("ChevronRight", 15), "rowlink", `aria-label="Inspect ${n}"`)}</div>`)}
<div class="bottom"><span>${frozen() ? "Operation U-142" : selection() + " · " + (list(patches()) || "Choose a component")}</span>${reviewControl()}</div></section>
<div class="split">${comparison(s.focus)}<section class="panel pad">${heading(names[s.focus] + " checks", link("platform", "All platforms"))}${evidence(s.focus)}</section></div>`;
  }
  function comparison(i) {
    return `<section class="panel pad">${heading(names[i] + " image", link("digest", "Full digests"))}${diff(i)}<p class="registry">${icon("Container", 16)} registry.example.test/fieldnotes/${ids[i]}</p></section>`;
  }
  function stackView() {
    const i = s.focus;
    return `<div class="master">
 <section class="panel components">${heading("Components", frozen() ? "" : selection())}
 ${each((j, n) => `<div class="component ${i === j ? "picked" : ""}">${pick(j)}${button("focus" + j, identity(j) + `<span class="vpair">${running(j)}${frozen() ? "" : " → " + versions[j][1]} <small class="${statusTone(j)}">${state(j)[0]}</small></span>` + icon("ChevronRight", 16), "quiet", `aria-pressed="${i === j}"`)}</div>`)}
 <div class="bottom">${link("import", icon("FileCode2", 15) + " Compose draft")}${reviewControl()}</div></section>
 <section class="panel pad detail">${heading(icon(glyphs[i], 20) + " " + names[i] + " release", link("digest", "Full digests"))}
 ${diff(i)}${evidence(i)}
 <div class="bottom"><span>${owner(i)} · ${ids[i]}:${ports[i]}</span>${frozen() ? link("inspect", "Inspect " + names[i]) : button("only" + i, "Review " + names[i] + " only", "", missing(i) || (git() && i !== 1) ? "disabled" : "")}</div>
 </section></div>
 <section class="panel pad summary">${heading("Stack resources", link("storage", "Recovery details"))}<div class="resourceFacts">${[
   ["Network", "Internal only"],
   ["Database claim", volume() + " · 20 GiB"],
   ["Secret reference", secret()],
   ["Image policy", link("rules", "Patch only")],
 ]
   .map(([k, v]) => `<div><small>${k}</small><b>${v}</b></div>`)
   .join("")}</div></section>`;
  }
  function pathView() {
    const i = s.focus;
    return `<section class="panel map">
 <div class="line qhead"><h2>${icon("Workflow", 19)} Request path</h2>${link("proof", failed() ? "GET /notes · HTTP 503" : "GET /notes · HTTP 200")}</div>
 <div class="route">${each((j, n) => `${j ? `<div class="wire ${failed() ? (j === 1 ? "broken" : "unobserved") : ""}"><small>${j === 1 ? "HTTP" : failed() ? "Untested" : "TCP"}</small>${icon("ChevronRight", 15)}</div>` : ""}${button("focus" + j, `<span class="line">${icon(glyphs[j], 23)} <b>${n}</b> <span class="${failed() && j === 1 ? "bad" : "ok"}">${health(j)}</span></span><span class="versions">${running(j)} ${frozen() ? "" : icon("ChevronRight", 15) + " " + versions[j][1]}</span><small>${ids[j]}:${ports[j]} · ${state(j)[0]}</small>`, "station", `aria-pressed="${i === j}"`)}`)}</div>
 <div class="bottom">${link("storage", icon("Database", 16) + " " + volume() + " · Retained")}${reviewControl()}</div></section>
 <div class="split"><section class="panel pad">${heading(names[i] + " impact", link("digest", "Full digests"))}${diff(i)}<p>${["Serves /notes. A failed release affects the web interface only.", "Web depends on this service. Without a ready API endpoint, /notes fails even if the database is healthy.", "Both services depend on this data. Check the verified restore point before updating."][i]}</p></section>
 <section class="panel steps">${heading("Update order", frozen() ? "" : selection())}${each((j, n) => `<label>${pick(j)}<b>${j + 1}. ${n}</b><span class="${statusTone(j)}">${state(j)[0]}</span></label>`)}
 <div class="bottom">${link("platform", "Check platforms")}<span>ClusterIP · Internal only</span></div></section></div>`;
  }
  function historyView() {
    return `<section class="panel pad">${heading("Fieldnotes activity", link("reset", "Reset simulation"))}${s.log.length ? s.log.map((x) => row(x, "Garden lab · garden", x.includes("503") ? "bad" : "ok")).join("") : "<p>No simulated changes yet.</p>"}${row("Restore rehearsal passed", proofTime() + " · " + volume() + " · checksum matched")}</section>`;
  }

  const choices = {
    volume: {
      "": "Choose storage",
      "db-data": "New claim · db-data · 20 GiB",
      "garden-postgres": "Existing · garden-postgres · 20 GiB",
    },
    binding: { "": "Choose an existing Secret", "fieldnotes-db": "fieldnotes-db", "garden-db": "garden-db" },
  };
  function yaml() {
    return `services:
  web:
    image: fieldnotes/web:2.3.4
    replicas: ${s.replicas[0]}
    depends_on: [api]
  api:
    image: fieldnotes/api:1.7.9
    replicas: ${s.replicas[1]}
    depends_on: [db]
  db:
    image: fieldnotes/db:16.4.1
    volume: ${s.volume || "unbound"}
    secretRef: ${s.binding || "unbound"}`;
  }
  const source = `services:
  web:
    image: fieldnotes/web:2.3.4
    ports: ["8080"]
    depends_on: [api]
  api:
    image: fieldnotes/api:1.7.9
    depends_on: [db]
  db:
    image: fieldnotes/db:16.4.1
    volumes:
      - ./data:/var/lib/postgresql/data
    environment:
      POSTGRES_PASSWORD: [redacted]`;
  const lines = (raw) =>
    raw
      .split("\n")
      .map(
        (line, j) =>
          `<span class="${(j === 11 && !s.volume) || (j === 13 && !s.binding) ? "marked" : ""}"><i>${j + 1}</i>${esc(line).replace(/^(\s*)([\w_]+:)/, "$1<b>$2</b>")}</span>`,
      )
      .join("");
  function importView() {
    const live = s.deploy === "live",
      interrupted = s.deploy === "blocked",
      open = [s.volume, s.binding].filter((x) => !x).length;
    if (s.phase !== "ready")
      return banner(
        "Fieldnotes already exists",
        "Finish the current update before importing another stack. Choose Compose import in Simulation to start a separate rehearsal.",
        button("options", "Simulation options"),
      );
    if (live || interrupted)
      return (
        banner(
          live ? "All three services verified" : "API denied by admission",
          live
            ? "Garden lab · garden · Internal only. /notes returned HTTP 200."
            : "Database already passed its data check. Correct the API request before continuing.",
          live ? action("begin", "Check image updates") : action("retry", "Review API retry"),
          live ? "good" : "warn",
        ) +
        `<section class="panel pad">${heading("Deployment D-108", link("tasks", "Task history"))}${row("Database · Verified", s.volume + " · UID " + (s.volume === "db-data" ? "458d" : "70ad") + " · 20 GiB · retained")}${row("API · " + (live ? "Verified" : "Stopped"), live ? s.replicas[1] + " ready endpoints" : "CPU request exceeds the limit", live ? "ok" : "bad")}${row("Web · " + (live ? "Verified" : "Waiting"), live ? "ClusterIP · " + s.replicas[0] + " ready endpoints" : "Requires API readiness", live ? "ok" : "dim")}</section>`
      );
    const summary = `<div class="conversion">${[2, 1, 0].map((j, k) => `<div><span>${k + 1}</span>${icon(glyphs[j], 20)}<div><b>${names[j]}</b><small>${["Wait for API · ClusterIP", "Wait for Database · ClusterIP", "Start after storage binds"][j]}</small></div>${j === 2 ? "1 replica" : `<label>Replicas <select data-key="count${j}" aria-label="${names[j]} replicas">${options({ 1: 1, 2: 2, 3: 3 }, String(s.replicas[j]))}</select></label>`}</div>`).join("")}</div>`;
    const sourcePane = `<pre class="source" aria-label="Redacted Compose example">${lines(source)}</pre><p>Local sample · No host files, variables or image layers read.</p>`;
    const editor = `<section class="panel pad editor"><div class="line"><h2>${s.draftMode === "source" ? "compose.yaml" : "Deployment order"}</h2>${segment("Editor", { source: "Source", visual: "Visual", yaml: "YAML" }, s.draftMode)}</div>${s.draftMode === "source" ? sourcePane : s.draftMode === "yaml" ? `<label for="yaml">Stack draft · Edit replicas (1–3) or use a listed binding</label><textarea spellcheck="false" id="yaml">${esc(s.raw ?? yaml())}</textarea><p id="syntax" role="alert"></p><div class="actions">${button("discard", "Discard edits")}${action("save", "Use YAML")}</div>` : summary + `<p>Startup dependencies become readiness checks. Each service stays private until a separate publishing review.</p>`}</section>`;
    const form = `<section class="panel pad bindings">${heading("Database bindings", tag(open ? open + " unresolved" : "Ready", open ? "pending" : "ok"))}
<p>Choose resources in <b>garden</b>. The source stays on this device.</p>
${Object.entries(choices)
  .map(
    (
      [k, opts],
      j,
    ) => `<label>${j ? "Password reference" : "Data volume"}<small>${j ? "Line 14 · Replace the redacted password." : "Line 12 · Replace the host directory ./data."}</small>
<select data-key="${k}" ${s.draftMode === "yaml" ? "disabled" : ""} aria-label="${j ? "Password reference" : "Data volume"}">${options(opts, s[k])}</select></label>`,
  )
  .join("")}
${s.volume ? `<p class="bindingNote">${dataNotice()}</p>` : ""}
<div class="bottom">${button("discardImport", "Cancel")}${button("deploy", "Review deployment", "primary", open || s.draftMode === "yaml" ? "disabled" : "")}</div></section>`;
    return `${entry === "path" ? '<div class="chain">Database → API → Web · Start each service only when its dependency is ready.</div>' : ""}<div class="split">${entry === "stack" ? form + editor : editor + form}</div>`;
  }
  function saveYaml() {
    const raw = document.querySelector("#yaml").value.trimEnd(),
      prior = yaml().split("\n");
    const parsed = raw.split("\n"),
      ok =
        parsed.length === prior.length &&
        parsed.every((l, i) => {
          if ([3, 7].includes(i)) return /^    replicas: [1-3]$/.test(l);
          if ([11, 12].includes(i)) {
            const field = i === 11 ? "volume" : "secretRef",
              v = l.slice(6 + field.length);
            return (
              l.startsWith("    " + field + ": ") &&
              (v === "unbound" || (!!v && Object.hasOwn(choices[i === 11 ? "volume" : "binding"], v)))
            );
          }
          return l === prior[i];
        });
    if (!ok) {
      document.querySelector("#syntax").textContent =
        "Draft unchanged. Keep the sample fields and indentation. Edit only replica counts or listed bindings.";
      document.querySelector("#yaml").focus();
      return false;
    }
    s.replicas = [+parsed[3].at(-1), +parsed[7].at(-1), 1];
    ["volume", "binding"].forEach((k, j) => {
      const v = parsed[11 + j].split(": ")[1];
      s[k] = v === "unbound" ? "" : v;
    });
    s.raw = undefined;
    s.draftMode = "visual";
    return true;
  }
  function dialog(title, body, cta = "", confirm = "", extra = "") {
    if (!modal.open) opener = document.activeElement;
    modal.innerHTML = `<h2 tabindex="-1" id="title">${title}</h2>${body}<div class="actions">${extra}${button("close", cta ? "Cancel" : "Close")}${cta ? action(cta, confirm) : ""}</div>`;
    if (!modal.open) modal.showModal();
    modal.scrollTop = 0;
    modal.querySelector("h2").focus();
  }
  function review() {
    const scope = patches();
    if (!scope.length || frozen()) return;
    const details = scope
      .map(
        (i) =>
          `<section class="reviewItem"><div class="line"><strong>${names[i]} · ${ids[i]}</strong>${owner(i)}</div>${diff(i)}<details><summary>Full image references</summary>${hashLines(i)}</details></section>`,
      )
      .join("");
    dialog(
      git() ? "Review API proposal" : "Review image changes",
      `<p>Fieldnotes · garden · Garden lab</p><p>${git() ? "Create a draft in garden-config. A merge requires a reviewer." : "Image only · " + list(scope) + ". Stop at the first failed health check."}</p>${details}<p>Linux AMD64 and ARM64 verified. ${scope.includes(2) ? "Database · restore verified for " + volume() + ". No migration planned." : ""} Live workloads keep their sidecars and storage.</p>`,
      "apply",
      git() ? "Create draft PR" : scope.length === 1 ? "Apply update" : "Apply " + scope.length + " updates",
    );
  }
  function hashLines(i) {
    return [false, true]
      .map(
        (n) =>
          `<small>${n ? focusLabel(i) : "Running"}</small><code class="hashline">registry.example.test/fieldnotes/${ids[i]}@${full(i, n ? !changed(i) : changed(i))}</code>`,
      )
      .join("");
  }
  function optionsDialog() {
    dialog(
      "Simulation",
      `${controls()}<p>Changing the scenario resets the rehearsal. All resources are synthetic.</p><div class="shortcuts">${button("rules", "Update policy")}${button("storage", "Data protection")}${button("import", "Import Compose")}${button("reset", "Reset simulation")}${button("designs", "Compare designs")}</div>`,
    );
  }
  function resetTo(mode) {
    reset(mode);
    if (mode === "missing") s.chosen = [0, 2];
    if (mode === "git") s.chosen = [1];
    if (mode === "import") s.draftMode = entry === "updates" ? "source" : "visual";
  }
  function paint(focus, top = false) {
    document.documentElement.classList.toggle("vm-dark", dark);
    if (entry === "index") {
      gallery();
      return;
    }
    app.innerHTML = shell();
    const current = app.querySelector("[aria-selected=true]");
    if (current)
      current.parentElement.scrollLeft = Math.max(
        0,
        current.offsetLeft -
          current.parentElement.offsetLeft +
          current.offsetWidth -
          current.parentElement.clientWidth +
          8,
      );
    const target = focus && Array.from(app.querySelectorAll(focus)).find((el) => el.getClientRects().length);
    if (target) target.focus({ preventScroll: true });
    if (top) {
      window.scrollTo(0, 0);
      if (!target) {
        const result = app.querySelector(".flash");
        if (result) {
          result.tabIndex = -1;
          const summary = [...result.querySelector("div").children].map((node) => node.textContent).join(". ");
          announce(summary);
        } else announce("");
        (result || app.querySelector("main")).focus({ preventScroll: true });
      }
    }
  }
  function toast(text) {
    clearTimeout(notice);
    document.querySelector(".toast")?.remove();
    const el = document.createElement("div");
    el.className = "toast";
    el.textContent = text;
    app.append(el);
    announce(text);
    notice = setTimeout(() => el.remove(), 2200);
  }
  function go(view, back = false) {
    if (s.view !== view && !back) trail.push(s.view);
    s.view = view;
    paint("#tab-" + view, true);
    app.querySelector("#tab-" + view).scrollIntoView({ inline: "nearest", block: "nearest" });
  }
  function close() {
    if (modal.open) modal.close();
    if (opener?.isConnected) opener.focus({ preventScroll: true });
  }
  function act(id) {
    const i = s.focus;
    if (id === "close") {
      close();
      if (priorSelection) {
        s.chosen = priorSelection;
        priorSelection = null;
        paint('[data-do="only' + s.focus + '"]');
      }
      return;
    }
    if (id === "designs") {
      location.href = url("index");
      return;
    }
    if (id === "options") {
      optionsDialog();
      return;
    }
    if (id === "search" || id === "menu") {
      dialog(
        id === "search" ? "Find a view" : "Navigation",
        `${id === "search" ? '<input type="search" id="lookup" aria-label="Filter views" placeholder="Find a view">' : ""}<div class="shortcuts">${Object.entries(
          views,
        )
          .map(([k, [g, n]]) => button(k, icon(g) + n))
          .join("")}</div><p id="empty" hidden>No matching views.</p>`,
      );
      modal.querySelector("input")?.focus();
      return;
    }
    if (id === "scope")
      return dialog(
        "Namespace",
        facts(["Cluster", "Garden lab"], ["Namespace", "garden"], ["Stack", "Fieldnotes"]) +
          `<p>This rehearsal is scoped to the garden namespace.</p>`,
      );
    if (id === "rules")
      return dialog(
        "Update policy",
        facts(
          ["Scope", "Fieldnotes · garden"],
          ["Channel", "Patch only"],
          ["Automatic updates", "Off"],
          ["Prereleases", "Excluded"],
          ["Registry", "Garden registry"],
        ) +
          `<p>1.7.10 follows 1.7.9. Minor releases such as 1.8.0 are outside this rehearsal. A moved tag requires a new review.</p>`,
      );
    if (id === "tasks")
      return dialog("Recent tasks", historyView().replace(link("reset", "Reset simulation"), ""));
    if (id === "digest") return dialog(names[i] + " image digests", hashLines(i));
    if (id === "platform")
      return dialog(
        "Linux platform checks",
        each((j, n) =>
          row(
            n + " " + versions[j][1],
            missing(j) ? "AMD64 only · ARM64 is required" : "ARM64 and AMD64 verified",
            missing(j) ? "bad" : "ok",
          ),
        ) + "<p>Registry metadata only · No layers downloaded. Advisory source unavailable.</p>",
      );
    if (id === "storage")
      return dialog(
        "Database protection",
        facts(
          ["Claim", volume()],
          ["Capacity", "20 GiB"],
          ["Policy", "Retain"],
          ["Recovery point", "R-018 · Private restore verified"],
          ["Last rehearsal", proofTime()],
          ["Data marker", "Verified"],
        ) +
          (canRestore()
            ? "<p>Image reversal leaves the data untouched. A schema change requires a separate recovery plan.</p>"
            : "<p>R-018 protects database files only. Ask the registry owner to recover API 1.7.9 at the previous digest. Verify both Linux platforms before reviewing the API again.</p>"),
      );
    if (id === "inspect")
      return dialog(
        "Fieldnotes · " + names[i],
        facts(
          ["Namespace", "garden"],
          ["Owner", owner(i)],
          ["Service", "ClusterIP · " + ports[i]],
          ["Replicas", health(i)],
          ["Image", running(i)],
          ["Access", "Internal only"],
        ) + hashLines(i),
      );
    if (id === "proof")
      return dialog(
        "Live checks",
        each((j, n) =>
          row(
            n + " · " + running(j),
            health(j) + " · " + (j === 1 && failed() ? "No endpoints" : "Endpoints ready"),
            j === 1 && failed() ? "bad" : "ok",
          ),
        ) +
          row("GET /notes", failed() ? "HTTP 503" : "HTTP 200", failed() ? "bad" : "ok") +
          row("Data marker", "Matched · " + volume() + " retained"),
      );
    if (id === "review") return review();
    if (id === "restore") {
      if (!failed() || !canRestore() || s.pr) return;
      return dialog(
        "Restore API 1.7.9",
        `<p>Fieldnotes · garden · API container only</p>${hashLines(1)}<p>Web stays on ${running(0)}. Database stays on 16.4.1. Restoring an image cannot reverse database changes.</p>`,
        git() ? "reversePR" : "reverse",
        git() ? "Create reverse PR" : "Restore API",
      );
    }
    if (id === "deploy")
      return dialog(
        "Review deployment",
        `<p>Fieldnotes · garden · Garden lab</p>${facts(["Database", s.volume + " · 20 GiB"], ["Secret reference", s.binding], ["API", s.replicas[1] + " replicas"], ["Web", s.replicas[0] + " replicas"], ["Access", "Internal only"])}<p>${dataNotice()}</p><p>Start Database → API → Web. Wait for ready endpoints at each step. Keep the claim on failure. No Ingress will be created.</p>`,
        "install",
        "Deploy stack",
        button("deny", "Simulate API denial", "quiet"),
      );
    if (id === "retry")
      return dialog(
        "Retry API admission",
        facts(
          ["Database", "Verified · UID " + (s.volume === "db-data" ? "458d" : "70ad")],
          ["Claim", s.volume + " · unchanged"],
          ["API CPU", "500m → 250m"],
          ["Then", "Start Web"],
        ) + `<p>The verified database and its volume will be reused.</p>`,
        "install",
        "Retry API",
      );
    if (id === "discardImport")
      return dialog(
        "Leave import?",
        `<p>The local draft will be discarded. Existing workloads will stay as they are.</p>`,
        "abandon",
        "Discard draft",
      );
    if (id === "skip")
      return dialog(
        "Stop this batch?",
        `<p>Database will stay on 16.4.1. The failed API still needs attention.</p>`,
        "stop",
        "Skip Database",
      );
    if (id === "reversePR") {
      s.pr = "draft";
      s.log.unshift("Reverse PR #43 opened");
    }
    if (id === "revmerge") {
      s.pr = "merged";
      s.log.unshift("Reverse PR #43 merged · Awaiting Flux");
    }
    close();
    if (id === "theme") {
      dark = !dark;
      paint('[data-do="theme"]');
      return;
    }
    if (id === "reset") {
      resetTo("ready");
      paint(null, true);
      return;
    }
    if (id === "collapse") {
      app.classList.toggle("collapsed");
      paint('[data-do="collapse"]');
      return;
    }
    if (id === "refresh") {
      toast(
        failed()
          ? "Rechecked · API still returns HTTP 503"
          : "Evidence refreshed · " + (s.mode === "missing" ? "ARM64 still missing" : "No changes"),
      );
      return;
    }
    if (id === "back") {
      go(trail.pop(), true);
      return;
    }
    if (Object.hasOwn(views, id)) {
      go(id);
      return;
    }
    if (id.startsWith("focus")) {
      s.focus = +id.at(-1);
      paint('[data-do="' + id + '"]');
      return;
    }
    if (id.startsWith("only")) {
      priorSelection = s.chosen;
      s.chosen = [+id.at(-1)];
      paint('[data-do="' + id + '"]');
      review();
      return;
    }
    if (id === "save" && !saveYaml()) return;
    if (id === "discard") {
      s.raw = undefined;
      s.draftMode = "visual";
    }
    if (["visual", "source", "yaml"].includes(id)) {
      if (s.draftMode === "yaml" && s.raw !== undefined && id !== "yaml" && !saveYaml()) return;
      s.draftMode = id;
      paint('[data-do="' + id + '"]');
      return;
    }
    if (id === "abandon") {
      s.binding = "";
      s.volume = "";
      s.raw = undefined;
      s.replicas = [2, 2, 1];
      go(entry);
      return;
    }
    if (id === "deny") {
      s.deploy = "blocked";
      s.log.unshift("D-108 · API admission denied. Database verified.");
    }
    if (id === "install") {
      const { binding, volume, replicas, log } = s;
      resetTo("ready");
      Object.assign(s, { binding, volume, replicas, log, view: "import", deploy: "live" });
      s.log.unshift("D-108 · Database → API → Web verified · Private restore check passed");
    }
    if (id === "begin") {
      const { log, binding, volume, replicas } = s;
      resetTo("ready");
      Object.assign(s, { log, binding, volume, replicas, deploy: "live" });
      go(entry);
      return;
    }
    if (id === "apply") {
      priorSelection = null;
      if (s.mode === "moved" && !s.moved && s.chosen.includes(1)) {
        s.phase = "stale";
        s.log.unshift("API tag moved · No writes");
      } else if (git()) {
        s.phase = "draft";
        s.log.unshift("Draft #42 created");
      } else if (s.chosen.includes(1)) pause();
      else {
        s.done = patches();
        s.phase = "complete";
        s.log.unshift(list(s.done) + " · Verified");
      }
    }
    if (id === "resolve") {
      s.moved = true;
      s.phase = "ready";
      s.focus = 1;
    }
    if (id === "merge") {
      s.phase = "merged";
      s.log.unshift("PR #42 merged · Reconciliation pending");
    }
    if (id === "reconcile") pause();
    if (id === "recheck") {
      toast("API · HTTP 503 · 0 ready endpoints");
      return;
    }
    if (id === "stop") {
      s.skip = true;
      s.log.unshift("Database skipped");
    }
    if (id === "reverse" && canRestore() && (!git() || s.pr === "merged")) {
      s.phase = "restored";
      s.log.unshift("API restored · 1.7.9 · /notes returned HTTP 200");
    }
    paint(null, true);
  }
  modal.addEventListener("cancel", (e) => {
    e.preventDefault();
    act("close");
  });
  document.addEventListener("click", (e) => {
    const btn = e.target.closest("button[data-do]");
    if (btn) act(btn.dataset.do);
  });
  document.addEventListener("input", (e) => {
    if (e.target.id === "yaml") s.raw = e.target.value;
    if (e.target.id === "lookup") {
      const choices = modal.querySelectorAll(".shortcuts button");
      choices.forEach((x) => (x.hidden = !x.textContent.toLowerCase().includes(e.target.value.toLowerCase())));
      modal.querySelector("#empty").hidden = [...choices].some((x) => !x.hidden);
    }
  });
  document.addEventListener("change", (e) => {
    const { key, check } = e.target.dataset,
      value = e.target.value;
    if (key === "scenario") {
      close();
      resetTo(value);
      paint(null, true);
      return;
    }
    if (check !== undefined) {
      const i = +check;
      s.chosen = e.target.checked ? [...s.chosen, i].sort() : s.chosen.filter((j) => j !== i);
      paint('[data-check="' + i + '"]');
      return;
    }
    if (!key) return;
    if (key.startsWith("count")) s.replicas[+key.at(-1)] = +value;
    else s[key] = value;
    paint('[data-key="' + key + '"]');
  });
  document.addEventListener("keydown", (e) => {
    if (entry === "index") return;
    if (modal.open) {
      if (e.key === "Escape" && e.target.id === "lookup") {
        e.preventDefault();
        act("close");
      }
      return;
    }
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
      e.preventDefault();
      act("search");
      return;
    }
    if (!e.target.matches('[role="tab"]')) return;
    const tabs = [...document.querySelectorAll('[role="tab"]')],
      idx = tabs.indexOf(e.target);
    const next = {
      ArrowRight: (idx + 1) % tabs.length,
      ArrowLeft: (idx + tabs.length - 1) % tabs.length,
      Home: 0,
      End: tabs.length - 1,
    }[e.key];
    if (next !== undefined) {
      e.preventDefault();
      go(tabs[next].dataset.do);
    }
  });
  resetTo(start);
  paint();
})();
