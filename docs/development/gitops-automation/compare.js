(() => {
  const { start, update, images } = globalThis.imageStudy;
  let s = start();
  const el = id => document.getElementById(id);
  const dialog = document.querySelector("dialog");
  const digest = {
    "1.7": "47ca196f49c7833fb01fb2d1533f3b0768639bfc6d5e923120e6f6fe0cf30410",
    "1.8": "b807af31288751927273de962f4b4817eb1bb4709c33d319c31db1f930f80832",
    "1.9": "a774d0151a31b44a9501a54206aad2b5dd4f6eb5e3495101910af340fa279119",
  };
  const button = (action, label, kind = "") =>
    `<button class="${kind}" data-do="${action}">${label}</button>`;
  const row = (term, value) => `<div><dt>${term}</dt><dd>${value}</dd></div>`;
  const value = v => `<code>${digest[v].slice(0,8)}</code>`;
  const image = v => "registry.example/garden/fieldnotes@sha256:" + digest[v];
  const ready = () => s.live.ready == null ? "Readiness pending" : s.live.ready + " of 3 Pods ready";
  const stages = ["draft", "checks", "merged", "applied", "ready", "done"];
  const titles = {
    inspect: "Running image", edit: "Change image", review: "Review image change",
    stale: "The source changed", draft: "Draft awaiting review", checks: "Checks passed",
    merged: "Waiting for Flux", applied: "Checking the rollout",
    failed: "Rollout blocked", ready: "Checking Service endpoints", done: "Rollout verified"
  };
  const simulation = {
    review: [["move", "New commit on main"]],
    draft: [["checks", "Checks pass"]], checks: [["merge", "Approve and merge"]],
    merged: [["flux", "Flux applies commit"]],
    applied: [["ready", "Pods become ready"], ["fail", "Two Pods fail"]],
    failed: [["ready", "Pods recover"]], ready: [["endpoints", "Verify endpoints"]]
  };
  function summary() {
    const { live, stage, target, source, previous } = s;
    const mixed = live.ready !== 3;
    const text = {
      inspect: "Flux manages this Deployment. Changes go through GitHub review.",
      edit: "Only the web container image will change.",
      review: previous ? "Propose restoring the previous image. The failed rollout stays visible until readiness changes."
        : "Only the image digest changes. GitHub approval is required before rollout.",
      stale: `You reviewed ${s.base}. The head of main is now ${s.head}. No draft was created.`,
      draft: "A reviewer must approve the change in GitHub. The cluster has not changed.",
      checks: "Two checks passed. The pull request still needs approval and merge.",
      merged: `GitHub merged ${source} at ${s.head}. Flux last applied ${live.applied}.`,
      applied: `Flux applied ${live.applied}. Waiting for the Deployment and its Service.`,
      failed: "Two Pods failed readiness checks. Service availability is unverified.",
      ready: "All three Pods are ready. The Service still needs three ready addresses.",
      done: `Fieldnotes ${live.image} has three ready Pods and three ready Service endpoints.`,
    };
    const title = previous && stage === "review" ? "Review revert to " + s.target : titles[stage];
    const col = (label, v, second = false) => `
      <div class="version ${second ? 'proposed' : ''}">
        <h3>${label}</h3>
        <div class="pair"><div class="number">${v}</div>
        ${second && stage === "edit" ? button("choose", "Change version", "choose") : ""}</div>
        <div class="hash">sha256:${value(v)}</div>
      </div>`;
    const pre = ["edit","review","stale","draft","checks","merged"].includes(stage);
    const from = pre ? live.image : s.prior;
    const label = stage === "draft" ? "In draft" : stage === "checks" ? "In review" : stage === "merged" ? "Merged" : "Proposed";
    const compare = stage === "inspect" ? col("Running",live.image) :
      pre ? col(live.ready===1 ? "Partially ready" : "Running",from)+col(label,target,true) :
      col("Previous",from)+col(mixed ? "Applied" : "Running",live.image,true);
    const message = s.refreshed && ["edit","review"].includes(stage) ?
      "Source refreshed. The image and owner still match. Check your selection again." : text[stage];
    return `<section aria-labelledby="title">
      <h2 id="title" tabindex="-1" class="${stage === 'failed' ? 'danger' : ''}">${title}</h2>
      <div class="compare">${compare}</div>
      <p class="explain ${stage === 'stale' ? 'warn' : ''}">${message}</p>
      ${previous && live.ready === 1 && ["review","stale"].includes(stage) ? '<p class="danger">The failed version still has only 1 of 3 Pods ready.</p>' : ""}
    </section>`;
  }
  function evidence() {
    const to = s.stage === "inspect" ? s.live.image : s.target;
    const from = ["applied","ready","failed","done"].includes(s.stage) ? s.prior : s.live.image;
    return `<dl class="facts">
      ${row("Platforms", "ARM64 and AMD64")}
      ${row("Git source", `garden-config / main <code>${s.head}</code>`)}
      ${row("Image on main", "Fieldnotes "+s.source+" "+value(s.source))}
      <div class="compact"><dt>Autoscaling</dt><dd>3 running · 6 fit · 8 allowed</dd></div>
    </dl>
    <div class="wide">
      <div class="bar"><h3>apps/garden/fieldnotes.yaml</h3><code>web.image</code></div>
      <div class="pairdigests">${[...new Set([from,to])].map(v=>`<div><b>Fieldnotes ${v}</b><code>${image(v)}</code></div>`).join("")}</div>
    </div>
    <div class="links">${button("source", "Source & digests")}${button("policy","Scaling policy")}</div>`;
  }
  function capacity() {
    return `<section><h2>Replica capacity</h2>
      <p class="reading"><b>3</b> running <span>of 8 allowed</span></p>
      <div class="scale" aria-hidden="true">${Array.from({length:8},(_,n)=>`<span class="${n<3?'on':n<6?'fit':'over'}"></span>`).join("")}</div>
      <p class="caption">Six replicas fit on eligible workers. The last two may stay pending.</p>
      <dl class="facts">
        ${row("CPU use", "64% of request")}
        ${row("Autoscale target", "70% CPU")}
        ${row("Replica range", "2 to 8")}
      </dl>
      <p class="caption">The autoscaler controls replicas. Flux manages the policy.</p></section>`;
  }
  function timeline() {
    const n = s.stage === "failed" ? 3 : stages.indexOf(s.stage);
    const events = [
      ["Draft created", "Pull request #" + s.pr],
      ["Checks passed", "2 of 2"],
      ["Merged", n >= 3 ? s.live.applied : s.head],
      ["Flux applied", s.live.applied],
      ["Deployment ready", "3 of 3"],
      ["Service verified", "3 addresses"],
    ].slice(0,n+1);
    if(s.stage==="failed") events.push(["Readiness failed", "1 of 3 ready"]);
    return `<section><h2>Delivery</h2><dl class="facts events">
      ${events.map(([k,v])=>row(k,v)).join("")}</dl>
      ${n<5?'<p class="caption">Service endpoints are unverified for this change.</p>':""}
      ${s.previous && n<3?'<p class="danger">The previous rollout is still blocked.</p>':""}
    </section>`;
  }
  function actions() {
    const act = (label, controls) => `<p>${label}</p><div>${controls}</div>`;
    const primary = (action, label) => button(action,label,"primary");
    switch(s.stage){
      case "edit":return act("Review before creating a draft.",button("cancel","Cancel")+primary("review","Review change"));
      case "review":return act("Simulation only. No request goes to GitHub.",(s.previous?"":button("back","Back"))+button("cancel","Cancel")+primary("create","Create draft PR"));
      case "stale":return act("Your selection is saved.",button("cancel","Cancel")+primary("refresh","Refresh source"));
      case "failed":return act("Check readiness before reverting.",(s.previous?"":button("revert","Propose revert"))+primary("diagnose","Inspect failed Pods"));
      case "done":return act("Deployment and Service verified.",primary("finish","Return to deployment"));
      case "inspect":return act("Managed in Git.",primary("edit","Change image"));
      default:return act("Pull request #"+s.pr,button("inspect","View deployment","secondary"));
    }
  }
  function modal(title, content) {
    dialog.innerHTML = `<div class="bar"><h2 id="dialogTitle">${title}</h2>${button("close","Close")}</div>${content}`;
    dialog.showModal();
  }
  function source() {
    const versions = [...new Set([s.live.image, s.source, s.stage==="inspect"?s.source:s.target, ...(["applied","ready","done","failed"].includes(s.stage)?[s.prior]:[])])];
    modal("Source & digests",`<p>garden-config / main · ${s.head}</p>
      <p><code>apps/garden/fieldnotes.yaml</code><br><code>spec.template.spec.containers[web].image</code></p>
      <p>Flux last applied ${s.live.applied}. The Kustomization references this file directly.</p>
      ${versions.map(v=>`<section><div class="bar"><h3>Fieldnotes ${v}</h3>${button("copy-"+v,"Copy image")}</div>
        <code class="digest" tabindex="0">${image(v)}</code></section>`).join("")}<p role="status"></p>`);
  }
  function render(focus) {
    const { stage, live } = s;
    el("observed").innerHTML = `<strong class="${live.ready===3?'good':live.ready===1?'danger':''}">${ready()}</strong><span>Flux · ${live.applied}</span>`;
    el("decision").innerHTML = summary();
    el("details").innerHTML = evidence();
    el("context").innerHTML = stages.includes(stage)||stage==="failed" ? timeline() : capacity();
    el("actions").innerHTML = actions();
    const controls = simulation[stage]||[];
    document.querySelector('[data-do=study]').textContent = controls.length ? "Offline events" : "Offline study";
    el("sim").hidden = !controls.length;
    el("sim").innerHTML = `<span>Simulate</span>${controls.map(([a,b])=>button(a,b)).join("")}`;
    if(focus){
      el("announcer").textContent = el("title").textContent + ". " + document.querySelector(".explain").textContent;
      const target = focus === "choose" ? document.querySelector(".choose") :
        focus === "next" && controls.length ? el("sim").querySelector("button") : el("title");
      target.focus({preventScroll:true});
      if(target === el("title")) window.scrollTo(0,0);
      else target.scrollIntoView({block:"nearest"});
    }
  }
  document.addEventListener("click", async e=>{
    const control=e.target.closest("[data-do]");
    if(!control)return;
    const a=control.dataset.do;
    if(a==="close")return dialog.close();
    if(a==="theme"){
      const dark=document.documentElement.classList.toggle("vm-dark");
      control.textContent=dark?"Light mode":"Dark mode";
      return;
    }
    if(a==="choose")return modal("Choose a version",`<p>All versions support ARM64 and AMD64.</p>${images.filter(v=>v!==s.live.image).map(v=>button(v,`Fieldnotes ${v} ${value(v)}${v===s.target?' · Selected':''}`,"option")).join("")}`);
    if(a==="study")return modal("Offline study",`<p>This is a simulation. No requests reach GitHub or the cluster.</p><p>${simulation[s.stage] ? "Choose the next event." : "Review an image, then choose Offline events to test a new commit, a failed rollout or a successful recovery."}</p>${(simulation[s.stage]||[]).map(([key,name])=>button(key,name,"option")).join("")}<p><a href="index.html">Original designs</a></p>${button("reset","Reset study","secondary")}`);
    if(a==="source")return source();
    if(a.startsWith("copy-")){
      const v=a.slice(5);
      try { await navigator.clipboard.writeText(image(v)); control.textContent="Copied"; }
      catch {
        const range=document.createRange();
        range.selectNodeContents(control.closest("section").querySelector(".digest"));
        getSelection().removeAllRanges();
        getSelection().addRange(range);
        dialog.querySelector('[role=status]').textContent="Image selected. Use your device’s Copy command.";
      }
      return;
    }
    if(a==="policy")return modal("Fieldnotes autoscaling",`<p>Flux manages this policy. Only the autoscaler changes the replica count.</p>
      <dl class="facts">${row("Current / desired","3 / 3")}${row("Minimum / maximum","2 / 8")}${row("CPU use / target","64% / 70%")}${row("Sample age","20 seconds")}</dl>
      <p>Eligible workers have 750m CPU free. At 250m per Pod, three more replicas fit. The seventh and eighth may wait for capacity.</p>
      <code>apps/garden/fieldnotes-hpa.yaml</code>`);
    if(a==="inspect")return modal("Live Deployment",`<p>garden / fieldnotes · web</p><dl class="facts">
      ${row("Applied image",s.live.image+" "+value(s.live.image))}${row("Flux applied",s.live.applied)}
      ${row("Readiness",ready())}${row("Ready endpoints",s.live.endpoints??"Unverified")}</dl>`);
    if(a==="diagnose")return modal("Readiness failure",`<p>Only one of three Pods is ready. The last sample returned HTTP 503 from the readiness probe on two Pods.</p>
      <dl class="facts">${row("fieldnotes-6cb-j4m","Ready")}${row("fieldnotes-6cb-n8d","HTTP 503")}${row("fieldnotes-6cb-x2q","HTTP 503")}</dl>
      <p>Check the web container logs before deciding whether to propose a revert. Service recovery still needs endpoint verification.</p>`);
    if(dialog.open)dialog.close();
    dialog.replaceChildren();
    const next=update(s,a);
    if(next===s)return;
    s=next;
    render(images.includes(a)?"choose":control.closest("footer")&&a!=="reset"&&a!=="move"&&window.innerWidth>900?"next":"title");
  });
  render();
})();
