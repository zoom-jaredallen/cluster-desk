// The three prototypes share the same synthetic observations and transitions.
(() => {
  const view = document.body.dataset.view;
  const app = document.querySelector("#app");
  const dialog = document.querySelector("dialog");
  const { start, update, images } = globalThis.imageStudy;
  const variants = {
    deployment: ["A", "Deployment detail", "Change the image alongside live Pod health. Inspect failed probes in the Pods section."],
    releases: ["B", "Release comparison", "Select a registry version by digest. Follow the rollout by selecting individual replicas."],
    inventory: ["C", "Workload inspector", "Keep the filtered list beside the change. Investigate failed checks in the delivery record."],
  };
  const digest = {
    "1.7": "47ca196f49c7833fb01fb2d1533f3b0768639bfc6d5e923120e6f6fe0cf30410",
    "1.8": "b807af31288751927273de962f4b4817eb1bb4709c33d319c31db1f930f80832",
    "1.9": "a774d0151a31b44a9501a54206aad2b5dd4f6eb5e3495101910af340fa279119",
  };
  const labels = {
    edit:"Change image", review:"Review image change", stale:"Review expired", inspect:"Current image",
    draft:"Draft created", checks:"Checks passed", merged:"Waiting for Flux", applied:"Checking Pods",
    failed:"Rollout blocked", ready:"Checking Service endpoints", done:"Rollout verified",
  };
  const events = {
    review:[["move","New commit on main"]], draft:[["checks","Checks pass"]],
    checks:[["merge","Approve and merge"]], merged:[["flux","Flux applies commit"]],
    applied:[["fail","Two Pods fail"],["ready","Pods become ready"]],
    failed:[["ready","Pods recover"]], ready:[["endpoints","Verify endpoints"]],
  };
  const names = ["fieldnotes-6cb-j4m","fieldnotes-6cb-n8d","fieldnotes-6cb-x2q"];
  const logo = `<svg width="26" height="30" viewBox="0 0 28 32" aria-hidden="true">
    <path fill="#5ad6ef" d="M14 0 27 7.5 14 15 1 7.5z"/>
    <path fill="#26abc7" d="M1 11l11.5 6.5V31L1 24.5z"/>
    <path fill="#0e819d" d="m15.5 17.5 11.5-6.5v13.5L15.5 31z"/></svg>`;
  const brand = `<div class="brand">${logo}Cluster Desk</div>`;
  let observer;
  let s = start(), section = "image", pod = 1, filter = "";
  let dark = new URLSearchParams(location.search).get("theme") === "dark";
  const btn = (a, label, cls="") => `<button type="button" data-do="${a}" class="${cls}">${label}</button>`;
  const primary = (a,label) => btn(a,label,"primary");
  const link = (a,label) => btn(a,label,"link");
  const pair = (label,val) => `<div><dt>${label}</dt><dd>${val}</dd></div>`;
  const code = v => `<code>${v}</code>`;
  const short = v => code("sha256:"+digest[v].slice(0,8));
  const ready = () => s.live.ready == null ? "Readiness pending" : s.live.ready+" of 3 Pods ready";
  const tone = () => s.live.ready === 3 ? "ok" : s.live.ready === 1 ? "bad" : "pending";
  const status = (message,kind) => `<span class="status ${kind}">${message}</span>`;
  const title = () => s.previous && s.stage==="review" ? "Review revert to "+s.target : labels[s.stage];
  const planning = () => ["edit","review","stale","inspect"].includes(s.stage);
  const theme = () => btn("theme",dark?"Light mode":"Dark mode","quiet");
  const suffix = () => dark ? "?theme=dark" : "";
  function gallery() {
    document.title = "Compare image change workflows · Cluster Desk";
    app.innerHTML = `<header class="galleryBar">${brand}${theme()}</header>
      <main class="gallery">
        <h1>Changing an image through Git</h1>
        <p>Milestone 3 · Three offline studies of the same change to Fieldnotes in the Garden lab.</p>
        <div class="previews">${Object.entries(variants).map(([key,[letter,name,desc]])=>`
          <a href="${key}.html${suffix()}">
            <div class="preview"><iframe tabindex="-1" inert title="${name} preview" src="${key}.html${suffix()}"></iframe></div>
            <h2>${letter} · ${name}</h2><p>${desc}</p><strong>Open ${name.toLowerCase()}</strong>
          </a>`).join("")}</div>
        <section class="panel pad"><h2>Try the same change in each workspace</h2>
          <ol><li>Compare 1.7 with 1.8. Try 1.9, check the full digest, then switch back to 1.8.</li>
          <li>Review the change. In <b>Offline events</b>, simulate a new commit on main. Refresh the source and create a draft.</li>
          <li>Follow the simulated checks, merge and Flux update. Choose <b>Two Pods fail</b>. Find both HTTP 503 responses.</li>
          <li>Review a revert. Check that readiness stays at one until new observations arrive. Verify the Service endpoints.</li></ol>
          <p>All data is simulated. Open any study to start fresh, or choose <b>Offline events</b> and <b>Reset study</b> at any time.</p>
        </section>
      </main>`;
    observer?.disconnect();
    observer = new ResizeObserver(entries=>entries.forEach(({target})=>{
      target.firstElementChild.style.transform=`scale(${target.clientWidth/1440})`;
    }));
    document.querySelectorAll(".preview").forEach(box=>observer.observe(box));
  }
  const icon = (name,size=16) => `<svg aria-hidden="true" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">${globalThis.deskSymbols[name]}</svg>`;
  const tool = (action,symbol,label,cls="",attrs="") =>
    `<button data-do="${action}" class="tool ${cls}" aria-label="${label}" title="${label}" ${attrs}>${icon(symbol,18)}</button>`;
  let collapsed=false, favourite=false;
  const navGroups = {
    Workspace:[
      ["LayoutDashboard","Dashboard"],["LayoutGrid","Apps"],["Star","Favourites","favourites"],
      ["Clock3","Recent","picker"],["History","Activity","record"],
    ],
    Compute:[
      ["Monitor","Virtual machines"],["Boxes","Workloads","picker"],["FileSliders","Deploy workload"],
      ["ListRestart","Rollouts","record"],["Server","Host nodes","placement"],["KeyRound","SSH keys"],
    ],
    Storage:[
      ["HardDrive","Disks"],["Database","Volumes and claims"],["Camera","Volume snapshots"],
      ["ChartNoAxesCombined","Longhorn"],
    ],
  };
  function navigation() {
    return `<div class="cluster">${icon("Boxes",20)}<div><small>Cluster</small>Garden lab</div></div>
      <nav aria-label="Main navigation">${Object.entries(navGroups).map(([group,items])=>`
        <h3>${group}</h3>${items.map(([glyph,text,action])=>action?
          btn(action,icon(glyph)+text,text==="Workloads"?"active":""):
          `<span title="Outside this offline study" aria-disabled="true">${icon(glyph)}${text}</span>`).join("")}`).join("")}
      </nav>
      <div class="session">${icon("LockKeyhole")}<div>Cluster session<small>Offline simulation</small></div>
        ${tool("studies","Ellipsis","Study options")}</div>`;
  }
  function topbar() {
    return `<header>
      <div class="crumbs">${tool("menu","PanelLeft","Navigation","mobile")}
        ${tool("collapse","PanelLeft",collapsed?"Show navigation":"Hide navigation","desktop")}
        ${tool("studies","Ellipsis","Compare studies","desktop")}
        <div class="trail">${icon("LayoutDashboard",15)} Garden lab ${icon("ChevronRight",13)}
        Workloads ${icon("ChevronRight",13)} garden ${icon("ChevronRight",13)} fieldnotes ${icon("ChevronRight",13)}
        <b>${view==="deployment"?({image:"Image",diagnose:"Pods",pods:"Pods",policy:"Scaling",history:"Delivery"})[section]:view==="releases"?"Releases":"Inspector"}</b></div>
      </div>
      <div class="tools">
        ${btn("find",icon("Search")+"<span>Search</span><kbd>⌘ K</kbd>","search")}
        ${tool("star","Star",favourite?"Remove from favourites":"Add to favourites","star",`aria-pressed="${favourite}"`)}
        ${tool("theme",dark?"Moon":"Monitor",dark?"Light mode":"Dark mode")}
        ${btn("namespace","garden"+icon("ChevronDown",14),"scope")}
        ${tool("observe","RefreshCw","Refresh observations")}
        ${btn("events","Offline events","mobile")}
      </div></header>`;
  }
  function commands() {
    return `<div class="commands" role="group" aria-label="Deployment actions">
      <div>${tool("source","GitBranch","View Git source") }${tool("manifest","FileCode2","Inspect image field")}</div>
      <div>${tool("showPods","Boxes","Inspect Pods")}${tool("scaling","SlidersHorizontal","View scaling policy")}
      ${tool("record","History","Delivery record")}</div>
      <div>${tool("more","Ellipsis","More actions")}</div></div>`;
  }
  function identity() {
    return `<div class="identity">${icon("Boxes",48)}<div><div class="line"><h1>Fieldnotes</h1>${status(ready(),tone())}</div>
      <p>Deployment · garden · web</p></div></div>`;
  }
  const toolbox=[
    ["source","GitBranch","Git source and digests"],["manifest","FileCode2","Image field"],
    ["showPods","Boxes","Pod readiness"],["scaling","SlidersHorizontal","Scaling policy"],
    ["record","History","Delivery record"],["placement","Server","Pod placement"],
    ["picker","LayoutGrid","Workloads in garden"],["events","Workflow","Offline events"],
  ];
  function shortcuts() {
    return `<div class="shortcuts">${toolbox.map(([a,glyph,text])=>btn(a,icon(glyph)+text)).join("")}</div>`;
  }
  function studyOptions() {
    return `<div class="choices">${Object.entries(variants).map(([key,[letter,name]])=>
      `<a href="${key}.html${suffix()}">${letter} · ${name}</a>`).join("")}
      <a href="index.html${suffix()}">Compare designs</a>${btn("reset","Reset study")}</div>`;
  }
  function sourceFacts() {
    return `<dl>${pair("Repository","garden-config / main")}
      ${pair("Manifest",code("apps/garden/fieldnotes.yaml"))}
      ${pair("Image on main","Fieldnotes "+s.source+" · "+code(s.head))}
      ${pair("Flux applied",code(s.live.applied))}</dl>`;
  }
  function sourcePanel() {
    return `<section class="panel pad"><div class="line"><h2>Git source</h2>${status("Flux managed","info")}</div>
      ${sourceFacts()}</section>`;
  }
  function policy() {
    return `<div class="line"><h2>Autoscaling</h2>${status("Flux managed","info")}</div>
      <dl>${pair("Current / desired","3 / 3 replicas")}${pair("Minimum / maximum","2 / 8 replicas")}
      ${pair("CPU use / target","64% / 70%")}${pair("Sample age","20 seconds")}</dl>
      <p>The autoscaler owns the replica count. Manual scaling is locked. Change the policy in ${code("apps/garden/fieldnotes-hpa.yaml")}.</p>
      <p>Eligible workers have 750m CPU free. At 250m per Pod, three more fit. Replicas seven and eight may have to wait.</p>`;
  }
  function podState(i) {
    return s.live.ready==null ? ["Pending","pending"] : i<s.live.ready ? ["Ready","ok"] : ["HTTP 503","bad"];
  }
  function pods() {
    return `<div class="line"><h2>Pod readiness</h2>${status(ready(),tone())}</div>
      <dl>${names.map((name,i)=>pair(name,status(...podState(i)))).join("")}</dl>
      ${s.live.ready===1?`<p class="error">Two web containers returned HTTP 503 on the last readiness probe. Check their logs before reverting.</p>`:""}
      <p>Ready Service endpoints · ${s.live.endpoints ?? "Unverified"}</p>`;
  }
  function podStrip(selectable=false) {
    return `<div class="replicas">${names.map((name,i)=>{
      const [state,t]=podState(i);
      return `<button data-do="${selectable?"replica"+i:"pods"}" class="${selectable&&pod===i?"selected":""}">
        <span class="idPrefix">${name.slice(0,-3)}</span><span>${name.slice(-3)}</span><strong class="${t}">${state}</strong></button>`;
    }).join("")}</div>`;
  }
  function health() {
    return `<section class="panel pad"><div class="line"><h2>Live Deployment</h2>${link("pods","View Pods")}</div>
      ${podStrip()}<dl>${pair("Applied image","Fieldnotes "+s.live.image)}${pair("Service endpoints",s.live.endpoints==null?"Unverified":"3 ready")}
      ${pair("Autoscaling",link("policy","3 replicas · 70% CPU target"))}
      ${pair("Estimated capacity","6 of 8 replicas fit")}${pair("Flux revision",code(s.live.applied))}</dl></section>`;
  }
  function versions() {
    const pre = planning() || ["draft","checks","merged"].includes(s.stage);
    const label = {draft:"In draft",checks:"In review",merged:"Merged"}[s.stage] || "Proposed";
    return pre ? [[s.live.ready===1?"Partially ready":"Running",s.live.image],[label,s.target]] :
      [["Previous",s.prior],[s.live.ready===3?"Running":"Applied",s.live.image]];
  }
  function comparison() {
    return `<div class="compare">${versions().map(([label,v],i)=>`<div>
      <span>${label}</span>${i && s.stage==="edit"?
      `<select aria-label="Proposed version">${images.filter(x=>x!==s.live.image).map(x=>`<option ${x===v?"selected":""}>${x}</option>`).join("")}</select>`:
      `<b>${v}</b>`}<span class="hash">${short(v)}<code>sha256:${digest[v]}</code></span></div>`).join("")}</div>`;
  }
  function releaseRows() {
    const row = (v,active) => `<button data-do="${v}" aria-pressed="${active}" class="release ${active?"selected":""}">
      <strong>${v}</strong>${short(v)}<span>${active?"Proposed":"Choose"}</span></button>`;
    return `<div class="releases">
      <div class="release"><span>Version</span><span>Digest</span><span>Image</span></div>
      <div class="release"><strong>${s.live.image}</strong>${short(s.live.image)}<span class="ok">Running</span></div>
      ${images.filter(x=>x!==s.live.image).map(x=>row(x,x===s.target)).join("")}</div>`;
  }
  function actions() {
    switch (s.stage) {
      case "edit": return btn("cancel","Cancel")+primary("review","Review change");
      case "review": return btn("cancel","Cancel","quiet")+btn("back","Back")+primary("create","Create draft PR");
      case "stale": return btn("cancel","Cancel")+primary("refresh","Refresh source");
      case "inspect": return primary("edit","Change image");
      case "done": return primary("finish","View Deployment");
      case "failed": return (s.previous?"":btn("revert","Propose revert"))+primary("diagnose","Inspect failed Pods");
      default: return primary("events","Simulate next event");
    }
  }
  function reviewFacts() {
    return `<dl>${pair("Base","garden-config / main · "+code(s.base))}
      ${pair("Manifest",code("apps/garden/fieldnotes.yaml"))}
      ${pair("Field",code("spec.template.spec.containers[web].image"))}</dl>
      <p>${s.previous?"The failing image stays in place until Flux applies the revert.":"Only the web image changes. GitHub approval and merge are required before Flux can apply it."}</p>
      <p class="note">Simulation only. No request goes to GitHub.</p>`;
  }
  function decision() {
    const edit = s.stage==="edit", inspect = s.stage==="inspect";
    return `<section class="panel decision"><div class="pad">
      <div class="line"><h2>${view==="releases"&&edit?"Registry versions":title()}</h2>${link("source","Full digests")}</div>
      ${s.stage==="stale"?`<div class="notice warn"><b>main moved from ${s.base} to ${s.head}</b><p>No draft was created. Refresh and review the new base.</p></div>`:""}
      ${s.refreshed&&s.stage!=="stale"?`<p class="note">Source refreshed at ${code(s.head)}. Your selection is unchanged.</p>`:""}
      ${inspect?`<dl>${pair("Image","Fieldnotes "+s.live.image)}${pair("Digest",short(s.live.image))}</dl>`:
        view==="releases"&&edit ? releaseRows() : comparison()}
      ${edit && view!=="releases"?`<dl class="imageFacts">${pair("Repository",code("registry.example/garden/fieldnotes"))}${pair("Platforms",icon("Cpu",14)+" ARM64 and AMD64")}</dl>`:""}
      ${s.stage==="review"?reviewFacts():edit?
        `<p>Only the <b>web</b> container image will change.</p>`:""}
      </div><div class="actions">${actions()}</div></section>`;
  }
  function delivery() {
    const {stage,pr,head,live,source}=s;
    const merged=["merged","applied","failed","ready","done"].includes(stage);
    const lines = [
      ["GitHub",planning()?"main · "+head:`PR #${pr} · ${merged?"Merged":stage==="checks"?"Checks passed":"Draft"}`],
      ["Flux",`${live.applied} · ${stage==="merged"?"Waiting for "+head:"Applied"}`],
      ["Deployment",`${live.image} · ${ready()}`],
      ["Service",live.endpoints==null?"Endpoints unverified":"3 ready endpoints"],
    ];
    return `<section class="panel pad"><h2>${planning()?"Last delivery":"Delivery record"}</h2>
      <dl class="record">${lines.map(([name,value])=>pair(name,value)).join("")}</dl>
      ${stage==="merged"?`<p>Git now specifies ${source}. The cluster still runs ${live.image}.</p>`:""}
      ${stage==="failed"&&view==="inventory"?link("diagnose","Read probe results"):""}</section>`;
  }
  function rollout() {
    const {stage,target,live}=s;
    const copy={
      draft:`Draft #${s.pr} proposes ${target}. Waiting for GitHub checks.`,
      checks:`Both checks passed on #${s.pr}. Approval and merge are still required.`,
      merged:`main now specifies ${target}. Flux last applied ${live.applied} with image ${live.image}.`,
      applied:`Flux applied ${live.image}. Pod readiness and Service endpoints are unverified.`,
      failed:`Only 1 of 3 Pods is ready on ${live.image}. Two probes failed. Service availability is unverified.`,
      ready:"All three Pods are ready. The Service still needs three ready addresses.",
      done:`Fieldnotes ${live.image} has three ready Pods and three ready Service endpoints.`,
    };
    return `<section class="panel notice ${stage==="failed"?"warn":stage==="done"?"success":"note"}">
      <div><h2>${icon(stage==="failed"?"TriangleAlert":stage==="done"?"CircleCheck":"Activity",18)} ${title()}</h2><p>${copy[stage]}</p></div>
      <div class="actions">${actions()}</div></section>`;
  }
  function evidence() {
    return `<section class="panel pad"><div class="line"><h2>Image history</h2>${link("source","Full digests")}</div>
      ${comparison()}${s.stage==="failed"&&view==="deployment"?podStrip():""}</section>`;
  }
  function diagnostic() {
    const [state,t]=podState(pod);
    return `<section class="panel pad"><div class="line"><h2>Replica placement</h2>${link("image","Back")}</div>
      ${podStrip(true)}<dl>${pair("Pod",names[pod])}${pair("Worker","edge-0"+(pod+1))}
      ${pair("Probe result",status(state,t))}</dl>
      <p>${t==="bad"?"The web readiness probe failed. Check the container logs before reverting.":"This Pod passed its readiness check."}</p></section>`;
  }
  function deployment() {
    const tabs = [["image","Image"],["pods","Pods"],["policy","Scaling"],["history","Delivery"]];
    const active = section==="diagnose"?"pods":section;
    return `<div class="line heading">${identity()}${commands()}</div>
      <nav class="sections" aria-label="Deployment sections">${tabs.map(([id,name])=>
        `<button data-do="${id}" ${id===active?'aria-current="page"':""}>${icon(({image:"Container",pods:"Boxes",policy:"SlidersHorizontal",history:"GitPullRequest"})[id])}${name}</button>`).join("")}</nav>
      ${planning()?"":rollout()}
      <div class="columns">
        ${active==="image"?(planning()?decision():evidence()):
          active==="history"?delivery():`<section class="panel pad">${active==="pods"?pods():policy()}
            <div class="return">${btn("image","Back to image")}</div></section>`}
        ${active==="image"?(planning()?health():delivery()):sourcePanel()}
      </div>
      ${active==="image"&&["edit","inspect"].includes(s.stage)?`<section class="panel pad strip">
        <div><h2>${icon("GitBranch",17)} Flux source</h2><p>garden-config / main · ${code(s.head)}</p></div>
        <div><b>Manifest</b><p>${code("apps/garden/fieldnotes.yaml")}</p></div>
        <div><b>Image on main</b><p>Fieldnotes ${s.source} · ${short(s.source)}</p></div>
      </section>`:""}`;
  }
  function releases() {
    return `<div class="line heading">${identity()}${commands()}</div>
      ${planning()?`<div class="columns">
        ${decision()}
        <section class="panel pad"><div class="line"><h2>${s.stage==="inspect"?"Running":"Selected"} image</h2>
        ${status("Compatible","ok")}</div>
        <dl>${pair("Repository",code("registry.example/garden/fieldnotes"))}
        ${pair("Version",s.stage==="inspect"?s.live.image:s.target)}
        ${pair("Platforms","ARM64 and AMD64")}
        ${pair("Digest",code("sha256:"+digest[s.stage==="inspect"?s.live.image:s.target]))}</dl></section>
      </div><div class="columns">${sourcePanel()}${health()}</div>`:
      `${rollout()}<div class="columns">${section==="diagnose"?diagnostic():health()}${delivery()}</div>${evidence()}`}`;
  }
  const workloads = ["fieldnotes","thumbnailer","worker"];
  const inventoryRows = () => workloads.map((name,i)=>`<button data-do="pick-${name}" class="resource ${name==="fieldnotes"?"selected":""}">
    <b>${name}</b><small>${i?i===1?"2 of 2 Pods ready":"1 of 1 Pods ready":ready()}</small></button>`).join("");
  function inventory() {
    return `<div class="inventory">
      <section class="panel list"><h2>Workloads</h2><input type="search" aria-label="Filter workloads" placeholder="Filter workloads">
        <div class="resources">${inventoryRows()}</div><p hidden id="empty">No matches in garden.</p>
      </section>
      <div class="stack"><div class="line">${identity()}${commands()}</div>
        ${planning()?`<div class="inspector">${decision()}${s.stage==="review"?health():sourcePanel()}</div>`:
          `${rollout()}<div class="inspector">${delivery()}${section==="diagnose"?
          `<section class="panel pad">${pods()}<div class="return">${btn("image","Back to delivery")}</div></section>`:evidence()}</div>`}
        ${["edit","inspect","stale"].includes(s.stage)?`<section class="panel pad strip"><div><h2>Live Deployment</h2><p>${link("pods",ready())}</p></div>
          <div><b>Platforms</b><p>ARM64 and AMD64</p></div>
          <div><b>Autoscaling</b><p>${link("policy","3 running · 6 fit · 8 allowed")}</p></div></section>`:""}
      </div></div>`;
  }
  function modal(name,content) {
    dialog.innerHTML = `<div class="line"><h2 id="dialogTitle">${name}</h2>${btn("close","Close")}</div>${content}`;
    if(!dialog.open)dialog.showModal();
  }
  function details(a) {
    if(a==="more")return modal("Fieldnotes actions",shortcuts());
    if(a==="studies")return modal("Milestone 3 studies",studyOptions());
    if(a==="find"){
      modal("Search Fieldnotes",`<input id="lookup" aria-label="Search actions" placeholder="Find a setting or view">${shortcuts()}<p hidden id="noResults">No matching actions.</p>`);
      dialog.querySelector("input").focus();
      return;
    }
    if(a==="namespace")return modal("Namespace",`<p>These sample workloads are scoped to garden.</p>${inventoryRows()}`);
    if(a==="favourites")return modal("Favourites",favourite?btn("pick-fieldnotes","garden / fieldnotes"):`<p>Use the star to keep Fieldnotes here during this study.</p>${btn("star","Add Fieldnotes")}`);
    if(a==="placement")return modal("Pod placement",`<dl>${names.map((name,i)=>pair(name,"edge-0"+(i+1)+" · "+(i===2?"AMD64":"ARM64"))).join("")}</dl>`);
    if(a==="record")return modal("Fieldnotes",delivery());
    if(a==="showPods")return modal("Fieldnotes",pods());
    if(a==="scaling")return modal("Fieldnotes",policy());
    if(a==="manifest")return modal("Container image",`<p>${code("apps/garden/fieldnotes.yaml")} · ${code(s.head)}</p>
      <h3>${code("spec.template.spec.containers[web].image")}</h3>
      <p>On main · Fieldnotes ${s.source}</p><code class="digest">registry.example/garden/fieldnotes@sha256:${digest[s.source]}</code>
      ${s.target!==s.source&&s.stage!=="inspect"?`<p>Proposed · Fieldnotes ${s.target}</p><code class="digest">registry.example/garden/fieldnotes@sha256:${digest[s.target]}</code>`:""}`);
    if(a==="inspector")return modal("Deployment inspector",`<p>Garden lab / garden / fieldnotes</p>
      <dl>${pair("Container","web")}${pair("Image","Fieldnotes "+s.live.image)}${pair("Readiness",ready())}
      ${pair("Ready endpoints",s.live.endpoints??"Unverified")}${pair("Flux revision",code(s.live.applied))}</dl>${shortcuts()}`);

    if(a==="menu")return modal("Cluster Desk",`<div class="rail">${navigation()}</div>`);
    if(a==="events")return modal("Offline events",`<p>Simulated observations only. No cluster or GitHub access.</p>
        <div class="choices">${(events[s.stage]||[]).map(([id,name])=>btn(id,name)).join("")}
        ${btn("reset","Reset study")}<a href="index.html${suffix()}">Compare designs</a></div>`);
    if(a==="source"){
      const refs=s.stage==="inspect"?[["Running",s.live.image]]:versions();
      return modal("Image source",`${sourceFacts()}<p>${code("spec.template.spec.containers[web].image")}</p>
        <p>Platforms · ARM64 and AMD64</p>${refs.map(([label,v])=>`<h3>${label} · ${v}</h3>
        <code class="digest">registry.example/garden/fieldnotes@sha256:${digest[v]}</code>`).join("")}`);
    }
    if(a==="history")return modal("Fieldnotes",delivery());
    if(a==="policy")return modal("Fieldnotes",policy());
    if(a==="pods")return modal("Fieldnotes",pods());
    if(a==="picker")return modal("Workloads in garden",inventoryRows());
    if(a.startsWith("pick-")){
      const thumbnail=a==="pick-thumbnailer";
      return modal(a.slice(5),`<p>Deployment · garden</p><dl>
        ${pair("Container",thumbnail?"renderer":"worker")}${pair("Pods",thumbnail?"2 of 2 ready":"1 of 1 ready")}
        ${pair("Replica owner",thumbnail?"Autoscaler":"Manual scale")}${pair("Git source","No linked source")}</dl>
        <p>A Git change requires a linked source. Your Fieldnotes selection is preserved.</p>${btn("close","Return to Fieldnotes")}`);
    }
  }
  function applyFilter() {
    const input=document.querySelector("[type=search]");
    if(!input)return;
    input.value=filter;
    const rows=Array.from(document.querySelectorAll(".resources button"));
    rows.forEach(row=>row.hidden=!row.textContent.toLowerCase().includes(filter.toLowerCase()));
    document.querySelector("#empty").hidden=rows.some(row=>!row.hidden);
  }
  function wideEvidence() {
    return `<div class="wide columns"><section class="panel pad"><h2>Pod placement</h2>
      <dl>${names.map((name,i)=>pair(name,`edge-0${i+1} · ${i===2?"AMD64":"ARM64"} &nbsp; ${status(...podState(i))}`)).join("")}</dl></section>
      <section class="panel pad"><h2>Scheduling capacity</h2><dl>${pair("CPU available","750m on eligible workers")}
      ${pair("CPU per Pod","250m")}${pair("Room to grow","3 additional replicas")}</dl>
      <p>Replicas seven and eight may have to wait for capacity.</p></section></div>`;
  }
  function render(focus) {
    document.querySelector("#announcement").className="sr";
    document.documentElement.classList.toggle("vm-dark",dark);
    if(view==="index"){
      gallery();
      if(focus)document.querySelector("[data-do=theme]").focus();
      return;
    }
    document.title=`${title()} · ${variants[view][1]} · Cluster Desk`;
    app.classList.toggle("collapsed",collapsed);
    app.innerHTML=`<aside class="rail">${brand}${navigation()}</aside>
      <div class="page">${topbar()}
      <main tabindex="-1" data-stage="${s.stage}" aria-label="Fieldnotes image update">
        <div class="context">${link("picker",icon("ArrowLeft",15)+"Workloads")}${link("inspector",icon("PanelRight",16)+"Inspector")}</div>
        ${({deployment,releases,inventory})[view]()}
        ${wideEvidence()}
      </main>
      <footer>${btn("record",icon("ListChecks",17)+"Recent tasks · "+(s.pr?1:0),"recent")}
        <span>${variants[view][0]} · ${variants[view][1]}</span>
        ${btn("events","Offline events"+icon("ChevronUp",16),"eventMenu")}
        ${tool("reset","RotateCcw","Reset study")}
        <a href="index.html${suffix()}">Compare designs</a></footer></div>`;
    applyFilter();
    if(focus){
      const node=focus==="select"?document.querySelector("select"):Array.from(app.querySelectorAll("[data-do]")).find(el=>el.dataset.do===focus && el.offsetWidth);
      (node||document.querySelector("main")).focus({preventScroll:true});
      if(!node)window.scrollTo(0,0);
      document.querySelector("#announcement").textContent=title()+". "+ready()+". Selected "+s.target;
    }
  }
  document.addEventListener("input",e=>{
    if(e.target.id==="lookup"){
      const items=[...dialog.querySelectorAll(".shortcuts button")];
      items.forEach(item=>item.hidden=!item.textContent.toLowerCase().includes(e.target.value.toLowerCase()));
      dialog.querySelector("#noResults").hidden=items.some(item=>!item.hidden);
    }
    if(e.target.type==="search"){filter=e.target.value;applyFilter()}
  });
  document.addEventListener("keydown",e=>{
    if(view!=="index" && (e.metaKey||e.ctrlKey) && e.key.toLowerCase()==="k"){
      e.preventDefault();details("find");
    }
  });
  document.addEventListener("change",e=>{
    if(e.target.tagName==="SELECT"){s=update(s,e.target.value);render("select")}
  });
  document.addEventListener("click",e=>{
    const button=e.target.closest("[data-do]");
    if(!button)return;
    const a=button.dataset.do;
    if(dialog.open)dialog.close();
    if(a==="close")return;
    if(a==="collapse"){collapsed=!collapsed;render(a);return}
    if(a==="star"){favourite=!favourite;render(a);return}
    if(a==="observe"){
      const toast=document.querySelector("#announcement");
      toast.textContent="Observation refreshed · "+ready()+" · Flux "+s.live.applied;
      toast.className="toast";
      setTimeout(()=>toast.className="sr",2600);return;
    }
    if(a==="theme"){dark=!dark;render("theme");return}
    if(a==="image"||a==="diagnose"||(view==="deployment"&&["pods","policy","history"].includes(a))){
      section=a; pod=1; render("main");
      if(a==="diagnose"){
        const panel=document.querySelector(view==="inventory"?".inspector>section:last-child":".columns>section");
        panel.tabIndex=-1;
        panel.focus({preventScroll:true});
        panel.scrollIntoView({block:"nearest"});
      }
      return;
    }
    if(a.startsWith("replica")){pod=Number(a.slice(-1));render(a);return}
    if(a==="pick-fieldnotes"){section="image";render("main");return}
    const next=update(s,a);
    if(next===s && !images.includes(a)){details(a);return}
    if(a==="reset"){filter="";favourite=false;collapsed=false;}
    s=next;section="image";
    render(images.includes(a)?a:"main");
  });
  render();
})();
