// Run with mise exec -- node docs/development/gitops-automation/workspaces/workspace.browser.mjs
import assert from "node:assert/strict";
import {chromium} from "../../../../web/node_modules/playwright-core/index.mjs";

const browser = await chromium.launch({channel:"chrome"});
const variants = ["deployment","releases","inventory"];
const widths = [320,390,430,768,1024,1366,1440,1920,2560,3440,3840,5120];
const problems = [];
let checks = 0;
const url = name => new URL(name+".html",import.meta.url).href;

async function pageFor(width, scale = 1) {
  const height = width<390?640:width<768?844:Math.max(800,Math.round(width*9/16));
  const p = await browser.newPage({viewport:{width,height},hasTouch:width<768,deviceScaleFactor:scale,reducedMotion:"reduce"});
  p.on("pageerror",e=>problems.push(e.message));
  p.on("console",e=>{if(e.type()==="error")problems.push(e.text())});
  p.on("requestfailed",r=>problems.push(r.url()));
  await p.route(/^https?:/,route=>{problems.push(route.request().url());return route.abort()});
  p.setDefaultTimeout(3500);
  return p;
}

async function layouts(width, scale) {
  const p=await pageFor(width,scale);
  try {
    for(const view of variants) {
      await p.goto(url(view));
      checks+=await p.evaluate(({width,view})=>{
        let count=0;
        const click=a=>{
          const scope=document.querySelector("dialog[open]")||document;
          const node=[...scope.querySelectorAll('[data-do="'+a+'"]')].find(el=>el.offsetWidth);
          if(!node)throw Error("Missing "+a);
          node.click();
        };
        const event=a=>{click("events");click(a)};
        function check(stage) {
          const main=document.querySelector("main");
          const id=[view,width,stage,document.documentElement.className].join(" ");
          if(main.dataset.stage!==stage)throw Error(id+" got "+main.dataset.stage);
          if(document.documentElement.scrollWidth>innerWidth)throw Error(id+" page overflow");
          const action=main.querySelector(".primary")?.getBoundingClientRect();
          if(stage==="edit"&&action.bottom>innerHeight)throw Error(id+" action below fold");
          if(stage==="stale"&&main.querySelector('[data-do="create"]'))throw Error(id+" stale action");
          if(stage==="failed"&&!main.innerText.includes("1 of 3 Pods ready"))throw Error(id+" lost failure");
          if(stage==="done"&&!main.innerText.includes("3 ready"))throw Error(id+" missing endpoints");
          count++;
        }
        for(const dark of [false,true]){
          if(dark)click("theme");
          check("edit");click("review");check("review");event("move");check("stale");
          click("refresh");check("edit");click("review");click("create");check("draft");
          event("checks");check("checks");event("merge");check("merged");event("flux");check("applied");
          event("fail");check("failed");click("diagnose");check("failed");
          if(!document.querySelector("main").innerText.includes("HTTP 503"))throw Error(view+" missing diagnosis");
          click("revert");check("review");click("cancel");check("failed");click("revert");click("create");
          check("draft");
          if(!document.querySelector(".identity").innerText.includes("1 of 3"))throw Error("False recovery");
          event("checks");event("merge");check("merged");event("flux");event("ready");check("ready");
          event("endpoints");check("done");click("finish");check("inspect");click("reset");
        }
        return count;
      },{width,view});
    }
  } finally {await p.close()}
}

async function journey(view,width,keyboard=false) {
  const p=await pageFor(width,width===390?2:1);
  const control=(a,root="")=>p.locator(root+'[data-do="'+a+'"]:visible').first();
  const click=async(a,root="")=>{
    const target=control(a,root);
    if(keyboard){
      for(let n=0;n<70;n++){
        if(await target.evaluate(el=>el===document.activeElement))return p.keyboard.press("Enter");
        await p.keyboard.press("Tab");
      }
      throw Error("Keyboard could not reach "+view+" "+a);
    }
    return width===390?target.tap():target.click();
  };
  const event=async a=>{await click("events");await click(a,"dialog ")};
  const main=()=>p.locator("main").innerText();
  try{
    await p.goto(url(view));
    if(view==="inventory"&&width===1440){
      const search=p.getByRole("searchbox");
      await search.fill("no-such-app");
      assert.ok(await p.locator("#empty").isVisible());
      await search.fill("field");
    }
    if(view==="releases")await click("1.9");
    else if(!keyboard)await p.locator("select").selectOption("1.9");
    await click("source","main .decision ");
    const refs=await p.locator(".digest").allTextContents();
    assert.equal(refs.length,2);
    assert.ok(refs.every(text=>/@sha256:[a-f0-9]{64}$/.test(text)));
    if(!keyboard||view==="releases")assert.match(refs[1],/a774d015/);
    await p.keyboard.press("Escape");
    assert.equal(await p.evaluate(()=>document.activeElement.dataset.do),"source");
    await click("review");await click("back");await click("review");await event("move");
    assert.equal(await p.locator('[data-do="create"]').count(),0);
    await click("refresh");await click("review");
    assert.match(await main(),/7ac26d9/);
    if(!keyboard||view==="releases")assert.match(await main(),/1\.9/);
    await click("cancel");await click("edit");await click("review");await click("create");
    await event("checks");await event("merge");
    assert.match(await main(),/1\.7/);
    await event("flux");await event("fail");await click("diagnose");
    assert.match(await main(),/HTTP 503/);
    if(view==="releases"){
      await click("replica2");
      assert.match(await main(),/edge-03/);
    }
    await click("revert");await click("cancel");await click("revert");await click("create");
    assert.match(await main(),/1 of 3 Pods ready/);
    await event("checks");await event("merge");await event("flux");await event("ready");
    assert.match(await main(),/Endpoints unverified/);
    await event("endpoints");assert.match(await main(),/Rollout verified/);
    await click("finish");assert.match(await main(),/Fieldnotes 1\.7/);
    if(view==="inventory"&&width===1440)assert.equal(await p.getByRole("searchbox").inputValue(),"field");
  } finally {await p.close()}
}
async function toolbar(view,width) {
  const p=await pageFor(width);
  try {
    await p.goto(url(view));
    const click=async selector=>{
      const el=p.locator(selector).first();
      if(width===390)await el.tap();else await el.click();
    };
    assert.equal(await p.locator(".commands button[aria-label][title] svg").count(),6);
    assert.equal(await p.locator(".rail nav svg").count(),15);
    if(view==="deployment")assert.equal(await p.locator(".sections button svg").count(),4);
    for (const [which,text] of Object.entries({
      source:"Image source",manifest:"Container image",showPods:"Pod readiness",
      scaling:"Autoscaling",record:"Last delivery"
    })) {
      if(width===390)await click(".commands [data-do=more]");
      await click((width===390?"dialog ":".commands ")+"[data-do="+which+"]");
      assert.ok((await p.locator("dialog[open]").innerText()).includes(text));
      await p.keyboard.press("Escape");
    }
    await click("[data-do=inspector]");
    assert.match(await p.locator("dialog[open]").innerText(),/Flux revision/);
    await p.keyboard.press("Escape");
    await click("[data-do=find]");
    await p.locator("#lookup").fill("scaling");
    assert.equal(await p.locator("dialog .shortcuts button:visible").count(),1);
    await click("dialog .shortcuts button:visible");
    assert.match(await p.locator("dialog[open]").innerText(),/70%/);
    await p.keyboard.press("Escape");
    if(width===1440) {
      await click("[data-do=star]");
      assert.equal(await p.locator(".star").getAttribute("aria-pressed"),"true");
      await click("[data-do=collapse]");
      assert.equal(await p.locator("aside").isVisible(),false);
      await click("[data-do=collapse]");
      assert.ok(await p.locator("aside").isVisible());
      await click("[data-do=observe]");
      assert.match(await p.locator(".toast").innerText(),/8fa31be/);
    } else {
      await click("[data-do=menu]");
      await click("dialog [data-do=picker]");
      assert.match(await p.locator("dialog[open]").innerText(),/fieldnotes/);
    }
  } finally {await p.close()}
}
try{
  for(const width of [1440,390])for(const view of variants)await toolbar(view,width);
  console.log("Six toolbar journeys passed");
  for(const width of widths)await layouts(width,1);
  await layouts(2560,2);
  console.log(checks,"layout and state checks passed");
  for(const width of [390,1440,320,1366]){
    for(const view of variants){
      await journey(view,width,width===320||width===1366);
      console.log(view,width,"passed");
    }
  }
  for(const width of [320,1440]){
    const p=await pageFor(width);
    await p.goto(url("index"));
    await p.locator("header button").click();
    assert.equal(await p.locator(".previews a").count(),3);
    assert.equal(await p.evaluate(()=>document.documentElement.scrollWidth),width);
    await p.locator(".previews a").first().click();
    await p.waitForURL(url("deployment")+"?theme=dark");
    await p.locator("html.vm-dark .commands").waitFor();
    await p.close();
  }
  assert.deepEqual(problems,[]);
  console.log("Comparison links and theme passed. No browser or network errors.");
}finally{await browser.close()}
