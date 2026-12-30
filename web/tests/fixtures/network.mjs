import { fixture } from "./inventory.mjs";
import { access } from "./access.mjs";

export async function networkFixture(t, role = "administrator") {
  const { page } = await fixture(t);
  await access(page, role);
  const issuer = {
    kind: "Issuer",
    name: "private",
    namespace: "lab",
    group: "cert-manager.io",
  };
  const issuerStatus = { reference: issuer, state: "ready" };
  const certificate = {
    name: "leaf",
    namespace: "lab",
    uid: "cert-id",
    status: "ready",
    issuer,
    issuerStatus,
    conditions: [],
    source: "clusterDesk",
    renewal: "scheduled",
    secretName: "tls-leaf",
    dnsNames: ["web.example.test"],
  };
  const ingress = {
    name: "front",
    namespace: "lab",
    uid: "route-id",
    version: "5",
    className: "traefik",
    managed: true,
    withdrawing: false,
    addresses: [],
    certificate: "leaf",
    tls: [{ hosts: certificate.dnsNames, secret: certificate.secretName }],
    rules: [
      {
        host: certificate.dnsNames[0],
        path: "/",
        pathType: "Prefix",
        service: "web",
        port: 80,
        portName: "",
        diagnostic: "2 / 2 endpoints ready",
      },
    ],
  };
  const writes = [];
  const reply = (path, json) =>
    page.route("**/api/v1/" + path, (r) => r.fulfill({ json }));
  await reply("capabilities*", {
    modules: ["workloads", "certificates"],
    features: ["workloads", "certificates"],
  });
  await reply("certificates?*", { state: "available", items: [] });
  await reply("ingresses?*", { items: [ingress] });
  const ns = "namespaces/lab/";
  await reply(ns + "certificate-issuers", {
    issuers: { state: "available", items: [issuerStatus] },
    clusterIssuers: { state: "denied", items: [] },
  });
  await reply(ns + "certificates/leaf", certificate);
  await reply(ns + "pki/certificates/*/trace?*", { items: [], warnings: [] });
  await reply(ns + "ingresses/front", ingress);
  await reply(ns + "ingress-options", {
    classes: [
      {
        name: "traefik",
        default: true,
        controller: "traefik.io/ingress-controller",
      },
    ],
    services: [{ name: "web", ports: [{ name: "http", port: 80 }] }],
    warnings: [],
    certificateEnabled: true,
  });
  for (const resource of ["certificates", "ingresses"]) {
    await page.route("**/api/v1/" + ns + resource, (r) => {
      const body = r.request().postDataJSON();
      writes.push({
        body,
        header: r.request().headers()["x-clusterdesk-request"],
      });
      const reviewed = !!(body.token || body.confirm);
      const receipt = {
        token: "review-" + resource,
        expires: Math.floor(Date.now() / 1000) + 180,
      };
      return resource === "certificates"
        ? r.fulfill({
            status: reviewed ? 202 : 200,
            json: {
              ...receipt,
              certificate,
              state: reviewed ? "accepted" : "review",
            },
          })
        : r.fulfill({
            json: { ...receipt, ingress, warnings: [], applied: reviewed },
          });
    });
  }
  return { page, writes, reply, certificate, ingress };
}

export function sampleService() {
  return {
    namespace: "lab",
    name: "web",
    uid: "one",
    version: "1",
    type: "ClusterIP",
    clusterIP: "10.1.1.1",
    addresses: [],
    ports: [{ name: "http", protocol: "TCP", port: 80, target: "8080" }],
    kind: "VirtualMachinePool",
    target: "workers",
    owner: "Cluster Desk",
    status: "Endpoints ready",
    ready: 1,
    total: 1,
    known: true,
    managed: true,
    editable: true,
    reason: "",
    affinity: "None",
    traffic: "",
    selector: {},
    labels: {},
    note: "",
    manifest: "",
    events: [],
    warnings: [],
    backends: [],
  };
}
