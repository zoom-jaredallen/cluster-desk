// These stand-alone studies share one synthetic incident. Navigation never replays a task.
(() => {
  const app = document.querySelector("#app"),
    modal = document.querySelector("dialog");
  const entry = document.body.dataset.view;
  const designs = {
    node: [
      "A",
      "Worker maintenance",
      "Start on the host. Resolve the one failed check before reviewing the evacuation.",
    ],
    recovery: [
      "B",
      "Application recovery",
      "Start with Fieldnotes. Choose a backup and prove the restored copy works before moving the Pods.",
    ],
    placement: [
      "C",
      "Pod placement",
      "Start with the destinations. Compare current and proposed requests, then inspect the blocked move.",
    ],
  };
  const query = new URLSearchParams(location.search);
  let previews,
    openPaused = !query.has("full");
  const pauseDescriptions = {
    node: "Start with the worker’s evacuation queue. Check the stalled move and the disruption budget.",
    recovery: "Start with Fieldnotes. Check which Pod still serves requests and inspect the recovery evidence.",
    placement: "Follow the move from worker-03 to worker-01. Inspect exactly where the volume mount stalled.",
  };
  let dark = query.has("dark") || (!query.has("light") && matchMedia("(prefers-color-scheme: dark)").matches);
  const url = (id) => id + ".html?" + (dark ? "dark" : "light") + (openPaused ? "&paused" : "&full");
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
  const facts = (...rows) => `<dl>${rows.map(([k, v]) => `<div><dt>${k}</dt><dd>${v}</dd></div>`).join("")}</dl>`;
  const tag = (text, kind = "info") => `<span class="status ${kind}">${text}</span>`;
  const heading = (name, control = "") => `<div class="line"><h2>${name}</h2>${control}</div>`;
  const hint = (title, body, cta = "", kind = "warn") =>
    `<section class="message ${kind}">${icon(kind === "success" ? "CircleCheck" : kind === "note" ? "Activity" : "TriangleAlert", 20)}<div><b>${title}</b><div>${body}</div></div>${cta}</section>`;
  const join = (a, b) => `<div class="twocol">${a}${b}</div>`;
  const panel = (body) => `<section class="panel pad">${body}</section>`;
  const foot = (body, cta) => `<div class="foot"><span>${body}</span>${cta}</div>`;
  const check = (title, sub, value, kind = "ok", to = "") =>
    `<${to ? 'button data-do="' + to + '"' : "div"} class="check"><span class="${kind}">${icon(kind === "ok" ? "CircleCheck" : kind === "risk" ? "TriangleAlert" : "Clock3", 18)}</span><span><b>${title}</b><small>${sub}</small></span><strong class="${kind}">${value}</strong>${to ? icon("ChevronRight", 15) : ""}</${to ? "button" : "div"}>`;
  const custom = (key, label, values, current) =>
    `<label class="field">${label}<select data-key="${key}">${values.map(([k, v]) => `<option value="${k}" ${k === current ? "selected" : ""}>${v}</option>`).join("")}</select></label>`;
  const scenarios = {
    normal: "Full rehearsal",
    gap: "Incomplete metrics",
    wait: "Start at storage pause",
    lost: "Lost eviction response",
    prior: "Already cordoned",
    single: "Single-node cluster",
  };
  function gallery() {
    app.innerHTML = `<header class="galleryBar">${logo}<div class="tools">Milestone 6 · Simulated lab ${theme()}</div></header>
 <main class="gallery"><h1>Can worker-03 go offline?</h1>
 <div class="intro"><p>${openPaused ? "The first replacement is waiting for storage. One Fieldnotes Pod still serves traffic on worker-03. Decide when it’s safe to resume." : "Prove that Fieldnotes can recover, check where both Pods fit and practise a storage delay during evacuation."}</p>
 <div class="segment" role="group" aria-label="Starting point">${button("begin", "Full rehearsal", "", `aria-pressed="${!openPaused}"`)}${button("pause", "Storage pause", "", `aria-pressed="${openPaused}"`)}</div></div>
 <div class="previews">${Object.entries(designs)
   .map(
     ([id, [letter, title, desc]]) =>
       `<a href="${url(id)}"><div class="preview"><iframe title="${title} preview" tabindex="-1" inert src="${url(id)}&preview"></iframe></div><h2>${letter} · ${title}</h2><p>${openPaused ? pauseDescriptions[id] : desc}</p><strong>Open design ${letter} ${icon("ChevronRight", 16)}</strong></a>`,
   )
   .join("")}</div>
 <section class="exercise">${heading("Repeat all three steps in each design", button("reset", icon("RotateCcw", 15) + " Reset previews"))}
 ${openPaused ? `<ol><li><b>Find the serving Pod.</b> Which eviction must wait, and why?</li><li><b>Recheck storage.</b> Advance the lab clock, then verify the replacement before continuing.</li><li><b>Finish maintenance.</b> Confirm both endpoints, check the data and review the return to service.</li></ol>` : `<ol><li><b>Prove recovery.</b> Repair the private restore. Cancel a review, then verify both the data and the app.</li><li><b>Check the fit.</b> Compare requests. Can both Pods move without changing their resources?</li><li><b>Move one Pod at a time.</b> Verify the replacements, then review the worker’s return to service.</li></ol>`}
 <p>All actions use synthetic data. Open Simulation to try a different failure. Reset starts the full rehearsal.</p></section></main>`;
    previews?.disconnect();
    previews = new ResizeObserver((items) =>
      items.forEach(
        ({ target }) => (target.firstChild.style.transform = "scale(" + target.clientWidth / 1440 + ")"),
      ),
    );
    document.querySelectorAll(".preview").forEach((el) => previews.observe(el));
  }
  const screens = {
    node: ["Server", "Preflight"],
    recovery: ["History", "Recovery"],
    placement: ["Layers", "Placement"],
    advice: ["ChartNoAxesCombined", "Resources"],
  };
  const initial = (caseId = "normal") => ({
    caseId,
    view: entry,
    mount: "waiting",
    point: 0,
    target: 0,
    proposal: false,
    period: "7d",
    proof: false,
    attempt: false,
    phase: "blocked",
    binding: "",
    paused: false,
    reconciled: false,
    done: [],
    revision: 0,
    stopped: false,
    suspended: false,
  });
  function pausedStart() {
    return {
      ...initial("wait"),
      phase: "moving",
      proof: true,
      attempt: true,
      binding: "v2",
      done: [
        "Restore R-018 · 4 MiB matched · HTTP 200 · fieldnotes-v18",
        "Started M6-043 · Cordoned worker-03",
        "Eviction accepted · fieldnotes-h2p",
      ],
    };
  }
  let s = openPaused ? pausedStart() : initial(),
    trail = [],
    collapsed = false,
    opener = null,
    timer;
  const hasRoom = () => s.caseId !== "single";
  const prior = () => s.caseId === "prior";
  const gap = () => s.caseId === "gap" && s.period === "7d";
  const delayed = () => ["normal", "wait"].includes(s.caseId) && s.phase === "moving" && s.mount !== "mounted";
  const progressed = () => !["blocked", "ready"].includes(s.phase);
  const complete = () => s.phase === "returned" || s.phase === "held";
  const cordoned = () => prior() || (progressed() && s.phase !== "returned");
  const moveCount = () =>
    ["drained", "checked", "held", "returned"].includes(s.phase)
      ? 2
      : ["first", "second"].includes(s.phase)
        ? 1
        : 0;
  const pointName = () => ["Today · 02:00", "Yesterday · 02:00", "Today · 08:30"][s.point];
  const receipt = () =>
    s.done.length
      ? `<ol class="record">${s.done
          .map(
            (x, i) =>
              `<li>${icon("CircleCheck", 17)}<div>${x}<small>Task M6-${101 + i} · Cedar lab</small></div></li>`,
          )
          .reverse()
          .join("")}</ol>`
      : "<p>No tasks yet. Opening a preview changes nothing.</p>";
  const state = () =>
    complete()
      ? ["Verified", "ok"]
      : s.phase === "checked"
        ? ["Checks passed", "ok"]
        : s.phase === "drained"
          ? ["Evacuated", "ok"]
          : progressed()
            ? [s.stopped ? "Stopped" : delayed() ? "Drain paused" : "Cordoned", "pending"]
            : !hasRoom() || !s.proof
              ? ["Evacuation blocked", "pending"]
              : ["Ready to review", "ok"];
  const navitems = [
    [
      "Workspace",
      [
        ["LayoutDashboard", "Dashboard"],
        ["LayoutGrid", "Apps"],
        ["History", "Activity", "tasks"],
      ],
    ],
    [
      "Compute",
      [
        ["Monitor", "Virtual machines"],
        ["Boxes", "Workloads", "recovery"],
        ["Server", "Host nodes", "node"],
        ["Layers", "Capacity", "placement"],
        ["ChartNoAxesCombined", "Resource history", "advice"],
      ],
    ],
    [
      "Storage",
      [
        ["HardDrive", "Disks"],
        ["Database", "Volumes and claims", "volume"],
        ["Camera", "Recovery points", "recovery"],
        ["Workflow", "Longhorn", "volume"],
      ],
    ],
  ];
  function rail() {
    return `${logo}<div class="cluster">${icon("Boxes", 21)}<div><small>Cluster</small>Cedar lab</div></div>
 <nav aria-label="Main navigation">${navitems.map(([group, links]) => `<h3>${group}</h3>${links.map(([g, name, id]) => (id ? button(id, icon(g, 15) + name, id === s.view && name !== "Workloads" ? "active" : "") : `<span aria-disabled="true" title="Outside this study">${icon(g, 15)}${name}</span>`)).join("")}`).join("")}</nav>
 <div class="session">${icon("LockKeyhole")}<div>Cluster session<small>Offline simulation</small></div>${tool("options", "Ellipsis", "Simulation options")}</div>`;
  }
  function shell() {
    const [name, kind, sub, g] = {
      node: [
        "worker-03",
        "Host nodes",
        "ARM64 · All namespaces · " + (cordoned() ? "Cordoned" : "Scheduling enabled"),
        "Server",
      ],
      recovery: ["Fieldnotes", "Recovery points", "Deployment · garden · fieldnotes-data", "Boxes"],
      placement: ["Placement plan", "Capacity", "From worker-03 · All namespaces · ARM64", "Layers"],
      advice: ["Fieldnotes", "Resource history", "Deployment · garden · web container", "Boxes"],
    }[s.view];
    const titleStatus =
      delayed() && s.view !== "advice"
        ? state()
        : s.view === "recovery"
          ? s.proof
            ? ["Restore verified", "ok"]
            : ["Partial protection", "pending"]
          : s.view === "advice"
            ? gap()
              ? ["Limited history", "pending"]
              : ["Preview", "info"]
            : state();
    const tabs = Object.entries(screens)
      .map(([id, [glyph, t]]) =>
        button(
          id,
          icon(glyph) + (id === "node" && progressed() ? "Evacuation" : t),
          "",
          `role="tab" id="tab-${id}" aria-controls="area" aria-selected="${s.view === id}" tabindex="${s.view === id ? 0 : -1}" ${s.view === id ? 'aria-current="page"' : ""}`,
        ),
      )
      .join("");
    return `<aside class="rail">${rail()}</aside><div class="page">
 <header><div class="crumbs">${tool("collapse", "PanelLeft", collapsed ? "Show navigation" : "Hide navigation", "desktop")}${tool("menu", "PanelLeft", "Navigation", "mobile")}<span class="phone-sim">Simulation</span>${tool("designs", "Ellipsis", "Compare designs", "desktop")}
 <div class="trail">${icon("LayoutDashboard", 15)} Cedar lab ${icon("ChevronRight", 14)} ${kind} ${icon("ChevronRight", 14)} <b>${name}</b></div></div>
 <div class="tools">${button("search", icon("Search") + "<span>Search</span><kbd>⌘ K</kbd>", "search", 'aria-label="Search"')}${theme()}${button("scope", (s.view === "recovery" || s.view === "advice" ? "garden" : "All namespaces") + icon("ChevronDown", 14), "scope")}${tool("refresh", "RefreshCw", "Refresh evidence")}${tool("options", "Ellipsis", "Simulation options", "mobile")}</div></header>
 <main tabindex="-1"><div class="context">${trail.length ? link("back", icon("ArrowLeft") + "Back to " + (trail.at(-1) === "node" && progressed() ? "Evacuation" : screens[trail.at(-1)][1])) : link("designs", icon("ArrowLeft") + "Compare designs")}${link("inspect", icon("PanelRight", 16) + " Inspector")}</div>
 <div class="line heading"><div class="identity">${icon(g, 46)}<div><div class="line"><h1>${name}</h1>${tag(...titleStatus)}</div><p>${sub}</p></div></div>
 <div class="commands" role="group" aria-label="Workspace actions"><div>${tool("volume", "Database", "Volume health")}${tool("schedule", "Clock3", "Backup schedule")}</div><div>${tool("tasks", "ListChecks", "Task history")}${tool("inspect", "SlidersHorizontal", "Inspect resources")}${tool("options", "Ellipsis", "Simulation settings")}</div></div></div>
 <div class="sections" role="tablist" aria-label="Maintenance views">${tabs}</div>
 ${!["normal", "wait"].includes(s.caseId) ? `<div class="scenario">Simulation · ${scenarios[s.caseId]} ${link("options", "Change")}</div>` : ""}<div id="area" role="tabpanel" aria-labelledby="tab-${s.view}">${{ node: nodeView, recovery: restoreView, placement: placementView, advice: adviceView }[s.view]()}</div></main>
 <footer>${button("tasks", icon("ListChecks") + " Recent tasks · " + s.done.length, "recent")}<span>${designs[entry].slice(0, 2).join(" · ")} · Offline simulation</span>
 ${button("options", "Simulation" + icon("ChevronUp", 15), "eventMenu")}${button("reset", icon("RotateCcw", 15) + " Reset")}</footer></div>`;
  }
  const workers = [
    ["worker-01", 1140, 2304],
    ["worker-02", 1280, 2560],
  ];
  const size = () => (s.proposal && !gap() ? [250, 400] : [500, 768]);
  function bar(w, mode = "cpu", preview = false) {
    const cpu = mode === "cpu",
      [, usedCPU, usedMem] = w,
      used = cpu ? usedCPU : usedMem,
      amount = preview ? size()[cpu ? 0 : 1] : cpu ? 500 : 768;
    const total = cpu ? 2000 : 4096,
      free = total - used - amount;
    return `<div class="measure"><span>${cpu ? "CPU" : "Memory"}</span><div class="track" aria-hidden="true"><i style="width:${(100 * used) / total}%"></i><i style="width:${(100 * amount) / total}%"></i></div><span>${free}${cpu ? "m" : " MiB"} free</span></div>`;
  }
  function capacity() {
    return panel(
      heading("After the move", link("placement", "View placement")) +
        `<p>Current requests · 500m CPU and 768 MiB per Pod</p>
 ${hasRoom() ? workers.map((w) => `<div class="destination"><b>${icon("Server", 16)} ${w[0]}</b>${bar(w)}${bar(w, "memory")}</div>`).join("") + legend() : "<p>There are no other workers. Both Pods would lose service.</p>"}`,
    );
  }
  function legend() {
    return `<div class="legend"><span>Already reserved</span><span>Fieldnotes</span><span>Free</span></div>`;
  }
  function precheck() {
    return panel(
      heading("Evacuation checks", link("refresh", "Recheck")) +
        check(
          "Tested recovery",
          s.proof ? "4 MiB verified · HTTP 200" : "Fieldnotes · Private restore",
          s.proof ? "Passed" : s.attempt ? "Awaiting test" : "Startup failed",
          s.proof ? "ok" : "risk",
          "recovery",
        ) +
        check(
          "Destination capacity",
          hasRoom() ? "2 Pods · 2 eligible workers" : "Only one worker",
          hasRoom() ? "Fits" : "Blocked",
          hasRoom() ? "ok" : "risk",
          "placement",
        ) +
        check("Disruption budget", "2 of 2 Pods ready · Minimum 1", "1 allowed", "ok", "budget") +
        check("Longhorn volume", "fieldnotes-data · Shared access", "Healthy", "ok", "volume") +
        check("Stays on worker-03", "2 DaemonSet Pods · No local claims", "Expected", "ok", "remaining"),
    );
  }
  function banner() {
    if (!hasRoom())
      return hint(
        "No other worker can take these Pods",
        "Taking worker-03 offline would interrupt Fieldnotes.",
        link("options", "Change scenario"),
      );
    if (s.attempt && !s.proof)
      return hint(
        "Verify the private restore",
        "Check the response from garden-drill. Both live Pods remain online.",
        action("verify", "Verify restore"),
        "note",
      );
    if (!s.proof)
      return hint(
        "Fieldnotes needs a tested recovery point",
        "The private copy failed to start. Both live Pods are healthy.",
        action(entry === "node" ? "repair" : "recovery", entry === "node" ? "Fix restore" : "Inspect restore"),
      );
    return hint(
      "Both Pods can move at current requests",
      "Restore verified · One disruption allowed at a time.",
      action("review-move", "Review evacuation"),
      "success",
    );
  }
  function nodeView() {
    if (progressed()) return progressView();
    return (
      banner() +
      join(precheck(), capacity()) +
      `<div class="line panel summary"><div>${icon("Boxes", 20)}<div><b>Fieldnotes</b><small>garden · Deployment · 2 Pods</small></div></div><span>1,000m CPU · 1,536 MiB requested</span>${link("advice", "Compare requests " + icon("ChevronRight", 15))}</div>`
    );
  }
  function recoveryResults() {
    return (
      check("Archive integrity", "4 MiB · SHA-256 matched", "Verified") +
      check("Fresh claim", "garden-drill / notes-copy", "Bound") +
      check(
        "Application startup",
        s.proof
          ? "GET /health · HTTP 200"
          : s.attempt
            ? "Startup check pending"
            : "Reader lacks access to the copied files",
        s.proof ? "Ready" : s.attempt ? "Pending" : "Failed",
        s.proof ? "ok" : s.attempt ? "muted" : "risk",
      ) +
      check(
        "Response marker",
        "Expected fieldnotes-v18",
        s.proof ? "Matched" : "Unverified",
        s.proof ? "ok" : "muted",
      )
    );
  }
  function repairBody() {
    return `<p>The copied files require the <b>notes-reader</b> Secret. The trial used an outdated binding in <b>garden-drill</b>.</p>
 ${custom(
   "binding",
   "Destination Secret",
   [
     ["", "notes-reader-v1 · Outdated"],
     ["v2", "notes-reader-v2 · Available"],
   ],
   s.binding,
 )}
 <p class="help">Only the isolated copy will restart. The source claim, live traffic and backup schedule stay unchanged.</p>`;
  }
  function recoveryCTA() {
    if (s.proof)
      return foot(
        "Receipt R-018 · Source unchanged",
        action("node", progressed() ? "View maintenance" : "Check worker-03"),
      );
    if (s.attempt) return foot("Ready to test the private copy", action("verify", "Verify restore"));
    return foot("Private copy · Ingress disabled", action("repair", "Fix restore"));
  }
  function restoreView() {
    if (delayed() && !s.stopped) return progressView();

    const pts = [
      ["Today", "02:00", "MinIO · Off cluster", s.proof ? "Verified" : s.attempt ? "Retest" : "Startup failed"],
      ["Yesterday", "02:00", "MinIO · Off cluster", "Untested"],
      ["Today", "08:30", "Local snapshot", "Local only"],
    ];
    const history = panel(
      heading("Recovery points", link("schedule", s.suspended ? "Suspended" : "Daily · 02:00")) +
        `<p>Latest backup · Today at 02:00</p><div class="points">${pts.map(([day, time, source, status], i) => button("point-" + i, `${icon(i === 2 ? "Camera" : "Database", 19)}<span><b>${day} · ${time}</b><small>${source}</small></span><span class="${i ? "muted" : s.proof ? "ok" : "risk"}">${status}</span>`, "point", `aria-pressed="${s.point === i}"`)).join("")}</div>
 ${facts(["Last tested successfully", s.proof ? "Today · 02:00" : "None"], ["Consistency", "Crash-consistent"], ["Covered", "Deployment, Service, PVC"], ["Excluded", link("bindings", "Secret values, Ingress")])}`,
    );
    let proof = panel(
      heading("Restore rehearsal", link("volume", "View claim")) +
        `<p>Today · 02:00 &nbsp; / &nbsp; garden-drill</p>` +
        recoveryResults() +
        recoveryCTA(),
    );
    if (s.point)
      proof = panel(
        heading(pointName()) +
          facts(
            ["Location", s.point === 2 ? "On this cluster" : "Off cluster"],
            ["Revision", s.point === 2 ? "v18" : "v17"],
            ["Scope", s.point === 2 ? "Claim only" : "Previous release"],
          ) +
          `<p>${s.point === 2 ? "This snapshot shares the cluster’s failure domain." : "This point predates Fieldnotes v18."} Use today’s 02:00 off-cluster backup for this rehearsal.</p>` +
          foot("No change to the source", button("point-0", "Select current backup")),
      );
    const notice =
      !s.proof && !s.point
        ? `<div class="recovery-note">${hint(s.attempt ? "worker-03 awaits a restore test" : "Private restore blocked maintenance on worker-03", s.attempt ? "Check startup and the response marker." : "Only the copy failed. Both live Fieldnotes Pods are ready.", action(s.attempt ? "verify" : "repair", s.attempt ? "Verify restore" : "Fix restore"), s.attempt ? "note" : "warn")}</div>`
        : "";
    return (
      notice +
      `<div class="recovery">${history}${proof}</div>` +
      `<div class="summary panel line"><div>${icon("Server", 20)}<div><b>worker-03 · ${state()[0]}</b><small>${s.proof ? "Recovery verified for Fieldnotes v18" : "Maintenance requires a working copy of v18."}</small></div></div>${link("node", "View worker checks " + icon("ChevronRight", 16))}</div>`
    );
  }
  function placementView() {
    if (progressed()) return progressView();
    if (!hasRoom())
      return (
        banner() +
        panel(
          heading("Single-node cluster") +
            facts(
              ["Remaining nodes", "0"],
              ["Fieldnotes", "2 Pods would stop"],
              ["Storage", "No alternate attachment"],
            ) +
            link("node", "Back to preflight"),
        )
      );
    const [cpu, mem] = size();
    const board = panel(
      heading(
        "Evacuation preview",
        `<div class="segment">${button("actual", "Current", "", `aria-pressed="${!s.proposal}"`)}${button("proposed", "Proposed", "", `aria-pressed="${s.proposal}"`)}</div>`,
      ) +
        `<p>${s.proposal ? "What if requests changed?" : "Current requests"} · ${cpu}m CPU and ${mem} MiB per Pod</p>
 <div class="board">${workers
   .map((w, i) =>
     button(
       "target-" + i,
       `
 <span class="origin">${icon("Boxes", 22)}<span><b>fieldnotes-${i ? "k6q" : "h2p"}</b><small>worker-03</small></span></span>
 <span class="arrow">${icon("ChevronRight", 18)}</span>
 <span class="dest"><span class="line"><b>${icon("Server", 16)} ${w[0]}</b><strong class="ok">Fits</strong></span>${bar(w, "cpu", true)}${bar(w, "memory", true)}</span>`,
       "lane",
       `aria-pressed="${s.target === i}"`,
     ),
   )
   .join("")}</div>${legend()}
 ${foot("2 DaemonSet Pods stay on worker-03", link("advice", "Compare requests"))}`,
    );
    const w = workers[s.target];
    const detail = panel(
      heading(w[0], tag("Ready", "ok")) +
        `<p>Destination for fieldnotes-${s.target ? "k6q" : "h2p"}</p>` +
        facts(
          ["Architecture", "ARM64"],
          ["CPU before move", w[1].toLocaleString("en-US") + "m of 2,000m"],
          ["Memory before move", w[2].toLocaleString("en-US") + " of 4,096 MiB"],
          ["Longhorn", link("volume", "Healthy · RWX")],
          ["Disruptions", link("budget", "1 allowed")],
          ["Restore test", s.proof ? "Verified" : s.attempt ? "Pending" : "Startup failed"],
        ) +
        (s.proposal
          ? hint(
              "Estimate only",
              "The live plan still reserves 500m and 768 MiB.",
              link("actual", "Show current"),
              "note",
            )
          : foot("Placement estimate", link("recovery", "View restore evidence"))),
    );
    const notice = s.proof
      ? hint(
          "Both Pods fit and recovery is verified",
          "Review worker-03 using the current requests.",
          action("node", "View preflight"),
          "success",
        )
      : s.attempt
        ? hint(
            "Verify the private restore",
            "Check the application response before moving either Pod.",
            action("verify", "Verify restore"),
            "note",
          )
        : hint(
            "worker-03 needs a verified restore",
            "The Pods fit, but the private Fieldnotes copy failed to start. Live traffic is unaffected.",
            action("repair", "Fix restore"),
          );
    return notice + `<div class="placement">${board}${detail}</div>`;
  }
  function adviceView() {
    const table = panel(
      heading(
        "Requests per Pod",
        custom(
          "period",
          "History",
          [
            ["7d", "7 days"],
            ["30d", "30 days"],
          ],
          s.period,
        ),
      ) +
        `<p>Prometheus · ${gap() ? 89 : s.period === "7d" ? 96 : 94}% comparable samples · web</p>
 <table><thead><tr><th>Measure</th><th>CPU</th><th>Memory</th></tr></thead><tbody>
 <tr><th>Current request</th><td>500m</td><td>768 MiB</td></tr>
 <tr><th>Usage p95</th><td>200m</td><td>256 MiB</td></tr>
 <tr><th>Observed peak</th><td>410m</td><td>400 MiB</td></tr>
 <tr><th>Proposed</th><td>${gap() ? "—" : "250m"}</td><td>${gap() ? "—" : "400 MiB"}</td></tr></tbody></table>
 ${gap() ? hint("History is incomplete", "At least 90% coverage is required. Try the 30-day window.") : "<p>25% above p95, rounded up. Memory also covers the observed peak.</p>"}`,
    );
    return join(
      table,
      panel(
        heading("Impact across two Pods") +
          facts(
            ["Current", "1,000m · 1,536 MiB"],
            ["Proposed", gap() ? "Withheld" : "500m · 800 MiB"],
            ["Request reduction", gap() ? "Unknown" : "500m · 736 MiB"],
            ["Live usage", "No change from preview"],
            ["Evacuation", "Uses current requests"],
          ) +
          `<p>${hasRoom() ? "Both Pods fit without a reduction. Adjusting requests would start a separate rollout." : "No other worker is available. Lower requests cannot create a destination."}</p>` +
          foot(
            link("node", "Worker checks"),
            progressed()
              ? button("placement", "View evacuation")
              : gap()
                ? button("placement", "Current placement")
                : action("proposed", "Preview placement"),
          ),
      ),
    );
  }
  function holdView() {
    const checked = s.mount === "checked",
      elapsed = s.mount === "elapsed";
    const toolAction = checked ? action("advance", "Advance 30 seconds") : action("recheck", "Recheck mount");
    const banner = s.stopped
      ? hint(
          "Evacuation stopped · Keep worker-03 online",
          "One eviction was accepted. Storage is still pending on worker-01. Resuming only restarts checks.",
          action("resume", "Review resume"),
        )
      : hint(
          "Keep worker-03 online",
          checked
            ? "Still waiting for fieldnotes-data. The last serving Pod must stay on this worker."
            : elapsed
              ? "The lab clock advanced. Confirm the mount before checking the replacement."
              : "The first replacement is waiting for storage. Evicting the remaining Pod would take Fieldnotes offline.",
          toolAction,
        );
    const queue = panel(
      heading("Evacuation · 0 of 2 moved", link("tasks", "Run M6-043")) +
        check("worker-03", "Scheduling disabled by this run", "Cordoned") +
        check("fieldnotes-r7x", "Replacement on worker-01", "Mount pending", "risk", "volume") +
        check("fieldnotes-k6q", "Serving on worker-03", "Eviction held", "muted", "budget") +
        foot(
          "One eviction accepted",
          s.stopped ? link("tasks", "Read receipt") : button("stop", "Stop evacuation"),
        ),
    );
    const protection =
      panel(
        heading("Live Service · 1 of 2 endpoints", link("budget", "Disruption budget")) +
          `<div class="serviceflow">
 <div class="svc">${icon("Network", 26)}<div><b>fieldnotes.garden</b><small>HTTP 200 · fieldnotes-v18</small></div></div>
 <div class="fork">
 ${button("budget", icon("CircleCheck", 19) + "<span><b>fieldnotes-k6q</b><small>worker-03 · Serving traffic</small></span><strong>Ready</strong>", "outlet")}
 ${button("volume", icon("Clock3", 19) + "<span><b>fieldnotes-r7x</b><small>worker-01 · Waiting for /data</small></span><strong>Not Ready</strong>", "outlet waiting")}
 </div></div>`,
      ) +
      join(
        panel(
          heading("Last tested recovery", link("tasks", "Receipt R-018")) +
            check("Private restore", "garden-drill · 4 MiB matched", "Verified") +
            check("Application marker", "fieldnotes-v18 · HTTP 200", "Matched") +
            foot("No traffic switched", button("stop", "Stop evacuation")),
        ),
        panel(
          heading("What’s holding the drain?", link("volume", "Volume details")) +
            facts(
              ["fieldnotes-data", checked ? "Still waiting" : elapsed ? "Recheck required" : "Mount pending"],
              ["New disruptions allowed", "0"],
              ["Minimum ready", "1 Pod"],
            ) +
            `<p>Keep the serving Pod until its replacement has storage and is Ready. Then recheck the disruption budget.</p>`,
        ),
      );
    const map = panel(
      heading("Moves from worker-03", link("tasks", "Run M6-043")) +
        `<p>Headroom with current requests · 500m CPU and 768 MiB per Pod</p><div class="board">${workers
          .map((w, i) =>
            button(
              "target-" + i,
              `
 <span class="origin">${icon("Boxes", 21)}<span><b>${i ? "fieldnotes-k6q" : "fieldnotes-r7x"}</b><small>${i ? "Serving on worker-03" : "Replaces fieldnotes-h2p"}</small></span></span>
 <span class="arrow">${icon("ChevronRight", 18)}</span>
 <span class="dest"><span class="line"><b>${icon("Server", 16)} ${w[0]}</b><strong class="${i ? "muted" : "risk"}">${i ? "Held" : "Waiting"}</strong></span>${bar(w)}${bar(w, "memory")}</span>`,
              "lane",
              `aria-pressed="${s.target === i}"`,
            ),
          )
          .join("")}</div>` +
        legend() +
        foot("Second eviction blocked", button("stop", "Stop evacuation")),
    );
    const held = panel(
      heading("worker-02 · Move held", link("budget", "View budget")) +
        facts(
          ["Original Pod", "fieldnotes-k6q"],
          ["Currently on", "worker-03"],
          ["Ready endpoints", "1 of 2"],
          ["Disruptions allowed", "0"],
          ["Eviction", "Not submitted"],
        ) +
        `<p>Wait for fieldnotes-r7x on worker-01 to serve traffic before evicting this Pod.</p>` +
        foot("Source still required", link("target-0", "Inspect first move")),
    );
    const side = panel(
      heading(
        s.view === "placement" ? "worker-01 · Mount checks" : "Resume conditions",
        link("volume", "Volume details"),
      ) +
        facts(
          ["Longhorn replicas", "2 healthy"],
          ["fieldnotes-data", checked ? "Still waiting" : elapsed ? "Recheck required" : "Mount pending"],
          ["Replacement", "Not Ready"],
          ["Ready endpoints", "1 of 2"],
          ["Disruptions allowed", link("budget", "0 remaining")],
        ) +
        `<p>Resume only after the mount succeeds, the replacement is Ready and the disruption budget allows another move.</p>`,
    );
    const details =
      s.view === "placement"
        ? `<div class="placement">${map}${s.target ? held : side}</div>`
        : s.view === "recovery"
          ? protection
          : join(queue, side);
    return (
      banner +
      details +
      `<div class="panel summary line"><div>${icon("Clock3", 19)}<div><b>${s.stopped ? "Stopped" : "Drain paused"} · ${elapsed ? "14:34:30" : "14:34:00"}</b><small>${checked ? "No new eviction. Advance the lab clock to simulate storage recovery." : "The original eviction is recorded. No automatic retry."}</small></div></div>${link("tasks", "Recent tasks " + icon("ChevronRight", 15))}</div>`
    );
  }
  function progressView() {
    if (delayed()) return holdView();
    const moved = moveCount(),
      end = complete(),
      first = s.phase === "moving",
      second = s.phase === "second",
      lost = s.caseId === "lost" && first && !s.reconciled;
    const pending = first || second;
    const [lead, copy, id, verb] = s.stopped
      ? [
          "Evacuation stopped",
          "worker-03 stays cordoned. Reconcile its last operation before resuming.",
          "resume",
          "Review resume",
        ]
      : lost
        ? [
            "Eviction response lost",
            "Read the existing receipt before taking another action. Do not repeat the eviction.",
            "recover",
            "Read receipt",
          ]
        : pending
          ? [
              "Keep worker-03 online",
              first && s.mount === "mounted"
                ? "Storage is mounted on worker-01. Confirm Pod readiness and the disruption budget before continuing."
                : "Check the replacement Pod and its storage before completing this move.",
              "ready",
              "Check replacement",
            ]
          : s.phase === "first"
            ? [
                "Keep worker-03 online until both Pods have moved",
                "The replacement is Ready. Both endpoints respond and the budget allows one more disruption.",
                "next",
                "Continue evacuation",
              ]
            : s.phase === "drained"
              ? [
                  "worker-03 is evacuated and safe to take offline",
                  "Both replacements are Ready with storage mounted. Keep the worker cordoned. After maintenance, bring it online and verify.",
                  "tests",
                  "Verify after maintenance",
                ]
              : s.phase === "checked"
                ? [
                    "Worker and application checks passed",
                    "worker-03 stays cordoned until you approve scheduling.",
                    "return",
                    "Review uncordon",
                  ]
                : [
                    "Maintenance verified",
                    prior()
                      ? "worker-03 was already cordoned. Its original scheduling state was preserved."
                      : "worker-03 can accept Pods again. Fieldnotes is serving both endpoints.",
                    "tasks",
                    "Read receipts",
                  ];
    const lane = (i) =>
      check(
        "fieldnotes-" + (i < moved || (pending && i === moved) ? (i ? "t9d" : "r7x") : i ? "k6q" : "h2p"),
        i < moved
          ? "Replacement · worker-0" + (i + 1)
          : i === moved && pending
            ? "Moving to worker-0" + (i + 1)
            : "On worker-03",
        i < moved ? "Ready" : i === moved && pending ? (lost ? "Unknown" : "Checking") : "Waiting",
        i < moved ? "ok" : "muted",
      );
    const ready = end || s.phase === "checked",
      verified = ready || s.phase === "drained";
    return (
      hint(
        lead,
        copy,
        end ? button(id, verb) : action(id, verb),
        lost || s.stopped ? "warn" : pending ? "note" : "success",
      ) +
      join(
        panel(
          heading("Evacuation · " + moved + " of 2", link("tasks", "M6-043")) +
            check(
              "worker-03",
              prior() ? "Previously cordoned" : "Scheduling",
              cordoned() ? "Cordoned" : "Enabled",
            ) +
            lane(0) +
            lane(1) +
            foot(
              "DaemonSet Pods remain on the host",
              !s.stopped && moved < 2 ? button("stop", "Stop evacuation") : link("remaining", "View remaining"),
            ),
        ),
        panel(
          heading("Service continuity", link("volume", "Volume details")) +
            facts(
              ["Ready endpoints", lost ? "Checking" : pending ? "1 of 2" : "2 of 2"],
              ["Disruptions available", pending ? "0" : "1"],
              [
                "Volume",
                verified
                  ? "Mounted on both workers"
                  : second
                    ? "Checking worker-02"
                    : s.mount === "mounted" || moved
                      ? "Mounted on worker-01"
                      : "Checking worker-01",
              ],
              ["Recovery point", "R-018 · Verified"],
              ["Worker readiness", ready ? "Ready" : "Recheck after maintenance"],
              ["Application response", verified ? "HTTP 200 · fieldnotes-v18" : "Pending final test"],
              ["Data check", verified ? "4 MiB · SHA-256 matched" : "Pending final test"],
            ),
        ),
      )
    );
  }
  function show(id, title, body, controls = "", drawer = false) {
    if (!modal.open) opener = document.activeElement;
    modal.className = drawer ? "drawer" : "";
    modal.innerHTML = `<div class="line"><h2 id="title">${title}</h2>${button("close", "Close", "link")}</div>${body}${controls ? `<div class="actions">${controls}</div>` : ""}`;
    if (!modal.open) modal.showModal();
    modal.scrollTop = 0;
    (modal.querySelector("input,select") || modal.querySelector("button"))?.focus();
  }
  const close = () => {
    modal.close();
    modal.innerHTML = "";
    if (opener?.isConnected) opener.focus();
    opener = null;
  };
  function confirm(id, title, text, verb, extra = "") {
    show(
      id,
      title,
      `${text}${extra}<label class="field">Type <b>worker-03</b> to confirm<input autocomplete="off" spellcheck="false" id="confirm"></label>`,
      button("close", "Cancel") + button("approve-" + id, verb, "primary", "disabled"),
    );
  }
  function repair() {
    const extra =
      s.view === "placement"
        ? facts(["Move", "worker-03 → " + workers[s.target][0]], ["Blocked by", "Fieldnotes restore"])
        : s.view === "node"
          ? facts(
              ["Recovery point", "Today · 02:00"],
              ["Test claim", "garden-drill / notes-copy"],
              ["Integrity", "4 MiB · Verified"],
            )
          : "";
    show(
      "repair",
      "Fix the private restore",
      extra + repairBody(),
      button("close", "Cancel") +
        button("review-restore", "Review restore", "primary", s.binding ? "" : "disabled"),
      s.view !== "recovery",
    );
  }
  function openInfo(id) {
    const details = {
      scope: [
        "Scope",
        facts(
          ["Source", "garden / Fieldnotes"],
          ["Private copy", "garden-drill / Fieldnotes"],
          ["Node checks", "All namespaces"],
        ) + `<p>The preview needs all namespaces to account for every Pod on worker-03.</p>`,
      ],
      inspect: [
        "Resource inspector",
        facts(
          ["Cluster", "Cedar lab · Simulated"],
          ["Worker", "worker-03 · ARM64"],
          ["Node ID", "node-3f78"],
          ["Scheduling", cordoned() ? "Cordoned" : "Enabled"],
          ["Deployment", "garden / Fieldnotes"],
          ["Image revision", "v18"],
          ["Observation", "Revision " + (s.revision + 1)],
          ["Run", "M6-043"],
        ) + link("tasks", "View recent tasks"),
      ],
      tasks: ["Recent tasks", receipt() + link("node", progressed() ? "Open maintenance run" : "View worker-03")],
      budget: [
        "Disruption budget",
        facts(
          ["Deployment", "garden / Fieldnotes"],
          ["Pods", "2"],
          ["Minimum available", "1"],
          ["Allowed now", ["moving", "second"].includes(s.phase) ? "0 · Wait for readiness" : "1 Pod"],
        ) + `<p>Recheck the allowance, storage and readiness before each eviction. A refusal pauses the run.</p>`,
      ],
      remaining: [
        "Remaining Pods",
        facts(["Network agent", "DaemonSet"], ["Storage agent", "DaemonSet"]) +
          `<p>These node-managed Pods stay until the worker goes offline. Neither carries the application data.</p>`,
      ],
      volume: [
        "fieldnotes-data",
        facts(
          ["Storage", "Longhorn · ReadWriteMany"],
          ["Replicas", "2 healthy · Off worker-03"],
          ["Shared endpoint", "worker-01"],
          [
            "Replacement mount",
            s.phase === "second"
              ? "Checking worker-02"
              : moveCount() === 2
                ? "Both confirmed"
                : delayed()
                  ? "Not verified"
                  : s.mount === "mounted" || moveCount() === 1
                    ? "Confirmed on worker-01"
                    : "No pending check",
          ],
          ["App data", "4 MiB"],
          ["Test target", "garden-drill / notes-copy"],
        ) + link("recovery", "Inspect recovery points"),
      ],
      bindings: [
        "Excluded from backup",
        facts(
          ["Secret values", "Rebind by name"],
          ["Ingress", "Disabled in trial"],
          ["Scheduled jobs", "Paused in trial"],
        ) +
          `<p>Only the name of the destination Secret is visible. The original namespace and claim stay intact.</p>`,
      ],
      designs: [
        "Compare designs",
        `<div class="shortcuts">${Object.entries(designs)
          .map(([k, v]) => `<a href="${url(k)}">${v[0]} · ${v[1]}</a>`)
          .join(
            "",
          )}<a href="${url("index")}">Comparison and task script</a></div><p>Opening another design starts a new simulation.</p>`,
      ],
      options: [
        "Simulation",
        `<p>${designs[entry].slice(0, 2).join(" · ")}. All data is synthetic. Pick a scenario to start a fresh run.</p><div class="shortcuts">${Object.entries(
          scenarios,
        )
          .map(([key, label]) => button("case-" + key, label + (s.caseId === key ? " · Selected" : "")))
          .join("")}</div>${link("designs", "Compare designs")}`,
      ],
      menu: [
        "Navigation",
        `<div class="shortcuts">${Object.entries(screens)
          .map(([k, [g, t]]) => button(k, icon(g) + " " + t))
          .join(
            "",
          )}${button("volume", "Longhorn volume")}${button("schedule", "Backup schedule")}${button("designs", "Compare designs")}</div>`,
      ],
      search: [
        "Search Cedar lab",
        `<input type="search" id="lookup" placeholder="Name or resource" aria-label="Search resources"><div class="shortcuts">${[
          ["node", "worker-03 · Host"],
          ["recovery", "Fieldnotes · Recovery points"],
          ["placement", "worker-01 and worker-02 · Placement"],
          ["advice", "Fieldnotes · Resource requests"],
          ["volume", "fieldnotes-data · Longhorn"],
        ]
          .map(([k, t]) => button(k, t))
          .join("")}</div><p hidden id="empty">No matches in this lab.</p>`,
      ],
    };
    if (details[id]) show(id, ...details[id], "", ["inspect", "tasks", "volume", "menu", "options"].includes(id));
  }
  const controls = (id) =>
    [...app.querySelectorAll("[data-do]")].filter((el) => el.dataset.do === id && el.getClientRects().length);
  function focusId(id, index = 0) {
    const buttons = controls(id);
    const target = buttons[index] || buttons[0];
    if (!target) return;
    target.focus();
    const { top, bottom } = target.getBoundingClientRect();
    if (top < 0 || bottom > innerHeight - 56) target.scrollIntoView({ block: "center" });
  }
  function render(focus = "") {
    const index = controls(focus).indexOf(document.activeElement);
    document.documentElement.classList.toggle("vm-dark", dark);
    if (entry === "index") {
      gallery();
      if (focus) focusId(focus, index);
      return;
    }
    app.classList.toggle("collapsed", collapsed);
    app.innerHTML = shell();
    if (focus === "tab") document.querySelector("[aria-selected=true]").focus();
    else if (focus) focusId(focus, index);
    else {
      document.querySelector("main").focus({ preventScroll: true });
      window.scrollTo(0, 0);
    }
  }
  function go(page, focus = "") {
    if (modal.open) close();
    if (s.view !== page) trail.push(s.view);
    s.view = page;
    render(focus);
  }
  function record(msg) {
    s.done.push(msg);
    s.revision++;
    announce(msg);
  }
  function reset(id = "normal") {
    if (modal.open) close();
    openPaused = id === "wait";
    s = openPaused ? pausedStart() : initial(id);
    trail = [];
    collapsed = false;
    render();
    announce("New simulation · " + scenarios[id]);
  }
  function dispatch(id, el) {
    if (id === "theme") {
      dark = !dark;
      render("theme");
      return;
    }
    if (entry === "index") {
      openPaused = id === "reset" ? !query.has("full") : id === "pause";
      render(id);
      return;
    }
    if (screens[id]) {
      if (id === "placement") s.proposal = false;
      go(id, el?.getAttribute("role") === "tab" ? "tab" : "");
      return;
    }
    if (id.startsWith("case-")) return reset(id.slice(5));
    if (id.startsWith("target-")) {
      s.target = +id.slice(-1);
      render(id);
      const target = document.querySelector(".placement>section:last-child");
      if (target && target.getBoundingClientRect().top > innerHeight - 120) {
        target.tabIndex = -1;
        target.focus({ preventScroll: true });
        target.scrollIntoView({ block: "start" });
      }
      return;
    }
    if (id.startsWith("point-")) {
      s.point = +id.slice(-1);
      render(id);
      return;
    }
    if (id.startsWith("approve-") && (!modal.open || document.querySelector("#confirm")?.value !== "worker-03"))
      return;
    switch (id) {
      case "collapse":
        collapsed = !collapsed;
        render("collapse");
        break;
      case "close":
        close();
        break;
      case "back":
        s.view = trail.pop() || entry;
        render();
        break;
      case "reset":
        reset();
        break;
      case "refresh":
        s.revision++;
        render("refresh");
        clearTimeout(timer);
        app.insertAdjacentHTML(
          "beforeend",
          '<div role="status" class="toast">Evidence refreshed · Revision ' + (s.revision + 1) + "</div>",
        );
        timer = setTimeout(() => app.querySelector(".toast")?.remove(), 1800);
        break;
      case "proposed":
        if (gap()) {
          go("advice");
          break;
        }
        s.proposal = true;
        go("placement", s.view === "placement" ? id : "");
        break;
      case "actual":
        s.proposal = false;
        render(id);
        break;
      case "repair":
        s.point = 0;
        if (s.attempt) {
          go("recovery");
          break;
        }
        repair();
        break;
      case "review-restore":
        if (s.binding === "v2")
          show(
            id,
            "Review isolated restore",
            facts(
              ["Source", "garden / Fieldnotes · v18"],
              ["Point", "Today · 02:00 · MinIO"],
              ["Trial namespace", "garden-drill"],
              ["New claim", "notes-copy"],
              ["Secret reference", "notes-reader-v2"],
              ["Traffic and schedules", "Disabled"],
            ) +
              `<p>Restart only the private copy using the verified data on its fresh claim. The live Service keeps its original endpoints.</p>`,
            button("repair", "Back") + button("close", "Cancel") + action("restart", "Restart copy"),
          );
        break;
      case "restart":
        close();
        s.attempt = true;
        record("Restarted the private copy · notes-copy");
        render();
        if (s.view === "node")
          show(
            "evidence",
            "Test the private copy",
            recoveryResults() +
              `<p>Check the copied data and the response from garden-drill. Both live Pods remain online.</p>`,
            button("close", "Later") + action("verify", "Verify restore"),
            true,
          );
        break;
      case "verify":
        if (modal.open) close();
        s.proof = true;
        s.phase = "ready";
        record("Restore R-018 · 4 MiB matched · HTTP 200 · fieldnotes-v18");
        render();
        announce("Private restore verified. Live data unchanged.");
        break;
      case "schedule":
        show(
          id,
          "Backup schedule",
          facts(
            ["Fieldnotes", s.suspended ? "Suspended" : "Daily · 02:00 UTC"],
            ["Repository", "MinIO · Off cluster"],
            ["Retention", "7 successful points"],
            ["Overlap", "Skip if locked"],
            ["Last successful backup", "Today · 02:00"],
          ) + `<p>Existing recovery points stay available. The trial copy never runs this schedule.</p>`,
          button("close", "Cancel") +
            action("schedule-review", s.suspended ? "Review resume" : "Review suspension"),
        );
        break;
      case "schedule-review":
        show(
          id,
          s.suspended ? "Resume daily backups?" : "Suspend daily backups?",
          `<p>Only the garden / Fieldnotes backup schedule changes. Keep all points and any active job.</p>`,
          button("schedule", "Back") +
            button("close", "Cancel") +
            action("schedule-set", s.suspended ? "Resume schedule" : "Suspend schedule"),
        );
        break;
      case "schedule-set":
        s.suspended = !s.suspended;
        record(s.suspended ? "Suspended backup schedule" : "Resumed backup schedule");
        close();
        render();
        break;
      case "review-move":
      case "resume":
        if (!s.proof || !hasRoom()) break;
        if (id === "resume") {
          const second = s.phase === "second",
            lost = s.caseId === "lost" && s.phase === "moving" && !s.reconciled;
          confirm(
            id,
            "Resume checks",
            facts(
              ["Host", "worker-03 · Cordoned"],
              ["Run", "M6-043"],
              ["Evictions", lost ? "Response lost · Read receipt" : second ? "2 accepted" : "1 accepted"],
              ["fieldnotes-k6q", second ? "Evicted · Check worker-02" : "Serving on worker-03"],
              [
                "Storage",
                second
                  ? "Checking worker-02"
                  : delayed()
                    ? "Mount pending on worker-01"
                    : moveCount() === 1 || s.mount === "mounted"
                      ? "Mounted on worker-01"
                      : "Checking worker-01",
              ],
            ) + "<p>Keep worker-03 online. This resumes the existing run without submitting another eviction.</p>",
            "Resume checks",
          );
          break;
        }
        confirm(
          id,
          "Review evacuation",
          facts(
            ["Host", "worker-03 · All namespaces"],
            ["Scheduling", cordoned() ? "Keep existing cordon" : "Cordon before moving"],
            ["Workload", "garden / Fieldnotes"],
            ["Moves", "2 Pods · One at a time"],
            ["Remaining", "2 DaemonSet Pods"],
            ["Storage", "Longhorn · Healthy"],
            ["Recovery", "R-018 · Verified"],
            ["Requests", "Unchanged · Current values"],
          ) +
            `<p>One endpoint may be unavailable during each move. This run cannot reboot the host. ${prior() ? "The original cordon will stay in place." : "Return to service requires another review."}</p>`,
          prior() ? "Start evacuation" : "Cordon and evacuate",
        );
        break;
      case "approve-review-move":
        close();
        s.phase = "moving";
        s.target = 0;
        record("Started M6-043 · " + (prior() ? "Existing cordon kept" : "Cordoned worker-03"));
        record(s.caseId === "lost" ? "Eviction response lost" : "Eviction accepted · fieldnotes-h2p");
        go("node");
        break;
      case "advance":
        s.mount = "elapsed";
        render();
        break;
      case "recheck":
        if (s.mount === "elapsed") {
          s.mount = "mounted";
          record("fieldnotes-data mounted · worker-01");
          go("node");
        } else {
          s.mount = "checked";
          render();
          announce("The replacement is still waiting for storage. Evacuation remains paused.");
        }
        break;
      case "recover":
        s.reconciled = true;
        record("Found original eviction · No repeat");
        render();
        break;
      case "ready":
        if (delayed() || s.stopped) break;
        s.phase = s.phase === "moving" ? "first" : "drained";
        record("Verified replacement on worker-0" + moveCount() + " · Attached and Ready");
        if (s.phase === "drained") record("Endpoints 2/2 · HTTP 200 · SHA-256 matched");
        render();
        break;
      case "next":
        if (s.phase !== "first" || s.stopped) break;
        s.phase = "second";
        record("Rechecked budget · Second eviction accepted");
        render();
        break;
      case "stop":
        show(
          id,
          "Stop evacuation?",
          `<p>Stop before the next move. The accepted eviction continues, completed moves stay in place and worker-03 stays cordoned.</p>`,
          button("close", "Cancel") + action("stop-confirm", "Stop after this move"),
        );
        break;
      case "stop-confirm":
        close();
        s.view = "node";
        s.stopped = true;
        record("Stopped M6-043 · Cordon retained");
        render();
        break;
      case "approve-resume":
        close();
        s.stopped = false;
        record("Reconciled M6-043 · Resumed remaining checks");
        render();
        break;
      case "tests":
        s.phase = prior() ? "held" : "checked";
        record("Worker Ready · Endpoints 2/2 · Data verified");
        render();
        break;
      case "return":
        if (!prior() && s.phase === "checked")
          confirm(
            id,
            "Return worker-03 to service?",
            `<p>Allow scheduling on the same worker cordoned by M6-043. Both replacements stay on their new hosts. The data, application response and node checks passed.</p>`,
            "Uncordon worker",
          );
        break;
      case "approve-return":
        close();
        s.phase = "returned";
        record("Restored scheduling on worker-03");
        render();
        break;
      default:
        openInfo(id);
    }
  }
  document.addEventListener("click", (e) => {
    const el = e.target.closest("[data-do]");
    if (el && !el.disabled) dispatch(el.dataset.do, el);
  });
  document.addEventListener("change", (e) => {
    const key = e.target.dataset.key;
    if (key === "period") {
      s.period = e.target.value;
      s.proposal = false;
      render();
      document.querySelector("[data-key=period]").focus();
    }
    if (key === "binding") {
      s.binding = e.target.value;
      modal.querySelector("[data-do=review-restore]").disabled = !s.binding;
    }
  });
  modal.addEventListener("input", (e) => {
    if (e.target.id === "confirm") modal.querySelector(".primary").disabled = e.target.value !== "worker-03";
    if (e.target.id === "lookup") {
      for (const b of modal.querySelectorAll(".shortcuts button"))
        b.hidden = !b.textContent.toLowerCase().includes(e.target.value.toLowerCase());
      modal.querySelector("#empty").hidden = !!modal.querySelector(".shortcuts button:not([hidden])");
    }
  });
  modal.addEventListener("cancel", (e) => {
    e.preventDefault();
    close();
  });
  document.addEventListener("keydown", (e) => {
    if (entry === "index" || modal.open) return;
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
      e.preventDefault();
      openInfo("search");
      return;
    }
    if (e.target.getAttribute("role") !== "tab") return;
    const ids = Object.keys(screens),
      p = ids.indexOf(s.view),
      key = { Home: 0, End: 3, ArrowLeft: (p + 3) % 4, ArrowRight: (p + 1) % 4 }[e.key];
    if (key !== undefined) {
      e.preventDefault();
      dispatch(ids[key], e.target);
    }
  });
  render();
})();
