import { immutable } from "./immutable.mjs";
import { fixture } from "./inventory.mjs";

export const storageReview = immutable({
  uid: "disk-root",
  resourceVersion: "17",
  claimUid: "claim",
  claimVersion: "8",
  requestedGiB: 24,
  minimumExpansionGiB: 25,
  requested: "24Gi",
  allocated: "24Gi",
  className: "longhorn",
  volumeMode: "Filesystem",
});

export async function storageFixture(
  t,
  role = "administrator",
  clusterWritable = true,
) {
  const { page } = await fixture(t);
  const reply = (path, json) =>
    page.route("**/api/v1/" + path, (r) => r.fulfill({ json }));
  await reply("session", {
    mode: "managed",
    authenticated: true,
    role,
    writable: role !== "viewer",
    writeNamespaces: ["lab"],
    storageClusterAdmin: clusterWritable && role === "administrator",
  });
  await reply("capabilities*", {
    modules: ["workloads"],
    features: ["workloads"],
  });
  return { page, reply };
}

export async function deskBrowser(t, admin = true, remote) {
  const { page } = await fixture(t);
  let profile = { revision: "0", columns: [], views: [], favourites: [] },
    tasks = [],
    writes = 0;
  const policy = {
    revision: "1",
    activityDays: 90,
    taskDays: 30,
    backupDays: 7,
    scheduled: false,
    schedule: "0 2 * * *",
  };
  await page.route("**/api/v1/session", (r) =>
    r.fulfill({
      json: {
        mode: "local",
        authenticated: true,
        writable: admin,
        preferences: true,
        profileID: "demo",
        applicationAdmin: admin,
        backgroundPower: admin,
        persistentState: true,
      },
    }),
  );
  await page.route("**/api/v1/desk/**", (r) => {
    const req = r.request(),
      url = new URL(req.url()).pathname.split("/desk/")[1],
      send = (json) => r.fulfill({ json });
    if (url === "workspaces") return r.fallback();
    if (url === "profile") {
      if (req.method() === "PUT")
        profile = { ...req.postDataJSON(), revision: "2" };
      return send(profile);
    }
    if (url === "tasks") {
      if (req.method() === "POST") {
        writes++;
        const b = req.postDataJSON();
        tasks = b.targets.map((v, i) => ({
          ...v,
          id: String(i),
          action: b.action,
          at: Date.now(),
          state: "Queued",
        }));
      }
      return send({ items: tasks });
    }
    if (url === "remote" && remote) {
      remote.policy = req.postDataJSON();
      return send(remote.policy);
    }
    if (url === "remote/verify" && remote) {
      remote.error = "Test restore failed. Check the recovery key.";
      return send({ message: "Verification queued." });
    }
    if (url === "settings")
      return send({
        remote,
        driver: "bbolt",
        schema: "1",
        bytes: 65536,
        profiles: 1,
        tasks: 2,
        activity: 34,
        keyReady: true,
        policy,
        lastBackup: "",
        backupError: "",
        backups: [],
      });
    if (url === "restore/review")
      return send({
        ticket: "review",
        profiles: 1,
        tasks: 2,
        activity: 3,
        created: "2026-12-06T00:00:00Z",
        policy,
      });
    if (url === "check")
      return send({ message: "Storage integrity check passed." });
    return r.fulfill({ status: 404, json: { message: "Unexpected request" } });
  });
  return { page, writes: () => writes };
}
