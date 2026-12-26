// Local, synthetic study. Run from the project with the web dependencies installed.
import assert from "node:assert/strict";
import {chromium} from "../../../web/node_modules/playwright-core/index.mjs";

const browser = await chromium.launch({channel:"chrome"});
const url = new URL("compare.html",import.meta.url).href;
const failures = [];
let checks = 0;
try {
  for(const width of [320,390,430,768,900,1024,1366,1440,1920,2560,3440,3840,5120]){
    const height = width < 390 ? 640 : width <= 430 ? 844 : width <= 1024 ? 900 : Math.round(width*9/16);
    const p=await browser.newPage({viewport:{width,height},hasTouch:width<=430,reducedMotion:"reduce"});
    p.setDefaultTimeout(3000);
    p.on("pageerror",e=>failures.push(e.message));
    p.on("console",e=>{if(e.type()==="error")failures.push(e.text())});
    p.on("requestfailed",r=>failures.push(r.url()));
    await p.route(/^https?:/,route=>{failures.push("Unexpected network");return route.abort()});
    await p.goto(url);
    const btn=a=>p.locator('[data-do="'+a+'"]:visible').first();
    const click=async a=>width<=430 ? btn(a).tap() : btn(a).click();
    const event=async a=>{
      await click("study");
      await p.locator('dialog [data-do="'+a+'"]').click();
    };
    const check=async(title,expectAction=false)=>{
      assert.equal(await p.locator("#title").textContent(),title);
      assert.match(await btn("study").textContent(), /Offline/);
      if (title === "Review image change") {
        assert.match(await p.locator("#actions").innerText(),/No request goes to GitHub/);
        if (width<=900) {
          assert.ok(await p.getByText("3 running · 6 fit · 8 allowed",{exact:true}).isVisible());
          assert.equal(await p.getByText("Replica capacity").isVisible(),false);
        }
      }
      const result=await p.evaluate(()=> {
        const el=document.querySelector("#actions .primary");
        const b=el?.getBoundingClientRect();
        return {overflow:document.documentElement.scrollWidth-innerWidth,
          visible:b ? b.bottom<=innerHeight+1 && b.y>=0 && el.contains(document.elementFromPoint(b.x+b.width/2,b.y+b.height/2)) : true};
      });
      assert.ok(result.overflow<=0, title+" overflow at "+width);
      if(expectAction && width<=430)assert.ok(result.visible,title+" action at "+width);
      checks++;
    };
    for(const dark of [false,true]){
      if(dark)await click("theme");
      await check("Change image",true);
      await click("source");
      assert.equal(await p.locator("dialog .digest").count(),2);
      assert.ok((await p.locator("dialog .digest").allTextContents()).every(t=>/@sha256:[0-9a-f]{64}$/.test(t)));
      await p.keyboard.press("Escape");
      assert.equal(await p.evaluate(()=>document.activeElement.dataset.do),"source");
      await click("policy");
      await click("close");
      await click("choose");
      await click("1.9");
      await click("review");
      await check("Review image change",true);
      assert.match(await p.locator("#decision").innerText(),/1\.9/);
      await click("back");
      await click("cancel");
      await check("Running image",true);
      await click("edit");
      await click("review");
      await event("move");
      await check("The source changed",true);
      await click("refresh");
      await check("Change image",true);
      await click("review");
      await click("create");
      await check("Draft awaiting review");
      await event("checks");
      await event("merge");
      await check("Waiting for Flux");
      await click("inspect");
      assert.match(await p.locator("dialog").innerText(),/1\.7/);
      await click("close");
      await event("flux");
      await check("Checking the rollout");
      await event("fail");
      await check("Rollout blocked",true);
      await click("diagnose");
      assert.match(await p.locator("dialog").innerText(),/HTTP 503/);
      await click("close");
      await click("revert");
      await check("Review revert to 1.7",true);
      await click("cancel");
      await check("Rollout blocked",true);
      await click("revert");
      await click("create");
      await click("inspect");
      assert.match(await p.locator("dialog").innerText(),/1 of 3 Pods ready/);
      await click("close");
      for(const step of ["checks","merge","flux","ready"])await event(step);
      await check("Checking Service endpoints");
      await event("endpoints");
      await check("Rollout verified",true);
      await click("finish");
      await check("Running image",true);
      await event("reset");
      assert.equal(await p.evaluate(()=>document.documentElement.classList.contains("vm-dark")),dark);
    }
    await p.close();
    console.log(width,"light and dark passed");
  }
  assert.deepEqual(failures,[]);
  console.log(checks,"state checks passed");
} finally {await browser.close()}
