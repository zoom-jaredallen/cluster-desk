import { immutable } from "./immutable.mjs";
// VM controls and sample pool responses.

export async function vmTab(page, name) {
  await page
    .getByRole("navigation", { name: "VM sections" })
    .getByRole("link", { name, exact: true })
    .click();
}
export async function inventoryBack(page) {
  await page
    .locator(".vm-detail")
    .getByRole("link", { name: /Virtual machines/ })
    .click();
}
export async function nextVM(page) {
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Review VM", exact: true })
    .click();
}

export const samplePool = immutable({
  name: "workers",
  uid: "pool",
  resourceVersion: "5",
  image: "quay.io/example/guest:1.0",
  architecture: "arm64",
  replicas: 2,
  current: 2,
  ready: 1,
  paused: false,
  manageable: true,
  reason: "",
  conditions: [],
  members: ["workers-0", "workers-1"],
});
