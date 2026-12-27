// Local design study. Every observation, permission and operation is simulated.
(() => {
  const app = document.querySelector("#app"), dialog = document.querySelector("dialog");
  const view = document.body.dataset.view;
  const variants = {
    health:["A","Change timeline","Follow the changes leading up to the failure and resume the interrupted restart."],
    route:["B","Request path","Start at the hostname. Select a hop and compare what the internal and external clients see."],
    impact:["C","Configuration impact","Start at the rotated Secret. Inspect its consumers and select only the workload that missed the restart."]
  };
  const icon=(name,size=17)=>`<svg width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">${deskSymbols[name]}</svg>`;
  const logo=`<div class="brand"><svg width="26" height="30" viewBox="0 0 28 32" aria-hidden="true"><path fill="#5ad6ef" d="M14 0 27 7.5 14 15 1 7.5z"/><path fill="#26abc7" d="M1 11l11.5 6.5V31L1 24.5z"/><path fill="#0e819d" d="m15.5 17.5 11.5-6.5v13.5L15.5 31z"/></svg>Cluster Desk</div>`;
  const btn=(id,label,cls="",attrs="")=>`<button data-do="${id}" class="${cls}" ${attrs}>${label}</button>`;
  const tool=(id,g,label,cls="")=>btn(id,icon(g,18),"tool "+cls,`aria-label="${label}" title="${label}"`);
  const link=(id,label)=>btn(id,label,"link");
  const pair=(l,v)=>`<div><dt>${l}</dt><dd>${v}</dd></div>`;
  const facts=(...pairs)=>`<dl>${pairs.map(p=>pair(...p)).join("")}</dl>`;
  const badge=(t,cls="info")=>`<span class="status ${cls}">${t}</span>`;
  const here=(yes)=>yes?'aria-current="page"':"";
  const announce=msg=>{document.getElementById("announce").textContent=msg};
  const query=new URLSearchParams(location.search);
  let dark=query.has("dark")||(!query.has("light")&&matchMedia("(prefers-color-scheme: dark)").matches);
  const href=id=>id+".html?"+(dark?"dark":"light");
  const theme=()=>tool("theme",dark?"Sun":"Monitor",dark?"Light mode":"Dark mode");
  const displayTheme=()=>document.documentElement.classList.toggle("vm-dark",dark);
  const menu=()=>Object.entries(variants).map(([id,[letter,name]])=>`<a href="${href(id)}">${letter} · ${name}</a>`).join("");
  function gallery(){
    app.innerHTML=`<header class="galleryBar">${logo}<div class="tools">Milestone 5 · Offline study ${theme()}</div></header>
    <main class="chooser"><h1>Why is the Fieldnotes API down?</h1>
    <p>After a Secret rotation, the web Pods restarted but the API Pods did not. Restore access without interrupting the healthy workloads.</p>
    <section class="designs">${Object.entries(variants).map(([id,[letter,name,summary]])=>`<a class="panel" href="${href(id)}">
    <div class="preview"><iframe src="${href(id)}&preview" inert tabindex="-1" title="${name} preview"></iframe></div>
    <h2>${letter} · ${name} ${icon("ChevronRight")}</h2><p>${summary}</p></a>`).join("")}</section>
    <section class="panel pad task"><h2>Try the same repair in each design</h2>
    <ol><li>Find the change at 14:32 and inspect the consumers of <code>db-access</code>.</li><li>Review the outstanding restart, cancel once, then resume only <b>fieldnotes-api</b>.</li><li>Check both client locations. Try a lost restart response under <b>Simulation</b> or the phone’s top-right menu.</li></ol>
    <p>All data is simulated. Open any design to start fresh. Reset is always available in the task bar.</p></section></main>`;
  }
  const defaults=()=>({page:view,tab:"home",step:"broken",hop:3,event:2,consumer:0,
    fault:"normal", window:"1h", checked:false, star:false, age:0, collapsed:false});
  let s=defaults(), trail=[], focusReturn, toastTimer;
  const applied=()=>["saved","partial","verified"].includes(s.step);
  const done=()=>s.step==="verified";

  const missing=()=>s.fault==="limited";
  const state=()=>done()?["Healthy","ok"]:s.step==="saved"?["Verification pending","pending"]:s.step==="lost"?["Restart unconfirmed","pending"]:s.step==="partial"?["TLS error","bad"]:["API unavailable","bad"];
  const screens={health:["Activity","Health"],route:["Network","Network"],impact:["FileSliders","Configuration"],history:["History","Timeline"]};
  const time=()=>`14:${done()||s.step==="partial"?"43":applied()?"42":"40"}:${String(s.age%60).padStart(2,"0")}`;
  function rail(){
    const groups={Workspace:[["LayoutDashboard","Dashboard"],["LayoutGrid","Apps"],["Star","Favourites","favourites"],["Clock3","Recent","tasks"],["History","Activity","history"]],
    Compute:[["Monitor","Virtual machines"],["Boxes","Workloads","health"],["ListRestart","Rollouts","history"],["Server","Host nodes"]],
    Networking:[["Network","Services","route"],["Workflow","Ingresses","route"]],
    Configuration:[["KeyRound","Secrets","secret"]],
    Storage:[["HardDrive","Disks"],["Database","Volumes and claims"],["ChartNoAxesCombined","Longhorn"]]};
    const selected=s.tab==="history"?"Activity":s.page==="impact"?"Secrets":s.page==="route"?"Ingresses":"Workloads";
    return `${logo}<div class="cluster">${icon("Boxes",21)}<div><small>Cluster</small>Cedar lab</div></div>
    <nav aria-label="Main navigation">${Object.entries(groups).map(([g,items])=>`<h3>${g}</h3>${items.map(([glyph,t,id])=>id?btn(id,icon(glyph,15)+t,t===selected?"active":""):`<span aria-disabled="true" title="Outside this simulation">${icon(glyph,15)}${t}</span>`).join("")}`).join("")}</nav>
    <div class="session">${icon("LockKeyhole")}<div>Cluster session<small>Offline simulation</small></div>${tool("options","Ellipsis","Simulation options")}</div>`;
  }
  function shell(){
    const page=s.tab==="history"?"history":s.page;
    const [area,name,g,sub]=page==="route"?["Ingresses","notes.example.test","Network","Ingress · garden · Fieldnotes"]:
      page==="impact"?["Secrets","db-access","KeyRound","Secret · garden · Opaque"]:
      ["Workloads","Fieldnotes","Boxes","Application · garden · 2 Deployments"];
    return `<aside class="rail">${rail()}</aside><div class="page">
    <header><div class="crumbs">${tool("collapse","PanelLeft",s.collapsed?"Show navigation":"Hide navigation","desktop")}${tool("menu","PanelLeft","Navigation","mobile")}${tool("designs","Ellipsis","Choose a design","desktop")}
    <div class="trail">${icon("LayoutDashboard",15)} Cedar lab ${icon("ChevronRight",13)}${area} ${icon("ChevronRight",13)}garden ${icon("ChevronRight",13)}<b>${name}</b></div></div>
    <div class="tools">${btn("search",icon("Search")+"<span>Search</span><kbd>⌘ K</kbd>","search",'aria-label="Search"')}
    ${tool("star","Star",s.star?"Remove favourite":"Add favourite","star")}${theme()}${btn("scope","garden"+icon("ChevronDown",14),"scope")}
    ${tool("refresh","RefreshCw","Refresh observations")}${tool("options","Ellipsis","Simulation options","mobile")}</div></header>
    <main tabindex="-1"><div class="context">${link("back",icon("ArrowLeft")+(trail.length?"Back":area))}${link("inspect",icon("PanelRight",16)+" Inspector")}</div>
    <div class="line heading"><div class="identity">${icon(g,46)}<div><div class="line"><h1>${name}</h1>${page==="impact"?badge("4 consumers"):badge(...state())}</div><p>${sub}</p></div></div>
    <div class="commands" role="group" aria-label="Workspace actions"><div>${tool("logs","FileCode2","Pod logs")}${tool("clients","Activity","Client checks")}</div>
    <div>${tool("history","History","Change history")}${tool("inspect","PanelRight","Resource identity")}${tool("more","Ellipsis","More actions")}</div></div></div>
    <nav class="sections" aria-label="Workspaces">${Object.entries(screens).map(([id,[glyph,t]])=>btn(id,icon(glyph)+t,"",here(page===id))).join("")}</nav>
    ${s.fault!=="normal"?`<div class="fixture">${link("options","Simulation · "+faults[s.fault])} ${link("clear","Clear")}</div>`:""}
    ${content(page)}</main>
    <footer>${btn("tasks",icon("ListChecks")+" Recent tasks · 1","recent")}
    <span>${variants[view][0]} · ${variants[view][1]} · Offline</span>${btn("options","Simulation "+icon("ChevronUp"),"eventMenu")}${btn("reset",icon("RotateCcw",15)+" Reset")}<a href="${href("index")}">Compare</a></footer></div>`;
  }
  const faults={normal:"Full access",limited:"Activity unavailable",stale:"Deployment changes during review",lost:"Restart response lost",external:"External TLS mismatch"};
  // Event IDs remain stable when a completed restart adds observations.
  const events=()=>[
    ["14:32","Secret rotated","db-access · Version 17 to 18","FileSliders","change","Activity","The credential owner rotated db-access. Four workloads reference it. Only startup metadata is shown.","impact","Inspect consumers"],
    ["14:33","Web restart complete","fieldnotes-web · 3 of 3 Pods ready","ListRestart","change","Rollouts","All three web Pods started after the rotation. No further restart is scheduled for this Deployment.","webLogs","Read web logs"],
    ["14:34","API restart interrupted","fieldnotes-api · 2 Pods still on revision 41","ListRestart","broken","Rollout receipt","The rollout stopped before applying the API restart. Both API Pods started at 14:09, before the Secret changed. Their readiness checks now report database authentication errors.","route","Inspect request path"],
    ["14:35","Public request failed","notes.example.test · HTTP 503","TriangleAlert","broken","External check","The client reached the ingress. The API Service had no ready endpoints. DNS and TLS both succeeded.","clients","Compare clients"],
    ["14:09","Last healthy deployment","fieldnotes-api · 2 ready Pods","CircleCheck","good","Rollouts","Both API Pods were ready at the last successful check before the rotation.","logs","Read API logs"],
    ...(applied()?[["14:42","API restart complete","fieldnotes-api · Revision 42","ListRestart","change","Rollout receipt","Two new API Pods are ready. The web Pods are unchanged.","tasks","View task"]]:[]),
    ...(done()?[["14:43","Both clients verified","HTTP 200 · Fieldnotes responded","CircleCheck","good","Client checks","Internal and external clients received the Fieldnotes marker. The incident is resolved.","clients","View checks"]]:[]),
  ];
  function timeline(){
    const ev=events(), rows=ev.map((e,i)=>[e,i]).filter(([e,i])=>!(missing()&&e[5]==="Activity")&&!(s.window==="15m"&&i===4)).sort(([a],[b])=>b[0].localeCompare(a[0]));
    return `<section class="panel pad timeline"><div class="line"><h2>Change timeline</h2><select aria-label="Time window" id="window">${[["15m","Last 15 minutes"],["1h","Last hour"],["24h","Last 24 hours"]].map(([v,l])=>`<option value="${v}" ${s.window===v?"selected":""}>${l}</option>`).join("")}</select></div>
    ${missing()?`<div class="incomplete">Activity unavailable. Changes may be missing. ${link("clear","Retry")}</div>`:""}
    <div class="chronology">${rows.map(([[t,h,desc,g,cls],i])=>btn("event-"+i,`<time>${t}</time><i class="${cls}">${icon(g,16)}</i><span><b>${h}</b><small>${desc}</small></span>${icon("ChevronRight",15)}`,"moment",`aria-pressed="${s.event===i}"`)).join("")}</div>
    <div class="line muted"><span>Today · UTC+11</span>${link("history","Inspect timeline")}</div></section>`;
  }
  function eventDetail(){
    const [t,h,desc,g,cls,source,copy,action,label]=events()[s.event]||events()[2];
    return `<section class="panel pad detail"><div class="line"><h2>${h}</h2><time>${t}</time></div><p>${copy}</p>
    ${facts(["Source",source],["Observation",desc],["Namespace","garden"],["Application","Fieldnotes"])}
    <div class="line">${link(action,label)}${link("health","View health")}</div></section>`;
  }
  const unknown=()=>s.step==="lost";
  const consumers=()=>[
    ["fieldnotes-api","Deployment","Environment",unknown()?"—":applied()?"14:42":"14:09",unknown()?"Unconfirmed":applied()?"Restarted":"Needs restart",unknown()?"pending":applied()?"ok":"bad",unknown()?"Check the rollout receipt before retrying.":applied()?"Both API Pods started after the rotation.":"Both API Pods started at 14:09, before the rotation. Neither is ready. They read db-access only at startup."],
    ["fieldnotes-web","Deployment","Environment","14:33","Restarted","ok","All three Pods started after the rotation and are ready. Restarting again would interrupt healthy replicas."],
    ["nightly-export","CronJob","Environment","02:00","Next run","info","No Job is active. The next scheduled Job reads the current Secret at 02:00 tomorrow."],
    ["report-worker","Deployment","Environment","—","Scaled to zero","info","There are no running Pods. New replicas will read the current Secret when this workload scales up."]
  ];
  function next(){
    return {broken:["review","Review API restart"],lost:["receipt","Check restart status"],saved:["verify","Verify both paths"],partial:["tls","Inspect certificate"],verified:["tasks","View recovery record"]}[s.step];
  }
  const primary=()=>btn(...next(),"primary");
  function notice(){
    const [heading,body]={
      broken:["Secret rotated at 14:32. Only the web Pods restarted.","Both API Pods still report database authentication errors."],
      lost:["Restart status unknown","The response was lost. Check the original request before retrying."],
      saved:["Both API Pods are ready","The restart completed. Check internal and external access before closing the incident."],
      partial:["Inside the cluster, the API responds. External TLS still fails.","The certificate does not cover notes.example.test. No further restart is needed."],
      verified:["Fieldnotes is reachable again","Both clients received HTTP 200 at 14:43. Only the two API Pods restarted during recovery."]
    }[s.step];
    return `<div class="notice ${done()?"success":"warn"}">${icon(done()?"CircleCheck":"TriangleAlert",21)}<div><strong>${heading}</strong><p>${body}</p></div>${s.step==="broken"?link("logs","Read API logs"):primary()}</div>`;
  }
  function decision(){
    if(s.step==="broken")return `<div class="decisionBar"><span>Only fieldnotes-api · 2 Pods</span>${primary()}</div>`;
    return `<div class="decisionBar"><span>${unknown()?"Awaiting receipt":done()?"Verified at 14:43":"API restarted at 14:42"}</span>${link("tasks","Restart history")}</div>`;
  }
  function progress(){
    return `<section class="panel decision"><div class="pad"><div class="line"><h2>Restart progress</h2>${link("impact","All consumers")}</div>
    <div class="line rotation"><div>${icon("KeyRound")} <b>db-access</b></div><span>Secret · v17 → v18</span></div>
    <div class="deployments">${[1,0].map(i=>{
      const [name,,,start,status,kind]=consumers()[i],num=i?3:2;
      return `<div class="deployment"><div class="line"><b>${name}</b><strong class="${kind}">${status}</strong></div>
      <div class="replicaLine"><span class="${kind}">${Array(num).fill(icon("Box",20)).join("")}</span>
      <span>${unknown()&&!i?"Awaiting receipt":`${i||applied()?num:0} of ${num} ready · Started ${!i&&applied()?"14:42":start}`}</span></div>${!i&&s.step==="broken"?'<small>Restart interrupted · Still on revision 41</small>':""}</div>`;
    }).join("")}</div>
    ${link("route",icon("Network",15)+" Inspect request path")}</div>${decision()}</section>`;
  }
  function checks(){
    const internal=done()||s.step==="partial",outside=done();
    const empty=["saved","lost"].includes(s.step);
    const results=[["Inside the cluster","fieldnotes-api.garden",internal?"HTTP 200 · 4 ms":"No endpoints",internal],
      ["External client","notes.example.test",s.step==="partial"?"TLS mismatch":outside?"HTTP 200 · 28 ms":"HTTP 503 · 32 ms",outside]];
    return `<section class="panel pad checks"><div class="line"><h2>Client checks</h2>${link("clients","Details")}</div>
    ${results.map(([label,path,v,ok])=>`<div class="line client"><div><b>${label}</b><small>${path}</small></div><strong class="${empty?"muted":ok?"ok":"bad"}">${empty?"Pending":v}</strong></div>`).join("")}
    <div class="line"><small>${empty?"Waiting for a fresh check":"Checked "+(done()||s.step==="partial"?"14:43":s.checked?time():"14:35")}</small>${unknown()?link("receipt","Check restart status"):btn("verify",icon("RefreshCw",15)+" Run checks","small")}</div></section>`;
  }
  function health(){
    return `${notice()}<div class="panes health"><div>${timeline()}</div><div>${progress()}</div><div class="extra">${eventDetail()}${checks()}</div></div>`;
  }
  function route(){
    const waiting=unknown()?"Unknown":null;
    const hops=[
      ["Network","DNS","192.0.2.12","Resolved","The resolver returned the load balancer address.",["Record","A · notes.example.test"]],
      ["LockKeyhole","TLS","HTTPS · 443",s.step==="partial"?"Mismatch":"Valid","The external client checks the certificate against notes.example.test.",["Certificate name",s.step==="partial"?"archive.example.test":"notes.example.test"]],
      ["Workflow","Ingress","traefik · /api","Matched","The Ingress selects the fieldnotes-api Service. The web route is healthy.",["Backend","fieldnotes-api · 80"]],
      ["Boxes","Service","fieldnotes-api",waiting||(applied()?"2 endpoints":"No endpoints"),"The selector matches two Pods. Only ready Pods can receive traffic.",["Target","TCP · 3000"]],
      ["Container","API Pods","Revision "+(applied()?"42":"41"),waiting||(applied()?"2 ready":"0 ready"),applied()?"Both replacement Pods passed readiness.":"Readiness failed on both Pods. Database authentication was rejected.",["Last start",applied()?"14:42":"14:09"]]
    ];
    const [glyph,name,sub,status,copy,row]=hops[s.hop];
    const fault=outcome=>["Mismatch","No endpoints","0 ready"].includes(outcome);
    return `${s.step==="broken"?"":notice()}<section class="panel pad route"><div class="line"><h2>Request path <span>/api</span></h2>${s.step==="broken"?badge("HTTP 503","bad"):badge(...state())}</div>
    ${s.step==="broken"?'<p class="pathSummary">After the 14:32 Secret rotation, the web Pods restarted. The API stayed on revision 41.</p>':""}<div class="hops">${hops.map(([g,n,v,outcome],i)=>btn("hop-"+i,`<span class="station">${icon(g,22)}</span><b>${n}</b><span>${v}</span><strong>${outcome}</strong>`,"hop "+(fault(outcome)?"breakpoint":outcome==="Unknown"?"uncertain":""),`aria-pressed="${s.hop===i}"`)).join("")}</div></section>
    <div class="panes network">${s.hop>=3?`<section class="panel decision"><div class="pad detail"><div class="line"><h2>${name} · ${status}</h2>${link("logs","API logs")}</div>
    <p>${unknown()?"Check the restart receipt to refresh Pod evidence.":applied()?"Both API Pods started after the Secret rotation.":"Both API Pods failed their database sign-in. They started before the Secret changed."}</p>
    ${facts(["Last API start",unknown()?"Unconfirmed":applied()?"14:42":"14:09"],["Secret rotated",link("impact","db-access · 14:32")],["Web restart","14:33 · 3 ready"])}</div>${decision()}</section>`:
    `<section class="panel pad detail"><div class="line"><h2>${name} · ${sub}</h2>${badge(status,fault(status)?"bad":"ok")}</div><p>${copy}</p>${facts(row,["Observed",time()])}${link("hop-3","Inspect API Service")}</section>`}
    ${checks()}<div class="extra">${timeline()}</div></div>`;
  }
  function impact(){
    const [name,kind,usage,start,status,tone,text]=consumers()[s.consumer];
    return `${s.step==="broken"?"":notice()}<div class="panes impact"><section class="panel directory">
    <div class="pad"><div class="line"><h2>Secret consumers</h2>${link("history","View timeline")}</div><p>Rotated at 14:32 · Version 17 → 18</p></div>
    <div class="consumer labels"><span>Workload</span><span>Last start</span><span>Status</span></div>
    ${consumers().map(([id,k,u,t,label,c],i)=>btn("select-"+i,`<span><b>${id}</b><small>${k}<span class="mobileTime">${t==="—"?"":" · "+t}</span></small></span><time>${t}</time><strong class="${c}">${label}</strong>`,"consumer",`aria-pressed="${s.consumer===i}"`)).join("")}
    <div class="subnote">${icon("LockKeyhole",15)} Secret values are hidden.</div></section>
    <section class="panel decision"><div class="pad detail"><div class="line"><h2>${name}</h2>${badge(status,tone)}</div><p>${text}</p>
    ${facts(["Reads Secret via",usage+" variable"],["Owner","Cluster Desk"],["Namespace","garden"],[s.consumer===0?"API route":"Workload type",s.consumer===0?link("route",done()?"HTTP 200":applied()||unknown()?"Inspect path":"HTTP 503"):kind])}
    ${s.consumer===0?link("logs","Read API logs"):""}</div>
    ${s.consumer===0?decision():`<div class="decisionBar">${link("select-0","Return to fieldnotes-api")}</div>`}</section>
    <div class="extra">${timeline()}</div></div>`;
  }
  function content(page){
    return page==="history"?`<div class="panes history">${timeline()}<div class="stack">${eventDetail()}${s.step==="broken"?decision():notice()}</div><div class="extra">${checks()}</div></div>`:({health,impact,route})[page]();
  }
  function pop(id){
    const close=btn("close","Close"), go=btn("close","Cancel");
    const options={
      menu:["Navigation",()=>`<div class="rail">${rail()}</div>`],
      more:["Workspace actions",()=>`<div class="shortcuts">${btn("logs","API startup logs")}${btn("clients","Client checks")}${btn("tasks","Restart history")}${btn("options","Simulation options")}${btn("designs","Compare designs")}</div>`],
      designs:["Choose a design",()=>`<div class="choices">${menu()}<a href="${href("index")}">Compare all three</a></div>`],
      scope:["Namespace scope",()=>`<p>These examples use one namespace in Cedar lab.</p>${facts(["Namespace","garden"],["Application","Fieldnotes"])}`],
      favourites:["Favourites",()=>s.star?btn(view,"Fieldnotes · garden"):"<p>No saved application. Use the star in the toolbar to save Fieldnotes.</p>"],
      inspect:["Resource identity",()=>`${facts(["Cluster","Cedar lab"],["Namespace","garden"],["Application","Fieldnotes"],["Deployment","fieldnotes-api"],["UID","7b1d2a"],["Secret","db-access · v18"],["Observed",time()])}<p>Synthetic data · No connection to Kubernetes.</p>`],
      search:["Search this simulation",()=>`<input id="lookup" autofocus type="search" placeholder="Find a resource" aria-label="Find a resource"><div class="shortcuts">${btn("health","Fieldnotes · Application")}${btn("impact","db-access · Secret")}${btn("route","notes.example.test · Ingress")}${btn("history","fieldnotes-api · Timeline")}</div><p id="empty" hidden>No matching resources.</p>`],
      directory:["Fieldnotes resources",()=>`<div class="shortcuts">${btn("health","Application · Fieldnotes")}${btn("impact","Secret · db-access")}${btn("route","Ingress · notes.example.test")}</div>`],
      webLogs:["Web startup logs",()=>`<p>fieldnotes-web · garden · Revision 42</p><pre>14:33:12   Process started\n14:33:13   Database connected\n14:33:14   Ready</pre><p>All three web Pods are ready.</p>${link("impact","Inspect Secret consumers")}`],
      logs:["API startup logs",()=>`<p>fieldnotes-api · garden · ${applied()?"Revision 42":"Revision 41"}</p><pre>${applied()?"14:42:02   Process started\n14:42:03   Database connected\n14:42:04   Ready":"14:09:17   Process started\n14:34:02   Database authentication failed\n14:34:03   Readiness failed"}</pre><p>${unknown()?"Last observation before the restart request. ":""}Credential values are excluded.</p>${link("impact","Inspect Secret consumers")}`],
      options:["Simulation",()=>`<p>Each case starts a fresh offline incident.</p><div class="shortcuts">${Object.entries(faults).map(([key,value])=>btn("fault-"+key,value,s.fault===key?"selected":"")).join("")}</div>`],
      clients:["Client observations",()=>`<p>Fieldnotes · /api · garden</p>${facts(["Inside the cluster",s.step==="saved"||unknown()?"Unverified":applied()?"HTTP 200 · Fieldnotes":"No ready endpoints"],["External HTTPS",s.step==="saved"||unknown()?"Unverified":done()?"HTTP 200 · Fieldnotes":s.step==="partial"?"TLS mismatch":"HTTP 503"],["DNS","192.0.2.12"],["Web route · /","HTTP 200"])}${link("route","Inspect request path")}`],
      tasks:["Restart record",()=>`<p>db-access · Version 18 · garden</p>${facts(["Web · 14:33","3 ready"],["API · "+(applied()?"14:42":"14:34"),unknown()?"Unknown":applied()?"2 ready":"Interrupted"],["Other consumers","Unchanged"],["Verification",done()?"Passed":s.step==="partial"?"External TLS failed":"Pending"])}${done()?link("history","Inspect timeline"):primary()}`],
      review:["Restart fieldnotes-api?",()=>`<p>Cedar lab · garden · Deployment</p>
        ${facts(["Secret","db-access · v18"],["API Pods","Replace 2 · one at a time"],["Web Pods","Keep all 3 running"],["Job and idle worker","No change"])}
        <p>New API Pods read the current Secret at startup. Access can stay unavailable until the first Pod is ready.</p>
        <label for="confirm">Type <b>fieldnotes-api</b> to confirm</label><input id="confirm" autocomplete="off" spellcheck="false" autocapitalize="off">
        <div class="actions">${go}${btn("apply","Restart API","primary","disabled")}</div>`],
      stale:["The API Deployment changed",()=>`<p>The Deployment was edited during review. No restart was submitted. Refresh the consumer list before deciding again.</p><div class="actions">${go}${btn("reload","Refresh consumers","primary")}</div>`],
      tls:["Certificate mismatch",()=>`<p>The external client expected notes.example.test and received a certificate for archive.example.test. The internal API is healthy.</p>
        <p>In this simulation the certificate owner can correct the hostname. Recheck both clients afterwards.</p><div class="actions">${go}${btn("tls-fixed","Simulate certificate repair","primary")}</div>`]
    };
    const [title,body]=options[id];
    if(!dialog.open)focusReturn=document.activeElement?.dataset.do;
    dialog.innerHTML=`<div class="line"><h2 id="title">${title}</h2>${["review","stale","tls"].includes(id)?"":close}</div>${body()}`;
    if(!dialog.open)dialog.showModal();
    dialog.scrollTop=0;
    (dialog.querySelector("input")||dialog.querySelector("button"))?.focus();
  }
  function dismiss(){
    if(!dialog.open)return;
    dialog.close();
    if(focusReturn)app.querySelector(`[data-do="${focusReturn}"]`)?.focus({preventScroll:true});
  }
  function toast(msg){
    clearTimeout(toastTimer);
    document.querySelector(".toast")?.remove();
    const t=document.createElement("div");t.className="toast";t.textContent=msg;document.body.append(t);announce(msg);
    toastTimer=setTimeout(()=>t.remove(),2600);
  }
  function render(){
    displayTheme();
    if(view==="index")return gallery();
    app.classList.toggle("collapsed",s.collapsed);
    app.innerHTML=shell();
    app.querySelector(".star").setAttribute("aria-pressed",s.star);
  }
  function jump(page){
    trail.push({page:s.page,tab:s.tab,consumer:s.consumer,hop:s.hop,event:s.event,window:s.window,y:scrollY});
    s.tab=page==="history"?"history":"home";
    if(s.tab==="home")s.page=page;
    if(page==="impact")s.consumer=0;
    if(page==="route")s.hop=3;
    render();window.scrollTo(0,0);app.querySelector("main").focus({preventScroll:true});
  }
  function handle(id){
    document.querySelector(".toast")?.remove();
    if(id==="close")return dismiss();
    if(id==="theme"){dark=!dark;render();app.querySelector('[data-do="theme"]').focus();return}
    if(["webLogs","menu","options","designs","inspect","logs","more","search","scope","review","clients","tasks","tls","favourites"].includes(id))return pop(id);
    dismiss();
    if(id in screens)return jump(id);
    if(id==="secret")return jump("impact");
    if(id==="back"){
      if(!trail.length)return pop("directory");
      const prev=trail.pop();Object.assign(s,prev);render();window.scrollTo(0,prev.y);app.querySelector("main").focus({preventScroll:true});return;
    }
    let message="",selector="",resetScroll=false;
    if(id.startsWith("event-")){
      s.event=Number(id.split("-")[1]);
      if(s.tab!=="history")return jump("history");
      selector=".detail";message="Selected "+events()[s.event][1];
    }else if(id.startsWith("hop-")){
      s.hop=Number(id.split("-")[1]);selector=".network .detail";message="Showing "+["DNS","TLS","Ingress","Service","API Pod"][s.hop]+" details";
    }else if(id.startsWith("select-")){
      s.consumer=Number(id.split("-")[1]);selector=".impact .detail";message="Selected "+consumers()[s.consumer][0];
    }else if(id==="collapse")s.collapsed=!s.collapsed;
    else if(id==="star"){s.star=!s.star;message=s.star?"Fieldnotes saved":"Favourite removed"}
    else if(id==="refresh"){s.age++;message="Refreshed at "+time()}
    else if(id==="reset"||id.startsWith("fault-")){
      const {star,collapsed}=s;
      s={...defaults(),star,collapsed};trail=[];if(id!=="reset")s.fault=id.slice(6);
      resetScroll=true;message=id==="reset"?"Simulation reset":faults[s.fault];
    }else if(id==="clear"){s.fault="normal";message="Full observations restored"}
    else if(id==="apply"){
      if(s.fault==="stale")return pop("stale");
      if(s.step!=="broken")return;
      s.step=s.fault==="lost"?"lost":"saved";s.event=applied()?5:2;resetScroll=true;
    }else if(id==="reload"){
      s.fault="normal";message="Consumer list refreshed. Review again.";s.consumer=0;s.event=2;resetScroll=true;
    }else if(id==="receipt"){
      s.step="saved";s.event=5;resetScroll=true;message="Existing restart found. No duplicate submitted.";
    }else if(id==="tls-fixed"){s.fault="normal";s.step="saved";resetScroll=true;message="Certificate updated. Check both paths."}
    else if(id==="verify"){
      s.checked=true;s.age++;
      if(applied()){s.step=s.fault==="external"?"partial":"verified";s.event=done()?6:5;resetScroll=true}
      else message="API still unavailable · HTTP 503";
    }
    if(resetScroll&&s.tab==="history")s.tab="home";
    render();
    if(resetScroll){
      window.scrollTo(0,0);
      app.querySelector("main").focus({preventScroll:true});
      announce(app.querySelector(".notice")?.textContent||message);
    }else{
      const el=app.querySelector(`[data-do="${id}"]`);el?.focus({preventScroll:true});
      if(selector&&innerWidth<950)app.querySelector(selector)?.scrollIntoView({block:"nearest"});
    }
    if(message&&!selector)toast(message);else if(message)announce(message);
  }
  document.addEventListener("click",e=>{
    const button=e.target.closest("button[data-do]");
    if(button&&!button.disabled)handle(button.dataset.do);
  });
  dialog.addEventListener("cancel",e=>{e.preventDefault();dismiss()});
  dialog.addEventListener("input",e=>{
    if(e.target.id==="confirm")dialog.querySelector('[data-do="apply"]').disabled=e.target.value!=="fieldnotes-api";
    if(e.target.id==="lookup"){
      const rows=[...dialog.querySelectorAll(".shortcuts button")];
      rows.forEach(b=>b.hidden=!b.textContent.toLowerCase().includes(e.target.value.toLowerCase()));
      dialog.querySelector("#empty").hidden=rows.some(b=>!b.hidden);
    }
  });
  document.addEventListener("change",e=>{
    if(e.target.id==="window"){s.window=e.target.value; if(s.event===4&&s.window==="15m")s.event=2;render();document.querySelector("#window").focus()}
  });
  document.addEventListener("keydown",e=>{
    if(e.key==="Escape"&&dialog.open){e.preventDefault();dismiss();return}
    if(view!=="index"&&(e.metaKey||e.ctrlKey)&&e.key.toLowerCase()==="k"){e.preventDefault();pop("search")}
  });
  render();
})();
