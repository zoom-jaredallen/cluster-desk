import {
  Play,
  Square,
  RotateCw,
  SquareTerminal,
  ChevronDown,
} from "lucide-react";
import { useTasks } from "./vm-tasks";
import { guestURL } from "./vm-route";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Drawer } from "./components";
import type { VM } from "./model";
import type { VMAdministration } from "./api/generated";
import {
  administration,
  available,
  impact,
  powerVM,
  sameVM,
  title,
  type Power,
} from "./vm-operations";

type Props = {
  hidden?: number;
  single?: boolean;
  selection: VM[];
  inventory: VM[];
  canManage: (namespace: string) => boolean;
  clear: () => void;
  refresh: () => void;
};
export function BulkPower(props: Props) {
  const [action, setAction] = useState<Power>("start"),
    [review, setReview] = useState(false);
  const [more, show] = useState(false);
  const chosen = props.selection,
    one =
      chosen.length === 1
        ? props.inventory.find((v) => sameVM(v, chosen[0]))
        : undefined;
  function eligible(a: Power) {
    return chosen.some((v) => {
      const live = props.inventory.find((x) => sameVM(v, x));
      return (
        live &&
        props.canManage(live.namespace) &&
        (a === "restart" ? live.status === "Running" : available(live, a))
      );
    });
  }
  return (
    <div className="fleet-power" role="group" aria-label="VM actions">
      {(
        [
          ["start", Play],
          ["stop", Square],
          ["restart", RotateCw],
        ] as const
      ).map(([a, Icon]) => (
        <button
          key={a}
          disabled={!eligible(a)}
          title={eligible(a) ? impact[a] : "Select an eligible writable VM"}
          onClick={() => {
            setAction(a);
            setReview(true);
          }}
        >
          <Icon size={16} />
          {title(a)}
        </button>
      ))}
      {!props.single && (
        <button
          disabled={one?.status !== "Running"}
          title="Select one running guest"
          onClick={() => {
            if (one) location.hash = guestURL(one, "Console");
          }}
        >
          <SquareTerminal size={16} />
          Console
        </button>
      )}
      <button
        disabled={!chosen.length}
        aria-expanded={more}
        onClick={() => show(!more)}
      >
        More
        <ChevronDown size={14} />
      </button>
      {!props.single && (
        <span className="fleet-count">
          {chosen.length
            ? chosen.length + " selected · 50 maximum"
            : "Select VMs to act"}
          {props.hidden ? " · " + props.hidden + " outside this page" : ""}
        </span>
      )}
      {!props.single && chosen.length > 0 && (
        <button className="text" onClick={props.clear}>
          Clear selection
        </button>
      )}
      {more && chosen.length > 0 && (
        <div className="vm-line">
          <select
            aria-label="Bulk power action"
            value={action}
            onChange={(e) => setAction(e.target.value as Power)}
          >
            {(Object.keys(impact) as Power[]).map((x) => (
              <option key={x} value={x}>
                {title(x)}
              </option>
            ))}
          </select>
          <button onClick={() => setReview(true)}>Review selection</button>
        </div>
      )}
      {review && (
        <BulkReview {...props} action={action} close={() => setReview(false)} />
      )}
    </div>
  );
}
type Row = {
  report?: VMAdministration;
  reason?: string;
  outcome?: string;
  pending?: boolean;
};
function BulkReview({
  selection: initialSelection,
  action,
  close,
  inventory,
  canManage,
  clear,
  refresh,
}: Props & { action: Power; close: () => void }) {
  const [selection] = useState(initialSelection);
  const [rows, setRows] = useState<Record<string, Row>>({}),
    [phase, setPhase] = useState<"review" | "sending" | "done">("review");
  const tasks = useTasks();
  const latest = useRef({ inventory, canManage }),
    mounted = useRef(true);
  useLayoutEffect(() => {
    latest.current = { inventory, canManage };
  }, [inventory, canManage]);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  function update(vm: VM, row: Row) {
    setRows((old) => ({ ...old, [vm.uid]: { ...old[vm.uid], ...row } }));
  }
  function current(vm: VM) {
    return latest.current.canManage(vm.namespace)
      ? latest.current.inventory.find((x) => sameVM(vm, x))
      : undefined;
  }
  useEffect(() => {
    const abort = new AbortController();
    async function load() {
      for (const vm of selection) {
        if (abort.signal.aborted) return;
        if (!current(vm)) {
          update(vm, {});
          continue;
        }
        try {
          if (
            (action === "resume" && vm.status !== "Paused") ||
            (["restart", "pause"].includes(action) && vm.status !== "Running")
          ) {
            update(vm, { reason: "Unavailable for this VM." });
            continue;
          }
          const check = await fetch(
            "/api/v1/namespaces/" +
              encodeURIComponent(vm.namespace) +
              "/permissions/" +
              action +
              "?" +
              new URLSearchParams({ name: vm.name, refresh: "1" }),
            {
              signal: AbortSignal.any([
                abort.signal,
                AbortSignal.timeout(12000),
              ]),
              cache: "no-store",
            },
          );
          if (!check.ok) throw Error("Cannot verify permission");
          const permission = await check.json();
          if (!permission.allowed || permission.state !== "allowed") {
            update(vm, { reason: permission.reason || "Permission denied" });
            continue;
          }
          if (action === "start" || action === "stop") {
            update(vm, {});
            continue;
          }
          const report = await administration(vm, abort.signal);
          if (
            vm.instanceUID &&
            report.instanceUID &&
            report.instanceUID !== vm.instanceUID
          ) {
            update(vm, { reason: "Guest instance changed. Select it again." });
            continue;
          }
          if (!abort.signal.aborted) update(vm, { report });
        } catch (e) {
          if (!abort.signal.aborted) update(vm, { reason: String(e) });
        }
      }
    }
    void load();
    return () => abort.abort();
  }, [selection, action]);
  function reason(vm: VM, live: VM | undefined) {
    if (!live) return "VM changed, disappeared or is read-only.";
    if (live.instanceUID !== vm.instanceUID)
      return "Guest instance changed. Select it again.";
    if (!rows[vm.uid]) return "Checking…";
    return (
      rows[vm.uid].reason ||
      (!available(live, action, rows[vm.uid].report)
        ? "Unavailable for this VM."
        : "")
    );
  }
  const decisions = selection.map((vm) => ({
    vm,
    skip: reason(
      vm,
      canManage(vm.namespace)
        ? inventory.find((x) => sameVM(vm, x))
        : undefined,
    ),
  }));
  const count = decisions.filter((x) => !x.skip).length;
  const ready = selection.every((vm) => !!rows[vm.uid]);
  async function submit() {
    setPhase("sending");
    if (tasks.batch) {
      const eligible = decisions.filter(({ vm, skip }) => {
        const why = skip || reason(vm, current(vm));
        if (why) update(vm, { outcome: "Skipped · " + why });
        return !why;
      });
      if (eligible.length)
        try {
          await tasks.batch(
            action,
            eligible.map(({ vm }) => {
              const report = rows[vm.uid].report;
              return {
                namespace: vm.namespace,
                name: vm.name,
                uid: vm.uid,
                instanceUID: report?.instanceUID || vm.instanceUID,
                resourceVersion: report?.resourceVersion,
                instanceVersion: report?.instanceVersion,
              };
            }),
          );
          eligible.forEach(({ vm }) => update(vm, { outcome: "Queued" }));
        } catch (e) {
          eligible.forEach(({ vm }) => update(vm, { outcome: String(e) }));
        }
      refresh();
      setPhase("done");
      return;
    }
    const queue = decisions.map((d) => ({
      ...d,
      id: tasks.enqueue(d.vm, action),
    }));
    for (const { vm, skip, id } of queue) {
      if (!tasks.alive()) return;
      const live = current(vm),
        why = skip || reason(vm, live);
      if (why || !live) {
        tasks.set(id, "Skipped", why);
        update(vm, { outcome: "Skipped · " + why });
        continue;
      }
      update(vm, { pending: true });
      try {
        await tasks.send(
          {
            ...live,
            instanceUID: rows[vm.uid].report?.instanceUID || live.instanceUID,
          },
          action,
          () => powerVM(live, action, rows[vm.uid].report),
          id,
        );
        update(vm, { outcome: "Accepted", pending: false });
      } catch (e) {
        update(vm, {
          outcome: e instanceof Error ? e.message : "Unable to confirm request",
          pending: false,
        });
      }
    }
    refresh();
    setPhase("done");
  }
  function dismiss() {
    if (phase === "sending") return;
    close();
    if (phase === "done") {
      clear();
      refresh();
    }
  }
  return (
    <Drawer
      title={title(action) + " virtual machines"}
      onClose={dismiss}
      footer={
        <>
          <button disabled={phase === "sending"} onClick={dismiss}>
            {phase === "done" ? "Done" : "Cancel"}
          </button>
          {phase !== "done" && (
            <button
              className="primary"
              disabled={!ready || !count || phase === "sending"}
              onClick={submit}
            >
              {phase === "sending"
                ? "Sending requests…"
                : title(action) +
                  " " +
                  count +
                  " VM" +
                  (count === 1 ? "" : "s")}
            </button>
          )}
        </>
      }
    >
      <p>{impact[action]}</p>
      <strong>
        {ready
          ? count + " eligible · " + (selection.length - count) + " skipped"
          : "Checking permissions and guest identities…"}
      </strong>
      <p className="hint">
        Each request runs independently. Follow observed results in Recent
        tasks.{" "}
        {tasks.batch
          ? "Once queued, requests continue after you close this tab."
          : "Keep this tab open while requests are sent."}
      </p>
      <ul className="bulk-results" aria-live="polite">
        {decisions.map(({ vm, skip }) => {
          const row = rows[vm.uid];
          return (
            <li key={vm.uid}>
              <strong>
                {vm.namespace}/{vm.name}
              </strong>
              <small>{vm.status} at selection</small>
              <span
                className={
                  row?.outcome === "Accepted" || row?.outcome === "Queued"
                    ? "accepted"
                    : row?.outcome
                      ? "error"
                      : ""
                }
              >
                {row?.outcome ||
                  (row?.pending
                    ? "Sending…"
                    : skip ||
                      (phase === "sending" ? "Queued" : "Ready to " + action))}
              </span>
            </li>
          );
        })}
      </ul>
    </Drawer>
  );
}
