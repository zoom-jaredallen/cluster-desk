"use strict";
const design = document.body.dataset.design;
const shell = document.querySelector("#shell");
const guided = design === "A",
  compare = design === "B";
const titles = {
  A: "Guided maintenance",
  B: "Compare revisions",
  C: "Recovery journal",
};
const logo = `<svg viewBox="0 0 32 36" aria-hidden="true"><path fill="#63d5eb" d="M1 9 16 0l15 9-15 9z"/><path fill="#29bad2" d="M1 13l13 8v15L1 28z"/><path fill="#0984aa" d="m31 13-13 8v15l13-8z"/></svg>`;
let stage, historyStack, events, phase, attempt, chosen, checked, busy, delay;
let rechecked = false;
const initial = () => {
  clearTimeout(delay);
  stage = "home";
  historyStack = [];
  events = [
    [
      "09:10",
      "Backup verified",
      "Settings copy 17 · Media stays on the shared library.",
    ],
    ["08:00", "Revision 17 ready", "Private HTTP · One ready endpoint."],
  ];
  phase = "running";
  rechecked = false;
  attempt = 0;
  chosen = "";
  checked = false;
  busy = false;
};
const btn = (id, label, cls = "", off = false) =>
  `<button data-action="${id}" class="${cls}" ${off ? "disabled" : ""}>${label}</button>`;
const act = (id, label, disabled = false, destructive = false) =>
  `<div class="actions">${btn(id, label, destructive ? "caution" : "primary", disabled)}${historyStack.length ? btn("back", "Back") + btn("cancel", "Cancel") : ""}</div>`;
const note = (message, ok = false) =>
  `<div class="flag ${ok ? "ok" : "warn"}" role="status">${message}</div>`;
const facts = (rows) =>
  `<dl class="factgrid">${rows.map(([a, b]) => `<div><dt>${a}</dt><dd>${b}</dd></div>`).join("")}</dl>`;
function journal(full = true) {
  return `<ol class="entries">${events
    .slice(0, full ? events.length : 2)
    .map(
      ([time, what, detail]) =>
        `<li><time>${time}</time><div><strong>${what}</strong><p>${detail}</p></div></li>`,
    )
    .join("")}</ol>`;
}
const compareTable = () =>
  `<table class="diff"><thead><tr><th scope="col">Change</th><th scope="col">Revision 17</th><th scope="col">Revision 18</th></tr></thead><tbody>${[
    ["Settings", "Schema 1", "Schema 2"],
    ["Storage", "settings · 5 GiB", "Same claim"],
    ["Library", "Read-only", "Read-only"],
    ["Network", "Cluster only", "Cluster only"],
    ["Owner", "K3s", "K3s"],
  ]
    .map(
      ([label, before, after]) =>
        `<tr><th scope="row">${label}</th><td>${before}</td><td>${after}</td></tr>`,
    )
    .join("")}</tbody></table>`;
const status = () =>
  ({
    running: "Revision 17 ready",
    failed: "Revision 18 failed",
    restored: "Copy restored",
    verified: "Recovery verified",
    removed: "Original removed",
  })[phase];
const destination = "jellyfin-restore";
const copyDetails = () =>
  facts([
    ["Destination", destination + " / jellyfin"],
    ["Configuration", "New claim · settings-copy · 5 GiB"],
    ["Media", "Independent read-only snapshot · library-copy"],
    ["Access", "Cluster only · HTTP 8096 · No LAN route"],
  ]);
const labels = {
  A: ["Review update", "Plan recovery", "Open restored copy", "Review removal"],
  B: [
    "Review update",
    "Compare recovery options",
    "Inspect restored revision",
    "Compare removal effects",
  ],
  C: [
    "Review update",
    "Choose a recovery point",
    "Verify restored copy",
    "Review removal",
  ],
};
const removalEffects = [
  ["Original", "jellyfin / jellyfin · Revision 18"],
  [
    "Removal scope",
    "Original release, workload, private Service and dedicated account",
  ],
  ["Retained data", "settings · library · Backup 17"],
  [
    "Surviving app",
    "jellyfin-restore / jellyfin · Revision 17 · Private Service",
  ],
  ["Separate claims", "settings-copy and library-copy"],
];
const resumeNeeded = () => phase === "failed" && attempt === 1;
const exitRecovery = () => btn("exit", "Return to failed installation");
function home() {
  const i = ["running", "failed", "restored", "verified"].indexOf(phase);
  const action = resumeNeeded()
    ? act("resume", "Resume recovery")
    : i < 0
      ? ""
      : act(["update", "recovery", "open", "remove"][i], labels[design][i]);
  const notice =
    phase === "running"
      ? note(
          "A verified settings backup is available. Revision 18 changes how preferences are stored.",
          true,
        )
      : phase === "failed"
        ? note(
            "<strong>Update failed.</strong> Revision 18 could not load the playback plugin. No endpoints are ready. The settings migration completed, so an in-place downgrade is unsafe.",
          )
        : phase === "restored"
          ? note(
              "The restored settings match the backup. Open the copy and check playback.",
              true,
            )
          : phase === "verified"
            ? note(
                "The separate copy passed playback and preference checks. The original remains unavailable.",
                true,
              )
            : note(
                "Removed only jellyfin / jellyfin. Both original claims and the restored copy remain.",
                true,
              );
  const rows =
    phase === "removed"
      ? removalEffects
      : [
          ["Original", "jellyfin / jellyfin · K3s Helm controller"],
          [
            "Endpoints",
            phase === "running"
              ? "One ready · HTTP 8096"
              : "None ready · Original unavailable",
          ],
          ["Access", "Cluster only · No LAN route"],
          ["Data", "settings · Writable /config<br>library · Read-only /media"],
        ];
  const hasCopy = ["restored", "verified"].includes(phase);
  const copy = hasCopy
    ? facts([
        ["Recovery copy", "jellyfin-restore / jellyfin · Revision 17"],
        ["Private Service", "One ready endpoint · HTTP 8096"],
        ["Copied claims", "settings-copy · library-copy"],
      ])
    : "";
  const paused = resumeNeeded()
    ? note(
        rechecked
          ? "Backup verified again. A fresh restore still needs review."
          : "The copy checksum failed. Recheck backup 17 before retrying.",
      )
    : "";
  const summary = hasCopy
    ? copy +
      "<details><summary>Failed original</summary>" +
      facts(rows) +
      "</details>"
    : paused + facts(rows);
  if (guided)
    return `<h2>${status()}</h2>${notice}${summary}${action}<details><summary>Recent activity</summary>${journal()}</details>`;
  if (compare)
    return `<h2>${status()}</h2>${notice}${phase === "running" ? compareTable() : summary}${action}`;
  return `<h2>${status()}</h2>${notice}${summary}${action}${journal(false)}${events.length > 2 ? "<details><summary>Full history</summary>" + journal() + "</details>" : ""}`;
}
function panel() {
  if (busy)
    return `<h2>Checking the result</h2><p role="status">Waiting for the current operation. No second request is needed.</p><progress aria-label="Checking the operation"></progress>`;
  switch (stage) {
    case "home":
      return home();
    case "events":
      return `<h2>Operation history</h2>${journal()}${btn("back", "Back")}`;
    case "inventory":
      return `<h2>Retained data</h2>${facts([
        ["settings", "Original · Writable · 5 GiB"],
        ["library", "Original · Read-only · 500 GiB"],
        ["Backup 17", "Verified before update · 09:10"],
        [
          "Recovery copy",
          ["restored", "verified", "removed"].includes(phase)
            ? "settings-copy and library-copy"
            : "No verified copy",
        ],
      ])}${btn("back", "Back")}`;
    case "update":
      return `<h2>Update the original to revision 18?</h2>${note("Expect a short outage. The new settings format blocks an in-place downgrade. Recovery requires a separate restore.")}${compareTable()}<p>Backup 17 was verified at 09:10. The K3s installer uses cluster-admin. The application receives no API token.</p>${act("apply", "Apply update")}`;
    case "recovery":
      return `<h2>Choose a recovery point</h2>${note("Revision 18 changed settings before it stopped. Revision 17 cannot read those settings. A new copy keeps the original intact.")}${
        compare
          ? facts([
              ["In-place downgrade", "Blocked · Incompatible settings"],
              ["Isolated restore", "Supported · Reuses no live volumes"],
            ])
          : ""
      }${!guided && !compare ? journal(false) : ""}<label class="field">Settings backup<select id="backup"><option value="">Choose a backup</option><option value="bad" disabled>09:16 · Incomplete</option><option value="17" ${chosen ? "selected" : ""}>09:10 · Revision 17 · Verified</option></select></label>${act("plan", "Review restore", !chosen)}`;
    case "plan":
      return `<h2>Restore revision 17 separately?</h2><p>Use the 09:10 backup and a separate library snapshot. Leave the failed release and original volumes unchanged.</p>${copyDetails()}<p>K3s installs the copy with cluster-admin. No API token is mounted.</p>${act("restore", "Restore separate copy")}`;
    case "mismatch":
      return `<h2>Restore verification failed</h2>${note("The settings checksum differs from the backup. The copy was never started. Both original claims are unchanged.")}${facts(
        [
          ["Backup 17", "Expected SHA-256 · 45d1…d91c"],
          ["Temporary copy", "Observed SHA-256 · 13ef…772c"],
        ],
      )}<p>The incomplete, unmounted staging volume was discarded. Check the original backup again before making a fresh copy.</p>${act("verify", "Recheck backup")}${exitRecovery()}`;
    case "rechecked":
      return `<h2>Backup 17 verified again</h2>${note("The source checksum matches 45d1…d91c. Only the interrupted copy was damaged.", true)}${copyDetails()}<p>K3s installs the copy with cluster-admin. The application receives no API token.</p>${act("restore", "Retry separate restore")}${exitRecovery()}`;
    case "open":
      return `<h2>Jellyfin · Restored copy</h2>${note("Local session · jellyfin-restore · Settings checksum verified", true)}<p>Saved preference · Subtitles on</p><p>Library snapshot · One sample video</p>${act("play", "Test playback")}`;
    case "remove":
      return `<h2>Remove the failed original?</h2>${note("Only the failed original release and its owned resources will be removed.")}${facts(removalEffects)}<label class="inlinecheck"><input id="ack" type="checkbox" ${checked ? "checked" : ""}>I verified playback in jellyfin-restore.</label>${act("delete", "Remove original", !checked, true)}`;
  }
}
function draw(focus = true) {
  const contents = `<section class="panel pad flow">${panel()}</section>`;
  const menu = compare
    ? `<nav class="actionlist" aria-label="Inspect release">${["home", "inventory", "events"].map((k, i) => `<button data-action="${k}" aria-pressed="${stage === k}" ${busy ? "disabled" : ""}>${["Release comparison", "Storage", "Activity"][i]}</button>`).join("")}</nav>`
    : "";
  const path =
    guided && phase !== "removed"
      ? `<ol class="steps">${["Update", "Restore", "Verify", "Remove"].map((x, i) => `<li ${["running", "failed", "restored", "verified"][i] === phase ? 'aria-current="step"' : ""}><b>${i + 1}</b>${x}</li>`).join("")}</ol>`
      : "";
  shell.innerHTML = `<div class="shell"><aside><div class="brand">${logo}Cluster Desk</div><div class="target">Home lab</div><div class="group">Workspace</div><div class="navitem active">Marketplace</div><div class="navitem">Installed applications</div></aside>
 <header><strong>${design} · ${titles[design]}</strong><div class="tools"><a href="../index.html">Compare</a>${btn("theme", document.documentElement.classList.contains("dark") ? "Light theme" : "Dark theme")}${btn("reset", "Reset")}</div></header>
 <main id="main" class="workspace"><div class="${compare ? "" : "stage"} stack"><div><h1>Jellyfin</h1><p>Home lab · Namespace ${stage === "open" || phase === "removed" ? "jellyfin-restore" : "jellyfin"} · Simulation</p></div>${path}<div class="${compare ? "inspect" : ""}">${menu}${contents}</div></div></main></div>`;
  const heading = shell.querySelector("h2");
  heading.tabIndex = -1;
  if (focus) {
    heading.focus({ preventScroll: true });
    heading.scrollIntoView({ block: "nearest" });
  }
}
function finish(next) {
  stage = next;
  historyStack = [];
  checked = false;
  draw();
}
function run(task) {
  busy = true;
  draw();
  delay = setTimeout(() => {
    busy = false;
    task();
  }, 550);
}
function event(time, title, text) {
  events.unshift([time, title, text]);
}
function action(key) {
  if (key === "theme") {
    document.documentElement.classList.toggle("dark");
    draw(false);
    shell.querySelector("[data-action=theme]").focus();
    return;
  }
  if (key === "reset") {
    initial();
    draw();
    return;
  }
  if (busy) return;
  if (key === "cancel" || key === "home" || key === "exit") {
    if (!resumeNeeded()) chosen = "";
    finish("home");
    return;
  }
  if (key === "resume" && resumeNeeded()) {
    finish(rechecked ? "rechecked" : "mismatch");
    return;
  }
  if (key === "back") {
    checked = false;
    stage = historyStack.pop() || "home";
    draw();
    return;
  }
  if (key === "apply") {
    run(() => {
      phase = "failed";
      event(
        "09:16",
        "Update failed",
        "Revision 18 · Playback plugin failed to load after migration.",
      );
      finish("home");
    });
    return;
  }
  if (key === "restore" && chosen && (attempt === 0 || rechecked)) {
    run(() => {
      attempt++;
      if (attempt === 1) {
        event(
          "09:21",
          "Copy rejected",
          "Staging checksum differed. Source retained.",
        );
        finish("mismatch");
      } else {
        phase = "restored";
        event(
          "09:26",
          "Copy restored",
          "Matching settings checksum · Service ready.",
        );
        finish("home");
      }
    });
    return;
  }
  if (key === "verify") {
    run(() => {
      rechecked = true;
      event("09:23", "Backup rechecked", "Source checksum matched.");
      finish("rechecked");
    });
    return;
  }
  if (key === "play") {
    run(() => {
      phase = "verified";
      event(
        "09:28",
        "Test clip completed",
        "Direct play · Subtitles on · Recovery copy.",
      );
      finish("home");
    });
    return;
  }
  if (key === "delete" && checked) {
    run(() => {
      phase = "removed";
      event(
        "09:30",
        "Original removed",
        "Both claims retained. Recovery copy ready.",
      );
      finish("home");
    });
    return;
  }
  if (stage === key) return;
  if (!["inventory", "events"].includes(stage)) historyStack.push(stage);
  stage = key;
  draw();
}
shell.addEventListener("click", (e) => {
  const b = e.target.closest("[data-action]");
  if (b && !b.disabled) action(b.dataset.action);
});
shell.addEventListener("change", (e) => {
  if (e.target.id === "backup") {
    chosen = e.target.value;
    shell.querySelector("[data-action=plan]").disabled = !chosen;
  }
  if (e.target.id === "ack") {
    checked = e.target.checked;
    shell.querySelector("[data-action=delete]").disabled = !checked;
  }
});
document.addEventListener("keydown", (e) => {
  if (
    e.key === "Escape" &&
    (historyStack.length || ["mismatch", "rechecked"].includes(stage)) &&
    !busy &&
    !e.target.matches("select")
  )
    action("back");
});
initial();
draw(false);
