import test from "node:test";
import assert from "node:assert/strict";
import { connectedDomains, destinationInput, setupPayload } from "../src/dns-setup-policy.ts";

test("domain selection matches the first exact external profile and retains unmatched profiles", () => {
  const core = { id: "core", zone: "pods", kind: "core", policy: "bootstrap", canReview: true };
  const ready = { id: "web", zone: "lab", kind: "external", status: "ready" };
  const first = { id: "web", zone: "lab" };
  const duplicate = { ...first };
  const other = { id: "web", zone: "other" };
  const profiles = [first, duplicate, other, core];
  const result = connectedDomains([ready, core], { podProfile: "core", profiles });
  assert.equal(result.incomplete, core);
  assert.equal(result.domains.at(-1).profile, first);
  assert.equal(result.domains[0].item, core);
  assert.equal(result.domains[0].profile, undefined);
  assert.deepEqual(result.domains.slice(1, 4).map(d => d.profile), [duplicate, other, core]);
});

test("matching 1,000 destinations avoids a profile scan for every item", () => {
  let reads = 0;
  const profiles = Array.from({ length: 1000 }, (_, n) => ({
    get id() { reads++; return String(n); }, zone: "lab",
  }));
  const items = profiles.map((_, n) => ({id:String(n), kind:"external", status:"ready", zone:"lab"}));
  const result = connectedDomains(items, {profiles});
  assert.equal(result.domains.length, items.length);
  assert.equal(result.domains[999].profile, profiles[999]);
  assert.equal(reads, profiles.length);
});

test("discovery drops stale resolvers and separates rotation from reviewed changes", () => {
  const input = {action:"connect", provider:"unifi", authMethod:"unifi-cloud", resolver:"old", id:"custom"};
  const choice = {id:"one", name:"My site"};
  const next = destinationInput(input, choice, [{id:"unifi-my-site"}], {profiles:[{id:"unifi-my-site-2"}]}, false, false);
  assert.equal(next.id, "unifi-my-site-3");
  assert.equal(next.resolver, undefined);
  assert.equal(next.target, "one");
  assert.equal(destinationInput(input, choice, [], undefined, true, true).id, "custom");
  const fields = {input, draft:input, hint:"", confirm:""};
  assert.equal(setupPayload({...fields,step:"credentials"}).action, "consoles");
  assert.equal(setupPayload({...fields,step:"manager"}).action, "discover");
  assert.throws(() => setupPayload({...fields,step:"zone"}), /check access/);
  const rotate = {...input,action:"rotate"};
  assert.equal(setupPayload({...fields,input:rotate,draft:rotate,step:"credentials"}),rotate);
  const payload = setupPayload({...fields,step:"review",ticket:"bound",confirm:"lab",draft:rotate});
  assert.deepEqual(payload, {...input,ticket:"bound",confirm:"lab"});
});
