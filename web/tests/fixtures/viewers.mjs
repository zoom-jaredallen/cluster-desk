import { immutable } from "./immutable.mjs";
import { readFile } from "node:fs/promises";
import { base } from "./runtime.mjs";

export const extensionPermission = immutable({
  group: "velero.io",
  version: "v1",
  resource: "backups",
  kind: "Backup",
  verb: "list",
  columns: { Phase: ".status.phase" },
});
export const extensionCurrent = immutable({
  name: "backups",
  version: "1.0.0",
  apiVersion: "clusterdesk.local/v2",
  digest: "4".repeat(64),
  verified: true,
  enabled: true,
  permissions: [extensionPermission],
});
export const extensionCandidate = immutable({
  ...extensionCurrent,
  version: "1.1.0",
  digest: "7".repeat(64),
  permissions: [
    {
      ...extensionPermission,
      columns: { Phase: ".status.phase", Errors: ".status.errors" },
    },
  ],
});
export const extensionSigner = "8".repeat(64);
export const extensionRevision = "a".repeat(64);
export const extensionTarget = "b".repeat(64);
export const extensionManifest =
  '{ "name": "backups", "description": "Sauvegardes — lab" }\r\n';
export const extensionSignature = Buffer.alloc(64, 42).toString("base64") + "\r\n";
export const extensionConfigMap =
  '{ "kind": "ConfigMap", "immutable": true, "metadata": {"name":"clusterdesk-viewers-fixture"} }\n';
export const extensionValues = '{"modulesConfigMap":"clusterdesk-viewers-fixture"}\n';
export const extensionInventory = immutable({
  revision: extensionRevision,
  signer: extensionSigner,
  canReview: true,
  items: [extensionCurrent],
});
export const extensionPlan = immutable({
  action: "upgrade",
  revision: extensionTarget,
  signer: extensionSigner,
  current: extensionCurrent,
  candidate: extensionCandidate,
  added: extensionCandidate.permissions,
  removed: extensionCurrent.permissions,
  retained: ["snapshots"],
  configMap: extensionConfigMap,
  values: extensionValues,
  warnings: ["Review startup compatibility"],
});

export async function openViewers(page) {
  await page.goto(base + "/#/marketplace");
  await page.getByRole("button", { name: "Resource viewers" }).press("Enter");
}

export async function chooseSignedFiles(
  page,
  manifest = extensionManifest,
  signature = extensionSignature,
) {
  await page.getByLabel("Signed manifest").setInputFiles({
    name: "backups.json",
    mimeType: "application/json",
    buffer: Buffer.from(manifest),
  });
  await page.getByLabel("Detached signature").setInputFiles({
    name: "backups.json.sig",
    mimeType: "text/plain",
    buffer: Buffer.from(signature),
  });
}

export async function downloadContents(page, name) {
  const pending = page.waitForEvent("download");
  await page.getByRole("button", { name }).click();
  const download = await pending;
  return readFile(await download.path(), "utf8");
}
