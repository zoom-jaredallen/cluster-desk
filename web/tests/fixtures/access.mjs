import { immutable } from "./immutable.mjs";
// Shared session and VM administration responses.

export async function access(page, role, writeNamespaces = ["lab"]) {
  await page.route("**/api/v1/session", (route) =>
    route.fulfill({
      json: {
        mode: "cluster",
        authenticated: true,
        writable: role !== "viewer",
        uploadConfigured: true,
        username: "operator",
        role,
        writeNamespaces,
      },
    }),
  );
}
export const adminReport = immutable({
  resourceVersion: "14",
  instanceUID: "",
  instanceVersion: "",
  runStrategy: "Halted",
  priorityClassName: "",
  labels: { owner: "ops" },
  annotations: {},
  actions: [],
  editReason: "",
  deleteReason: "",
  ownedDisks: ["root"],
  retainedDisks: ["iso"],
  cascadeReason: "",
  deleteReview: "review-14",
});
export async function administration(page, report = adminReport) {
  const writes = [];
  await page.route(
    /\/vms\/[^/]+\/(administration|pause|resume|restart)$/,
    (route) => {
      const r = route.request();
      if (r.method() === "GET") return route.fulfill({ json: report });
      writes.push({
        path: new URL(r.url()).pathname,
        uid: r.headers()["x-clusterdesk-vm-uid"],
        method: r.method(),
        body: r.postDataJSON(),
      });
      return route.fulfill({ status: r.method() === "PATCH" ? 204 : 202 });
    },
  );
  return writes;
}

export const accountIdentity = (extra) => ({
  mode: "managed",
  authenticated: false,
  writable: false,
  uploadConfigured: false,
  loginURL: "",
  authMethod: "password",
  setupRequired: false,
  writeNamespaces: [],
  ...extra,
});
export const signedInIdentity = immutable(accountIdentity({
  authenticated: true,
  writable: true,
  uploadConfigured: true,
  username: "admin",
  role: "administrator",
  allNamespaceAdmin: true,
}));
