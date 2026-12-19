const design = document.body.dataset.design,
  $ = (s) => document.querySelector(s),
  main = $("main");
const icons = ["Globe", "LockKeyhole", "HardDrive", "Layers"],
  titles = ["Access", "Admin account", "Storage", "Replicas"];
const svg = (n) =>
  '<svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.8">' +
  strokes[n] +
  "</svg>";
const esc = (s) =>
  String(s)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
function btn(id, title, kind = "", icon = "", attrs = "") {
  return (
    '<button data-act="' +
    id +
    '" class="' +
    kind +
    '" ' +
    attrs +
    ">" +
    (icon ? svg(icon) : "") +
    title +
    "</button>"
  );
}
const iconBtn = (id, title, icon) =>
  btn(id, "", "flat", icon, 'aria-label="' + title + '" title="' + title + '"');
const alert = (msg, kind = "info") =>
  '<div class="' +
  kind +
  '" role="' +
  (kind === "error" ? "alert" : "status") +
  '">' +
  svg(
    kind === "error"
      ? "TriangleAlert"
      : kind === "success"
        ? "CircleCheck"
        : "Info",
  ) +
  "<div>" +
  msg +
  "</div></div>";
let dark = matchMedia("(prefers-color-scheme:dark)").matches,
  s,
  timer;
function init() {
  clearTimeout(timer);
  s = {
    page: "setup",
    step: 0,
    edit: -1,
    tab: 0,
    code: design === "C",
    access: "Private",
    secret: "admin",
    claim: "settings",
    size: 8,
    storage: "ssd",
    replicas: 1,
    memory: "128Mi",
    raw: fixture.values,
    invalid: "",
    fail: false,
    large: false,
    search: false,
  };
  render();
}
function fields(i) {
  const select = (title, key, items) =>
    "<label>" +
    title +
    '<select id="' +
    key +
    '">' +
    Object.entries(items)
      .map(
        ([id, label]) =>
          '<option value="' +
          id +
          '" ' +
          (s[key] === id ? "selected" : "") +
          ">" +
          label +
          "</option>",
      )
      .join("") +
    "</select></label>";
  const input = (title, k, min, max) =>
    "<label>" +
    title +
    '<input type="number" min="' +
    min +
    '" max="' +
    max +
    '" id="' +
    k +
    '" value="' +
    esc(s[k]) +
    '"></label>';
  const generated = s.secret === "admin",
    fresh = s.claim === "settings";
  return (
    '<div class="fields">' +
    [
      select("Who needs access?", "access", {
        Private: "Only this cluster",
        LAN: "Devices on my LAN",
      }),
      select("Administrator password", "secret", {
        admin: "Generate a password",
        "saved-admin": "Use saved-admin",
      }),
      select("Data volume", "claim", {
        settings: "Create a volume",
        "saved-data": "Use saved-data",
      }) +
        (fresh
          ? select("Storage class", "storage", {
              ssd: "ssd · Default",
              longhorn: "longhorn",
            }) + input("Size (GiB)", "size", 1, 64)
          : ""),
      input("Pod replicas", "replicas", 1, 8),
    ][i] +
    "</div><p>" +
    [
      "ClusterIP · Port 80. Connect with a private tunnel.",
      generated
        ? "Cluster Desk will create Secret <strong>admin</strong> at install. Retrieve the password from Secrets."
        : "Secret <strong>saved-admin</strong> contains both required keys. Its password stays unchanged.",
      fresh
        ? "New claim <strong>settings</strong> in grafana. Keep it after removal."
        : "Existing claim · 16 GiB on ssd. Grafana can change the data on this volume.",
      "SQLite supports one instance. More replicas need a shared database.",
    ][i] +
    "</p>" +
    issue(i)
  );
}
function issue(i) {
  if (i === 0 && s.access === "LAN")
    return alert(
      "LAN access needs a verified route. " +
        btn("private", "Use cluster access"),
      "error",
    );
  if (i === 3 && s.replicas !== 1)
    return alert(
      "SQLite requires one replica. " + btn("one", "Use one replica"),
      "error",
    );
  if (
    i === 2 &&
    s.claim === "settings" &&
    !(Number.isInteger(s.size) && s.size > 0 && s.size <= 64)
  )
    return alert("Choose a whole number from 1 to 64 GiB.", "error");
  return "";
}
function blocked() {
  return [0, 1, 2, 3].find((i) => issue(i)) !== undefined || !!s.invalid;
}
function summary(review = false) {
  const descriptions = [
    s.access === "LAN"
      ? "LAN · Route unavailable"
      : "Cluster only · Port 80<small>Private tunnel</small>",
    s.secret === "admin"
      ? "Generate password<small>Create Secret admin</small>"
      : "Use saved-admin<small>Keep existing password</small>",
    s.claim === "settings"
      ? "Create " +
        esc(s.size) +
        " GiB on " +
        s.storage +
        "<small>Keep claim settings after removal</small>"
      : "Use saved-data · 16 GiB on ssd<small>Existing data may change</small>",
    s.replicas +
      " " +
      (s.replicas === 1 ? "replica" : "replicas") +
      "<small>Built-in SQLite</small>",
  ];
  return (
    '<div class="sheet">' +
    titles
      .map(
        (title, i) =>
          '<div class="row"><h3>' +
          svg(icons[i]) +
          title +
          "</h3><div>" +
          descriptions[i] +
          "</div>" +
          (review
            ? ""
            : btn(
                "edit" + i,
                s.edit === i ? "Done" : "Edit",
                "flat",
                "",
                'aria-expanded="' +
                  (s.edit === i) +
                  '" aria-label="' +
                  (s.edit === i ? "Done editing " : "Edit ") +
                  title +
                  '"',
              )) +
          "</div>" +
          (!review && s.edit === i
            ? '<div class="edit">' + fields(i) + "</div>"
            : !review
              ? issue(i)
              : ""),
      )
      .join("") +
    "</div>"
  );
}
function sync() {
  if (s.invalid) return;
  const doc = YAML.parseDocument(s.raw);
  doc.setIn(["replicas"], s.replicas);
  doc.setIn(["admin", "existingSecret"], s.secret);
  doc.setIn(["persistence", "existingClaim"], s.claim);
  s.raw = doc.toString({ lineWidth: 0 });
}
function parse() {
  const doc = YAML.parseDocument(s.raw);
  const err = doc.errors[0] || doc.warnings[0];
  if (err)
    return (
      "Line " +
      (err.linePos?.[0].line || 1) +
      " · Check indentation and duplicate keys."
    );
  let obj;
  try {
    obj = doc.toJS({ maxAliasCount: 0 });
  } catch {
    return "Remove YAML aliases.";
  }
  const base = YAML.parseDocument(fixture.values).toJS();
  function check(v, b, path) {
    if (path === "resources.requests.memory" && ["128Mi", "256Mi"].includes(v))
      return "";
    if (path === "replicas" && Number.isInteger(v) && v > 0 && v <= 8)
      return "";
    if (
      path === "persistence.existingClaim" &&
      ["settings", "saved-data"].includes(v)
    )
      return "";
    if (path === "admin.existingSecret" && ["admin", "saved-admin"].includes(v))
      return "";
    if (b === v) return "";
    if (
      b &&
      v &&
      typeof b === "object" &&
      typeof v === "object" &&
      !Array.isArray(v)
    ) {
      for (const k of new Set([...Object.keys(b), ...Object.keys(v)])) {
        const mismatch = check(
          v[k],
          Object.hasOwn(b, k) ? b[k] : undefined,
          path ? path + "." + k : k,
        );
        if (mismatch) return mismatch;
      }
      return "";
    }
    const remedy =
      path === "resources.requests.memory"
        ? "Use 128Mi or 256Mi."
        : path === "persistence.existingClaim"
          ? "Use settings or saved-data."
          : path === "admin.existingSecret"
            ? "Use admin or saved-admin."
            : path === "replicas"
              ? "Enter 1 to 8."
              : "Restore the verified setting or reset this file.";
    const offset = doc.getIn(path.split("."), true)?.range?.[0] ?? 0;
    const line = s.raw.slice(0, offset).split("\n").length - 1;
    return (
      "Line " +
      (line < 0 ? 1 : line + 1) +
      " · " +
      esc(path || "values") +
      " · " +
      remedy
    );
  }
  const problem = check(obj, base, "");
  if (problem) return problem;
  s.memory = obj.resources.requests.memory;
  s.secret = obj.admin.existingSecret;
  s.claim = obj.persistence.existingClaim;
  s.replicas = obj.replicas;
  return "";
}
function highlight(text) {
  return (
    text
      .split("\n")
      .map(
        (l, i) =>
          "<span>" +
          (i + 1) +
          "</span>" +
          esc(l)
            .replace(/^(\s*(?:- )?)([^:#]+:)(.*)$/, "$1<b>$2</b><i>$3</i>")
            .replace(/^(\s*#.*|---)$/, "<em>$1</em>")
            .replace(/<i>( (?:true|false|[0-9]+))<\/i>/, "<em>$1</em>"),
      )
      .join("\n") + "\n"
  );
}
function tabs(names, sel, prefix, label) {
  return (
    '<div class="tabs" role="tablist" aria-label="' +
    label +
    '">' +
    names
      .map((n, i) =>
        btn(
          prefix + i,
          n,
          "",
          "",
          'role="tab" aria-selected="' +
            (sel === i) +
            '" tabindex="' +
            (sel === i ? 0 : -1) +
            '"',
        ),
      )
      .join("") +
    "</div>"
  );
}
function editor() {
  const ro = s.tab !== 0 || s.page !== "setup",
    hidden = s.tab === 1 && blocked();
  const text = [
    s.raw,
    fixture.renders[[s.secret, s.claim, s.memory].join("/")] || "",
    fixture.defaults,
  ][s.tab];
  return (
    '<section class="code ' +
    (s.large ? "large" : "") +
    '">' +
    tabs(
      ["Helm values", "Manifest", "Defaults"],
      s.tab,
      "tab",
      "Helm documents",
    ) +
    (hidden
      ? alert(
          "Fix the settings before previewing the manifest. " +
            btn("tab0", "Return to values"),
          "error",
        )
      : '<div class="toolbar"><strong>' +
        ["values.yaml", "manifest.yaml", "Chart defaults"][s.tab] +
        (ro ? " · Read only" : " · Editable") +
        "</strong>" +
        (s.search
          ? '<input aria-label="Find text" id="query" placeholder="Find text">'
          : "") +
        iconBtn("find", "Find", "Search") +
        iconBtn("copy", "Copy", "Copy") +
        (!ro
          ? btn("format", "Format", "flat") +
            iconBtn("restore", "Reset file", "RotateCcw")
          : "") +
        iconBtn(
          "expand",
          s.large ? "Collapse" : "Expand",
          s.large ? "Minimize2" : "Maximize2",
        ) +
        '</div><div id="problem" aria-live="polite">' +
        errors() +
        '</div><div class="editor"><pre aria-hidden="true">' +
        highlight(text) +
        '</pre><textarea aria-label="' +
        ["Helm values", "Manifest", "Chart defaults"][s.tab] +
        '" spellcheck="false" autocapitalize="off" autocomplete="off" wrap="off" ' +
        (ro ? "readonly" : "") +
        ">" +
        esc(text) +
        "</textarea></div>") +
    (s.tab === 0 && !ro
      ? '<small class="hint">Demo edits · Secret, claim, replicas and requested memory (128Mi or 256Mi). Other settings are locked.</small>'
      : "") +
    "</section>"
  );
}
function errors() {
  return s.invalid
    ? alert(s.invalid + " Return to Helm values to correct the file.", "error")
    : s.tab === 0 && design !== "C"
      ? issue(3)
      : "";
}
function form() {
  if (design === "A") return summary();
  if (design === "B")
    return (
      '<div class="step"><nav aria-label="Setup steps">' +
      titles
        .map((t, i) =>
          btn(
            "step" + i,
            "<i>" +
              (i + 1) +
              "</i>" +
              ["Access", "Account", "Storage", "Replicas"][i] +
              (issue(i) ? " !" : ""),
            "",
            "",
            i === s.step ? 'aria-current="step"' : "",
          ),
        )
        .join("") +
      '</nav><section class="sheet"><h2>' +
      titles[s.step] +
      "</h2>" +
      fields(s.step) +
      "</section></div>"
    );
  return (
    '<div class="sheet">' +
    titles
      .map(
        (t, i) =>
          '<div class="edit"><h2 class="fieldTitle">' +
          t +
          "</h2>" +
          fields(i) +
          "</div>",
      )
      .join("") +
    "</div>"
  );
}
function setup() {
  const pair = design === "C",
    next = design === "B" && !s.code && s.step < 3;
  return (
    (pair
      ? ""
      : tabs(
          ["Guided setup", "Advanced YAML"],
          +s.code,
          "mode",
          "Setup mode",
        )) +
    (pair
      ? '<div class="split"><div id="guided">' +
        form() +
        "</div>" +
        editor() +
        "</div>"
      : s.code
        ? editor()
        : form()) +
    '<div id="notice" role="status">' +
    (!pair &&
    (s.code || design === "B") &&
    [0, 2, 3].some((i) => issue(i) && (s.code || s.step !== i))
      ? alert(
          "A setting needs attention. " +
            btn("fix", "Check " + titles[[0, 2, 3].find((i) => issue(i))]),
          "error",
        )
      : "") +
    '</div><div class="actions">' +
    btn("cancel", "Cancel", "flat") +
    (s.code && !pair
      ? btn("mode0", "Back to setup")
      : design === "B" && s.step
        ? btn("back", "Back")
        : "") +
    (next
      ? btn("review", "Review now", "", "", blocked() ? "disabled" : "")
      : "") +
    btn(
      next ? "next" : "review",
      next ? "Continue" : "Review install",
      "primary",
      "",
      blocked() && !next ? "disabled" : "",
    ) +
    "</div>"
  );
}
function wireScroll() {
  if ($("textarea"))
    $("textarea").onscroll = (e) => {
      const pre = $("pre");
      pre.scrollTop = e.target.scrollTop;
      pre.scrollLeft = e.target.scrollLeft;
    };
}
function render(focus) {
  document.documentElement.classList.toggle("vm-dark", dark);
  $("header").innerHTML =
    '<strong>Cluster Desk</strong><span class="lab">Marketplace</span><a href="../../installer-review/index.html">Design ' +
    design +
    " · Demo</a>" +
    btn("reset", "Reset", "flat", "RotateCcw") +
    iconBtn(
      "theme",
      dark ? "Light theme" : "Dark theme",
      dark ? "Sun" : "Moon",
    );
  main.className = design === "C" && s.page === "setup" ? "wide" : "";
  const heading = {
    setup: "Install Grafana",
    review: "Review Grafana",
    running: "Installing Grafana",
    failure: "Grafana needs attention",
    done: "Grafana is ready",
    inspect: "Installed applications",
    cancelled: "Setup cancelled",
    connect: "Private access",
  };
  let html =
    '<div class="scope"><a href="../index.html">' +
    svg("ArrowLeft") +
    "Compare designs</a><span>" +
    svg("Server") +
    'Kubelab / grafana · ARM64</span></div><div class="identity"><div class="emblem">' +
    svg("AppWindow") +
    '</div><div><h1 tabindex="-1">' +
    heading[s.page] +
    '</h1><p>Grafana 13.4.0 · Chart 15.4.0 · <a href="https://grafana.com/" target="_blank" rel="noopener">grafana.com</a></p></div></div>';
  const actions = (body) => '<div class="actions">' + body + "</div>";
  switch (s.page) {
    case "setup":
      html += setup();
      break;
    case "review":
      html +=
        '<div class="flex section"><h2>Release in grafana</h2>' +
        btn("file", s.file ? "Show settings" : "Inspect YAML", "", "CodeXml") +
        "</div>" +
        (s.file ? editor() : summary(true)) +
        alert(
          (s.secret === "admin"
            ? "Create Secret admin. "
            : "Reuse Secret saved-admin. ") +
            (s.claim === "settings"
              ? "Create claim settings (" +
                s.size +
                " GiB on " +
                s.storage +
                ")."
              : "Grafana can change existing data on saved-data.") +
            " Keep both after removal.",
        ) +
        '<p class="space">Memory request · ' +
        (s.memory === "128Mi" ? "128Mi" : "128Mi → 256Mi") +
        " · Image and permissions locked</p>" +
        '<label class="switch space"><input id="fail" type="checkbox" ' +
        (s.fail ? "checked" : "") +
        ">Simulate a volume mount failure</label>" +
        actions(
          btn("cancel", "Cancel", "flat") +
            btn("back", "Back") +
            btn("install", "Install Grafana", "primary"),
        );
      break;
    case "running":
      html += alert("Waiting for the Grafana pod to start.");
      break;
    case "failure":
      html +=
        (s.detached
          ? alert("Volume detached from grafana-old. Safe to retry.", "success")
          : alert(
              "The volume is still attached to another pod. Pod grafana-old is shutting down. Check the attachment before retrying.",
              "error",
            )) +
        '<p class="space">Retry reuses ' +
        s.claim +
        " and Secret " +
        s.secret +
        ".</p>" +
        actions(
          btn("inspect", "Inspect release") +
            (s.detached
              ? btn("retry", "Retry mount", "primary")
              : btn("check", "Check attachment", "primary")),
        );
      break;
    case "done":
      html +=
        alert(
          "1 of 1 pod ready · " +
            s.claim +
            " mounted · Private service verified.",
          "success",
        ) +
        actions(
          btn("inspect", "View installed") +
            btn("connect", "Connect privately", "primary"),
        );
      break;
    case "inspect":
      html +=
        "<h2>Grafana · " +
        (s.failed ? "Mount failed" : "Running") +
        '</h2><div class="space">' +
        summary(true) +
        "</div>" +
        actions(btn("result", "Back to release"));
      break;
    case "connect":
      html +=
        alert(
          "Private tunnel verified in this simulation. Open Grafana on localhost port 3000.",
        ) +
        '<p class="space">Sign in with admin-user and admin-password from grafana / Secrets / ' +
        s.secret +
        ".</p>" +
        actions(btn("result", "Back to release"));
      break;
    case "cancelled":
      html +=
        "<p>No cluster changes were made.</p>" +
        actions(btn("reset", "Start again", "primary"));
      break;
  }
  main.innerHTML = html;
  if (s.page === "setup")
    for (const h of main.querySelectorAll("h3")) {
      const x = document.createElement("h2");
      x.className = "fieldTitle";
      x.innerHTML = h.innerHTML;
      h.replaceWith(x);
    }
  if ($("#guided")) $("#guided").inert = !!s.invalid;
  $("header").inert = s.large;
  if (s.large)
    for (let x = $(".large"); x && x !== main; x = x.parentElement)
      for (let n of x.parentElement.children) n.inert = n !== x;
  wireScroll();
  if (focus) ($(focus) || $("h1")).focus({ preventScroll: focus !== "h1" });
}

function ask(title, note, yes, fn) {
  const d = $("dialog");
  d.innerHTML =
    '<h2 id="prompt">' +
    title +
    "</h2><p>" +
    note +
    '</p><div class="actions">' +
    btn("dismiss", "Go back") +
    btn("accept", yes, "primary") +
    "</div>";
  d.showModal();
  d.querySelector("[data-act=accept]").onclick = () => {
    d.close();
    fn();
  };
}
document.onclick = async (e) => {
  const b = e.target.closest("button");
  if (!b) return;
  const a = b.dataset.act,
    idx = +a.slice(-1);
  let focus = '[data-act="' + a + '"]';
  if (a === "accept") return;
  if (a === "dismiss") return $("dialog").close();
  if (a === "reset") return init();
  if (a === "cancel")
    return ask(
      "Discard setup?",
      "This clears the draft. No resources have been created.",
      "Discard",
      () => {
        s.page = "cancelled";
        render("h1");
      },
    );
  if (a === "restore")
    return ask(
      "Reset values.yaml?",
      "Restore the verified Helm settings. Storage size and class stay unchanged.",
      "Reset file",
      () => {
        s.raw = fixture.values;
        s.invalid = parse();
        render("textarea");
      },
    );
  if (a === "copy") {
    const value = $("textarea").value;
    try {
      await navigator.clipboard.writeText(value);
      b.innerText = "Copied";
    } catch {
      $("textarea").select();
      b.innerText = "Selected";
    }
    return;
  }
  if (a === "theme") {
    dark = !dark;
    document.documentElement.classList.toggle("vm-dark", dark);
    b.innerHTML = svg(dark ? "Sun" : "Moon");
    b.title = dark ? "Light theme" : "Dark theme";
    b.setAttribute("aria-label", b.title);
    return;
  }
  if (a.startsWith("edit")) s.edit = s.edit === idx ? -1 : idx;
  if (a.startsWith("step")) s.step = idx;
  if (a.startsWith("tab")) {
    s.tab = idx;
    s.search = false;
    if (s.large && s.tab === 1 && blocked()) s.large = false;
  }
  if (a.startsWith("mode")) {
    if (idx === 0 && s.invalid) {
      s.tab = 0;
      render("textarea");
      return;
    }
    s.code = !!idx;
    s.tab = 0;
    if (!s.code && s.replicas !== 1) {
      s.edit = s.step = 3;
    }
  }
  if (a === "check") {
    s.detached = true;
    focus = '[data-act="retry"]';
  }
  if (a === "file") {
    s.file = !s.file;
    s.tab = 0;
  }
  if (a === "next") {
    if (issue(s.step)) return;
    s.step++;
    focus = "h1";
  }
  if (a === "fix") {
    if (s.invalid) {
      s.tab = 0;
      render("textarea");
      return;
    }
    s.code = false;
    s.edit = s.step = [0, 2, 3].find((i) => issue(i));
    focus = "h1";
  }
  if (a === "one") {
    s.replicas = 1;
    sync();
    focus = s.code ? "textarea" : "#replicas";
  }
  if (a === "private") {
    s.access = "Private";
    focus = "#access";
  }
  if (a === "find") {
    s.search = !s.search;
    focus = s.search ? "#query" : "textarea";
  }
  if (a === "expand") s.large = !s.large;
  if (a === "format" && !s.invalid) {
    s.raw = YAML.parseDocument(s.raw).toString({ lineWidth: 0 });
    focus = "textarea";
  }
  if (a === "review" && !blocked()) {
    s.page = "review";
    s.file = false;
    s.tab = 0;
    focus = "h1";
  }
  if (a === "back") {
    if (s.page === "review") s.page = "setup";
    else s.step--;
    focus = "h1";
  }
  if (a === "install" || a === "retry") {
    s.failed = a === "install" && s.fail;
    s.page = "running";
    focus = "h1";
    timer = setTimeout(() => {
      s.page = s.failed ? "failure" : "done";
      render("h1");
    }, 530);
  }
  if (["inspect", "connect", "result"].includes(a)) {
    s.page = a === "result" ? (s.failed ? "failure" : "done") : a;
    focus = "h1";
  }
  render(focus);
};
const inputNumber = (e) => {
  const { id, value } = e.target;
  s[id] = Number(value);
  if (id === "replicas") sync();
  const box = e.target.closest(".edit,section.sheet");
  box.querySelector(".error")?.remove();
  box.insertAdjacentHTML("beforeend", issue(id === "size" ? 2 : 3));
  for (const b of main.querySelectorAll("[data-act=review]"))
    b.disabled = blocked();
  if (design === "A") {
    const template = document.createElement("template");
    template.innerHTML = summary();
    const row = box.previousElementSibling;
    row.querySelector("div").innerHTML = template.content
      .querySelectorAll(".row")
      [s.edit].querySelector("div").innerHTML;
  }
  if (design === "C") {
    $(".code").outerHTML = editor();
    wireScroll();
  }
};
document.onchange = (e) => {
  const { id, value, checked } = e.target;
  if (id === "fail") {
    s.fail = checked;
    return;
  }
  if (!["access", "secret", "storage", "claim"].includes(id)) return;
  s[id] = value;
  if (["secret", "claim"].includes(id)) sync();
  render("#" + id);
};
document.oninput = (e) => {
  if (e.target.type === "number") return inputNumber(e);
  if (e.target.tagName !== "TEXTAREA" || e.target.readOnly) return;
  s.raw = e.target.value;
  s.invalid = parse();
  $("pre").innerHTML = highlight(s.raw);
  e.target.onscroll(e);
  $("#problem").innerHTML = errors();
  if ($("#guided")) {
    $("#guided").innerHTML = form();
    $("#guided").inert = !!s.invalid;
  }
  $("[data-act=review]").disabled = blocked();
};
document.onkeydown = (e) => {
  const tab = e.target.closest("[role=tab]");
  if (tab && ["Home", "End", "ArrowRight", "ArrowLeft"].includes(e.key)) {
    e.preventDefault();
    const list = [...tab.parentElement.children];
    list[
      e.key === "Home"
        ? 0
        : e.key === "End"
          ? list.length - 1
          : (list.indexOf(tab) +
              (e.key === "ArrowRight" ? 1 : -1) +
              list.length) %
            list.length
    ].click();
  }
  if (e.key === "Escape" && s.large && !$("dialog").open) {
    s.large = false;
    render("[data-act=expand]");
  }
  if (e.target.id === "query" && e.key === "Enter") {
    const t = $("textarea"),
      q = e.target.value.toLowerCase(),
      v = t.value.toLowerCase();
    let p = v.indexOf(q, t.selectionEnd);
    if (p === -1) p = v.indexOf(q);
    if (p < 0) {
      e.target.setCustomValidity("No match");
      e.target.reportValidity();
      e.target.setCustomValidity("");
      return;
    }
    t.focus();
    t.setSelectionRange(p, p + q.length);
    t.scrollTop = Math.max(0, (v.slice(0, p).split("\n").length - 3) * 22);
  }
};
init();
