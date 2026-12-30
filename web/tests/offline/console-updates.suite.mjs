import { test } from "node:test";
import assert from "node:assert/strict";
import { base } from "../fixtures/runtime.mjs";
import { deskBrowser } from "../fixtures/storage.mjs";

export default function register() {
  test("Console updates require review and recover status on refresh without resubmitting", async t => {
    const { page } = await deskBrowser(t);
    const offer = {state:"available", channel:"preview", current:"1.5.0-rc.80",target:"1.5.0-rc.81",owner:"helm",release:"desk",namespace:"lab"};
    let applies=0, phase="backup";
    await page.route("**/api/v1/desk/updates**", route => {
      const req=route.request(), path=new URL(req.url()).pathname;
      if(path.endsWith("/review")) return route.fulfill({json:{...offer,reviewId:"r".repeat(64),revision:"12"}});
      if(path.endsWith("/apply")){
        applies++;
        assert.deepEqual(Object.keys(req.postDataJSON()).sort(),["idempotencyKey","reviewId"]);
        return route.fulfill({status:202,json:{...offer,operationId:"a".repeat(64)}});
      }
      return route.fulfill({json:path.includes("/operations/")?{...offer,phase,revision:"12",operationId:"a".repeat(64)}:offer});
    });
    await page.goto(base+"/#/settings?section=updates");
    await page.getByRole("button",{name:"Review update"}).click();
    assert.equal(applies,0);
    await page.getByText(/terminal sessions/).waitFor();
    await page.getByRole("button",{name:"Upgrade to 1.5.0-rc.81"}).click();
    await page.getByText("Backing up settings").waitFor();
    phase="restored";
    await page.reload();
    await page.getByText(/Previous version restored/).waitFor();
    assert.equal(applies,1);
  });

  test("Flux update review offers a draft only and never claims deployment", async t => {
    const {page} = await deskBrowser(t);
    const offer={state:"proposal",owner:"flux",channel:"preview",current:"1.5.0-rc.80",target:"1.5.1",commit:"a".repeat(40),digest:"sha256:"+"1".repeat(64)};
    let drafts=0;
    await page.route("**/api/v1/desk/updates**",route=>{
      const path=new URL(route.request().url()).pathname;
      if(path.endsWith("/review"))return route.fulfill({json:{...offer,reviewId:"d".repeat(64),repository:"org/lab",base:"main"}});
      if(path.endsWith("/apply")){
        drafts++;
        return route.fulfill({status:202,json:{...offer,state:"draft",pullUrl:"https://github.com/org/lab/pull/7"}});
      }
      return route.fulfill({json:offer});
    });
    await page.goto(base+"/#/settings?section=updates");
    await page.getByRole("button",{name:"Review update"}).click();
    assert.equal(drafts,0);
    assert.equal(await page.getByText(/terminal sessions/).count(),0);
    await page.getByRole("button",{name:"Create draft pull request"}).click();
    await page.getByRole("link",{name:"Open draft pull request"}).waitFor();
    assert.equal(drafts,1);
  });

  test("Console update notice links to Settings and snoozes only the offered version",async t=>{
    const {page}=await deskBrowser(t);
    const offer={state:"available",owner:"helm",channel:"preview",current:"1.5.0-rc.80",target:"1.5.1",lastCheck:"2026-12-01T12:00:00Z"};
    await page.route("**/api/v1/session",r=>r.fulfill({json:{mode:"local",authenticated:true,writable:true,applicationAdmin:true,consoleUpdates:true,profileID:"demo",preferences:true}}));
    await page.route("**/api/v1/desk/updates",r=>r.fulfill({json:offer}));
    await page.goto(base+"/#/settings");
    const notice=page.getByTitle("Cluster Desk 1.5.1 available");
    await notice.click();
    await page.getByRole("button",{name:"Remind me in 7 days"}).click();
    await notice.waitFor({state:"hidden"});
    await page.getByRole("button",{name:"Review update"}).waitFor();
    offer.target="1.5.2";
    await page.reload();
    await page.getByTitle("Cluster Desk 1.5.2 available").waitFor();
  });
}
