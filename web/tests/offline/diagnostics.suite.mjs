import { test } from "node:test";
import assert from "node:assert/strict";
import { opButton } from "../fixtures/navigation.mjs";
import { base } from "../fixtures/runtime.mjs";
import { storageFixture } from "../fixtures/storage.mjs";
import { checkViewport } from "../fixtures/viewport.mjs";

export default function register() {
  const opsObserved = "2026-12-01T12:00:00Z";

  test("capacity-plan previews architecture, selector, taint and quota evidence", async t => {
    const { page, reply } = await storageFixture(t);
    const amounts = {cpu:"1500m",memory:"2Gi",pods:"40"};
    const node = {name:"worker-a", uid:"worker-uid", architecture:"amd64", ready:"Ready",
      allocatable:amounts, requested:{cpu:"0",memory:"0"}, remaining:amounts, contributors:[], placed:0, findings:[]};
    const report = {observedAt:opsObserved, outcome:"snapshot", coverage:"cluster", nodesState:"available",
      podsState:"available", metricsState:"disabled", quotaState:"unchecked", defaultsState:"unchecked",
      volumeState:"unchecked", architectures:[{...node, nodes:1}], nodes:[node], findings:[], current:0, additional:0, placed:0};
    await reply("operations/capacity*", report);
    const bodies = [];
    await page.route("**/api/v1/namespaces/lab/operations/capacity/preview", route => {
      const body = route.request().postDataJSON();
      bodies.push(body);
      const message = body.architecture==="arm64" ? "Architecture mismatch" :
        body.selectors ? "Pool selector mismatch" : !body.tolerations ? "Dedicated pool taint" : "Quota exceeded";
      const finding = { code:"blocked", state:"blocker", message, nextStep:"Check the draft." };
      return route.fulfill({json:{...report, requests:body.requests, outcome:"blocked", additional:1, findings:[finding]}});
    });
    await page.goto(base + "/#/capacity?namespace=lab");
    await opButton(page,"Preview change").click({timeout:5000});
    await page.getByLabel("CPU request").fill("200m");
    await page.getByLabel("Memory request").fill("64Mi");
    const arch = page.locator('select[name="architecture"]');
    async function check(reason) {
      await opButton(page,"Estimate placement").click({timeout:3000});
      await page.getByText(reason,{exact:false}).first().waitFor({timeout:3000});
    }
    await arch.selectOption("arm64");
    await check("Architecture mismatch");
    await arch.selectOption("amd64");
    await page.getByLabel("Required selectors").fill("pool=apps");
    await check("Pool selector mismatch");
    await page.getByLabel("Required selectors").fill("");
    await check("Dedicated pool taint");
    await page.getByLabel("Tolerations").fill("pool=apps:NoSchedule");
    await check("Quota exceeded");
    assert.deepEqual(bodies[3].tolerations,[{key:"pool",value:"apps",operator:"Equal",effect:"NoSchedule"}]);
    assert.equal(bodies[1].selectors.pool,"apps");
    await page.setViewportSize({width:390,height:844});
    await checkViewport(page);
    await opButton(page,"Contributors on worker-a").first().click({timeout:3000});
    await page.getByText("Top contributors").waitFor({timeout:3000});
    await page.keyboard.press("Escape");
    await page.goto(base + "/#/capacity?namespace=lab&kind=Deployment&name=api&uid=one&surge=auto");
    await page.getByPlaceholder("Live strategy").waitFor({timeout:3000});
    await check("Dedicated pool taint");
    assert.equal(bodies.at(-1).rollout,true);
    assert.equal(bodies.at(-1).surge,undefined);
    await opButton(page,"Close preview").click({timeout:3000});
    assert.equal(await opButton(page,"Estimate placement").count(),0);
  });

  test("application-trace follows a failed pod, preserves the exact route and observes recovery", async t => {
    const {page,reply}=await storageFixture(t);
    const url=base + "/#/application-trace?namespace=lab&kind=Service&name=site&uid=svc";
    let ready=false;
    await page.route("**/api/v1/namespaces/lab/operations/application-trace?*", route=>{
      const s={id:"Service/svc",kind:"Service",name:"site",namespace:"lab",uid:"svc",resourceVersion:"1",apiVersion:"v1",health:"observed",reason:"Service port 80"};
      const p={...s,id:"Pod/p",kind:"Pod",name:"queued",uid:"p",health:ready?"ready":"failed",reason:ready?"Backend ready":"Probe failed"};
      return route.fulfill({json:{root:s.id,observedAt:opsObserved,state:"complete",nodes:[s,p],
        edges:[{from:s.id,to:p.id,evidence:"Verified target UID"}],warnings:[],
        paths:[{label:"http",health:p.health,reason:p.reason,firstFailure:ready?undefined:p.id}]}});
    });
    await reply("operations/pods/queued*", {pod:{name:"queued",uid:"p",namespace:"lab",phase:"Pending",scheduling:"Unschedulable"},
      conditions:[],requests:[],findings:[],nodesState:"available",capacityState:"available",podCoverage:"cluster",candidates:[],events:[],eventsState:"available"});
    await page.goto(url);
    await page.getByText(/First failure/).waitFor({timeout:5000});
    await page.setViewportSize({width:390,height:844});
    await checkViewport(page);
    const entries = page.locator("[data-trace-row]");
    await entries.first().focus();
    await page.keyboard.press("ArrowDown");
    assert.ok(await entries.last().evaluate(row => document.activeElement === row));
    await page.keyboard.press("Home");
    await page.keyboard.press("ArrowLeft");
    assert.equal(await entries.count(),1);
    await page.keyboard.press("ArrowRight");
    assert.equal(await entries.count(),2);
    await opButton(page,"Ordered list").click({timeout:3000});
    assert.equal(await entries.count(),2);
    await opButton(page,"Pod diagnostics").click({timeout:3000});
    await page.getByText("Current node checks").first().waitFor({timeout:4000});
    assert.match(page.url(),/pod=queued&uid=p/);
    await page.goBack();
    assert.equal(page.url(),url);
    await page.getByText(/First failure/).waitFor({timeout:4000});
    ready=true;
    await opButton(page,"Refresh trace").click({timeout:3000});
    await page.getByText("Backend ready",{exact:true}).first().waitFor({timeout:4000});
    assert.equal(await page.getByText(/First failure/).count(),0);
  });

  test("incident-inbox separates advice and incomplete sources without an alert provider",async t=>{
    const {page,reply}=await storageFixture(t,"viewer",false);
    const item={fingerprint:"failure",source:"Pods",rule:"pod-pending",severity:"warning",state:"active",
      lastObservedAt:opsObserved,affected:{kind:"Pod",name:"queued",namespace:"lab",uid:"p"},reason:"Pod waiting for scheduling",
      nextAction:"Open pod",recoveryLink:"#/diagnostics?scope=lab&pod=queued&uid=p"};
    await reply("operations/incidents*", {observedAt:opsObserved, providerCoverage:"snapshot", items:[item,
      {...item,fingerprint:"tip",state:"recommendation",reason:"Check the next backup"}],
      sources:[{source:"Pods",state:"available"},{source:"Certificates",state:"denied"}]});
    await reply("operations/alerts/delivery",{state:"restricted",items:[],canSilence:false,truncated:false});
    await page.goto(base+"/#/alerts?namespace=lab");
    await page.getByText("Pod waiting for scheduling").first().waitFor({timeout:5000});
    assert.equal(await page.getByText("Check the next backup").count(),0);
    assert.match(await page.getByRole("link",{name:"Trace application"}).first().getAttribute("href"),/name=queued&uid=p/);
    await page.getByText(/Incomplete sources/).click({timeout:3000});
    await page.getByText(/Certificates.*denied/).first().waitFor({timeout:3000});
    await page.getByRole("tab",{name:/^Active/}).focus();
    await page.keyboard.press("End");
    await page.getByRole("tab",{name:/Recommendations/,selected:true}).waitFor({timeout:3000});
    await page.getByText("Check the next backup").first().waitFor({timeout:3000});
    assert.equal(await opButton(page,"Silence").count(),0);
    await page.setViewportSize({width:390,height:844});
    await checkViewport(page);
  });

  test("incident-inbox exports scoped rules and reviews a single provider silence",async t=>{
    const {page,reply}=await storageFixture(t);
    await reply("operations/incidents*", {observedAt:opsObserved,providerCoverage:"snapshot",items:[],sources:[]});
    const item={fingerprint:"f123",namespace:"lab",pod:"worker",uid:"p",rule:"DeskPodRestarts",severity:"warning",startsAt:opsObserved,canSilence:true,receiver:"fixture"};
    await reply("operations/alerts/delivery",{state:"available",items:[item],canSilence:true,truncated:false});
    await reply("operations/alerts/rules/preview",{metricState:"available",manifest:"kind: PrometheusRule"});
    const review={reviewId:"ticket",state:"review",rule:item.rule,endsAt:new Date(Date.now()+300_000).toISOString(),expiresAt:new Date(Date.now()+120_000).toISOString()};
    await reply("operations/alerts/silences/review",review);
    await reply("operations/alerts/silences/apply",{...review,state:"accepted",silenceId:"silence"});
    await page.goto(base+"/#/alerts?namespace=lab");
    await page.getByText("Export a pod restart rule").click({timeout:5000});
    await opButton(page,"Preview rule").click({timeout:3000});
    await page.getByRole("link",{name:"Download rule"}).waitFor({timeout:3000});
    await page.setViewportSize({width:390,height:844});
    await checkViewport(page);
    await opButton(page,"Silence").click({timeout:3000});
    await opButton(page,"Review silence").click({timeout:3000});
    await page.getByLabel("Type DeskPodRestarts to confirm").fill(item.rule,{timeout:3000});
    await opButton(page,"Confirm silence").click({timeout:3000});
    await page.getByText(/Alertmanager accepted/).waitFor({timeout:3000});
    await reply("operations/alerts/delivery",{state:"unavailable",items:[],canSilence:false,truncated:false});
    await opButton(page,"Refresh alerts").click({timeout:3000});
    await page.getByText(/Provider status is unknown/).waitFor({timeout:3000});
    assert.equal(await opButton(page,"Silence").count(),0);
  });
}
