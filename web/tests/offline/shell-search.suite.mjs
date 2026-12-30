import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { searchSources } from "../fixtures/navigation.mjs";
import { networkFixture } from "../fixtures/network.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  test("administration shell searches authorised resources by keyboard and returns to scope",async t=>{
   const {page,calls}=await fixture(t);await searchSources(page);
   await page.goto(base+"/#/disks?namespace=lab");
   const open=page.getByRole("button",{name:"Search Cluster Desk"});
   await open.waitFor();
   await page.keyboard.press("Control+k");
   const input=page.getByRole("combobox",{name:"Search resources and pages"});
   await input.fill("pi-vm");
   await page.getByRole("option",{name:/pi-vm/}).waitFor();
   await input.press("Enter");
   await page.waitForURL(/vm=pi-vm/);
   assert.match(page.url(),/uid=vm-running/);
   assert.match(page.url(),/namespace=lab/);
   await open.click();await input.fill("no-such-page-or-resource");await input.press("Escape");
   assert.ok(await open.evaluate(b=>b===document.activeElement));
   assert.equal(calls.filter(x=>x.method!=="GET").length,0);
  });
  test("administration shell scopes navigation and clears recent resources",async t=>{
   const {page}=await fixture(t);
   await page.goto(base+"/#/vms?namespace=lab&vm=pi-vm&target=lab&uid=vm-running&pane=Hardware");
   await page.getByRole("heading",{name:"pi-vm",exact:true}).first().waitFor();
   await page.getByRole("navigation",{name:"Main navigation"}).getByRole("link",{name:"Recent",exact:true}).click();
   await page.locator("main").getByRole("link",{name:/pi-vm/}).first().waitFor();
   await page.getByRole("button",{name:"Clear recent"}).click();
   assert.equal(await page.locator("main").getByRole("link",{name:/pi-vm/}).count(),0);
   await page.getByRole("navigation",{name:"Main navigation"}).getByRole("link",{name:"Disks",exact:true}).click();
   assert.match(page.url(),/namespace=lab/);
  });
  test("administration shell does not advertise search to a signed out session",async t=>{
   const {page}=await fixture(t,{loggedIn:false});
   await page.goto(base+"/#/dashboard");
   await page.getByRole("link",{name:/Sign in/}).waitFor();
   await page.keyboard.press("Meta+k");
   assert.equal(await page.getByRole("combobox",{name:"Search resources and pages"}).count(),0);
  });

  test("administration shell rejects replaced favourites and keeps shared login links private by default",async t=>{
   const {page,vms}=await fixture(t);
   const writes=[];
   let profile={revision:"0",columns:[],views:[],favourites:[]};
   await page.route("**/api/v1/session",r=>r.fulfill({json:{authenticated:true,mode:"managed",username:"operator",preferences:true,profileID:"shared",writable:false}}));
   await page.route("**/api/v1/desk/profile",r=>{
   if(r.request().method()==="PUT"){profile=r.request().postDataJSON();writes.push(profile);}
   return r.fulfill({json:profile});
   });
   await page.goto(base+"/#/vms?namespace=lab&target=lab&vm=pi-vm&uid=vm-running");
   await page.getByRole("button",{name:"Add to favourites",exact:true}).click();
   await page.getByRole("link",{name:"Favourites",exact:true}).click();
   await page.locator("main").getByRole("link",{name:/pi-vm/}).waitFor();
   await page.reload();
   await page.locator("main").getByRole("link",{name:/pi-vm/}).waitFor();
   assert.equal(writes.length,0);
   vms[0].uid="new-identity";
   await page.getByRole("button",{name:"Refresh",exact:true}).first().click();
   await page.getByText("Unavailable in this scope").waitFor();
   assert.equal(await page.locator("main").getByText(/pi-vm/).count(),0);
   await page.getByLabel("Shared with this login").check();
   await page.getByText("No favourites yet").waitFor();
   await page.getByRole("navigation",{name:"Main navigation"}).getByRole("link",{name:"Disks",exact:true}).click();
   const saved=page.waitForResponse(r=>r.url().endsWith("/desk/profile")&&r.request().method()==="PUT");
   await page.getByRole("button",{name:"Add to favourites",exact:true}).click();
   await saved;
   assert.deepEqual(writes[0].favourites.map(f=>f.url),["#/disks?namespace=lab"]);
  });
  test("administration shell distinguishes duplicate names and opens an action without submitting it",async t=>{
   const {page,vms,calls}=await fixture(t);await searchSources(page);
   vms.push({...vms[0],namespace:"other",uid:"other-uid"});
   await page.goto(base+"/#/dashboard");
   await page.getByRole("button",{name:"Search Cluster Desk"}).waitFor();
   await page.keyboard.press("Meta+k");
   const input=page.getByRole("combobox",{name:"Search resources and pages"});
   await input.fill("pi-vm");
   await page.getByRole("option",{name:/pi-vm.*other/}).waitFor();
   assert.equal(await page.getByRole("option",{name:/pi-vm/}).count(),2);
   await input.fill("other pi-vm");
   await input.press("Enter");
   await page.waitForURL(/uid=other-uid/);
   await page.getByRole("button",{name:"Search Cluster Desk"}).click();
   await input.fill("Upload image");
   await input.press("Enter");
   await page.getByRole("dialog",{name:"Upload local image"}).waitFor();
   assert.equal(calls.filter(x=>x.method!=="GET").length,0);
  });
  test("administration shell keeps namespace context and checks narrow layouts",async t=>{
   const {page}=await fixture(t);await searchSources(page);
   await page.goto(base+"/#/disks?namespace=lab");
   await page.getByRole("button",{name:"Search Cluster Desk"}).waitFor();
   await page.goto(base+"/");
   await page.waitForURL(/dashboard\?namespace=lab/);
   await page.goto(base+"/#/vms?namespace=lab");
   await page.getByRole("button",{name:"pi-vm",exact:true}).first().waitFor();
   for(const width of [1440,1024,390,320]){
   await page.setViewportSize({width,height:900});
   const check=async name=>{
   assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),name+" "+width);
   if(process.env.DESK_SHOTS)await page.screenshot({path:process.env.DESK_SHOTS+"/"+name+"-"+width+".png"});
   };
   await check("inventory");
   await page.getByRole("button",{name:"Search Cluster Desk"}).click();
   await page.getByRole("option",{name:/pi-vm/}).waitFor();
   await check("search");
   await page.keyboard.press("Escape");
   }
  });

  test("palette reuses the mounted certificate list only in the matching namespace", async t => {
    const {page,certificate,reply} = await networkFixture(t);
    await reply("certificates?*", {state:"available", items:[certificate]});
    await page.goto(base+"/#/certificates?namespace=lab");
    await page.getByLabel("Search certificates").waitFor();
    await page.getByText(certificate.name, {exact:true}).first().waitFor();
    const reads = [];
    page.on("request", r => {
      const url = new URL(r.url());
      if (url.pathname === "/api/v1/certificates") reads.push(url.search);
    });
    await page.keyboard.press("Control+k");
    await page.getByLabel("Search section").selectOption("certificates");
    const input = page.getByRole("combobox", {name:"Search resources and pages"});
    await input.fill(certificate.name);
    await page.getByRole("option", {name:new RegExp(certificate.name)}).first().waitFor();
    assert.deepEqual(reads, []);
    await input.press("Escape");
    // A long-lived mounted directory is not proof that the UID is still current.
    await page.clock.setFixedTime(new Date(Date.now()+60_000));
    await page.keyboard.press("Control+k");
    const fresh = page.waitForRequest(r => r.url().endsWith("/certificates?namespace=lab"), {timeout:3000});
    await page.getByLabel("Search section").selectOption("certificates");
    await fresh;
    assert.deepEqual(reads, ["?namespace=lab"]);
    reads.length = 0;
    await input.press("Escape");
    await reply("launcher*", {partial:false,items:[]});
    await page.goto(base+"/#/apps?namespace=other");
    await page.getByRole("heading",{name:"Apps",exact:true}).first().waitFor();
    await page.keyboard.press("Control+k");
    const lookup = page.waitForRequest(r => r.url().endsWith("/certificates?namespace=other"));
    await page.getByLabel("Search section").selectOption("certificates");
    await lookup;
    assert.deepEqual(reads, ["?namespace=other"]);
  });

  test("palette delays remote search and reads only the selected resource section", async t => {
    const {page} = await fixture(t);
    await searchSources(page);
    await page.route("**/api/v1/launcher*", r => r.fulfill({json:{partial:false,items:[]}}));
    await page.goto(base + "/#/apps");
    const open = () => page.keyboard.press("Control+k");
    await page.getByRole("heading", {name:"Apps", exact:true}).first().waitFor();
    const reads = [];
    page.on("request", r => {
      const path = new URL(r.url()).pathname;
      if (/^\/api\/v1\/(inventory|modules\/workloads|storage\/claims|certificates|managed-namespaces)$/.test(path)) reads.push(path);
    });
    await open();
    const input = page.getByRole("combobox", {name:"Search resources and pages"});
    await page.waitForTimeout(350);
    assert.deepEqual(reads, []);
    const section = page.getByLabel("Search section");
    await section.selectOption("dashboard");
    await input.fill("dash");
    await page.waitForTimeout(300);
    assert.deepEqual(reads, []);
    await section.selectOption("vms");
    await input.fill("pi-vm");
    await page.getByRole("option",{name:/pi-vm/}).first().waitFor();
    assert.deepEqual(reads, ["/api/v1/inventory"]);
    await input.press("Escape");
    await open();
    await input.fill("quick");
    await input.press("Escape");
    await page.waitForTimeout(300);
    assert.equal(reads.length, 1);
  });
}
