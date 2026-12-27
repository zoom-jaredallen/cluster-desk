// Design D uses the same in-memory fixtures and actions as the original studies.
globalThis.impactWorkspace = function ({
  ns, r, owner, screen, profile, before, after, used, activeResource, selection,
  error, outage, icon, btn, link, primary, action, tool, selected, status,
  heading, notice, instances, detail, info, compare, create, directory, pair
}) {
  const done = r.stage === "done";
  const review = screen === "review";
  const blocked = !r.keepBalancer;
  const external = owner === "Flux";
  const remaining = screen === "resume";
  const interrupted = ["unknown","missing","denied","blocked"].includes(r.stage);
  const history = !activeResource && (screen==="receipt" || remaining);
  const creating = ["create","confirm"].includes(screen);
  const controls = tool("facts","PanelRight","Namespace details");
  const nav = `<nav aria-label="Namespace sections" class="sections">
    ${selected("policy","SlidersHorizontal","Limits",!activeResource&&!history)}
    ${selected("explore","Box","Resources",activeResource)}
    ${selected("receipt","ListChecks","Activity",history)}</nav>`;

  function limits() {
    const editable = !done && !review;
    const proposed = r.only ? 4 : 6;
    const changed = after.slice(0,proposed).filter((v,i)=>v!==before[i]).length;
    const delta = [2,4,Number(r.storage||20),Number(!blocked)].map((v,i)=>
      Number((v-(r.fresh?0:[0.65,1.2,6,0][i])).toFixed(2)));
    const names = ["CPU requests","Memory requests","Storage requests","Load balancers"];
    const glyphs = ["Cpu","Server","HardDrive","Network"];
    const unit = [" CPU"," GiB"," GiB",""];
    function row(name,i) {
      const usage = r.fresh ? "0" : used[i];
      const currentPercent = r.fresh ? 0 : done ? [32.5,30,600/Number(r.storage||20),0][i] : [65,60,60,0][i];
      const warning = i===3 && blocked;
      const value = i===3 ? (warning ? "Blocked" : "1 available") : delta[i]+unit[i]+" left";
      const edit = i===2 ? "override" : "balancer";
      const label = i===2 ? "Edit storage limit" : "Edit load balancer limit";
      return `<tr class="${warning?"restriction":""}">
        <th scope="row">${icon(glyphs[i],17)}${name}</th>
        <td class="used"><span>${usage}</span>${i!==3&&!r.fresh?`<meter aria-label="${name} as a percentage of current limit" min="0" max="100" value="${currentPercent}"></meter>`:""}</td>
        <td class="previous">${before[i]}</td>
        ${done?"":`<td class="proposal">${editable&&i>=2?`<button class="value" data-do="${edit}" aria-label="${label}, ${after[i]}">${after[i]} ${icon("ChevronDown",14)}</button>`:after[i]}</td>`}
        <td class="effect">${warning?icon("TriangleAlert",16):""}${value}</td></tr>`;
    }
    const title = done ? "Enforced limits" : review ? "Proposed limits" : "Namespace limits";
    const impact = blocked ? "New LoadBalancer Services "+(done?"are":"will be")+" blocked." : "One LoadBalancer Service is allowed.";
    const message = done ? "Existing workloads are unchanged." : review ? "Server checks passed. Existing workloads will keep running." : "Existing workloads will keep running.";
    const details = r.only ? `<p class="excluded">Quota only · Container defaults stay unchanged.</p>` :
      `<details class="defaults" ${review?"open":""}>
        <summary>${icon("ChevronRight",16)}<b>Container defaults</b><span>${after[4]} CPU · ${after[5]} memory</span></summary>
        <div><p>New containers that omit requests inherit these values.</p>
        <dl>${pair("CPU request",done?after[4]:before[4]+" → "+after[4])}${pair("Memory request",done?after[5]:before[5]+" → "+after[5])}</dl></div></details>`;
    return `<section class="panel sheet ${review?"checking":""} ${done?"verified":""}">
      <div class="line sheetTitle"><h2>${title}</h2>
        <span>${r.stage==="created"&&!review?"Namespace created · ":""}${profile}${r.keepBalancer||r.storage&&r.storage!=="20"?" · Custom":""}</span></div>
      <table aria-label="${title}"><thead><tr>
      <th scope="col">Resource</th><th scope="col">In use</th><th scope="col">Current</th>
      ${done?"":'<th scope="col">Proposed</th>'}<th scope="col">${done?"Quota left":"Quota left after change"}</th>
      </tr></thead><tbody>${names.map(row).join("")}</tbody></table>
      ${details}
      <div class="decisionBar"><div><strong>${impact}</strong><p>${message}</p></div>
        <div class="actions">${done?btn("receipt","View record"):external?primary("export","Review export"):
          review?btn("policy","Cancel")+primary("apply","Apply to "+ns):
          btn("cancelPlan","Cancel")+primary("review","Review "+changed+" changes")}</div></div>
      </section>`;
  }

  function explore(){
    const noticeLine = outage ? `<div class="coverage">${icon("TriangleAlert")}<span>Metrics API unavailable. Widget results are complete.</span>${link("retry","Retry")}</div>`:"";
    return `${error?notice("Selection cleared",error,btn("dismiss","Dismiss")):""}
      <div class="line resourceBar"><div><h2>Widgets</h2>${status("Read only","info")}</div>
      ${action("viewer","GitBranch","Flux Sources","link")}</div>
      <div class="columns browse ${selection?"chosen":""}">${instances()}<div class="stack">${selection?detail():info()}${noticeLine}</div></div>`;
  }

  function pendingLimits(){
    const uncertain = r.stage==="unknown";
    const title = uncertain?"Quota unconfirmed":r.quota?"Quota verified":"Policy access required";
    const note = uncertain?"Check the saved quota before making another change.":r.quota?"Container defaults are still pending.":"An administrator must allow policy changes.";
    return notice(title,note,primary("receipt","Continue setup"))+
      `<section class="panel pad"><h2>${uncertain?"Last confirmed limits":"Current limits"}</h2>
        <dl>${["CPU requests","Memory requests","Storage requests","Load balancers"].map((name,i)=>pair(name,before[i])).join("")}</dl></section>`;
  }
  function progress() {
    const state = r.stage;
    const description = {
      unknown:["Did the quota save?","The connection dropped. Check the quota before trying again.","check","Check saved quota"],
      missing:["Quota saved. Defaults still pending.","The defaults request timed out. Only container defaults need another attempt.","resume","Review defaults"],
      done:["Setup verified",r.only?"One ResourceQuota verified. Container defaults were excluded.":"One ResourceQuota and one LimitRange verified. Existing workloads are unchanged.","policy","View limits"],
      created:["Namespace created","Review the proposed limits before applying them.","policy","Review limits"],
    }[state];
    if(!description || remaining) return compare();
    const [title,copy,a,text]=description;
    return `<section class="panel progressSheet"><div class="progressTitle">
      ${icon(done?"CircleCheck":state==="created"?"Layers":"TriangleAlert",26)}
      <div><h2>${title}</h2><p>${copy}</p></div>${primary(a,text)}</div>
      <dl>${pair("Namespace",ns+" · "+r.uid)}${pair("Profile",profile)}
        ${pair("Resource quota",r.quota?"Verified":state==="unknown"?"Unconfirmed":"Pending review")}
        ${pair("Container defaults",r.only?"Excluded":done?"Verified":state==="missing"?"Timed out":"Waiting for quota")}</dl>
      <div class="line">${link("directory",done?"Namespaces":"Leave setup")}${done?link("explore","Inspect resources"):""}</div></section>`;
  }
  if(screen==="directory")return directory();
  if(review)return `<div class="context">${action("policy","ArrowLeft","Edit limits","link")}</div>
    <div class="reviewHeading"><h1>Review changes to ${ns}</h1><p>Cedar lab · Managed by ${owner}</p></div>${limits()}`;
  if(creating)return `<div class="context">${action("directory","ArrowLeft","Namespaces","link")}</div>`+create();
  const message = r.uid?.startsWith("replacement")&&!r.stage ? notice("Replacement namespace","Review this new namespace separately. Previous reviews are invalid.") :
    external ? notice("Managed by Flux","Export for Git review. Changes here won’t affect the cluster.") : "";
  const body = activeResource ? explore() : ns==="kube-system" ? compare() :
    r.stage==="blocked" && !history ? notice("Replacement namespace","Identity changed. No limits are configured on "+r.uid+". The earlier review has expired.",btn("fresh","Compare replacement")) :
    history ? progress() : interrupted ? pendingLimits() : message+limits();
  return `<div class="context">${action("directory","ArrowLeft","Namespaces","link")}${activeResource?"":action("create","Layers","New namespace","link")}</div>
    ${heading("Layers",ns,owner==="Protected"?"Cedar lab · Protected namespace":"Cedar lab · Managed by "+owner,status(interrupted?"Setup incomplete":"Active",interrupted?"pending":"ok"),controls)}
    ${nav}${body}`;
};
