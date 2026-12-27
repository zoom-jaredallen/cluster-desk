// From the repository root, use the same Chrome installation as the web suite.
import assert from "node:assert/strict";
import {chromium} from "../../../web/node_modules/playwright-core/index.mjs";
import {mkdir} from "node:fs/promises";

const browser=await chromium.launch({channel:"chrome"});
const samples=new URL("../../../bin/m5/",import.meta.url);
const views=["health","route","impact"];
const issues=[];
let journeys=0,layouts=0;
const act=(p,id)=>p.locator('[data-do="'+id+'"]:visible').last().click();
const text=p=>p.locator("main").innerText();
async function open(width,height,scale=1){
  const p=await browser.newPage({viewport:{width,height},hasTouch:width<=430,deviceScaleFactor:scale,reducedMotion:"reduce"});
  p.setDefaultTimeout(3500);
  p.on("pageerror",e=>issues.push(e.message));
  p.on("console",m=>{if(m.type()==="error")issues.push(m.text())});
  p.on("requestfailed",r=>issues.push([r.url(),r.failure()?.errorText]));
  await p.route(/^https?:/,r=>{issues.push("Unexpected external request");return r.abort()});
  return p;
}
async function check(p,stage){
  const bad=await p.evaluate(()=>{
    const problems=[];
    if(document.documentElement.scrollWidth>innerWidth+1)problems.push("page overflow");
    for(const el of document.querySelectorAll("button,select,h1,h2,dd,dialog,.notice,.consumer,.trail,.panel,.sections,.commands")){
      if(!el.clientWidth||el.closest("[hidden]"))continue;
      if(el.scrollWidth>el.clientWidth+2)problems.push(el.className+" overflow "+el.innerText.slice(0,28));
      const r=el.getBoundingClientRect();
      if(r.right>innerWidth+2||r.left< -2)problems.push(el.className+" out of bounds");
    }
    return [...new Set(problems)];
  });
  if(bad.length)issues.push([p.viewportSize().width,stage,...bad]);
  layouts++;
}
const url=(v,theme)=>new URL(v+".html?"+theme,import.meta.url).href;
async function capture(p,name){
  if(process.env.M5_CAPTURE)await p.screenshot({path:new URL(name+".png",samples).pathname});
}
async function review(p){
  await act(p,"review");
  assert.match(await p.locator("dialog").innerText(),/Keep all 3 running/);
  await p.locator("#confirm").fill("fieldnotes-web");
  assert(await p.locator('[data-do="apply"]').isDisabled());
  await p.locator("#confirm").fill("fieldnotes-api");
  await act(p,"apply");
}
async function exercise(p,v,theme){
  const width=p.viewportSize().width;
  await p.goto(url(v,theme));
  await act(p,"history");
  await p.selectOption("#window","15m");
  assert.doesNotMatch(await p.locator(".chronology").innerText(),/14:09/);
  await act(p,"event-1");await act(p,"webLogs");
  assert.match(await p.locator("dialog").innerText(),/fieldnotes-web/);
  assert.doesNotMatch(await p.locator("dialog").innerText(),/authentication failed/);
  await act(p,"close");
  await act(p,"event-0");
  assert.match(await p.locator(".stack").innerText(),/Four workloads/);
  await act(p,"back");
  await act(p,"impact");
  assert.match(await p.locator('.consumer[data-do="select-0"]').innerText(),/14:09/);
  assert.match(await p.locator('.consumer[data-do="select-1"]').innerText(),/14:33/);
  for(const n of [1,2,3]){
    await act(p,"select-"+n);
    assert.equal(await p.locator('main [data-do="review"]').count(),0);
  }
  await act(p,"select-0");
  await act(p,"route");
  for(const n of [0,1,2,4,3])await act(p,"hop-"+n);
  await act(p,"reset");
  await act(p,"review");
  await check(p,v+" confirmation");
  await capture(p,v+"-confirm-"+width+"-"+theme);
  await act(p,"close");
  assert.match(await text(p),/Review API restart/);
  await act(p,"review");await p.keyboard.press("Escape");
  assert.equal(await p.evaluate(()=>document.activeElement.dataset.do),"review");
  await review(p);
  assert.match(await text(p),/Verify both paths/);
  await act(p,"verify");assert.match(await text(p),/reachable again/);
  await check(p,v+" recovered");
  await capture(p,v+"-verified-"+width+"-"+theme);
  await act(p,"tasks");assert.match(await p.locator("dialog").innerText(),/Passed/);
  await act(p,"close");
  for(const fault of ["limited","stale","lost","external"]){
    await act(p,"options");await act(p,"fault-"+fault);
    if(fault==="limited"){
      await act(p,"history");assert.match(await text(p),/Changes may be missing/);
      await review(p);await act(p,"history");
      assert.match(await p.locator(".stack").innerText(),/Rollout receipt/);
      assert.match(await p.locator(".chronology").innerText(),/API restart complete/);
      await act(p,"clear");assert.match(await text(p),/Secret rotated/);continue;
    }
    await review(p);
    if(fault==="stale"){
      assert.match(await p.locator("dialog").innerText(),/No restart was submitted/);
      await act(p,"reload");await review(p);
    }
    if(fault==="lost"){
      assert.match(await text(p),/Restart status unknown/);
      assert.equal(await p.locator('main [data-do="review"]').count(),0);
      await act(p,"receipt");
    }
    await act(p,"verify");
    if(fault==="external"){
      assert.match(await text(p),/External TLS still fails/);
      await act(p,"route");await act(p,"hop-1");
      assert.match(await p.locator(".network .detail").innerText(),/14:43/);
      await act(p,"tls");await act(p,"tls-fixed");await act(p,"verify");
    }
    assert.match(await text(p),/reachable again/);
  }
  await act(p,"reset");
  if(v==="health"){
    await act(p,"event-4");await act(p,"health");
    await review(p);await act(p,"verify");await act(p,"back");
    assert.match(await p.locator(".stack h2").innerText(),/Last healthy deployment/);
  }
  await p.keyboard.press("Control+k");
  await p.locator("#lookup").fill("missing");assert(await p.locator("#empty").isVisible());
  await p.keyboard.press("Escape");
  await act(p,"theme");
  assert.equal(await p.evaluate(()=>document.documentElement.classList.contains("vm-dark")),theme==="light");
  await p.getByText("Compare",{exact:true}).click();
  await p.locator(".designs a").first().waitFor();
  await p.waitForLoadState("load");
  await Promise.all(p.frames().slice(1).map(f=>f.locator("main").waitFor()));
  assert.equal(await p.locator(".designs a").count(),3);
  journeys++;
}
try{
  if(process.env.M5_CAPTURE)await mkdir(samples,{recursive:true});
  for(const width of [320,390,430,768,1024,1366,1440,1920,2560,3440,3840,5120]){
    const p=await open(width,width<=430?844:Math.max(800,Math.round(width*0.625)));
    for(const theme of ["light","dark"])for(const v of ["index",...views]){
      await p.goto(url(v,theme));await check(p,v+" "+theme);
      if([390,1440].includes(width))await capture(p,v+"-"+width+"-"+theme);
    }
    await p.close();
  }
  for(const [width,height,scale] of [[1440,900,1],[390,844,1],[320,568,1],[720,450,2],[2560,1440,2]]){
    await Promise.all(views.map(async v=>{
      const p=await open(width,height,scale);
      for(const theme of ["light","dark"])await exercise(p,v,theme);
      await p.close();
    }));
  }
  console.log("Problems", [...new Set(issues.map(JSON.stringify))].slice(0,12));
  assert.deepEqual(issues,[]);
  console.log({journeys,layouts,issues});
}finally{await browser.close()}
