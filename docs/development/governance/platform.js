// The three prototypes share the same synthetic observations and transitions.
(() => {
  const view = document.body.dataset.view;
  const app = document.querySelector("#app");
  const dialog = document.querySelector("dialog");
  const logo = `<svg width="26" height="30" viewBox="0 0 28 32" aria-hidden="true">
    <path fill="#5ad6ef" d="M14 0 27 7.5 14 15 1 7.5z"/>
    <path fill="#26abc7" d="M1 11l11.5 6.5V31L1 24.5z"/>
    <path fill="#0e819d" d="m15.5 17.5 11.5-6.5v13.5L15.5 31z"/></svg>`;
  const brand = `<div class="brand">${logo}Cluster Desk</div>`;
  let observer;
  let dark = new URLSearchParams(location.search).get("theme") === "dark";
  const btn = (a, label, cls="") => `<button type="button" data-do="${a}" class="${cls}">${label}</button>`;
  const primary = (a,label) => btn(a,label,"primary");
  const link = (a,label) => btn(a,label,"link");
  const pair = (label,val) => `<div><dt>${label}</dt><dd>${val}</dd></div>`;
  const status = (message,kind) => `<span class="status ${kind}">${message}</span>`;
  const theme = () => btn("theme",dark?"Light mode":"Dark mode","quiet");
  const suffix = () => dark ? "?theme=dark" : "";
  const icon = (name,size=16) => `<svg aria-hidden="true" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">${globalThis.deskSymbols[name]}</svg>`;
  const tool = (action,symbol,label,cls="",attrs="") =>
    `<button data-do="${action}" class="tool ${cls}" aria-label="${label}" title="${label}" ${attrs}>${icon(symbol,18)}</button>`;
  let collapsed=false;
  const designs = {
    namespace:["A","Namespace detail","Compare policy values beside current use. Check the quota receipt here if setup stops."],
    inspector:["B","Resource inspector","Select a Widget without losing the list. Switch namespaces to compare policies in place."],
    setup:["C","Guided setup","Create a namespace in stages. Return to the last verified step if a change fails."],
  };
  const impact = view==="impact";
  const split = impact || view==="inspector", guided = view==="setup";
  const esc = s => s.replaceAll("&","&amp;").replaceAll("<","&lt;").replaceAll('"',"&quot;");
  const action = (a,g,t,cls="")=>btn(a,icon(g)+t,cls);
  const label = (g,t)=>`<h2>${icon(g,18)} ${t}</h2>`;
  const panel = (body,css="")=>`<section class="panel pad ${css}">${body}</section>`;
  const notice = (headline,text,button="",kind="warn")=>`<div class="notice ${kind}"><div><h2>${icon(kind==="warn"?"TriangleAlert":"CircleCheck",17)} ${headline}</h2><p>${text}</p></div>${button}</div>`;
  const actions = (...items)=>`<div class="actions">${items.join("")}</div>`;
  const field = (id,title,value)=>`<label>${title}<input id="${id}" value="${esc(value)}" autocomplete="off"></label>`;
  const comparisonLink = ()=>`<a href="index.html${suffix()}">Compare designs</a>`;
  function gallery(){
    app.innerHTML=`<header class="galleryBar">${brand}${theme()}</header>
    <main class="gallery"><h1>Platform administration</h1>
    <p>Milestone 4 · Three ways to inspect custom resources and set namespace limits. All changes stay in this tab.</p>
    <a href="impact.html${suffix()}">Open the revised design · Namespace changes</a>
    <div class="previews">${Object.entries(designs).map(([key,[letter,name,desc]])=>`
      <a href="${key}.html${suffix()}"><div class="preview" aria-hidden="true">
      <iframe tabindex="-1" inert title="${name} preview" src="${key}.html${suffix()}"></iframe></div>
      <h2>${letter} · ${name}</h2><p>${desc}</p><strong>Open ${name.toLowerCase()} ${icon("ChevronRight",15)}</strong></a>`).join("")}</div>
    <section class="panel pad trial"><h2>Try the same two tasks in each design</h2>
    <ol><li>Choose <b>Create with profile</b>. Review <b>relay-dev</b> with Development v3. Check whether a load balancer is allowed.</li>
    <li>Create the namespace, review policies and apply. The connection drops. Verify the quota and finish only the missing step.</li>
    <li>Open <b>Resources</b> in <b>sandbox</b>. Find <b>relay-073</b>. Can you tell whether it’s ready while one API group is offline?</li></ol>
    <p>Use <b>Offline events</b> to change conditions or reset the study. Reopening a design also resets it.</p></section></main>`;
    observer?.disconnect();
    observer=new ResizeObserver(entries=>entries.forEach(({target})=>{
      target.firstElementChild.style.transform=`scale(${target.clientWidth/1440})`;
    }));
    document.querySelectorAll(".preview").forEach(box=>observer.observe(box));
  }

  let screen, ns, draft, records, selection, query, page, version, outage, replaced, removed, conditionAccess, scenario, filter, error;
  function reset(){
    screen=impact?"policy":split?"details":guided?"create":"policy";
    ns="sandbox"; records={sandbox:{uid:"ns-214"}, "relay-git":{uid:"ns-215"}, "kube-system":{uid:"ns-216"}};
    draft="relay-dev"; scenario="interrupt"; filter=""; error="";
    outage=true; removed=false; replaced=false; conditionAccess=true;
    clearSelection(); if(!impact&&split){if(innerWidth>930)selection=3;else screen="instances";}
  }
  function clearSelection(){ selection=null; query=""; page=1; version="v1"; }
  const exploring=()=>["definitions","instances","details"].includes(screen);
  const creating=()=>["create","confirm"].includes(screen);
  const target=()=>creating()?draft:ns;
  const current=()=>records[ns];
  const isGit=()=>ns==="relay-git";
  const owner=name=>name==="relay-git"?"Flux":name==="kube-system"?"Protected":"Cluster Desk";
  const taskTitle=()=>!impact&&exploring()?"Resources":"Namespaces";
  const selected=(a,g,t,active)=>`<button data-do="${a}" ${active?'aria-current="page"':""}>${icon(g)}${t}</button>`;
  function navigation(){
    const groups={
      Workspace:[["LayoutDashboard","Dashboard"],["LayoutGrid","Apps"],["Clock3","Recent","tasks"]],
      Compute:[["Monitor","Virtual machines"],["Boxes","Workloads"],["Server","Host nodes"]],
      Storage:[["Database","Volumes and claims"],["ChartNoAxesCombined","Longhorn"]],
      Administration:[["Layers","Namespaces","directory"],["Box","Resources","definitions"],["SlidersHorizontal","Quotas and limits","policy"],["Package","Marketplace"]],
      Extensions:[["GitBranch","Flux Sources","viewer"]]
    };
    return `<div class="cluster">${icon("Boxes",20)}<div><small>Cluster</small>Cedar lab</div></div>
      <nav aria-label="Main navigation">${Object.entries(groups).map(([group,items])=>`<h3>${group}</h3>${items.map(([g,t,a])=>a?
      btn(a,icon(g)+t,taskTitle()===t?"active":""):`<span aria-disabled="true" title="Outside this study">${icon(g)}${t}</span>`).join("")}`).join("")}</nav>
      <div class="session">${icon("LockKeyhole")}<div>Cluster session<small>Offline simulation</small></div>${tool("events","Ellipsis","Simulation options")}</div>`;
  }
  function topbar(){
    return `<header><div class="crumbs">${tool("menu","PanelLeft","Navigation","mobile")}
      ${tool("collapse","PanelLeft",collapsed?"Show navigation":"Hide navigation","desktop")}
      ${tool("studies","Ellipsis","Choose a design","desktop")}
      <div class="trail">${icon("LayoutDashboard",15)} Cedar lab ${icon("ChevronRight",13)}
      ${taskTitle()} ${icon("ChevronRight",13)} <b>${creating()?"Create with profile":screen==="directory"?"All":ns}</b></div></div>
      <div class="tools"><button data-do="find" class="search" aria-label="Search">${icon("Search")}<span>Search</span><kbd>⌘ K</kbd></button>
      ${tool("theme",dark?"Moon":"Monitor",dark?"Light mode":"Dark mode")}
      ${btn("scope","<span>"+(creating()||screen==="directory"?(impact?"Cluster":"All namespaces"):ns)+"</span>"+icon("ChevronDown",14),"scope")}
      ${tool("refresh","RefreshCw","Refresh observations")}
      ${impact?tool("events","Ellipsis","Offline events","mobile"):btn("events","Offline events","mobile")}</div></header>`;
  }
  function heading(g,title,sub,badge="",commands=""){
    return `<div class="line heading"><div class="identity">${icon(g,46)}<div><div class="line"><h1>${title}</h1>${badge}</div><p>${sub}</p></div></div>
    <div class="commands" role="group" aria-label="Workspace actions"><div>${commands||tool("scope","Layers","Switch namespace")+tool("definitions","Box","Resource definitions")}</div>
    <div>${tool("tasks","History","Setup history")}${tool("more","Ellipsis","More actions")}</div></div></div>`;
  }
  function tabs(){
    return `<nav aria-label="Workspace sections" class="sections">${selected("policy","SlidersHorizontal","Profile",!exploring()&&screen!=="receipt")}
    ${selected("definitions","Box","Resources",exploring())}${selected("receipt","ListChecks","Setup record",screen==="receipt")}</nav>`;
  }
  function context(){
    const [a,t]=screen==="resume"?["receipt","Setup record"]:screen==="details"?["instances","Instances"]:screen==="instances"?["definitions","Definitions"]:
      screen==="confirm"?["create","Edit namespace"]:screen==="review"?["policy","Compare profile"]:["directory","Namespaces"];
    return `<div class="context">${action(a,"ArrowLeft",t,"link")}${guided&&exploring()&&current().stage?action("receipt","ListChecks","Setup record","link"):creating()?action("definitions","Box","Resources","link"):action("create","Layers","Create with profile","link")}</div>`;
  }
  function picker(){
    return Object.keys(records).map(name=>btn("choose:"+name,`<b>${name}</b><small>${owner(name)} · ${records[name].stage?stageName(records[name].stage):"Active"}</small>`,"resource "+(ns===name&&!creating()?"selected":""))).join("");
  }
  function directory(){
    return heading("Layers","Namespaces","Cedar lab · "+Object.keys(records).length+" namespaces")+panel(`<div class="line"><h2>Compare profile</h2>${primary("create","Create with profile")}</div>
      <p>Select a namespace to check its policies and ownership.</p><div class="rows">${picker()}</div>`);
  }
  function namespaceList(){
    return `<aside class="panel pad roster"><h2>Namespaces</h2><input type="search" id="filter" value="${esc(filter)}" placeholder="Filter namespaces" aria-label="Filter namespaces">${picker()}<p hidden id="none">No matching namespaces</p></aside>`;
  }
  // A receipt belongs to one synthetic namespace. An uncertain write must be checked before retry.
  const stageName=s=>({created:"Namespace created",unknown:"Quota unverified",missing:"Defaults missing",done:"Verified",blocked:"Review expired",denied:"Approval required"})[s]||"No setup";
  const values=["2 CPU","4 GiB","20 GiB","0","100m","128 MiB"];
  const metrics=["CPU requests","Memory requests","Storage requests","Load balancers","Default CPU request","Default memory request"];
  const initial=["1 CPU","2 GiB","10 GiB","1","50m","64 MiB"];
  const used=["650m","1.2 GiB","6 GiB","0"];
  function proposed(){return values.map((v,i)=>i===3&&!creating()&&current().keepBalancer?"1":i===2?(creating()?esc(storage):current().storage||"20")+" GiB":v)}
  let storage="20";
  function actual(){
    const r=current();
    return proposed().map((v,i)=>r.stage==="done"||(i<4&&r.quota)?v:r.fresh?"None":initial[i]);
  }
  function matrix(simple=false){
    const prev=actual(), next=proposed(), r=current();
    const done=!simple&&r.stage==="done";
    return `<div role="table" aria-label="Policy comparison" class="matrix ${simple?"simple":""}"><div role="row" class="row head"><span role="columnheader">Policy</span>${simple?"":'<span role="columnheader">Configured</span>'}<span role="columnheader">${done?"Enforced":"Proposed"}</span></div>
    ${metrics.slice(0,(simple?only:r.only)?4:6).map((key,i)=>`${i===4?'<div class="subrow" role="row"><b role="rowheader">Container defaults</b></div>':""}<div role="row" class="row"><span role="rowheader">${key}${!simple&&i<4?`<small class="usage">Used · ${r.fresh?"0":used[i]}</small>`:""}</span>
    ${simple?"":`<span role="cell">${r.stage==="unknown"&&i<4?"Unknown":prev[i]}</span>`}<strong role="cell" class="${done?"ok":""}">${next[i]}</strong></div>`).join("")}</div>`;
  }
  function meters(){
    const fresh=current().fresh, live=actual();
    const pct=fresh?[0,0,0,0]:current().quota?[33,30,600/Number(current().storage||20),0]:[65,60,60,0];
    return panel(`<div class="line">${label("Activity","Current use")}${link("refresh","Refresh")}</div>
      <p>${ns} · ${current().stage==="unknown"?"Quota unverified":live[0]==="None"?"No quota configured":"Enforced quota"}</p>${metrics.slice(0,4).map((name,i)=>`<div class="reading"><div class="line"><span>${name}</span><b>${fresh?"0":used[i]}${current().stage==="unknown"||live[i]==="None"?"":` <span>of</span> ${live[i]}`}</b></div>
      ${current().stage==="unknown"||live[i]==="None"||live[i]==="0"?"":`<meter aria-label="${name}" value="${pct[i]}" max="100"></meter>`}</div>`).join("")}
      <dl>${pair("Managed by",owner(ns))}${pair("Registry","No assignment")}${pair("Storage class","local-path")}</dl>`);
  }
  function track(step){
    const names=["Create","Review policies","Apply quota","Set defaults"];
    if(creating()?only:current().only)names.pop();
    return `<ol class="steps">${names.map((t,i)=>`<li ${i===step?'aria-current="step"':""} class="${i<step?"ok":""}"><span>${i<step?icon("CircleCheck",20):i+1}</span>${t}</li>`).join("")}</ol>`;
  }
  function create(){
    const confirm=screen==="confirm";
    const form=panel(`${confirm&&impact?"<h1>Review namespace creation</h1>":label("Layers",confirm?"Review namespace creation":"Create with profile")}
      ${confirm?`<dl>${pair("Cluster","Cedar lab")}${pair("Namespace",esc(draft))}${pair("Profile",profileName())}${impact?pair("Storage request limit",storage+" GiB"):""}</dl>
      ${notice("Create the namespace only","Permissions and admission checks run after creation. You’ll review policies separately.","","")}`:
      `<div class="inputs">${field("name","Namespace name",draft)}
      <label>Profile<select id="profile"><option>Development v3</option><option ${only?'selected':''}>Development · quota only</option></select></label>
      ${field("storage","Storage requests (GiB)",storage)}</div><p id="validation" role="alert" class="error">${error}</p>
      <p>No access is granted. The proposed quota blocks new LoadBalancer Services.</p>`}
      ${actions(confirm&&impact?"":btn("directory","Cancel"),confirm?btn("create","Back"):"",confirm?primary("commit",impact?"Create namespace only":"Create namespace"):primary("confirm","Review namespace"))}`,"form");
    if(impact&&confirm)return `<div class="commitOnly">${form}</div>`;
    return heading("Layers",guided?"Namespace setup":"New namespace","Cedar lab · "+(confirm?"Confirm creation":"Choose a profile"))+
      (guided?track(0):"")+`<div class="columns build">${form}
      ${panel(`<div class="line">${label("SlidersHorizontal",profileName())}${status("Preview","info")}</div>
      ${matrix(true)}<p>The profile applies to future admissions. Existing workloads and access stay unchanged.</p>`,"previewPolicy")}</div>`;
  }
  function receipt(){
    const r=current(), stage=r.stage, complete=stage==="done", stop=stage==="blocked";
    const [title,copy,button]=({
      created:["Namespace created",r.only?"The quota still needs review. Defaults are excluded.":"The namespace exists. The quota and defaults still need review.",primary("policy","Compare profile")],
      unknown:["Quota response lost","The connection closed before confirmation. Check the saved quota before continuing.",primary("check","Check saved quota")],
      missing:["Quota verified · Defaults failed","The defaults request timed out. Resume with the LimitRange only.",primary("resume","Review remaining step")],
      done:["Setup verified",r.only?"One ResourceQuota verified. Container defaults were excluded.":"One ResourceQuota and one LimitRange verified. Existing workloads are unchanged.",btn("policy","View enforced values")],
      denied:["Policy access required","The namespace exists. Ask an administrator for quota and limit range permissions.",btn("recheck","Check permissions")],
      blocked:["Identity changed","The saved namespace identity no longer matches. Check the replacement before reviewing policies again.",btn("fresh","Compare replacement")],
    })[stage]||["No setup recorded","Compare this namespace with an approved profile.",btn("policy","Compare profile")];
    return notice(title,copy,button,complete?"success":!stage||stage==="created"?"":"warn")+
      panel(`${label("ListChecks","Setup record")}<dl>${pair("Namespace",ns)}${pair("Profile",stage?profileName():"None")}
      ${pair("Identity",stop?"Changed":r.fresh?r.uid:"Existing · "+(r.uid||"ns-214"))}
      ${pair("ResourceQuota",r.quota?"Verified":stage==="unknown"?"Unknown":"No write recorded")}
      ${pair("LimitRange",r.only?"Excluded":complete?"Verified":stage==="missing"?"Failed":"No write recorded")}</dl>
      ${stage&&!complete&&!stop?actions(btn("directory","Leave setup")):""}`)+
      (complete?panel(`<h2>Enforced values</h2>${matrix()}${actions(primary("definitions","Inspect resources"))}`):"");
  }
  function compare(){
    const r=current(), review=screen==="review", remaining=screen==="resume";
    if(ns==="kube-system")return notice("Protected namespace","Profiles cannot change this namespace.",btn("directory","Choose another"));
    if(screen==="receipt"||(!remaining&&["unknown","missing","blocked","denied"].includes(r.stage)))return receipt();
    if(remaining)return panel(`${label("ListChecks","Review remaining step")}<p>${ns} · Development v3</p>
      <dl>${pair("ResourceQuota","Verified · skip")}${pair("LimitRange","Set container defaults")}${pair("CPU request","100m")}${pair("Memory request","128 MiB")}</dl>
      <p>Namespace identity and profile revision still match. Defaults affect new containers only.</p>${actions(btn("receipt","Cancel"),primary("finish","Apply defaults"))}`);
    const done=r.stage==="done";
    return (isGit()?notice("Managed by Flux","Export a manifest for Git review. Cluster Desk cannot apply changes here."):
      review?notice("Policy checks passed","Namespace identity, permissions and server dry run verified for "+ns+".","","success"):"")+
      panel(`<div class="line">${label("SlidersHorizontal",review?"Review policies":done?"Enforced policy":"Compare profile")}
        ${review||done?status(profileName(),"info"):`<span class="edit">${profileName()} ${link("override","Edit storage")}</span>`}</div>
      ${matrix()}<p>${done?"New LoadBalancer Services are blocked.":"A limit of 0 blocks new LoadBalancer Services. Existing Services stay in place."}</p>
      ${actions(done?btn("receipt","Setup record"):btn(review?"policy":"directory",review?"Back":"Cancel"),
        done?primary("definitions","Inspect resources"):isGit()?primary("export","Review export"):review?primary("apply","Apply policies"):primary("review","Review policies"))}`);
  }
  function policy(){
    const r=current();
    const title=guided?"Namespace setup":ns;
    const sub=guided?ns+" · Cedar lab · "+owner(ns):"Namespace · Cedar lab · "+owner(ns);
    const step=({unknown:2,missing:3,done:4})[r.stage]??1;
    const body=`<div class="stack">${r.uid?.startsWith("replacement")&&!r.stage?notice("Replacement namespace","New identity "+r.uid+". Previous reviews are invalid."):""}${compare()}</div>`;
    return heading("Layers",title,sub,status(r.stage?stageName(r.stage):"Active",!r.stage||r.stage==="done"?"ok":"pending"),
      tool("override","SlidersHorizontal","Profile settings")+tool("receipt","ListChecks","Show setup record"))+
      (guided?track(step):tabs())+
      (split?`<div class="split">${namespaceList()}<div class="stack">${body}${meters()}</div></div>`:
      `<div class="columns">${body}<div class="stack">${meters()}${guided&&r.stage!=="done"?btn("definitions","Explore custom resources"):""}</div></div>`);
  }
  const widget=n=>"relay-"+String(n).padStart(3,"0");
  const results=()=>Array.from({length:ns==="sandbox"?500:0},(_,i)=>i+1).filter(n=>widget(n).includes(query.trim().toLowerCase()));
  const age=n=>replaced&&n===replacedId?"1 min":(n%14+1)+" days";
  const condition=n=>!conditionAccess||n%5===0?status("Metadata only","info"):n%7===3?status("Not ready","pending"):status("Ready","ok");
  function info(){
    return panel(`${label("Box","Widget definition")}<dl>${pair("API group","garden.example.test")}${pair("Scope","Namespaced")}${pair("Source","Confirmed CRD")}
      ${pair("Preferred version","v1")}${pair("Served versions",removed?"v1":"v1, v1beta1")}</dl><p>Shows identity, age and approved conditions.</p>`);
  }
  function detail(){
    const n=selection;
    if(!n)return info();
    const known=conditionAccess&&n%5!==0;
    if(impact){
      const elapsed=replaced&&n===replacedId?"1 min":"18 min";
      return panel(`<div class="line"><h2>${widget(n)}</h2>${condition(n)}</div>
        <p>${known?"Last transition · "+elapsed+" ago":"Readiness is unknown. Only metadata is available."}</p>
        <dl>${pair("API group","garden.example.test")}${pair("Version",version)}${pair("Age",age(n))}
        ${pair("UID",`<code>w-${n}-${replaced&&n===replacedId?"e19b":"ab81"}</code>`)}</dl>
        ${actions(btn("instances",'<span class="wideClose">Close details</span><span class="phoneBack">Back to instances</span>'))}`,"detail");
    }
    return panel(`<div class="line"><h2>${widget(n)}</h2>${condition(n)}</div><p>Widget · ${ns} · ${version}</p>
      <dl>${pair("API group","garden.example.test")}${pair("Age",age(n))}${pair("UID",`<code>w-${n}-${replaced&&n===replacedId?"e19b":"ab81"}</code>`)}</dl>
      <h3>${icon("Activity")} Conditions</h3>${known?`<dl>${pair("Ready",n%7===3?"False":"True")}${pair("Last transition",replaced&&n===replacedId?"1 min ago":"18 min ago")}</dl>`:
      "<p>Readiness is unknown. Only metadata is available.</p>"}
      ${actions(btn("instances",split?"Close details":"Back to instances"))}`,"detail");
  }
  function rows(){
    const all=results(), offset=(page-1)*7;
    return `<div class="row head"><span>Name</span><span>Age</span><span>Condition</span></div>
    ${all.slice(offset,offset+7).map(n=>btn("inspect:"+n,`<strong>${widget(n)}</strong><span>${age(n)}</span>${condition(n)}`,"row "+(selection===n?"selected":""))).join("")||
    `<p class="empty">${query?"No matching Widgets. "+link("clear","Clear search"):"No Widgets in "+ns+". "+link("choose:sandbox","Switch to sandbox")}</p>`}
    <div class="line pager"><span>${all.length?`${offset+1}–${Math.min(offset+7,all.length)} of ${all.length}`:"0 results"}</span>
    <div>${page>1?btn("prev","Previous"):""} ${offset+7<all.length?btn("next","Next"):""}</div></div>`;
  }
  function instances(){
    return panel(`<div class="line"><h2>Instances</h2><label class="version">Version<select id="version"><option value="v1">v1 · Preferred</option>
      ${removed?"":`<option ${version==="v1beta1"?"selected":""}>v1beta1</option>`}</select></label></div>
      <label class="lookup">${icon("Search")}<input type="search" id="query" aria-label="Search instances" placeholder="Search by name" value="${esc(query)}"></label>
      <div id="results">${rows()}</div>`,"instances");
  }
  function resources(){
    const defs=screen==="definitions", single=screen==="details"&&!split;
    const title=defs?"Resources":single?widget(selection):"Widgets";
    const sub=defs?ns+" · Namespaced APIs":"garden.example.test · "+ns+" · "+version;
    const header=heading("Box",title,sub,status("Read only","info"),tool("scope","Layers","Switch namespace")+tool("refresh","RefreshCw","Refresh discovery"))+
      `<div class="scopeMobile">${action("scope","Layers","Switch namespace","link")}</div>`;
    const coverage=outage?notice("Partial discovery","Metrics API offline. All Widgets are visible.",btn("retry","Retry discovery")):"";
    const alert=error?notice("Selection cleared",error,btn("dismiss","Dismiss")):"";
    if(defs&&guided)return header+coverage+`<div class="columns">${panel(`
      ${label("Search","Inspect a resource")}<div class="inputs"><label>Namespace<select id="guidedScope">${Object.keys(records).map(name=>`<option ${name===ns?"selected":""}>${name}</option>`).join("")}</select></label>
      <label>Definition<select id="kind"><option>Widget</option><option>Flux Sources · Signed viewer</option></select></label></div>
      <p>${ns==="sandbox"?"500 Widgets in sandbox.":"No Widgets in "+ns+"."} Only approved fields are available.</p>
      ${actions(btn("policy","Cancel"),primary("openKind","Inspect selection"))}`)}${info()}</div>`;
    if(defs)return header+coverage+`<div class="columns">${panel(`${label("Layers","Definitions")}
      <div class="line scopeLine"><p>Approved resources in ${ns}</p></div>
      <div class="rows">${btn("instances",`<div class="line"><b>Widget</b>${icon("ChevronRight")}</div><small>garden.example.test · ${removed?"v1":"v1, v1beta1"}</small>`,"resource")}</div>
      <h3>Signed viewers</h3>${action("viewer","GitBranch","Flux Sources","link")}`)}${info()}</div>`;
    const left=single?detail():instances(), right=split&&selection?detail():info();
    return header+(!guided&&!split?tabs():"")+alert+coverage+
      `<div class="columns browse ${split&&selection?"chosen":""}">${left}${right}</div>`;
  }
  function modal(title,html){
    dialog.innerHTML=`<div class="line"><h2 id="dialogTitle">${title}</h2>${btn("close","Close")}</div>${html}`;
    if(!dialog.open)dialog.showModal();
  }
  const choices=items=>`<div class="shortcuts">${items.map(([a,t])=>btn(a,t)).join("")}</div>`;
  function events(){
    const items=[["mode:interrupt","Lose quota response, then fail defaults"],["mode:normal","Complete without interruption"],["mode:deny","Deny policy access after creation"]];
    if(exploring())items.push(["conditions",conditionAccess?"Allow metadata only":"Restore condition access"],["outage",outage?"Restore Metrics API":"Fail Metrics API"]);
    if(!removed&&exploring())items.push(["remove","Remove v1beta1"]);
    if(selection&&exploring()&&!replaced)items.push(["replace","Replace selected Widget"]);
    if(!creating()&&!exploring()&&current().stage&&!["done","blocked"].includes(current().stage))items.push(["block","Replace namespace before resume"]);
    modal("Offline events",`<p>Simulated changes only. Next setup · ${({interrupt:"interrupted",normal:"uninterrupted",deny:"access denied"})[scenario]}.</p>${choices(items)}${actions(btn("reset","Reset study"),comparisonLink())}`);
  }
  function exportPreview(){
    const manifest=`apiVersion: v1
kind: ResourceQuota
metadata:
  name: development
  namespace: relay-git
spec:
  hard:
    requests.cpu: "2"
    requests.memory: 4Gi
    requests.storage: ${current().storage||20}Gi
    services.loadbalancers: "${current().keepBalancer?1:0}"
---
apiVersion: v1
kind: LimitRange
metadata:
  name: development
  namespace: relay-git
spec:
  limits:
    - type: Container
      defaultRequest:
        cpu: 100m
        memory: 128Mi`;
    modal("Review export for relay-git",`<p>Flux owns this namespace. Download for Git review. Nothing has been applied.</p><pre>${manifest}</pre><a download="relay-git.yaml" href="data:text/plain;charset=utf-8,${encodeURIComponent(manifest)}">Download manifest</a>`);
  }
  function render(focus="",message=""){
    document.documentElement.classList.toggle("vm-dark",dark);
    if(view==="index"){document.title="Platform administration · Cluster Desk";gallery();if(focus)app.querySelector("button").focus();return}
    const [letter,name]=impact?["D","Namespace changes"]:designs[view];
    document.title=target()+" · "+name+" · Cluster Desk";
    app.classList.toggle("collapsed",collapsed);
    app.innerHTML=`<aside class="rail">${brand}${navigation()}</aside><div class="page">${topbar()}
      <main tabindex="-1">${impact ? globalThis.impactWorkspace({
          ns, r:current(), owner:owner(ns), screen, profile:profileName(), before:actual(), after:proposed(),
          used, activeResource:exploring(), selection, error, outage, icon, btn, link, primary,
          action, tool, selected, status, heading, notice, instances, detail, info, compare, create, directory, pair
        }) : (screen==="directory"?"":context())+(creating()?create():screen==="directory"?directory():exploring()?resources():policy())}</main>
      <footer>${action("tasks","ListChecks","Recent tasks · "+Object.values(records).filter(r=>r.stage).length,"recent")}
      <span>${letter} · ${name}</span>${btn("events","Offline events"+icon("ChevronUp"),"eventMenu")}
      ${tool("reset","RotateCcw","Reset study")}${comparisonLink()}</footer></div>`;
    applyFilter();
    for(const item of app.querySelectorAll("#results button.row"))item.setAttribute("aria-pressed",item.classList.contains("selected"));
    if(selection&&screen==="details")document.title=widget(selection)+" · "+document.title;
    const el=Array.from(app.querySelectorAll("[data-do]")).find(e=>e.dataset.do===focus&&e.offsetWidth);
    if(el){el.focus();if(el.getBoundingClientRect().bottom>innerHeight-60)el.scrollIntoView({block:"center"})} else if(focus){app.querySelector("main").focus();window.scrollTo(0,0)}
    const live=document.querySelector("#announcement");
    live.className=message?"toast":"sr"; live.textContent=message||document.title;
    clearTimeout(render.timer); render.timer=setTimeout(()=>live.className="sr",2500);
  }
  function applyFilter(){
    const roster=app.querySelector(".roster");
    if(!roster)return;
    for(const item of roster.querySelectorAll(".resource"))item.hidden=!item.dataset.do.includes(filter.toLowerCase());
    roster.querySelector("#none").hidden=!!roster.querySelector(".resource:not([hidden])");
  }
  let only=false, replacedId=0, expired=[];
  const profileName=()=>(creating()?only:current().only)?"Development · quota only":"Development v3";
  function validateStorage(v){return /^([1-9][0-9]{0,2})$/.test(v)&&(+v>=6||creating()||current().fresh)}
  function act(a){
    const [cmd,arg]=a.split(":");
    const r=current();
    if(cmd==="save"){
      const v=dialog.querySelector("#amount").value;
      if(!validateStorage(v)){dialog.querySelector(".error").textContent=r.fresh?"Enter 1 to 999 GiB.":"Enter 6 to 999 GiB to cover current use.";return}
      r.storage=v;
    }
    if(dialog.open)dialog.close();
    let focus="main", msg="";
    error="";
    switch(cmd){
      case "close":return;
      case "theme":dark=!dark;focus="theme";break;
      case "collapse":collapsed=!collapsed;focus="collapse";break;
      case "menu":return modal("Navigation",`<div class="rail">${navigation()}</div>`);
      case "scope":return modal("Choose namespace",picker());
      case "studies":return modal("Compare designs",`<div class="choices">${Object.entries(designs).map(([key,[l,n]])=>`<a href="${key}.html${suffix()}">${l} · ${n}</a>`).join("")}${comparisonLink()}</div>`);
      case "more":case "find":return modal(cmd==="find"?"Search Cedar lab":"Workspace actions",
        (cmd==="find"?'<input type="search" placeholder="Find an action or namespace" id="lookup" aria-label="Find an action or namespace">':"")+
        choices([["scope","Switch namespace"],["create","Create with profile"],["definitions","Resource definitions"],["tasks","Setup history"]])+
        (cmd==="find"?'<h3>Destinations</h3>'+choices([["directory","Namespaces"],["widgets","Widgets in sandbox"],["viewer","Flux Sources"]])+'<h3>Namespaces</h3>'+picker():""));
      case "events":return events();
      case "viewer":return modal("Flux Sources",`<p>Signed viewer · ${ns} · Read only</p>${ns==="sandbox"?`<dl>${pair("GitRepository","cedar-config")}${pair("Revision","main · 8fa31be")}${pair("Ready","True")}</dl>`:"<p>No sources in this namespace.</p>"}`);
      case "tasks":{
        const tasks=Object.entries(records).filter(([,v])=>v.stage);
        return modal("Recent tasks",(tasks.length?choices(tasks.map(([name,v])=>["task:"+name,name+" · "+stageName(v.stage)])):"<p>No active setup.</p>")+expired.map(text=>`<p>${text}</p>`).join(""));
      }
      case "reset":reset();storage="20";only=false;replacedId=0;expired=[];msg="Study reset";break;
      case "refresh":focus="refresh";msg=outage&&exploring()?"Widgets refreshed. Discovery still partial.":"Observations refreshed";break;
      case "mode":scenario=arg;msg="Setup scenario changed";break;
      case "task":ns=arg;clearSelection();screen="receipt";break;
      case "choose":ns=arg;clearSelection();screen=exploring()?"instances":"policy";break;
      case "widgets":ns="sandbox";clearSelection();screen="instances";break;
      case "facts":return modal(ns,`<dl>${pair("Cluster","Cedar lab")}${pair("Namespace",ns)}${pair("UID",r.uid)}${pair("Managed by",owner(ns))}${pair("Storage class","local-path")}${pair("Registry","No assignment")}</dl>`);
      case "explore":screen=selection?"details":"instances";break;
      case "balancer":return modal("Load balancers in "+ns,`<p>The profile blocks new LoadBalancer Services. Existing Services keep running.</p>
        <label>Proposed limit<select id="lb"><option value="0">0 · Block new services</option><option value="1" ${r.keepBalancer?"selected":""}>1 · Allow one service</option></select></label>
        ${actions(btn("close","Cancel"),primary("setBalancer","Update comparison"))}`);
      case "setBalancer":r.keepBalancer=dialog.querySelector("#lb").value==="1";focus="balancer";break;
      case "cancelPlan":delete r.keepBalancer;r.storage=r.originalStorage;screen="directory";break;
      case "definitions":screen=impact&&selection?"details":"definitions";break;
      case "directory":case "policy":case "receipt":case "create":case "review":case "resume":screen=cmd;break;
      case "confirm":
        if(!/^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$/.test(draft))error="Use 1–63 lowercase letters, digits or internal hyphens.";
        else if(Object.hasOwn(records,draft))error="This namespace already exists. Choose another name.";
        else if(!validateStorage(storage))error="Enter a whole storage quantity from 1 to 999 GiB.";
        if(error){render();app.querySelector(error.startsWith("Enter")?"#storage":"#name").focus();return}
        screen="confirm";break;
      case "commit":
        ns=draft;clearSelection();records[ns]={fresh:true,originalStorage:storage,uid:"ns-"+(215+Object.keys(records).length),storage,only,stage:scenario==="deny"?"denied":"created"};
        draft="";storage="20";only=false;screen=scenario==="deny"?"receipt":"policy";break;
      case "recheck":if(scenario!=="deny"){r.stage="created";screen="policy"}else msg="Policy access still denied";break;
      case "override":
        if(r.stage&&r.stage!=="created"||ns==="kube-system")return modal("Profile settings","<p>Overrides are locked for this namespace or setup record.</p>");
        return modal(profileName()+" · "+ns,field("amount","Storage requests (GiB)",r.storage||"20")+'<p class="error" role="alert"></p>'+actions(btn("close","Cancel"),primary("save","Update comparison")));
      case "save":screen="policy";if(impact)focus="override";break;
      case "apply":
        r.uid??="ns-214";
        if(scenario==="interrupt")r.stage="unknown";
        else {r.stage="done";r.quota=true}
        screen="receipt";break;
      case "check":r.quota=true;r.stage=r.only?"done":"missing";break;
      case "finish":r.stage="done";screen="receipt";break;
      case "fresh":
        records[ns]={fresh:true,uid:"replacement-"+expired.length};screen="policy";break;
      case "block":
        expired.push(ns+" · "+(r.uid||"ns-214")+" · "+profileName()+" · Review expired");
        records[ns]={stage:"blocked",fresh:true,uid:"replacement-"+expired.length};screen="receipt";break;
      case "export":return exportPreview();
      case "openKind":
        if(app.querySelector("#kind").selectedIndex===1)return act("viewer");
        screen="instances";break;
      case "instances":focus=selection?"inspect:"+selection:"main";selection=null;screen="instances";break;
      case "inspect":selection=Number(arg);screen="details";focus=split&&app.querySelector("main").clientWidth>910?a:"main";break;
      case "next":case "prev":page+=cmd==="next"?1:-1;selection=null;screen="instances";focus="inspect:"+results()[(page-1)*7];break;
      case "clear":query="";page=1;break;
      case "conditions":conditionAccess=!conditionAccess;break;
      case "outage":outage=!outage;break;
      case "retry":outage=false;msg="Discovery complete";break;
      case "remove":removed=true;if(version==="v1beta1"){version="v1";selection=null;screen="instances";error="v1beta1 was removed. Select an instance again using v1."}break;
      case "replace":replaced=true;replacedId=selection;focus="inspect:"+selection;selection=null;screen="instances";error="The UID changed. Reopen the row to inspect the replacement.";break;
      case "dismiss":break;
    }
    render(focus,msg);
  }
  document.addEventListener("click",e=>{
    const b=e.target.closest("button[data-do]");
    if(b)act(b.dataset.do);
  });
  document.addEventListener("keydown",e=>{
    if(e.target.closest(".sections")&&["ArrowLeft","ArrowRight","Home","End"].includes(e.key)){
      const tabs=[...app.querySelectorAll(".sections button")], i=tabs.indexOf(e.target);
      e.preventDefault(); tabs[({ArrowLeft:(i+tabs.length-1)%tabs.length,ArrowRight:(i+1)%tabs.length,Home:0,End:tabs.length-1})[e.key]].focus();
    }
    if((e.metaKey||e.ctrlKey)&&e.key.toLowerCase()==="k"&&view!=="index"){e.preventDefault();act("find")}
  });
  document.addEventListener("input",({target:t})=>{
    if(t.id==="query"){
      query=t.value;page=1;selection=null;screen="instances";
      render();const input=app.querySelector("#query");input.focus();input.setSelectionRange(t.selectionStart,t.selectionStart);
    }
    if(t.id==="lookup")for(const item of dialog.querySelectorAll(".shortcuts button,.resource"))item.hidden=!item.textContent.toLowerCase().includes(t.value.toLowerCase());
    if(t.id==="filter"){filter=t.value;applyFilter()}
    if(t.id==="name")draft=t.value;
    if(t.id==="storage"){storage=t.value;app.querySelector(".previewPolicy .row:nth-child(4) strong").textContent=storage+" GiB"}
  });
  document.addEventListener("change",({target:t})=>{
    if(t.id==="profile"){only=t.selectedIndex===1;render();app.querySelector("#profile").focus()}
    if(t.id==="guidedScope"){ns=t.value;clearSelection();render();app.querySelector("#guidedScope").focus()}
    if(t.id==="version"){version=t.value;selection=null;screen="instances";render();app.querySelector("#version").focus()}
  });
  reset();render();
})();
