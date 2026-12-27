// Run from the repository root after installing the existing web dependencies.
import assert from "node:assert/strict";
import { chromium } from "../../../web/node_modules/playwright-core/index.mjs";

const browser = await chromium.launch({channel:"chrome"});
const views=["namespace","inspector","setup","impact"];
const url=view=>new URL(view+".html",import.meta.url).href;
const problems=[];
let layouts=0, journeys=0;
async function open(width,scale=1){
  const p=await browser.newPage({deviceScaleFactor:scale,hasTouch:width<768,viewport:{width,height:width<768?844:Math.max(800,Math.round(width*9/16))},reducedMotion:"reduce"});
  p.setDefaultTimeout(3500);
  p.on("console",m=>{if(m.type()==="error")problems.push(m.text())});
  p.on("pageerror",e=>problems.push(e.message));
  p.on("requestfailed",r=>problems.push(r.url()));
  await p.route(/^https?:/,r=>{problems.push(r.request().url());return r.abort()});
  return p;
}
async function check(p){
  const overflow=await p.evaluate(()=>[...document.querySelectorAll("body, main, .panel, .line, .steps, .row, .actions, footer, header, dialog, .sheet, .decisionBar")].filter(n=>n.offsetWidth&&n.scrollWidth>n.clientWidth+2).map(n=>n.className||n.tagName));
  if(overflow.length)problems.push([p.url(),p.viewportSize().width,overflow]);
  layouts++;
}
async function sizes(width,scale=1){
  const p=await open(width,scale);
  try{
    for(const v of ["index",...views]){
      for(const suffix of ["","?theme=dark"]){
        await p.goto(url(v)+suffix);
        await p.waitForSelector("main");
        if(v==="index")assert.equal(await p.locator(".previews a").count(),3);
        await check(p);
      }
    }
  } finally {await p.close()}
}
async function journey(width,view){
  const p=await open(width);
  const by=a=>p.locator('body:has(dialog[open]) dialog [data-do="'+a+'"]:visible, body:not(:has(dialog[open])) #app [data-do="'+a+'"]:visible').first();
  const click=async a=>{await by(a).click();await check(p)};
  const revised=view==="impact";
  const has=async s=>assert.ok((await p.locator("main").innerText()).includes(s),view+" "+width+" missing "+s);
  const event=async a=>{await click("events");await click(a)};
  const create=async()=>{if(view!=="setup")await click("create")};
  try{
    await p.goto(url(view));
    await click("theme");
    if(revised){
      await has("1.35 CPU left");await has("Review 6 changes");
      await click("balancer");await p.selectOption("#lb","1");await click("setBalancer");
      await has("Review 5 changes");await has("One LoadBalancer Service is allowed");
      await click("review");await has("Apply to sandbox");await click("policy");
      await click("cancelPlan");await click("choose:sandbox");await has("Review 6 changes");
    }
    await create();
    await p.fill("#name","sandbox");await click("confirm");await has("already exists");
    await p.fill("#name","relay-dev");await p.fill("#storage","0");await click("confirm");await has("whole storage");
    await p.fill("#storage","24");await click("confirm");await has("24 GiB");
    await click("create");await click("confirm");
    await by("commit").focus();await p.keyboard.press("Enter");await has("Namespace created");
    await click("review");await has("checks passed");await click("policy");await click("review");await click("apply");
    await has(revised?"Did the quota save?":"Quota response lost");if(revised){
      await click("policy");await has("Last confirmed limits");
      await click("receipt");
    }
    await click("check");await has(revised?"Defaults still pending":"Defaults failed");
    if(revised){
      await click("policy");await has("Current limits");await has("24 GiB");
      await click("receipt");await has("Defaults still pending");
    }
    await click("directory");await click("tasks");await click("task:relay-dev");
    await click("resume");await has("Verified · skip");await click("receipt");await click("resume");
    await click("finish");await has("Setup verified");if(revised)await click("policy");await has("24 GiB");
    if(revised)await click("explore");else await p.locator("main [data-do=definitions]").last().click();
    await has("Resources");if(!revised)await click(view==="setup"?"openKind":"instances");await has("No Widgets");await click("choose:sandbox");
    await click("next");await has("relay-008");await click("prev");
    await p.fill("#query","no-match");await has("No matching");await click("clear");
    await p.fill("#query","073");await click("inspect:73");await has(revised?"Last transition":"False");
    await event("replace");await has("UID changed");
    assert.equal(await p.evaluate(()=>document.activeElement.dataset.do),"inspect:73");
    await click("inspect:73");await has("e19b");await click("instances");
    assert.equal(await p.inputValue("#query"),"073");
    await p.selectOption("#version","v1beta1");await click("inspect:73");
    await event("remove");await has("v1beta1 was removed");assert.equal(await p.inputValue("#version"),"v1");
    await click("inspect:73");await event("conditions");await has("Readiness is unknown");
    await click("retry");await click("find");await click("viewer");
    assert.match(await p.locator("dialog").innerText(),/Signed viewer/);await p.keyboard.press("Escape");
    if(width<1091)await click("menu");await click("directory");await click("choose:relay-git");await has("Managed by Flux");
    assert.equal(await p.locator("[data-do=apply]").count(),0);
    await click("export");assert.match(await p.locator("pre").innerText(),/services.loadbalancers: "0"/);
    await p.keyboard.press("Escape");await click("directory");await click("choose:kube-system");await has("Protected namespace");
    await click("reset");await event("mode:deny");await create();await click("confirm");await click("commit");await has("Policy access required");
    await event("mode:interrupt");await click("recheck");await click("review");await click("apply");await click("check");await click("resume");
    await event("block");await has("Identity changed");assert.equal(await p.locator("[data-do=finish]").count(),0);
    if(revised){
      await click("policy");await has("No limits are configured");
      assert.equal(await p.locator("[data-do=apply]").count(),0);
    }
    await click("fresh");await has("Replacement namespace");await click("review");await has("checks passed");
    await click("reset");await event("mode:normal");await create();await p.selectOption("#profile",{index:1});
    await click("confirm");await has("Development · quota only");await click("commit");await click("review");await click("apply");await has("Container defaults were excluded");
    await click("create");assert.equal(await p.inputValue("#name"),"");
    await p.fill("#name","a".repeat(63));await click("confirm");await click("commit");await check(p);
    await click("more");await click("scope");await click("choose:sandbox");await has(revised?"Namespace limits":"Compare profile");
    await by("override").click();await p.fill("#amount","3");await click("save");
    assert.match(await p.locator("dialog").innerText(),/current use/);
    await p.fill("#amount","18");await click("save");await has("18 GiB");if(revised)await has("12 GiB left");
    if(view!=="setup"){
      const first=p.locator(".sections button").first();
      await first.focus();await p.keyboard.press("End");
      assert.equal(await p.evaluate(()=>document.activeElement.dataset.do),"receipt");
      await p.keyboard.press("Home");await p.keyboard.press("ArrowRight");
      assert.equal(await p.evaluate(()=>document.activeElement.dataset.do),revised?"explore":"definitions");
    }
    journeys++;
  } catch(e){
    console.error(view,width,await p.locator("main").innerText());throw e;
  } finally {await p.close()}
}
try{
  for(const group of [[320,390,430,768],[900,1024,1280,1366,1440],[1920,2560,3440,3840,5120]])await Promise.all(group.map(sizes));
  await sizes(2560,2);
  for(const w of [390,1440,320])await Promise.all(views.map(v=>journey(w,v)));
  assert.deepEqual(problems,[]);
  console.log({layouts,journeys,problems});
} finally {await browser.close()}
