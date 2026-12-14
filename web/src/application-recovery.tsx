import { useEffect, useState } from "react";
import { RefreshCw } from "lucide-react";
import type {
  ManagedItem,
  ManagedChange,
  ManagedList,
  WorkloadResult,
} from "./api/generated";
import { useData } from "./use-data";
import { submit } from "./workload-api";
import { Drawer, Pair } from "./components";
import "./application-recovery.css";

const names: Record<string, string> = {
  backup: "Back up now",
  schedule: "Schedule backups",
  stop: "Stop schedule",
  initialize: "Initialize repository",
  catalog: "Browse snapshots",
  restore: "Restore snapshot",
};
const frequencies: Record<string, string> = {
  "0 2 * * *": "Daily at 02:00 UTC",
  "0 */6 * * *": "Every six hours UTC",
  "0 2 * * 0": "Sundays at 02:00 UTC",
};
export default function Recovery({
  ns,
  item,
  install,
}: {
  ns: string;
  item?: ManagedItem;
  install: (draft: ManagedChange) => void;
}) {
  const [tick, bump] = useState(0);
  const [repo, setRepo] = useState("desk-repo-default");
  const [draft, set] = useState<ManagedChange>();
  const [message, notify] = useState("");
  const url =
    "/api/v1/namespaces/" +
    encodeURIComponent(ns) +
    "/management/marketbackups";
  const query = useData<ManagedList>(url, tick);
  const jobs = query.data?.items ?? [];
  const relevant = jobs.filter(
    (j) =>
      !item ||
      j.owner === item.name ||
      j.detail === "catalog" ||
      j.detail === "initialize",
  );
  const schedule = relevant.find(
    (j) => j.status === "Scheduled" && j.owner === item?.name,
  );
  const inventory = jobs.find(
    (j) => j.detail === "catalog" && j.source === repo,
  );
  const pending = jobs.some((j) => ["Pending", "Running"].includes(j.status));
  useEffect(() => {
    if (!pending || draft) return;
    const timer = setInterval(() => {
      if (!document.hidden) bump((n) => n + 1);
    }, 8000);
    return () => clearInterval(timer);
  }, [pending, draft]);
  function start(action: string) {
    const source = ["backup", "schedule"].includes(action)
      ? item
      : action === "stop"
        ? schedule
        : undefined;
    set({
      action,
      name: source?.name ?? "desk-" + action + "-" + Date.now(),
      source: schedule && action === "stop" ? schedule.source : repo,
      uid: source?.uid,
      resourceVersion: source?.resourceVersion,
      data: action === "schedule" ? { schedule: "0 2 * * *" } : {},
    });
  }
  function restore(snapshot: string, profile: string, source: string) {
    set({
      action: "restore",
      name: "desk-data-" + Date.now(),
      source,
      data: { snapshot, profile, class: "" },
    });
  }
  function launch(job: ManagedItem) {
    const [chart, version, size, , name] = job.data!.profile.split(":");
    const data: Record<string, string> = { size, service: "ClusterIP" };
    if (chart !== "nginx") data.claim = job.data!.claim;
    install({
      action: "create",
      chart,
      version,
      data,
      name: name.slice(0, 36) + "-restored",
    });
  }
  return (
    <div className="recovery">
      <div className="recovery-heading">
        <h2>{item ? "Application backups" : "Recover into " + ns}</h2>
        <button
          title="Refresh backups"
          aria-label="Refresh backups"
          onClick={() => bump((n) => n + 1)}
        >
          <RefreshCw size={16} />
        </button>
      </div>
      {message && <p role="status">{message}</p>}
      {query.error && <p role="alert">{query.error}</p>}
      <div className="recovery-grid">
        <section>
          <h3>S3 or MinIO repository</h3>
          <label className="field">
            Repository Secret
            <input value={repo} onChange={(e) => setRepo(e.target.value)} />
          </label>
          <p>
            Use a dedicated backup Secret in {ns}. To recover across clusters,
            connect the destination to the same repository.
          </p>
          <div className="release-tools">
            <button onClick={() => start("catalog")}>Browse snapshots</button>
            <button onClick={() => start("initialize")}>
              Initialize repository
            </button>
          </div>
          <a
            href="https://github.com/zoom-jaredallen/cluster-desk/blob/v1.5.0-rc.46/docs/application-recovery.md"
            target="_blank"
            rel="noreferrer"
          >
            Repository setup guide
          </a>
        </section>
        {item && (
          <section>
            <h3>Protection</h3>
            <Pair name="Volume">{item.data?.claim || "Settings only"}</Pair>
            <Pair name="Schedule">
              {schedule ? frequencies[schedule.data!.schedule] : "Off"}
            </Pair>
            {schedule && <Pair name="Destination">{schedule.source}</Pair>}
            <p>
              Each backup runs a test restore. Live files can change during
              capture.
            </p>
            <div className="release-tools">
              <button className="primary" onClick={() => start("backup")}>
                Back up now
              </button>
              <button onClick={() => start(schedule ? "stop" : "schedule")}>
                {schedule ? "Stop schedule" : "Schedule backups"}
              </button>
            </div>
          </section>
        )}
      </div>
      {inventory?.status === "Complete" && (
        <section>
          <h3>Recent snapshots · {repo}</h3>
          <p>
            Up to 12 snapshots from the last repository scan. Browse again after
            a new backup.
          </p>
          {!inventory.history?.length && <p>No application snapshots found.</p>}
          {inventory.history?.map((line) => {
            const [id, time, profile] = line.split("|");
            const [chart, version, , gi, name] = profile.split(":");
            return (
              <div className="recovery-row" key={id}>
                <div>
                  <strong>{name}</strong>
                  <p>
                    {chart} {version} ·{" "}
                    {gi === "0" ? "Settings only" : gi + " GiB"} ·{" "}
                    {new Date(time).toLocaleString()}
                  </p>
                </div>
                <button onClick={() => restore(id, profile, repo)}>
                  Restore {id.slice(0, 8)}
                </button>
              </div>
            );
          })}
        </section>
      )}
      <section>
        <h3>Recent activity</h3>
        {!query.busy && !relevant.length && (
          <p>No recovery jobs in the last 24 hours.</p>
        )}
        {relevant.map((j) => (
          <div key={j.uid} className="recovery-row">
            <div>
              <strong>
                {j.detail === "schedule" && j.status !== "Scheduled"
                  ? "Scheduled backup"
                  : names[j.detail]}{" "}
                · {j.status}
              </strong>
              <p>
                {j.owner || j.source} ·{" "}
                {new Date(j.createdAt!).toLocaleString()} · {j.name}
              </p>
              {j.detail === "restore" && j.data?.claim && (
                <p>New claim · {j.data.claim}</p>
              )}
              {j.status === "Failed" && (
                <p role="alert">
                  Check the recovery Job, repository access and available disk
                  space. Inspect any new claim before retrying.
                </p>
              )}
            </div>
            {j.status === "Verified" &&
              (j.detail === "restore" ? (
                <button onClick={() => launch(j)}>
                  Configure recovered app
                </button>
              ) : (
                <button
                  onClick={() =>
                    restore(j.data!.snapshot, j.data!.profile, j.source!)
                  }
                >
                  Restore {j.data!.snapshot.slice(0, 8)}
                </button>
              ))}
          </div>
        ))}
      </section>
      {draft && (
        <Review
          key={draft.action}
          initial={draft}
          ns={ns}
          url={url}
          item={item}
          close={() => set(undefined)}
          done={(name) => {
            set(undefined);
            notify(name + " submitted. Check recent activity.");
            bump((n) => n + 1);
          }}
        />
      )}
    </div>
  );
}
function Review({
  initial,
  ns,
  url,
  item,
  close,
  done,
}: {
  initial: ManagedChange;
  ns: string;
  url: string;
  item?: ManagedItem;
  close: () => void;
  done: (name: string) => void;
}) {
  const [draft, set] = useState(initial);
  const [receipt, review] = useState<WorkloadResult>();
  const [busy, wait] = useState(false);
  const [error, fail] = useState("");
  const { action, data, name } = draft;
  const stateful = action === "restore" && data?.profile.split(":")[3] !== "0";
  async function send() {
    wait(true);
    fail("");
    try {
      const result = await submit<WorkloadResult>(url, {
        ...draft,
        confirmName: name,
        reviewToken: receipt?.reviewToken,
      });
      if (receipt) done(result.name);
      else if (result.reviewToken) review(result);
      else fail("Review missing. Check the operation before retrying.");
    } catch (e) {
      fail((e as Error).message);
      review(undefined);
    } finally {
      wait(false);
    }
  }
  return (
    <Drawer
      title={names[action]}
      onClose={() => {
        if (!busy) close();
      }}
      footer={
        <>
          <button
            disabled={busy}
            onClick={() => (receipt ? review(undefined) : close())}
          >
            {receipt ? "Back" : "Cancel"}
          </button>
          <button
            className="primary"
            disabled={busy || (!!stateful && (!name || !data?.class))}
            onClick={send}
          >
            {busy
              ? "Checking…"
              : receipt
                ? "Confirm " + names[action].toLowerCase()
                : "Review operation"}
          </button>
        </>
      }
    >
      <Pair name="Namespace">{ns}</Pair>
      <Pair name="Repository Secret">{draft.source}</Pair>
      {action === "schedule" && (
        <label className="field">
          Frequency
          <select
            disabled={!!receipt || busy}
            value={data?.schedule}
            onChange={(e) =>
              set({ ...draft, data: { schedule: e.target.value } })
            }
          >
            {Object.entries(frequencies).map(([key, label]) => (
              <option value={key} key={key}>
                {label}
              </option>
            ))}
          </select>
        </label>
      )}
      {action === "stop" ? (
        <p>Remove {name} and its Jobs. Existing repository snapshots remain.</p>
      ) : action === "initialize" ? (
        <p>
          Create an encrypted restic repository at the configured location. Use
          only a new, dedicated prefix. Keep an independent copy of the
          password.
        </p>
      ) : action === "catalog" ? (
        <p>
          Read the twelve most recent application snapshots. No application
          files are restored.
        </p>
      ) : action === "restore" ? (
        <>
          <Pair name="Snapshot">{data?.snapshot}</Pair>
          <Pair name="Source">{data?.profile.split(":").reverse()[0]}</Pair>
          <Pair name="Application">
            {data?.profile.split(":").slice(0, 3).join(" · ")}
          </Pair>
          {stateful ? (
            <>
              <Pair name="Capacity">{data?.profile.split(":")[3]} GiB</Pair>
              <label className="field">
                New claim name
                <input
                  disabled={busy || !!receipt}
                  value={name}
                  onChange={(e) => set({ ...draft, name: e.target.value })}
                />
              </label>
              <label className="field">
                Storage class
                <input
                  disabled={busy || !!receipt}
                  value={data?.class}
                  placeholder="e.g. local-path"
                  onChange={(e) =>
                    set({ ...draft, data: { ...data, class: e.target.value } })
                  }
                />
              </label>
              <p>
                Creates a fresh filesystem claim. It stays in place even if
                recovery fails.
              </p>
            </>
          ) : (
            <p>Settings only. No volume is created.</p>
          )}
          <p>
            After verification, review a separate private installation. Supply
            new application Secret references and configure any routes
            separately.
          </p>
        </>
      ) : (
        <>
          <Pair name="Release">{name}</Pair>
          <Pair name="Source">{item?.data?.claim || "Settings only"}</Pair>
          <p>
            Mounts application data read-only and tests a full restore on
            temporary node storage. Allow enough free space for the data. This
            is a live file copy. Quiesce writes for application consistency.
          </p>
          <p>
            Snapshots remain until removed by repository maintenance. Stop
            schedules before changing the application.
          </p>
        </>
      )}
      {receipt && <Pair name="Reviewed operation">{receipt.name}</Pair>}
      {error && <p role="alert">{error}</p>}
    </Drawer>
  );
}
