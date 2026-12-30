import assert from "node:assert/strict";
import { fixture } from "./inventory.mjs";

export async function dnsFixture(
  t,
  {
    admin = true,
    writable = true,
    mode = "direct",
    external = false,
    bootstrap = false,
    count = 1,
    conflict = false,
  } = {},
) {
  const { page, vms, calls } = await fixture(t);
  page.setDefaultTimeout(10000);
  const name = "build.pods.home.arpa";
  const destination = {
    id: "lab-dns",
    kind: external ? "external" : "core",
    audience: external ? "private" : "pods",
    zone: "pods.home.arpa",
    mode,
    provider: external ? "webhook" : "CoreDNS",
    status: bootstrap ? "blocked" : "ready",
    message: external ? "Watching all namespaces. Check TXT ownership." : "",
    types: ["A", "AAAA", "CNAME"],
    namespaces: ["lab"],
    policy: bootstrap ? "bootstrap" : external ? "upsert-only" : "",
    canReview: mode !== "observe",
    canLookup: !bootstrap,
  };
  const row = {
    destination: destination.id,
    name,
    type: "A",
    values: ["192.0.2.9"],
    ttl: 300,
    namespace: external ? "lab" : undefined,
    sourceKind: external ? "DNSEndpoint" : "ConfigMap",
    sourceName: external ? "build" : "coredns-custom",
    uid: "source-id",
    revision: "7",
    owner: "Cluster Desk",
    editable: true,
  };
  const requests = [],
    queries = [];
  const logs = [];
  page.on("console", (m) => {
    if (
      ["error", "warning"].includes(m.type()) &&
      !/Failed to load resource|favicon/.test(m.text())
    )
      logs.push(m.text());
  });
  t.after(() => assert.deepEqual(logs, []));
  vms[0].interfaces = [{ name: "lan", address: "192.0.2.50" }];
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({
      json: { mode: "local", authenticated: true, writable, dnsAdmin: admin },
    }),
  );
  const history = [];
  await page.route("**/api/v1/activity?*", (r) => {
    history.push(Object.fromEntries(new URL(r.request().url()).searchParams));
    return r.fulfill({
      json: {
        items: [
          {
            time: "2026-12-01T01:00:00Z",
            actor: "operator",
            namespace: row.namespace,
            resource: row.destination + "/" + row.name,
            requestId: "request-1",
            action: "POST /api/v1/dns/apply",
            status: 202,
          },
        ],
      },
    });
  });
  await page.route("**/api/v1/load-balancers?*", (r) =>
    r.fulfill({
      json: {
        items: [
          {
            namespace: "lab",
            name: "frontend",
            clusterIP: "10.43.1.2",
            addresses: [],
          },
        ],
        warnings: [],
      },
    }),
  );
  await page.route("**/api/v1/dns/**", async (r) => {
    const url = new URL(r.request().url()),
      op = url.pathname.split("/").at(-1);
    if (op === "setup" && r.request().method() === "GET")
      return r.fulfill({ json: { installed: false, choices: [] } });
    if (op === "destinations")
      return r.fulfill({ json: { items: [destination] } });
    if (op === "records") {
      queries.push(url.searchParams);
      const offset = Number(url.searchParams.get("cursor") || 0);
      const items = Array.from(
        { length: Math.min(100, count - offset) },
        (_, i) => ({
          ...row,
          name:
            offset + i === 0
              ? name
              : offset + i === 1
                ? "very-long-service-name-with-multiple-labels.for-mobile-layout-testing.pods.home.arpa"
                : "node-" + (offset + i) + ".pods.home.arpa",
        }),
      );
      return r.fulfill({
        json: {
          items,
          warnings: [],
          next: offset + 100 < count ? String(offset + 100) : "",
        },
      });
    }
    assert.equal(r.request().headers()["x-clusterdesk-request"], "1");
    const body = r.request().postDataJSON();
    requests.push({ op, body });
    if (op === "lookup")
      return r.fulfill({
        json: {
          ...body,
          status: "answer",
          values: row.values,
          ttl: 300,
          resolver: "Cluster DNS",
          observedAt: new Date().toISOString(),
        },
      });
    if (op === "review")
      return r.fulfill({
        json: {
          mode,
          summary: "Proposed DNS change",
          before: "Old source",
          after: "New source",
          confirm: body.action === "delete" ? body.name : "",
          ...(mode === "git"
            ? {
                fragment: "data: managed keys",
                gitURL: bootstrap ? undefined : "https://git.example.test/dns",
              }
            : { ticket: "review-" + row.revision }),
        },
      });
    if (op === "apply" && conflict && row.revision === "7") {
      row.revision = "8";
      return r.fulfill({
        status: 409,
        json: { message: "Refresh this source." },
      });
    }
    if (op === "apply")
      return r.fulfill({ json: { message: "Source saved." } });
    throw Error("Unexpected DNS request");
  });
  return { page, name, row, queries, requests, calls, history };
}
