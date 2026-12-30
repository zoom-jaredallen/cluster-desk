import { test } from "node:test";
import assert from "node:assert/strict";
import { fixture } from "../fixtures/inventory.mjs";
import { base } from "../fixtures/runtime.mjs";

export default function register() {
  test("RC47 infrastructure preserves ownership and shows denied dependencies", async (t) => {
    const { page } = await fixture(t);
    const row = {
      id: "kubevirt",
      name: "KubeVirt",
      namespace: "kubevirt",
      workload: "virt-operator",
      state: "Available",
      owner: "Flux · ops",
      uid: "abc",
      image: "registry.example.org/virt@sha256:" + "a".repeat(64),
      dependencies: ["cdi"],
    };
    await page.route("**/api/v1/infrastructure", (r) =>
      r.fulfill({
        json: {
          items: [
            row,
            {
              ...row,
              id: "cdi",
              name: "CDI",
              state: "Access denied",
              uid: "",
              dependencies: [],
            },
          ],
        },
      }),
    );
    await page.goto(base + "/#/marketplace?view=infrastructure");
    const region = page.getByRole("region", { name: "Infrastructure packages" });
    await region.getByText(/Disk imports require CDI · Access denied/).waitFor();
    assert.equal(await region.getByRole("link", { name: "Open CDI" }).count(), 0);
    assert.equal(
      await region
        .getByRole("link", { name: "Open KubeVirt" })
        .getAttribute("href"),
      "#/vms",
    );
    for (const width of [320, 1440, 5120]) {
      await page.setViewportSize({ width, height: 900 });
      await page.waitForTimeout(250);
      assert(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth + 1,
        ),
      );
    }
  });

  test("RC48 certificate package loads on demand and fails closed on altered code", async (t) => {
    const { page } = await fixture(t);
    let loads = 0;
    await page.route("**/workspaces/cert-manager/*.js", async (route) => {
      loads++;
      const response = await route.fetch();
      await route.fulfill({
        response,
        body: (await response.text()) + "\nwindow.untrustedCode=true;",
      });
    });
    await page.goto(base + "/#/marketplace");
    await page
      .getByRole("button", { name: "Infrastructure", exact: true })
      .waitFor();
    assert.equal(loads, 0);
    await page.goto(base + "/#/certificates");
    await page
      .getByText(/Certificate workspace unavailable/)
      .waitFor({ timeout: 8000 });
    assert.equal(loads, 1);
    assert.equal(await page.evaluate(() => window.untrustedCode), undefined);
  });

  test("RC49 storage lifecycle never offers install for a partial or owned deployment", async (t) => {
    const { page } = await fixture(t);
    const p = {
      id: "longhorn",
      name: "Longhorn",
      workload: "longhorn-driver-deployer",
      namespace: "longhorn-system",
      state: "Not found",
      owner: "Unconfirmed",
      uid: "",
      image: "",
      dependencies: [],
    };
    const checks = [
      "longhorn-manager",
      "longhorn-csi-plugin",
      "volumes",
      "replicas",
      "backups",
      "backingimages",
      "volumeattachments",
      "recurringjobs",
    ].map((name) => ({ name, state: "Not found", detail: "Absent" }));
    await page.route("**/api/v1/infrastructure", (r) =>
      r.fulfill({ json: { items: [p] } }),
    );
    await page.route("**/infrastructure/longhorn/review", (r) =>
      r.fulfill({ json: { id: "longhorn", checks } }),
    );
    const click = (name) =>
      page.getByRole("button", { name, exact: true }).click();
    await page.goto(base + "/#/marketplace?view=infrastructure");
    await click("Review lifecycle");
    await page.getByText(/Single-node lab profile/).waitFor();
    assert.equal(
      await page.getByRole("button", { name: /Download longhorn/ }).count(),
      0,
    );
    await page.getByLabel(/I checked node prerequisites/).check();
    await page.getByText("Download longhorn-flux.yaml").waitFor();
    checks[2].state = "Access denied";
    await click("Refresh checks");
    await page.getByText(/Installation paused/).waitFor();
    Object.assign(p, {
      state: "Available",
      uid: "one",
      owner: "Flux · longhorn",
    });
    checks[2].state = "In use";
    await click("Refresh checks");
    await page.getByText(/Removal blocked by existing/).waitFor();
    assert.equal(
      await page.getByRole("button", { name: /Download longhorn/ }).count(),
      0,
    );
  });

  test("RC50 infrastructure separates guest placement from controller installation", async (t) => {
    const { page } = await fixture(t);
    const pkg = {
      id: "kubevirt",
      name: "KubeVirt",
      workload: "virt-operator",
      namespace: "kubevirt",
      state: "Available",
      owner: "Flux · ops",
      uid: "v1",
      image: "operator:v1.9.1",
      dependencies: ["cdi"],
    };
    const checks = [
      { name: "ARM64", state: "KVM advertised", detail: "One candidate" },
      { name: "AMD64", state: "No ready nodes", detail: "No candidates" },
      { name: "virtualmachines", state: "In use", detail: "Existing guests" },
    ];
    await page.route("**/api/v1/infrastructure", (r) =>
      r.fulfill({ json: { items: [pkg] } }),
    );
    await page.route("**/infrastructure/kubevirt/review", (r) =>
      r.fulfill({ json: { id: "kubevirt", checks } }),
    );
    await page.goto(base + "/#/marketplace?view=infrastructure");
    await page.getByRole("button", { name: "Review lifecycle" }).click();
    await page.getByText("KVM advertised", { exact: true }).waitFor();
    await page.getByText("No ready nodes", { exact: true }).waitFor();
    await page.getByText(/Keep the current controller owner/).waitFor();
    assert.equal(
      await page.getByLabel(/I checked for existing controllers/).count(),
      0,
    );
  });

  test("RC51 idle dashboard leaves packages and recurring VM task reads asleep", async (t) => {
    const { page } = await fixture(t);
    const resources = [];
    let reads = 0;
    page.on("request", (r) => {
      if (r.url().includes("/workspaces/")) resources.push(r.url());
    });
    await page.route("**/api/v1/session", (r) =>
      r.fulfill({
        json: {
          mode: "managed",
          authenticated: true,
          writable: true,
          role: "administrator",
          username: "operator",
          backgroundPower: true,
        },
      }),
    );
    await page.route("**/desk/tasks?recent=true", (r) => {
      reads++;
      return r.fulfill({ json: { items: [] } });
    });
    await page.clock.install();
    const initial = page.waitForResponse((r) =>
      r.url().includes("desk/tasks?recent=true"),
    );
    await page.goto(base + "/#/dashboard");
    await initial;
    await page.waitForTimeout(250);
    await page.clock.fastForward(32000);
    await page.waitForTimeout(200);
    assert.equal(reads, 1);
    assert.deepEqual(resources, []);
    await page.goto(base + "/#/vms");
    await page.getByRole("button", { name: "pi-vm", exact: true }).waitFor();
    assert.equal(resources.filter((n) => n.endsWith(".js")).length, 1);
    await page.clock.fastForward(32000);
    await page.waitForTimeout(200);
    assert.ok(reads >= 2);
  });

  test("RC52 workspace removal requires confirmation and leaves the controller review available",async t=>{
   const {page}=await fixture(t);
   const url=base+"/#/marketplace?view=infrastructure";
   const item={id:"longhorn",name:"Longhorn",uid:"controller",state:"Available",owner:"Flux",namespace:"longhorn-system",workload:"driver",dependencies:[]};
   await page.route("**/api/v1/infrastructure",r=>r.fulfill({json:{items:[item]}}));
   let state="bundled",writes=0;
   await page.route("**/api/v1/desk/workspaces",async r=>{
   const req=r.request();
   if(req.method()==="POST"){
   assert.deepEqual(req.postDataJSON(),{id:"longhorn",revision:"old",action:"remove",bundle:""});
   assert.equal(req.headers()["x-clusterdesk-request"],"1");
   writes++;state="removed";
   }
   return r.fulfill({json:{canManage:true,items:[{id:"longhorn",revision:"old",version:"1.0.0",state}]}});
   });
   await page.goto(url);
   const button=name=>page.getByRole("button",{name,exact:true});
   await button("Manage Longhorn workspace").click();
   await button("Remove workspace").click();
   await button("Cancel").click();
   assert.equal(writes,0);
   await button("Remove workspace").click();
   for(const width of [320,1440,5120]){
   await page.setViewportSize({width,height:900});
   await page.waitForTimeout(200);
   assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
   }
   await button("Remove workspace").click();
   await page.getByText(/Workspace · removed/).waitFor();
   assert.equal(writes,1);
   assert.equal(await page.getByRole("link",{name:"Open Longhorn"}).count(),0);
   await button("Review lifecycle").waitFor();
   await page.goto(base+"/#/longhorn");
   await page.getByText("Longhorn workspace unavailable").waitFor();
   assert.equal(await page.evaluate(()=>!!window.ClusterDeskLonghorn),false);
  });

  test("RC54 checks on demand, verifies the reviewed release and retains errors without retrying",async t=>{
   const {page}=await fixture(t);
   const row={id:"longhorn",state:"bundled",version:"1.5.0-rc.54",revision:"one"};
   const offer={id:row.id,release:row.version+".7",digest:"b".repeat(64),source:"a".repeat(40),notes:"Corrected volume history."};
   let reads=0;
   const actions=[];
   await page.route("**/api/v1/desk/workspace-updates",r=>{
   reads++;return r.fulfill({json:{items:[offer]}});
   });
   await page.route("**/api/v1/desk/workspaces",r=>{
   const req=r.request();
   if(req.method()==="GET")return r.fulfill({json:{canManage:true,publisher:"f".repeat(64),items:[row]}});
   const body=req.postDataJSON();
   assert.equal(body.digest,offer.digest);assert.equal(body.revision,"one");assert.equal(body.bundle,"");assert.equal(body.source,offer.source);
   actions.push(body.action);
   if(body.action==="review")return r.fulfill({json:{...row,version:offer.release,bytes:20000}});
   return r.fulfill({status:409,json:{message:"Release changed. Check for updates again."}});
   });
   await page.goto(base+"/#/marketplace");
   const button=name=>page.getByRole("button",{name,exact:true});
   await button("Updates").click();
   const region=page.getByRole("region",{name:"Workspace updates"});
   await region.waitFor();
   assert.equal(reads,0);
   await button("Check for updates").click();
   await button("Review Longhorn update").click();
   await region.getByText("Signature verified").waitFor();
   await region.getByText(offer.notes).waitFor();
   await region.locator("summary").click();
   for(const width of [320,1440,5120]){
   await page.setViewportSize({width,height:920});
   await page.waitForTimeout(180);
   assert(await region.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
   if(process.env.RC54_SHOTS)await page.screenshot({path:process.env.RC54_SHOTS+"/review"+width+".png"});
   }
   await region.getByRole("button",{name:"Cancel"}).click();
   assert.deepEqual(actions,["review"]);
   await button("Review Longhorn update").click();
   await button("Apply update").click();
   await region.getByRole("alert").waitFor();
   assert.deepEqual(actions,["review","review","upgrade"]);
  });
}
