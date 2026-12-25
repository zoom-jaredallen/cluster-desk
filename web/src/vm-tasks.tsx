import { deskRequest } from "./desk-profile";
import { useVisibleRefresh } from "./use-visible-refresh";
import type { LonghornCollection, PowerTarget, PowerTask } from "./api/generated";
import {
  createContext,
  useContext,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { ChevronDown, ChevronUp, ListChecks } from "lucide-react";
import type { Snapshot, VM } from "./model";
import { guestURL } from "./vm-route";
import { active, observe, type Task, type State } from "./vm-task-state";
import { impact, title, UnknownVMOutcome, type Power } from "./vm-operations";
import { useData, type Result } from "./use-data";
type Tracker = {
  deleting: (uid: string) => boolean;
  batch?: (action: Power, targets: PowerTarget[]) => Promise<void>;
  enqueue: (v: VM, a: Power) => string;
  set: (id: string, state: State, reason?: string) => void;
  send: <T>(
    v: VM,
    a: Task["action"],
    fn: () => Promise<T>,
    id?: string,
  ) => Promise<T>;
  alive: () => boolean;
};
export const LonghornTasks = createContext<{
  result: Result<LonghornCollection>;
  refresh: () => void;
  history: (visible: boolean) => void;
} | null>(null);
const Context = createContext<Tracker | null>(null);
export const useTasks = () => useContext(Context)!;
function read(key: string, scope: string): Task[] {
  try {
    const saved = JSON.parse(sessionStorage.getItem(key) || "null");
    // Older tab records have no grant identity. Do not restore them into a
    // potentially less privileged session.
    if (saved?.scope !== scope || !Array.isArray(saved.rows)) return [];
    return (saved.rows as Task[])
      .filter(
        (t) =>
          t &&
          typeof t.name === "string" &&
          typeof t.namespace === "string" &&
          typeof t.uid === "string" &&
          typeof t.action === "string" &&
          typeof t.id === "string" &&
          Date.now() - t.at < 86400000,
      )
      .slice(0, 100)
      .map((t) =>
        ["Queued", "Sending"].includes(t.state)
          ? {
              ...t,
              state: "Unknown",
              finished: Date.now(),
              reason: "Session interrupted. Check Activity before retrying.",
            }
          : t,
      );
  } catch {
    return [];
  }
}
// A bad row could be the only task still running. Accept a snapshot as a
// whole so a partial response can never certify that work has finished.
function powerRows(value: unknown): PowerTask[] | undefined {
  if (!value || typeof value !== "object" || !("items" in value)) return;
  const { items } = value;
  if (!Array.isArray(items)) return;
  for (const task of items) {
    if (!task || typeof task !== "object" ||
        ![task.id, task.uid, task.name, task.namespace].every(s => typeof s === "string" && s.length) ||
        !Number.isSafeInteger(task.at) ||
        (task.finished !== undefined && !Number.isSafeInteger(task.finished)) ||
        (task.requested !== undefined && !Number.isSafeInteger(task.requested)) ||
        (task.instanceUID !== undefined && typeof task.instanceUID !== "string") ||
        typeof task.action !== "string" || !Object.hasOwn(impact, task.action) ||
        !(active(task) || ["Observed", "Skipped", "Rejected", "Unknown"].includes(task.state)) ||
        (task.reason !== undefined && typeof task.reason !== "string")) return;
  }
  return items;
}

export function VMTasks({
  inventory, refreshInventory, readScope,
  actor,
  background,
  persistent,
  show,
  longhorn,
  children,
}: {
  inventory: Result<Snapshot>;
  refreshInventory: () => void;
  readScope: string;
  actor: string;
  background?: boolean;
  persistent?: boolean;
  show: boolean;
  longhorn?: boolean;
  children: ReactNode;
}) {
  const key = "clusterdesk.vm.tasks." + actor;
  const [local, update] = useState(() =>
      actor
        ? read(key, readScope).filter((t) => !background || t.action === "delete")
        : [],
    ),
    [open, toggle] = useState(false),
    [tick, advance] = useState(0);
  const [hidden, hide] = useState<string[]>([]);
  const [storageTick, checkStorage] = useState(0);
  const pendingStorage = useRef(new Set<string>());
  const [watchStorage, watch] = useState(false);
  const [historyOpen, history] = useState(false);
  useEffect(() => {
    function submitted(event: Event) {
      const ids = (event as CustomEvent).detail;
      if (Array.isArray(ids))
        for (const id of ids) pendingStorage.current.add(id);
      watch(true);
      checkStorage(n => n + 1);
    }
    window.addEventListener("clusterdesk:longhorn-tasks", submitted);
    return () => window.removeEventListener("clusterdesk:longhorn-tasks", submitted);
  }, []);
  const storage = useData<LonghornCollection>(
    actor && (longhorn || watchStorage || historyOpen) ? "/api/v1/storage/longhorn-ops/tasks" : "", storageTick, readScope,
  );
  // Keep observing after the operator closes a dialog or hides a tray row.
  useEffect(() => {
    if (!storage.data?.items) return;
    let changed = false;
    for (const task of storage.data.items) {
      if (["Pending", "Submitting"].includes(task.fields.state))
        pendingStorage.current.add(task.uid);
      else if (pendingStorage.current.delete(task.uid)) changed = true;
    }
    if (changed) window.dispatchEvent(new Event("clusterdesk:longhorn-settled"));
  }, [storage.data]);
  const tasks = (storage.data?.items ?? []).filter(t => !hidden.includes(t.uid));
  const inProgress = (storage.data?.items ?? []).filter(t => ["Pending", "Submitting"].includes(t.fields.state));
  const refreshStorage = useCallback(() => checkStorage(n => n + 1), []);
  const retryStorage = storage.error && (!storage.status || storage.status >= 500) && pendingStorage.current.size;
  useVisibleRefresh(historyOpen || inProgress.length || retryStorage ? 5000 : 0, refreshStorage, true);
  const remote = useData<unknown>(
    background ? "/api/v1/desk/tasks?recent=true" : "",
    tick, readScope, 12000,
  );
  // Only an incomplete read can borrow the last pending rows. A successful
  // response (including an empty list) or lost access replaces them outright.
  const items = useMemo(() => powerRows(remote.data), [remote.data]);
  const [unsettled, remember] = useState<PowerTask[]>([]);
  const [delay, backoff] = useState(3000);
  // A 2xx status precedes decoding. A truncated body, timeout during
  // decoding or invalid payload is still an incomplete observation.
  const incomplete = !remote.busy && !items && (!!remote.sampled ||
    (remote.status !== undefined && remote.status >= 200 && remote.status < 300));
  const transient = incomplete || (remote.error !== undefined && (!remote.status ||
    remote.status >= 500 || remote.status === 408 || remote.status === 429));
  const denied = remote.status === 401 || remote.status === 403;
  useEffect(() => {
    if (remote.busy) return;
    if (transient) {
      backoff(ms => Math.min(30000, ms * 2));
      return;
    }
    backoff(3000);
    remember(items?.filter(active) ?? []);
  }, [remote.busy, items, transient]);
  const recent = items ?? (transient || (remote.busy && !denied) ? unsettled : undefined);
  const rows = useMemo(() => background
    ? [
        ...local,
        ...(recent ?? []).filter(t => !hidden.includes(t.id)),
      ].sort((a, b) => b.at - a.at)
    : local, [background, local, recent, hidden]);
  const pendingRemote = recent?.some(active);
  // Keep active work visible across pages. An empty, collapsed tray needs
  // no interval outside the VM workspace. Refresh on return.
  const visible = show || open;
  const previous = useRef(visible);
  useEffect(() => {
    if (background && !denied && visible && !previous.current) advance(n => n + 1);
    previous.current = visible;
  }, [visible, background, denied]);
  useVisibleRefresh(
    background && !denied && !remote.busy ? (pendingRemote ? delay : visible ? 30000 : 0) : 0,
    () => advance(n => n + 1), true,
  );
  async function batch(action: Power, targets: PowerTarget[]) {
    try {
      const response = await deskRequest<unknown>("tasks", "POST", {
        action,
        targets,
        id: crypto.getRandomValues(new Uint32Array(4)).join("-"),
      });
      const accepted = powerRows(response);
      if (!accepted) throw Error("Incomplete task response");
      remember(old => [...old, ...accepted.filter(active)]);
    } catch (e) {
      throw Error(
        String(e) + ". Check recent tasks and Activity before retrying.",
      );
    } finally {
      advance((n) => n + 1);
    }
  }
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  useEffect(() => {
    if (actor)
      try {
        sessionStorage.setItem(
          key,
          JSON.stringify({ scope: readScope, rows: local.map(({ reason, ...t }) => t) }),
        );
      } catch {}
  }, [local, key, actor, readScope]);
  const watching =
    !background &&
    rows.some((t) => t.state === "Requested" && t.action !== "delete");
  const scopes = [
    ...new Set(
      rows.filter((t) => t.state === "Requested").map((t) => t.namespace),
    ),
  ];
  // A task may outlive its page. Only reuse a read for the same namespace
  // and never confirm an operation with a request started before submission.
  const url = watching ? "/api/v1/inventory" +
    (scopes.length === 1 ? "?namespace=" + encodeURIComponent(scopes[0]) : "") : "";
  const shared = watching && inventory.url === url;
  const localRead = useData<Snapshot>(shared ? "" : url, tick, readScope);
  const snapshot = shared ? inventory : localRead;
  useVisibleRefresh(watching ? 5000 : 0, () => {
    if (shared) refreshInventory();
    else advance(n => n + 1);
  });
  useEffect(() => {
    if (watching)
      update((old) =>
        old.map((t) =>
          observe(
            t,
            snapshot.error ||
              snapshot.busy ||
              (snapshot.fullReadStarted ?? 0) < (t.requested ?? 0)
              ? []
              : (snapshot.data?.vms ?? []),
            Date.now(),
            !snapshot.data?.warnings?.some((w) =>
              /^Virtual machine instances:/i.test(w),
            ),
          ),
        ),
      );
  }, [snapshot.sampled, snapshot.fullReadStarted, snapshot.error, snapshot.busy, tick, watching]);
  function enqueue(v: VM, action: Task["action"]) {
    const id = crypto.getRandomValues(new Uint32Array(4)).join("-"),
      { namespace, name, uid, instanceUID } = v;
    update((old) =>
      [
        {
          id,
          namespace,
          name,
          uid,
          instanceUID,
          action,
          at: Date.now(),
          state: "Queued" as const,
        },
        ...old,
      ].slice(0, 100),
    );
    return id;
  }
  function set(id: string, state: State, reason?: string) {
    update((old) =>
      old.map((t) =>
        t.id === id
          ? {
              ...t,
              state,
              reason,
              requested: state === "Requested" ? Date.now() : t.requested,
              finished: ["Queued", "Sending", "Requested"].includes(state)
                ? undefined
                : Date.now(),
            }
          : t,
      ),
    );
  }
  async function send<T>(
    v: VM,
    a: Task["action"],
    fn: () => Promise<T>,
    id: string = enqueue(v, a),
  ) {
    if (!mounted.current)
      throw Error("Session changed. Review the operation again.");
    set(id, "Sending");
    try {
      const result = await fn();
      set(id, "Requested");
      advance((n) => n + 1);
      return result;
    } catch (e) {
      const msg = e instanceof Error ? e.message : "Outcome unknown";
      set(
        id,
        e instanceof UnknownVMOutcome
          ? "Unknown"
          : "Rejected",
        msg,
      );
      throw e;
    }
  }
  const pending = rows.filter(active).length + inProgress.length;
  const latest = tasks[0] && (!rows[0] || Date.parse(tasks[0].created) >= rows[0].at) ? tasks[0] : undefined;
  return (
    <Context.Provider
      value={{
        deleting: (uid) =>
          local.some(
            (t) => t.uid === uid && t.action === "delete" && active(t),
          ),
        batch: background ? batch : undefined,
        enqueue,
        set,
        send,
        alive: () => mounted.current,
      }}
    >
      <LonghornTasks.Provider value={{ result: storage, refresh: refreshStorage, history }}>
        {children}
      </LonghornTasks.Provider>
      {local
        .filter((t) => t.action === "delete" && t.state === "Requested")
        .map((t) => (
          <ObserveDeletion key={t.id} task={t} finish={set} />
        ))}
      {actor && (show || rows.length > 0 || tasks.length > 0) && (
        <aside className="vm-tray" aria-label={tasks.length ? "Recent tasks" : "Recent VM tasks"}>
          <button
            className="tray-toggle"
            aria-expanded={open}
            onClick={() => toggle(!open)}
          >
            <ListChecks size={17} />
            Recent tasks · {rows.length + tasks.length}
            <span className="tray-outcome" aria-live="polite">
              {transient && pendingRemote ? "Task updates delayed" : pending ? pending + " pending" : latest?.fields.state || rows[0]?.state || "VM operations"}
            </span>
            <span className="tray-summary" aria-live="polite">
              {latest ? [latest.fields.title, latest.name, latest.fields.state].join(" · ") : rows[0]?.action === "delete" && rows[0].state === "Requested"
                ? "Deletion requested for " +
                  rows[0].namespace +
                  "/" +
                  rows[0].name
                : pending
                  ? pending + " pending"
                  : rows[0]
                    ? title(rows[0].action) +
                      " · " +
                      rows[0].name +
                      " · " +
                      rows[0].state
                    : "VM operations"}
            </span>
            {open ? <ChevronDown /> : <ChevronUp />}
          </button>
          {open && (
            <div className="tray-body">
              {(tasks.length > 0 || watchStorage) && <>
                <div className="vm-line">
                  <a href="#/longhorn?section=advanced&view=tasks" onClick={() => toggle(false)}>Longhorn tasks</a>
                  <button onClick={() => checkStorage(n => n + 1)}>Refresh tasks</button>
                </div>
                {storage.error && <p role="alert">Longhorn task status unavailable.</p>}
                {tasks.slice(0, 10).map(t => <div className="task-row" key={t.uid}>
                  <strong>{t.fields.title} · {t.name}</strong>
                  <span>{t.fields.state}</span>
                  <small>{t.fields.reason}</small>
                </div>)}
              </>}
              {(show || rows.length > 0) && <>
              <div className="vm-line">
                <small>
                  {background
                    ? persistent
                      ? "Power requests are saved on the server. "
                      : "Power requests stay in server memory until restart. "
                    : "Power requests in this browser tab. "}
                  Deletion status is tracked in this tab. Observed means the
                  requested state was seen. Check Activity before retrying
                  unknown outcomes.
                </small>
                <a href="#/activity">Activity</a>
                {background && (
                  <a href="#/settings?section=tasks">Task history</a>
                )}
                <button
                  onClick={() => {
                    update((old) => old.filter(active));
                    if (background)
                      hide((old) => [
                        ...old,
                        ...(items ?? [])
                          .filter((t) => !active(t))
                          .map((t) => t.id),
                      ]);
                  }}
                >
                  {background ? "Hide finished" : "Clear finished"}
                </button>
              </div>
              {background && (incomplete || remote.error) && (
                <p role="alert">Task updates unavailable. {incomplete ? "Incomplete task response." : remote.error}</p>
              )}
              </>}
              {snapshot.error && (
                <p role="alert">Observation unavailable. {snapshot.error}</p>
              )}
              {rows.map((t) => (
                <div className="task-row" key={t.id}>
                  <time>{new Date(t.at).toLocaleTimeString()}</time>
                  <span>
                    {title(t.action)} ·{" "}
                    {t.action === "delete" && t.state === "Observed" ? (
                      <span>
                        {t.namespace}/{t.name}
                      </span>
                    ) : (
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
                    )}
                    {t.reason && <small>{t.reason}</small>}
                    {t.action === "delete" && t.state === "Unknown" && (
                      <CheckRemoval task={t} finish={set} />
                    )}
                  </span>
                  <strong>{t.state}</strong>
                  <small>
                    {Math.max(
                      0,
                      Math.floor(((t.finished ?? Date.now()) - t.at) / 1000),
                    )}
                    s
                  </small>
                </div>
              ))}
            </div>
          )}
        </aside>
      )}
    </Context.Provider>
  );
}

// A missing row alone can mean a partial list, a changed scope or lost access.
// Confirm absence with a second, UID-bound read. Never retry the DELETE.
function ObserveDeletion({
  task,
  finish,
}: {
  task: Task;
  finish: Tracker["set"];
}) {
  const latest = useRef(finish);
  useEffect(() => {
    latest.current = finish;
  }, [finish]);
  useEffect(() => {
    const abort = new AbortController();
    let timer: number;
    function end(state: State, message: string) {
      if (!abort.signal.aborted) latest.current(task.id, state, message);
    }
    async function check() {
      if (Date.now() - (task.requested ?? task.at) > 300000)
        return end(
          "Unknown",
          "Removal was not confirmed. Check inventory and Activity.",
        );
      if (!document.hidden) {
        const result = await removal(task, abort.signal);
        if (result === "gone") return end("Observed", removalNotes.gone);
        if (result === "replaced") return end("Unknown", removalNotes.replaced);
      }
      if (!abort.signal.aborted) timer = window.setTimeout(check, 5000);
    }
    void check();
    return () => {
      abort.abort();
      window.clearTimeout(timer);
    };
  }, [task.id, task.requested, task.namespace, task.name, task.uid, task.at]);
  return null;
}

const removalNotes = {
  gone: "VM removal confirmed. Check Disks separately.",
  replaced: "A different VM now uses this name. Check Activity.",
  present: "The original VM is still listed. Check Activity before retrying.",
  uncertain: "Could not confirm removal. Check access, inventory and Activity.",
};

async function removal(
  task: Task,
  cancel?: AbortSignal,
): Promise<keyof typeof removalNotes> {
  const timeout = AbortSignal.timeout(12000);
  const signal = cancel ? AbortSignal.any([cancel, timeout]) : timeout;
  try {
    const response = await fetch(
      "/api/v1/inventory?" + new URLSearchParams({ namespace: task.namespace }),
      { signal, cache: "no-store" },
    );
    if (!response.ok) return "uncertain";
    const s: Snapshot = await response.json();
    const current = s.vms.find(
      (v) => v.namespace === task.namespace && v.name === task.name,
    );
    if (current) return current.uid === task.uid ? "present" : "replaced";
    if (s.warnings?.some((w) => /^Virtual machines:/i.test(w)))
      return "uncertain";
    const direct = await fetch(
      "/api/v1/namespaces/" +
        encodeURIComponent(task.namespace) +
        "/vms/" +
        encodeURIComponent(task.name) +
        "/administration",
      {
        signal,
        cache: "no-store",
        headers: { "X-ClusterDesk-VM-UID": task.uid },
      },
    );
    // An ingress or a missing dependent can also return 404. Only accept
    // Kubernetes' missing-resource response for this specific guest.
    if (
      direct.status === 404 &&
      direct.headers.get("content-type")?.includes("application/json")
    ) {
      const error = await direct.json();
      if (
        error.code === 404 &&
        error.message ===
          'virtualmachines.kubevirt.io "' + task.name + '" not found'
      )
        return "gone";
    }
  } catch {
    /* An interrupted read cannot establish removal. */
  }
  return "uncertain";
}

function CheckRemoval({
  task,
  finish,
}: {
  task: Task;
  finish: Tracker["set"];
}) {
  const [checking, setChecking] = useState(false);
  async function check() {
    setChecking(true);
    const result = await removal(task);
    finish(
      task.id,
      result === "gone" ? "Observed" : "Unknown",
      removalNotes[result],
    );
    setChecking(false);
  }
  return (
    <button disabled={checking} onClick={() => void check()}>
      {checking ? "Checking…" : "Check removal"}
    </button>
  );
}
