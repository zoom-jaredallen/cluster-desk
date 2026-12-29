import { useVisibleRefresh } from "./use-visible-refresh";
import { applicationName } from "./brand";
import { Library } from "./desk-navigation";
import { GitSettings } from "./git-vm";
import { ConsoleUpdates } from "./console-updates";
import { RefreshCw, GitBranch } from "lucide-react";
import { lazy, Suspense, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import {
  Palette,
  Archive,
  Database,
  Download,
  History,
  ShieldCheck,
  SlidersHorizontal,
  Star,
  Upload,
  Trash2,
} from "lucide-react";
import type {
  Identity,
  DeskStatus,
  RemotePolicy,
  RemoteStatus,
  DeskPolicy,
  DeskBackup,
  DeskResult,
  RestoreReview,
  PowerTasks,
  DeskProfile,
} from "./api/generated";
import { DeskResponseError, deskRequest, useProfile } from "./desk-profile";
import { Drawer, PageActions } from "./components";
import { RowTable, useRows } from "./resource-table";
import { useData } from "./use-data";
import { guestURL } from "./vm-route";
import { defaults, settings } from "./connection-settings";
import { AppearanceSettings } from "./appearance";
import "./desk-settings.css";

const AppearanceAdmin = lazy(() => import("./appearance-admin"));
const size = (n: number) =>
  n < 1024
    ? n + " B"
    : n < 1048576
      ? (n / 1024).toFixed(1) + " KiB"
      : (n / 1048576).toFixed(1) + " MiB";
const stamp = (s: string) => (s ? new Date(s).toLocaleString() : "Never");
function Line({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="ds-line">
      <strong>{label}</strong>
      <div>{children}</div>
    </div>
  );
}
function legacy(actor: string): Partial<DeskProfile> | undefined {
  try {
    const key = "clusterdesk.views." + actor;
    const get = (k: string) => JSON.parse(localStorage.getItem(k) || "null");
    const views = get(key),
      columns = get(key + ".columns");
    if (
      ![
        key,
        key + ".columns",
        "clusterdesk.vm.dark",
        "clusterdesk.vm.tree",
        "clusterdesk.vm.dense",
        "clusterdesk.console.v1",
      ].some((k) => localStorage.getItem(k) !== null)
    )
      return;
    const dark = get("clusterdesk.vm.dark");
    return {
      views: views ?? [],
      columns: columns ?? [],
      ...(typeof dark === "boolean"
        ? { dark, theme: dark ? "dark" : "light" }
        : {}),
      dense: get("clusterdesk.vm.dense") ?? false,
      tree: get("clusterdesk.vm.tree") ?? false,
      console: settings(),
    };
  } catch {
    return;
  }
}
function Personal({ identity }: { identity: Identity }) {
  const { profile: p, change, pending, blocked } = useProfile(),
    [importing, show] = useState(false);
  const old = legacy(identity.username || identity.mode || "local");
  if (!p) return <p>Personal preferences are unavailable.</p>;
  const display = p.console ?? defaults;
  return (
    <>
      <div className="ds-heading">
        <h2>My workspace</h2>
        <span role="status">
          {blocked
            ? "Preferences not saved"
            : pending
            ? "Saving…"
            : identity.persistentState
              ? "Saved across sessions"
              : "Held in server memory until restart"}
        </span>
      </div>
      <fieldset className="ds-sheet" disabled={blocked} aria-label="Workspace preferences">
        <Line label="Appearance">
          <AppearanceSettings />
        </Line>
        <Line label="Virtual machines">
          <div className="ds-checks">
            {(["dense", "tree"] as const).map((k) => (
              <label key={k}>
                <input
                  type="checkbox"
                  checked={p[k] ?? false}
                  onChange={(e) => change({ [k]: e.target.checked })}
                />
                {
                  {
                    dense: "Compact inventory rows",
                    tree: "Show inventory explorer",
                  }[k]
                }
              </label>
            ))}
          </div>
        </Line>
        <Line label="Graphical console">
          <div className="ds-inline">
            {(["quality", "compression"] as const).map((k) => (
              <label key={k}>
                {k === "quality" ? "Image quality" : "Compression"}
                <select
                  value={display[k]}
                  onChange={(e) =>
                    change({
                      console: { ...display, [k]: Number(e.target.value) },
                    })
                  }
                >
                  {Array.from({ length: 10 }, (_, i) => (
                    <option key={i}>{i}</option>
                  ))}
                </select>
              </label>
            ))}
            <label>
              <input
                type="checkbox"
                checked={display.scale}
                onChange={(e) =>
                  change({ console: { ...display, scale: e.target.checked } })
                }
              />
              Scale to fit
            </label>
          </div>
        </Line>
        <Line label="Saved VM views">
          {p.views.length ? (
            p.views.map((v) => (
              <div className="ds-link" key={v.name}>
                <a href={v.url}>{v.name}</a>
                <button
                  aria-label={"Remove view " + v.name}
                  onClick={() =>
                    change({ views: p.views.filter((x) => x !== v) })
                  }
                >
                  <Trash2 size={15} />
                </button>
              </div>
            ))
          ) : (
            <span>
              Save filters and columns under{" "}
              <a href="#/vms">Virtual machines</a> → Views.
            </span>
          )}
        </Line>
        {old && (
          <Line label="Previous browser settings">
            <button onClick={() => show(true)}>
              Import browser preferences
            </button>
          </Line>
        )}
      </fieldset>
      <div className="ds-heading">
        <h2>Favourites</h2>
      </div>
      <Library />
      {old && importing && (
        <Drawer
          title="Import browser preferences"
          onClose={() => show(false)}
          footer={
            <button
              className="primary"
              disabled={blocked}
              onClick={() => {
                change(old);
                show(false);
              }}
            >
              Replace preferences
            </button>
          }
        >
          <p>
            This replaces your VM display, console defaults, columns and saved
            views with settings from this browser. Check that these views are
            yours on a shared device. Favourites stay unchanged.
          </p>
          <strong>{old.views?.length} saved views</strong>
          {old.views?.map((v) => (
            <p key={v.name}>{v.name}</p>
          ))}
        </Drawer>
      )}
    </>
  );
}
function Tasks({ revision }: { revision: number }) {
  const [tick, set] = useState(0),
    r = useData<PowerTasks>("/api/v1/desk/tasks", revision + tick);
  const running = r.data?.items.some((t) =>
    ["Queued", "Sending", "Requested"].includes(t.state),
  );
  useVisibleRefresh(running ? 5000 : 0, () => set(x => x + 1));
  const view = useRows({
    name: "power tasks",
    rows: r.data?.items ?? [],
    initialOrder: "at:desc",
    alwaysOrder: true,
    placeholder: "Search VM, namespace or task ID…",
    extra: (t) => [t.id, t.reason ?? ""],
    facets: [
      {
        key: "state",
        label: "Task state",
        all: "All states",
        value: (t) => t.state,
      },
    ],
    columns: [
      {
        key: "at",
        label: "Submitted",
        value: (t) => new Date(t.at).toLocaleString(),
        sort: (t) => t.at,
      },
      {
        key: "vm",
        label: "Virtual machine",
        value: (t) => t.namespace + "/" + t.name,
        render: (t) => (
          <a
            href={guestURL(
              t,
              "Events",
              false,
              new URLSearchParams({ namespace: t.namespace }),
            )}
          >
            {t.namespace}/{t.name}
          </a>
        ),
      },
      { key: "action", label: "Action", value: (t) => t.action },
      {
        key: "state",
        label: "Outcome",
        value: (t) => t.state,
        render: (t) => (
          <>
            <strong>{t.state}</strong>
            {t.reason && <p>{t.reason}</p>}
          </>
        ),
      },
      {
        key: "id",
        label: "Task ID",
        value: (t) => t.id,
        render: (t) => (
          <details>
            <summary>Details</summary>
            <code>{t.id}</code>
          </details>
        ),
      },
    ],
  });
  return (
    <>
      <div className="ds-heading">
        <h2>My VM operations</h2>
      </div>
      <p>
        Requested means KubeVirt accepted the operation. Observed means Cluster
        Desk saw the target state. Check the guest before repeating an unknown
        request.
      </p>
      {r.error ? (
        <p role="alert">{r.error}</p>
      ) : r.busy && !r.data ? (
        <p>Reading tasks…</p>
      ) : (
        <RowTable
          view={view}
          rowKey={(t) => t.id}
          empty="No power requests in your retained history."
        />
      )}
    </>
  );
}
function Archives({
  rows,
  remote = false,
}: {
  rows: DeskBackup[];
  remote?: boolean;
}) {
  const view = useRows({
    name: remote ? "remote-backups" : "backups",
    rows,
    initialOrder: "created:desc",
    alwaysOrder: true,
    placeholder: "Search backup files…",
    columns: [
      {
        key: "created",
        label: "Created",
        value: (x) => stamp(x.created),
        sort: (x) => x.created,
      },
      {
        key: "name",
        label: "Encrypted archive",
        value: (x) => x.name,
        render: (x) => (
          <details>
            <summary>Archive · {x.name.slice(-14, -6)}</summary>
            <code>{x.name}</code>
          </details>
        ),
      },
      {
        key: "size",
        label: "Size",
        value: (x) => size(x.bytes),
        sort: (x) => x.bytes,
      },
      {
        key: "download",
        label: "Download",
        value: () => "Download",
        render: (x) => (
          <a
            className="ds-download"
            download
            href={
              "/api/v1/desk/" +
              (remote ? "remote/" : "backups/") +
              encodeURIComponent(x.name)
            }
          >
            <Download size={15} />
            Download
          </a>
        ),
      },
    ],
  });
  return (
    <RowTable
      view={view}
      rowKey={(x) => x.name}
      empty={
        remote
          ? "No remote archives listed. Create a backup or run Verify now to sync."
          : "No retained archives. Create a backup or enable a schedule."
      }
    />
  );
}
function RemoteStorage({
  remote,
  refresh,
}: {
  remote: RemoteStatus;
  refresh: () => void;
}) {
  const [draft, edit] = useState<RemotePolicy>(),
    [busy, setBusy] = useState(false),
    [error, fail] = useState(""),
    [notice, say] = useState("");
  const running = busy || remote.busy;
  const valid =
    !!draft &&
    Number.isInteger(draft.retentionDays) &&
    draft.retentionDays >= 1 &&
    draft.retentionDays <= 3650 &&
    Number.isInteger(draft.verifyDays) &&
    draft.verifyDays >= 1 &&
    draft.verifyDays <= 90;
  async function submit(policy?: RemotePolicy) {
    setBusy(true);
    fail("");
    say("");
    try {
      if (policy) {
        await deskRequest("remote", "PUT", policy);
        edit(undefined);
        say("Remote policy saved.");
      } else {
        await deskRequest("remote/verify", "POST");
        say("Restore check requested. The result appears below.");
      }
      refresh();
    } catch (e) {
      fail(String(e));
    } finally {
      setBusy(false);
    }
  }
  const warning = error && <p role="alert">{error}</p>;
  return (
    <>
      <div className="ds-heading">
        <h2>Off-cluster storage</h2>
        <div className="ds-tools">
          <button
            disabled={running}
            onClick={() => {
              fail("");
              edit({ ...remote.policy });
            }}
          >
            Edit remote policy
          </button>
          <button disabled={running} onClick={() => submit()}>
            <ShieldCheck size={16} />
            {remote.busy ? "Checking…" : "Verify now"}
          </button>
        </div>
      </div>
      {!draft && warning}
      {notice && (
        <p role="status" className="notice">
          {notice}
        </p>
      )}
      {remote.error && (
        <p role="alert">
          {remote.error} The archive list reflects the last successful listing.
        </p>
      )}
      <div className="ds-sheet">
        <Line label="S3 destination">
          <code>{remote.destination}</code>
          <small className="ds-caption">
            Last inventory check · {stamp(remote.checkedAt)}
          </small>
        </Line>
        <Line label="Last successful restore">
          {remote.verifiedAt ? (
            <>
              <span className="ds-proof">
                <ShieldCheck size={17} />
                {stamp(remote.verifiedAt)}
              </span>
              <small className="ds-caption">
                Archive {remote.verifiedFile.slice(-14, -6)} · Restored and
                checked in an isolated database
              </small>
            </>
          ) : (
            "No verified restore yet"
          )}
        </Line>
        <Line label="Remote policy">
          Keep for {remote.policy.retentionDays} days · Verify{" "}
          {remote.policy.verifyDays === 1
            ? "daily"
            : "every " + remote.policy.verifyDays + " days"}
          {remote.nextVerification && (
            <small className="ds-caption">
              Next check due · {stamp(remote.nextVerification)}
            </small>
          )}
        </Line>
      </div>
      {draft && (
        <Drawer
          title="Remote backup policy"
          onClose={() => {
            if (!busy) {
              fail("");
              edit(undefined);
            }
          }}
          footer={
            <button
              className="primary"
              disabled={!valid || running}
              onClick={() => submit(draft)}
            >
              Save remote policy
            </button>
          }
        >
          <div className="ds-form">
            {warning}
            <p>
              These settings apply to <code>{remote.destination}</code>. Local
              retention and the backup schedule are separate.
            </p>
            <label>
              Remote retention (days)
              <input
                type="number"
                min={1}
                max={3650}
                value={draft.retentionDays || ""}
                onChange={(e) =>
                  edit({ ...draft, retentionDays: Number(e.target.value) })
                }
              />
            </label>
            <small>
              Choose 1–3650 days. Shortening retention can permanently remove
              older uploads on the next sync. The newest and last verified
              copies are protected.
            </small>
            <label>
              Verify every (days)
              <input
                type="number"
                min={1}
                max={90}
                value={draft.verifyDays || ""}
                onChange={(e) =>
                  edit({ ...draft, verifyDays: Number(e.target.value) })
                }
              />
            </label>
            <small>
              Choose 1–90 days. {applicationName()} downloads the newest archive,
              restores it into a temporary database and checks its contents.
              Live settings and VM tasks stay untouched.
            </small>
          </div>
        </Drawer>
      )}
    </>
  );
}

function samePolicy(a: DeskPolicy, b: DeskPolicy) {
  return a.activityDays === b.activityDays && a.taskDays === b.taskDays &&
    a.backupDays === b.backupDays && a.scheduled === b.scheduled &&
    a.schedule === b.schedule;
}

function Administration({
  section,
  revision,
}: {
  section: string;
  revision: number;
}) {
  // Change the read scope after an uncertain write. A pending older poll
  // cannot establish what happened to the request we just sent.
  const [scope, recheck] = useState(0);
  const [checking, check] = useState<{ last: DeskStatus; policy?: DeskPolicy }>();
  const [tick, bump] = useState(0),
    r = useData<DeskStatus>("/api/v1/desk/settings", revision + tick, String(scope)),
    d = r.data ?? checking?.last;
  const [showRemote, selectRemote] = useState(false);
  const remote = d?.remote;
  // Leave active verifications responsive. Back off only while the
  // remote inventory stays idle, resetting on a change or manual refresh.
  const watching = section === "backups" && !!remote;
  const [interval, setIntervalMs] = useState(15000);
  useEffect(() => {
    setIntervalMs(15000);
  }, [watching, revision, remote?.busy, remote?.checkedAt, remote?.error]);
  useVisibleRefresh(watching ? (remote.busy ? 2000 : interval) : 0, () => {
    if (r.busy) return;
    if (!remote?.busy) setIntervalMs((ms) => Math.min(60000, ms * 2));
    bump((x) => x + 1);
  });
  const [draft, edit] = useState<DeskPolicy>(),
    [restore, open] = useState(false),
    [file, pick] = useState<File>(),
    [review, setReview] = useState<RestoreReview>(),
    [confirm, type] = useState("");
  const summary = useRef<HTMLHeadingElement>(null);
  const archive = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false),
    [error, fail] = useState(""),
    [notice, say] = useState(
      () => sessionStorage.getItem("desk.restore.notice") || "",
    );
  useLayoutEffect(() => {
    if (review) summary.current?.focus();
    else if (restore && error) archive.current?.focus();
  }, [review, restore, error]);
  useEffect(() => {
    sessionStorage.removeItem("desk.restore.notice");
  }, []);
  const locked = busy || !!checking;
  useEffect(() => {
    if (!checking || !r.data) return;
    check(undefined);
    const current = r.data.policy;
    if (!checking.policy) {
      selectRemote(false);
      fail("Backup outcome unknown. Check the refreshed local history before creating another archive.");
    } else if (samePolicy(current, checking.policy)) {
      edit(undefined);
      say("Save outcome unknown. Current settings match your request.");
    } else if (!draft) {
      fail("Save outcome unknown. Check the refreshed policy before making further changes.");
    } else if (draft.revision === current.revision) {
      fail("Save outcome unknown. The stored policy is unchanged. Review your draft before saving again.");
    } else {
      fail("Save outcome unknown. Settings changed. Close this draft and review the latest policy.");
    }
  }, [checking, r.data, draft]);
  const close = () => {
    if (busy) return;
    open(false);
    edit(undefined);
    pick(undefined);
    setReview(undefined);
    type("");
    fail("");
  };
  async function run(fn: () => Promise<string>, verifyOnLoss = false) {
    setBusy(true);
    fail("");
    say("");
    try {
      say(await fn());
      bump((x) => x + 1);
    } catch (e) {
      const uncertain = !(e instanceof DeskResponseError) || e.status >= 500;
      if (verifyOnLoss && uncertain && d) {
        check({ last: d, policy: draft });
        recheck(x => x + 1);
        return;
      }
      // Each apply attempt can consume its ticket, including a rejected one.
      if (restore && review) {
        setReview(undefined);
        type("");
        if (uncertain) {
          fail("Restore outcome unknown. Check current settings and sign-in access before verifying the archive again.");
          bump((x) => x + 1);
          return;
        }
      }
      fail(String(e));
    } finally {
      setBusy(false);
    }
  }
  const alert = checking ? (
    <p role="alert" className="ds-alert">
      Outcome unknown. {r.error ? (
        <>
          Could not refresh application storage.{" "}
          <button onClick={() => recheck(x => x + 1)}>Check again</button>
        </>
      ) : "Checking current settings and backup history…"}
    </p>
  ) : error && (
    <p role="alert" className="ds-alert">
      {error}
    </p>
  );
  if (!d)
    return <p role="status">{r.error || "Reading application storage…"}</p>;
  const backup = section === "backups",
    disk = d.driver === "bbolt",
    p = d.policy;
  const configure = () => {
    fail("");
    edit({ ...p });
  };
  return (
    <>
      <PageActions>
        {backup ? (
          <>
            <button
              disabled={locked || !d.keyReady}
              onClick={() => {
                fail("");
                open(true);
              }}
            >
              <Upload size={16} />
              Restore
            </button>
            <button
              className="primary"
              disabled={locked || !d.keyReady}
              onClick={() =>
                run(async () => {
                  await deskRequest("backups", "POST");
                  return remote
                    ? "Local archive created. Remote sync runs separately."
                    : "Encrypted local archive created.";
                }, true)
              }
            >
              <Archive size={16} />
              Create backup
            </button>
          </>
        ) : (
          <button
            disabled={locked}
            onClick={() =>
              run(
                async () =>
                  (await deskRequest<DeskResult>("check", "POST")).message,
              )
            }
          >
            <ShieldCheck size={16} />
            Check integrity
          </button>
        )}
      </PageActions>
      {notice && (
        <p role="status" className="notice">
          {notice}
        </p>
      )}
      {!restore && !draft && alert}
      {!checking && r.error && <p role="alert">{r.error}</p>}
      {d.backupError && <p role="alert">{d.backupError}</p>}
      {backup ? (
        <>
          <div className="ds-heading">
            <h2>Backup &amp; restore</h2>
            <button disabled={locked} onClick={configure}>Edit schedule</button>
          </div>
          <div className="ds-sheet">
            <Line label="Automatic backups">
              {p.scheduled ? (
                <>
                  <code>{p.schedule}</code> UTC
                </>
              ) : (
                "Off"
              )}{" "}
              · Keep locally for {p.backupDays} days
            </Line>
            <Line label="Last local backup">{stamp(d.lastBackup)}</Line>
            <Line label="Encryption">
              {d.keyReady
                ? "AES-256-GCM · Mounted recovery key available"
                : "Mount the backup key Secret and enable persistent storage in Helm to create or restore archives."}
            </Line>
          </div>
          {remote ? (
            <RemoteStorage remote={remote} refresh={() => bump((x) => x + 1)} />
          ) : (
            <p>
              Off-cluster storage is disabled. Configure <code>backup.s3</code>{" "}
              in Helm to copy encrypted archives to Amazon S3 or MinIO and
              verify restores automatically.
            </p>
          )}
          <div className="ds-heading">
            <h2>Backup history</h2>
            {remote ? (
              <div
                className="ds-source"
                role="group"
                aria-label="Archive location"
              >
                <button
                  aria-pressed={!showRemote}
                  onClick={() => selectRemote(false)}
                >
                  Local ({d.backups.length})
                </button>
                <button
                  aria-pressed={showRemote}
                  onClick={() => selectRemote(true)}
                >
                  Remote ({remote.count})
                </button>
              </div>
            ) : (
              <span>{d.backups.length} retained</span>
            )}
          </div>
          {remote && showRemote ? (
            <>
              <p>
                {remote.count > 100 ? "Showing the newest 100 archives. " : ""}
                Download an encrypted archive, then choose Restore to review it
                before applying changes.
              </p>
              <Archives key="remote" remote rows={remote.backups} />
            </>
          ) : (
            <Archives key="local" rows={d.backups} />
          )}
          <p>
            Keep the recovery key separately. Archives contain application
            settings, preferences, VM task history and Activity. Back up
            Kubernetes resources and guest disks independently.
          </p>
        </>
      ) : (
        <>
          <div className="ds-heading">
            <h2>Application storage</h2>
            <span>{disk ? "Persistent volume" : "Temporary memory"}</span>
          </div>
          <div className="ds-sheet">
            <Line label="Database">
              {disk
                ? "bbolt · " + size(d.bytes)
                : "In memory · Changes are lost on restart"}{" "}
              · Schema {d.schema}
            </Line>
            <Line label="Stored records">
              {d.profiles} {d.profiles === 1 ? "profile" : "profiles"} ·{" "}
              {d.tasks} {d.tasks === 1 ? "task" : "tasks"} · {d.activity}{" "}
              activity {d.activity === 1 ? "record" : "records"}
            </Line>
          </div>
          <div className="ds-heading">
            <h2>Retention</h2>
            <button disabled={locked} onClick={configure}>Edit retention</button>
          </div>
          <div className="ds-sheet">
            <Line label="Activity">
              {p.activityDays} days · Up to 10,000 records after cleanup
            </Line>
            <Line label="Completed tasks">
              {p.taskDays} days · Up to 4,000 records after cleanup
            </Line>
            <Line label="Encrypted archives">{p.backupDays} days</Line>
          </div>
          <p>
            Cleanup runs hourly. Export audit logs separately for long-term
            retention. Kubernetes and Flux continue to own cluster
            configuration.
          </p>
        </>
      )}
      {draft && (
        <Drawer
          title="Retention and backup schedule"
          dismissible={!busy}
          onClose={close}
          footer={
            <button
              className="primary"
              disabled={locked || draft.revision !== p.revision}
              onClick={() =>
                run(async () => {
                  await deskRequest("settings", "PUT", draft);
                  edit(undefined);
                  return "Application settings saved.";
                }, true)
              }
            >
              Save settings
            </button>
          }
        >
          <div className="ds-form">
            {alert}
            <p>
              Shorter retention can permanently remove older records at the next
              cleanup.
            </p>
            {(["activityDays", "taskDays", "backupDays"] as const).map((k) => (
              <label key={k}>
                {
                  {
                    activityDays: "Activity",
                    taskDays: "Completed tasks",
                    backupDays: "Backups",
                  }[k]
                }{" "}
                retention (days)
                <input
                  type="number"
                  min={1}
                  max={k === "backupDays" ? 90 : 365}
                  disabled={locked}
                  value={draft[k]}
                  onChange={(e) =>
                    edit({ ...draft, [k]: Number(e.target.value) })
                  }
                />
              </label>
            ))}
            <label>
              <input
                type="checkbox"
                checked={draft.scheduled}
                disabled={locked || (!d.keyReady && !draft.scheduled)}
                onChange={(e) =>
                  edit({ ...draft, scheduled: e.target.checked })
                }
              />
              Create automatic backups
            </label>
            <label>
              Schedule in UTC
              <input
                disabled={locked}
                value={draft.schedule}
                onChange={(e) => edit({ ...draft, schedule: e.target.value })}
              />
            </label>
            <small>
              Use five cron fields with one minute value. For example, 0 2 * * *
              runs daily at 02:00 UTC.
            </small>
          </div>
        </Drawer>
      )}
      {restore && (
        <Drawer
          title="Restore application settings"
          onClose={close}
          footer={
            review ? (
              <button
                className="danger"
                disabled={busy || confirm !== "RESTORE"}
                onClick={() =>
                  run(async () => {
                    const result = await deskRequest<DeskResult>(
                      "restore/apply",
                      "POST",
                      file,
                      {
                        "X-Desk-Review": review.ticket,
                        "X-Desk-Confirm": confirm,
                      },
                    );
                    close();
                    sessionStorage.setItem(
                      "desk.restore.notice",
                      result.message,
                    );
                    location.reload();
                    return result.message;
                  })
                }
              >
                Restore configuration
              </button>
            ) : (
              <button
                className="primary"
                disabled={busy || !file}
                onClick={() =>
                  run(async () => {
                    setReview(
                      await deskRequest<RestoreReview>(
                        "restore/review",
                        "POST",
                        file,
                      ),
                    );
                    return "";
                  })
                }
              >
                Verify and review
              </button>
            )
          }
        >
          <div className="ds-form">
            {alert}
            <label>
              Encrypted archive
              <input
                ref={archive}
                type="file"
                accept=".cdesk"
                disabled={busy}
                onChange={(e) => {
                  fail("");
                  pick(e.target.files?.[0]);
                  setReview(undefined);
                  type("");
                }}
              />
            </label>
            {review ? (
              <>
                <h3 ref={summary} tabIndex={-1}>
                  Verified archive · {stamp(review.created)}
                </h3>
                <p>
                  {review.accounts === 0
                    ? "This archive preserves current built-in accounts."
                    : review.accounts === undefined
                      ? "This archive may replace built-in accounts, passwords, identities and grants. Verify administrator access before restoring."
                      : `Replace current accounts with ${review.accounts} built-in ${review.accounts === 1 ? "account" : "accounts"} from this archive. This restores older passwords, identities and grants. Verify you can sign in as an administrator before restoring.`}{" "}
                  <strong>Restoring signs everyone out, including you.</strong>
                </p>
                {review.appearanceName && <p>Restore the name, logo and favicon for {review.appearanceName}. The default theme will be {review.appearanceDefault}.</p>}
                <p>
                  Retain Activity for {review.policy.activityDays} days, tasks
                  for {review.policy.taskDays} days and backups for{" "}
                  {review.policy.backupDays} days. Automatic backups will be{" "}
                  {review.policy.scheduled
                    ? review.policy.schedule + " UTC"
                    : "off"}
                  . Shorter retention can remove records during cleanup.
                </p>
                <p>
                  Replace retention, scheduling and {review.profiles} matching
                  profiles. Preserve other profiles. Merge {review.activity}{" "}
                  activity records and {review.tasks} tasks with current
                  history.
                </p>
                <p>
                  A safety backup is created first. Recovered operations will
                  never run automatically. Existing queued work continues. No
                  cluster objects change.
                </p>
                <label>
                  Type RESTORE within five minutes
                  <input
                    disabled={busy}
                    value={confirm}
                    onChange={(e) => type(e.target.value)}
                  />
                </label>
              </>
            ) : (
              <p>
                Choose an archive up to 12 MiB encrypted with the mounted
                recovery key. Review its contents before applying.
              </p>
            )}
          </div>
        </Drawer>
      )}
    </>
  );
}
export default function DeskSettings({
  identity,
  revision,
}: {
  identity: Identity;
  revision: number;
}) {
  const sections = [
    { id: "personal", label: "Preferences", icon: SlidersHorizontal },
    ...(identity.backgroundPower
      ? [{ id: "tasks", label: "Task history", icon: History }]
      : []),
    ...(identity.applicationAdmin
      ? [
          ...(identity.appearanceRevision ? [{ id: "appearance", label: "Appearance", icon: Palette }] : []),
          { id: "git", label: "Git", icon: GitBranch },
          { id: "storage", label: "Storage", icon: Database },
          { id: "backups", label: "Backup & restore", icon: Archive },
          { id: "updates", label: "Cluster Desk updates", icon: RefreshCw },
        ]
      : []),
  ];
  const query = new URLSearchParams(location.hash.split("?")[1]),
    section =
      sections.find((s) => s.id === query.get("section"))?.id || "personal";
  if (!identity.preferences)
    return <p>Settings are unavailable for this session.</p>;
  return (
    <section className="desk-settings">
      <nav aria-label="Settings sections">
        {sections.map(({ id, label, icon: Icon }) => (
          <a
            key={id}
            aria-current={section === id ? "page" : undefined}
            href={
              "#/settings?" +
              new URLSearchParams({ ...Object.fromEntries(query), section: id })
            }
          >
            <Icon size={16} />
            {label}
          </a>
        ))}
      </nav>
      {section === "updates" && identity.applicationAdmin ? (
        <ConsoleUpdates key={identity.profileID} />
      ) : section === "appearance" && identity.applicationAdmin ? (
        <Suspense fallback={<p role="status">Opening appearance settings…</p>}>
          {!identity.persistentState && <p role="alert">This installation uses temporary storage. Changes will be lost on restart.</p>}
          <AppearanceAdmin />
        </Suspense>
      ) : section === "git" ? (
        <GitSettings />
      ) : section === "personal" ? (
        <Personal identity={identity} />
      ) : section === "tasks" ? (
        <Tasks revision={revision} />
      ) : (
        <Administration key={section} section={section} revision={revision} />
      )}
    </section>
  );
}
