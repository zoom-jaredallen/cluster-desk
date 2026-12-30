import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { base } from "../fixtures/runtime.mjs";
import { storageFixture } from "../fixtures/storage.mjs";
import { checkViewport } from "../fixtures/viewport.mjs";

export default function register() {
  test("image-deployment advanced YAML, image-registry drift and private-templates rebinding", async t => {
    const {page, reply}=await storageFixture(t);
    page.setDefaultTimeout(4000);
    const errors=[];
    page.on("pageerror",e=>errors.push(e.message));
    const pin=(v)=>"sha256:"+v.repeat(64);
    const image="registry.example/team/notes";
    await reply("namespaces/lab/image-registries*", {items:[{id:"lab",host:"registry.example",repository:"team/notes",credentials:"anonymous"}]});
    await reply("namespaces/lab/image-registries/lab/tags*", {tags:["stable","1.7"]});
    await reply("private-templates*", {persistent:false,items:[]});
    await reply("storage/classes", {state:"available",items:[{name:"fast",isDefault:true}]});
    await reply("storage/claims*", {state:"available",items:[{namespace:"lab",name:"notes-data",storageClass:"fast",phase:"Bound",accessModes:["ReadWriteMany"]}]});
    await reply("namespaces/lab/operations/capacity/preview",{outcome:"estimated",placed:2,additional:2,findings:[]});
    let tag="a", writes=0;
    await page.route("**/api/v1/namespaces/lab/images/resolve", r=>r.fulfill({json:{digest:pin(tag),image:image+"@"+pin(tag),platforms:["arm64","amd64"],state:"partial",consumers:[],cachedOn:[],warnings:["Partial cache inventory"],observedAt:new Date().toISOString()}}));
    await page.route("**/api/v1/namespaces/lab/image-deployments/*", r=>{
      const body=r.request().postDataJSON();
      if(!body)return r.fulfill({status:404,json:{message:"No current receipt."}});
      if(r.request().url().endsWith("/apply"))writes++;
      return r.fulfill({json:{state:writes?"verified":"reviewed",requestId:body.requestId,reviewId:"reviewed",name:body.draft.name,namespace:"lab",message:writes?"Private endpoints ready":"Ready for review",effects:["Create a Deployment"],warnings:[]}});
    });
    await page.goto(base+"/#/deploy?namespace=lab");
    const ui=page.locator(".image-studio");
    const click=name=>ui.getByRole("button",{name,exact:true}).first().click();
    await click("Images");
    await click("stable");
    await click("Use in deployment");
    assert.equal(await ui.getByLabel("Container image",{exact:true}).inputValue(),image+":stable");
    await click("Inspect image");
    await ui.getByText("Partial cache inventory").first().waitFor();
    async function layouts(state) {
      for (const width of [390, 1440, 2560, 5120, 320]) {
        await page.setViewportSize({width,height:width>2000?1500:900});
        await page.evaluate(async()=>{await document.fonts.ready;window.scrollTo(0,0);await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)))});
        if(process.env.DESK_IMAGE_SHOTS)await page.screenshot({animations:"disabled",path:process.env.DESK_IMAGE_SHOTS+"/next-"+state+width+".png"});
        await checkViewport(page);
      }
      await page.setViewportSize({width:1280,height:900});
    }
    await layouts("guided");
    await page.emulateMedia({colorScheme:"dark"});
    await click("Advanced YAML");
    await layouts("advanced");
    await page.emulateMedia({colorScheme:"light"});
    const editor=ui.getByRole("textbox",{name:"Deployment YAML"});
    const yaml=await editor.inputValue();
    await editor.fill(yaml.replace("replicas: 1","replicas: 2"));
    await click("Guided");
    assert.equal(await ui.getByLabel("Replicas",{exact:true}).inputValue(),"2");
    await click("Review deployment");
    await ui.getByRole("button",{name:"Deploy to lab"}).waitFor();
    tag="b";
    await click("Deploy to lab");
    await ui.getByText(/image changed/i).first().waitFor();
    assert.equal(writes,0);
    await click("Review new digest");
    // A change during final server validation rejects the request before a receipt exists.
    await page.route("**/image-deployments/apply", r=>r.fulfill({status:409,json:{message:"The reviewed version changed."}}), {times:1});
    await click("Deploy to lab");
    await click("Refresh receipt");
    await ui.getByText(/No current receipt/).waitFor();
    assert.equal(await ui.getByLabel("Replicas",{exact:true}).inputValue(),"2");
    assert.equal(writes,0);
    await click("Review deployment");
    await click("Deploy to lab");
    await ui.getByText("Private endpoints ready").first().waitFor();
    assert.equal(writes,1);
    assert.deepEqual(errors,[]);
  });

  async function templateBrowser(t) {
    const { page, reply } = await storageFixture(t);
    await reply("session", {
      mode: "managed", role: "administrator", authenticated: true,
      writable: true, writeNamespaces: ["lab", "studio"],
    });
    await reply("namespaces/*/image-registries*", { items: [] });
    await reply("storage/classes", { state: "available", items: [{ name: "fast", isDefault: true }] });
    await reply("storage/claims*", {
      state: "available",
      items: ["lab", "studio"].map(namespace => ({
        name: namespace + "-data", namespace, phase: "Bound", storageClass: "fast",
        accessModes: ["ReadWriteMany"],
      })),
    });
    await reply("namespaces/*/operations/capacity/preview", {
      outcome: "estimated", additional: 1, placed: 1, findings: [],
    });
    const deployments = [];
    await page.route("**/api/v1/namespaces/*/image-deployments/*", route => {
      const body = route.request().postDataJSON();
      deployments.push({ path: new URL(route.request().url()).pathname, body });
      return route.fulfill({ json: {
        state: "reviewed", requestId: body.requestId, reviewId: "new-review",
        name: body.draft.name, namespace: body.draft.namespace, message: "Review private creation",
      } });
    });
    const ui = page.locator(".image-studio");
    const button = name => ui.getByRole("button", { name, exact: true });
    const field = name => ui.getByLabel(name, { exact: true });
    const image = "registry.example/team/notes@sha256:" + "a".repeat(64);
    return { page, reply, ui, button, field, image, deployments };
  }

  test("private-templates save only portable settings and rebind a prior revision before deployment", async t => {
    const { page, ui, button, field, image, deployments } = await templateBrowser(t);
    const versions = [], writes = [], reads = [];
    let archived = false, revoked = false;
    await page.route("**/api/v1/private-templates**", route => {
      const request = route.request();
      const path = new URL(request.url()).pathname;
      const send = json => route.fulfill({ json });
      if (request.method() === "GET") {
        if (!path.includes("/versions/"))
          return send({ persistent: true, items: archived ? [] : versions.slice(-1) });
        const revision = Number(path.split("/").at(-1));
        reads.push(revision);
        if (revoked) return route.fulfill({ status: 404, json: { message: "Template version unavailable." } });
        return send(versions[revision - 1]);
      }
      const body = request.postDataJSON();
      const apply = path.endsWith("/apply");
      writes.push({ apply, body });
      const item = {
        ...versions.at(-1), id: body.id, owner: "alice", owned: true,
        revision: versions.length + 1, schemaVersion: 1,
        defaults: body.defaults ?? versions.at(-1)?.defaults,
        description: body.description ?? versions.at(-1)?.description,
      };
      if (apply) {
        if (body.action === "archive") archived = true;
        else versions.push(item);
      }
      return send({ item, reviewId: "review-" + item.revision, message: "Template " + body.action + (apply ? " complete" : " reviewed") });
    });
    await page.goto(base + "/#/deploy?namespace=lab");
    await field("Container image").fill(image);
    await ui.locator("summary").filter({ hasText: "Configuration" }).click();
    await field("Image pull Secret").fill("planted-pull");
    await button("Add environment reference").click();
    await field("Variable name").fill("DB_PASSWORD");
    await ui.getByRole("combobox", { name: "Reference" }).selectOption("Secret");
    await field("Secret name").fill("planted-source");
    await field("Key").fill("planted-key");
    await ui.locator("summary").filter({ hasText: "Storage" }).click();
    await button("Mount existing claim").click();
    await field("Existing claim").fill("lab-data");
    await ui.locator("summary").filter({ hasText: "Networking and health" }).click();
    await field("Create a private ClusterIP Service").check();
    await field("Planned HTTPS hostname").fill("planted.example.org");
    await button("Save as private template").click();
    await field("Template name").fill("notes");
    await field("Description").fill("Original release");
    await button("Review new template").click();
    assert.equal(versions.length, 0);
    await button("Confirm create").click();
    await ui.getByText("Template create complete").waitFor();
    assert.doesNotMatch(JSON.stringify(writes), /planted|lab-data|"lab"/);
    assert.deepEqual(versions[0].defaults.variables, [{ name: "DB_PASSWORD", kind: "Secret" }]);
    assert.equal(versions[0].defaults.requiresPullSecret, true);
    assert.equal(versions[0].defaults.askHostname, true);
    assert.equal(versions[0].defaults.servicePort, 80);
    await button("Back to draft").click();
    await ui.locator("summary").filter({ hasText: "Resources and placement" }).click();
    await field("Replicas").fill("2");
    await button("Save as private template").click();
    const row = ui.getByRole("button", { name: /notes · alice/ });
    await row.click();
    await button("Review new revision").click();
    await button("Confirm revise").click();
    await ui.getByText("Template revise complete").waitFor();
    assert.deepEqual(versions.map(v => v.defaults.replicas), [1, 2]);
    await button("Back to draft").click();
    await ui.getByRole("combobox", { name: "Namespace" }).selectOption("studio");
    await page.setViewportSize({ width: 390, height: 844 });
    await button("Private templates").press("Enter");
    await row.press("Enter");
    await ui.getByRole("combobox", { name: "Revision" }).press("1");
    await ui.getByText(/Changed since revision 1 .*replicas/).waitFor();
    await checkViewport(page);
    revoked = true;
    await button("Use template").press("Enter");
    await ui.getByText("Template version unavailable.").waitFor();
    assert.equal(deployments.length, 0);
    revoked = false;
    await button("Use template").press("Enter");
    await ui.getByText(/Fresh draft/).waitFor();
    assert.equal(await ui.getByRole("combobox", { name: "Namespace" }).inputValue(), "studio");
    assert.equal(await field("Replicas").inputValue(), "1");
    for (const name of ["Existing claim", "Secret name", "Key", "Planned HTTPS hostname"])
      assert.equal(await field(name).inputValue(), "");
    const pull = ui.getByLabel(/Image pull Secret/);
    assert.equal(await pull.inputValue(), "");
    await button("Review deployment").press("Enter");
    await ui.getByText(/Choose a new image pull Secret/).waitFor();
    assert.equal(deployments.length, 0);
    assert.equal(await field("Variable name").inputValue(), "DB_PASSWORD");
    await pull.fill("studio-pull");
    await field("Existing claim").fill("studio-data");
    await field("Secret name").fill("studio-source");
    await field("Key").fill("password");
    const beforeReview = reads.length;
    await button("Review deployment").click();
    await button("Deploy to studio").waitFor();
    assert.deepEqual(reads.slice(beforeReview), [1]);
    assert.equal(deployments.length, 1);
    const { path, body } = deployments[0];
    assert.equal(path, "/api/v1/namespaces/studio/image-deployments/review");
    assert.equal(body.action, "create");
    assert.equal(body.draft.namespace, "studio");
    assert.equal(body.draft.pullSecret, "studio-pull");
    assert.equal(body.draft.environment[0].source, "studio-source");
    assert.equal(body.draft.mounts[0].claim, "studio-data");
    assert.equal(body.draft.servicePort, 80);
    assert.doesNotMatch(JSON.stringify(body), /planted|lab-data|reviewId|confirm/);
    revoked = true;
    await button("Deploy to studio").click();
    await ui.getByText("Template version unavailable.").waitFor();
    assert.equal(deployments.length, 1);
    revoked = false;
    await button("Back").click();
    await button("Private templates").click();
    await row.click();
    await button("Review archive").click();
    await button("Confirm archive").press("Enter");
    await ui.getByText("Template archive complete").waitFor();
    await row.waitFor({ state: "detached" });
    assert.equal(deployments.length, 1);
    assert.deepEqual(writes.map(({ apply, body }) => [body.action, body.expectedRevision, apply]), [
      ["create", 0, false], ["create", 0, true], ["revise", 1, false],
      ["revise", 1, true], ["archive", 2, false], ["archive", 2, true],
    ]);
    for (let n = 0; n < writes.length; n += 2) {
      const review = writes[n].body;
      assert.deepEqual(writes[n + 1].body, {
        ...review, confirm: "notes", reviewId: "review-" + (review.expectedRevision + 1),
      });
    }
  });

  test("private-templates file mode rejects unsafe imports while preserving the draft and portable export", async t => {
    const { page, reply, ui, button, field, image, deployments } = await templateBrowser(t);
    await reply("private-templates*", { persistent: false, items: [] });
    const changes = [];
    page.on("request", request => {
      if (request.method() !== "GET" && request.url().includes("/private-templates")) changes.push(request.url());
    });
    await page.emulateMedia({ colorScheme: "dark" });
    await page.setViewportSize({ width: 320, height: 720 });
    await page.goto(base + "/#/deploy?namespace=lab");
    await field("Container image").fill(image);
    await field("Workload name").fill("planted-name");
    await ui.locator("summary").filter({ hasText: "Configuration" }).click();
    await field("Image pull Secret").fill("planted-secret");
    await button("Save as private template").press("Enter");
    await ui.getByText(/File mode/).waitFor();
    await checkViewport(page);
    assert.equal(await button("Review new template").count(), 0);
    const downloading = page.waitForEvent("download");
    await button("Export template").press("Enter");
    const download = await downloading;
    const text = await readFile(await download.path(), "utf8");
    assert.doesNotMatch(text, /planted|"lab"/);
    const file = JSON.parse(text);
    assert.equal(file.schemaVersion, 1);
    assert.equal(file.defaults.requiresPullSecret, true);
    const upload = value => field("Import template file").setInputFiles({
      name: "template.json", mimeType: "application/json", buffer: Buffer.from(JSON.stringify(value)),
    });
    await upload({ ...file, schemaVersion: 2 });
    await ui.getByText(/Choose a version 1 template/).waitFor();
    await button("Back to draft").press("Enter");
    assert.equal(await field("Workload name").inputValue(), "planted-name");
    assert.equal(await field("Image pull Secret").inputValue(), "planted-secret");
    await button("Private templates").press("Enter");
    await upload({ ...file, defaults: { ...file.defaults, pullSecret: "planted-hidden" } });
    await ui.getByText(/Choose a version 1 template/).waitFor();
    assert.doesNotMatch(await ui.innerText(), /planted-hidden/);
    await upload(file);
    await ui.getByText(/Fresh draft/).waitFor();
    assert.equal(await field("Container image").inputValue(), image);
    assert.equal(await ui.getByLabel(/Image pull Secret/).inputValue(), "");
    assert.equal(await field("Workload name").inputValue(), "notes");
    assert.deepEqual(changes, []);
    assert.deepEqual(deployments, []);
  });
}
