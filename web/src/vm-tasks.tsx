import { deskRequest } from "./desk-profile";
import type { PowerTarget, PowerTasks } from "./api/generated";
import {
  createContext,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { ChevronDown, ChevronUp, ListChecks } from "lucide-react";
import type { Snapshot, VM } from "./model";
import { guestURL } from "./vm-route";
import { active, observe, type Task, type State } from "./vm-task-state";
import { title, type Power } from "./vm-operations";
import { useData } from "./use-data";
type Tracker = {
  batch?: (action: Power, targets: PowerTarget[]) => Promise<void>;
  enqueue: (v: VM, a: Power) => string;
  set: (id: string, state: State, reason?: string) => void;
  send: <T>(v: VM, a: Power, fn: () => Promise<T>, id?: string) => Promise<T>;
  alive: () => boolean;
};
const Context = createContext<Tracker | null>(null);
export const useTasks = () => useContext(Context)!;
function read(key: string): Task[] {
  try {
    return (JSON.parse(sessionStorage.getItem(key) || "[]") as Task[])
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
export function VMTasks({
  actor,
  background,
  persistent,
  show,
  children,
}: {
  actor: string;
  background?: boolean;
  persistent?: boolean;
  show: boolean;
  children: ReactNode;
}) {
  const key = "clusterdesk.vm.tasks." + actor;
  const [local, update] = useState(() =>
      actor && !background ? read(key) : [],
    ),
    [open, toggle] = useState(false),
    [tick, advance] = useState(0);
  const [hidden, hide] = useState<string[]>([]);
  const remote = useData<PowerTasks>(
    background ? "/api/v1/desk/tasks?recent=true" : "",
    tick,
  );
  const rows = background
    ? (remote.data?.items ?? [])
        .filter((t) => !hidden.includes(t.id))
        .slice(0, 100)
    : local;
  const pendingRemote = remote.data?.items.some(active);
  useEffect(() => {
    if (!background) return;
    function refresh() {
      if (!document.hidden) advance((n) => n + 1);
    }
    const interval = setInterval(refresh, pendingRemote ? 3000 : 30000);
    window.addEventListener("focus", refresh);
    return () => {
      clearInterval(interval);
      window.removeEventListener("focus", refresh);
    };
  }, [background, pendingRemote]);
  async function batch(action: Power, targets: PowerTarget[]) {
    try {
      await deskRequest<PowerTasks>("tasks", "POST", {
        action,
        targets,
        id: crypto.getRandomValues(new Uint32Array(4)).join("-"),
      });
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
    if (actor && !background)
      try {
        sessionStorage.setItem(
          key,
          JSON.stringify(rows.map(({ reason, ...t }) => t)),
        );
      } catch {}
  }, [rows, key, actor]);
  const watching = !background && rows.some((t) => t.state === "Requested");
  const scopes = [
    ...new Set(
      rows.filter((t) => t.state === "Requested").map((t) => t.namespace),
    ),
  ];
  const snapshot = useData<Snapshot>(
    watching
      ? "/api/v1/inventory" +
          (scopes.length === 1
            ? "?namespace=" + encodeURIComponent(scopes[0])
            : "")
      : "",
    tick,
  );
  useEffect(() => {
    if (!watching) return;
    const id = setInterval(() => {
      if (!document.hidden) advance((n) => n + 1);
    }, 5000);
    return () => clearInterval(id);
  }, [watching]);
  useEffect(() => {
    if (watching)
      update((old) =>
        old.map((t) =>
          observe(
            t,
            snapshot.error ||
              snapshot.busy ||
              (snapshot.sampled?.getTime() ?? 0) < (t.requested ?? 0)
              ? []
              : (snapshot.data?.vms ?? []),
            Date.now(),
          ),
        ),
      );
  }, [snapshot.sampled, snapshot.error, snapshot.busy, tick, watching]);
  function enqueue(v: VM, action: Power) {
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
    a: Power,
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
        /unknown|timeout|abort|network|fetch/i.test(msg)
          ? "Unknown"
          : "Rejected",
        msg,
      );
      throw e;
    }
  }
  const pending = rows.filter(active).length;
  return (
    <Context.Provider
      value={{
        batch: background ? batch : undefined,
        enqueue,
        set,
        send,
        alive: () => mounted.current,
      }}
    >
      {children}
      {actor && (show || rows.length > 0) && (
        <aside className="vm-tray" aria-label="Recent VM tasks">
          <button
            className="tray-toggle"
            aria-expanded={open}
            onClick={() => toggle(!open)}
          >
            <ListChecks size={17} />
            Recent tasks · {rows.length}
            <span aria-live="polite">
              {pending
                ? pending + " pending"
                : rows[0]
                  ? title(rows[0].action) +
                    " · " +
                    rows[0].name +
                    " · " +
                    rows[0].state
                  : "VM power operations"}
            </span>
            {open ? <ChevronDown /> : <ChevronUp />}
          </button>
          {open && (
            <div className="tray-body">
              <div className="vm-line">
                <small>
                  {background
                    ? persistent
                      ? "Saved on the server. "
                      : "Held in server memory until restart. "
                    : "Power requests in this browser tab. "}
                  Observed means the requested state was seen. Check Activity
                  before retrying unknown outcomes.
                </small>
                <a href="#/activity">Activity</a>
                {background && (
                  <a href="#/settings?section=tasks">Task history</a>
                )}
                <button
                  onClick={() =>
                    background
                      ? hide((old) => [
                          ...old,
                          ...rows.filter((t) => !active(t)).map((t) => t.id),
                        ])
                      : update((old) => old.filter(active))
                  }
                >
                  {background ? "Hide finished" : "Clear finished"}
                </button>
              </div>
              {background && remote.error && (
                <p role="alert">Task updates unavailable. {remote.error}</p>
              )}
              {snapshot.error && (
                <p role="alert">Observation unavailable. {snapshot.error}</p>
              )}
              {rows.map((t) => (
                <div className="task-row" key={t.id}>
                  <time>{new Date(t.at).toLocaleTimeString()}</time>
                  <span>
                    {title(t.action)} ·{" "}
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
                    {t.reason && <small>{t.reason}</small>}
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
