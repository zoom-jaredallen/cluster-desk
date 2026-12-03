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
  selection: VM[];
  inventory: VM[];
  canManage: (namespace: string) => boolean;
  clear: () => void;
  refresh: () => void;
};
export function BulkPower(props: Props) {
  const [action, setAction] = useState<Power>("start"),
    [review, setReview] = useState(false);
  return (
    <div className="bulk-bar">
      <strong>{props.selection.length} selected · 50 maximum</strong>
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
      <button className="primary" onClick={() => setReview(true)}>
        Review selection
      </button>
      <button onClick={props.clear}>Clear selection</button>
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
  selection,
  action,
  close,
  inventory,
  canManage,
  clear,
  refresh,
}: Props & { action: Power; close: () => void }) {
  const [rows, setRows] = useState<Record<string, Row>>({}),
    [phase, setPhase] = useState<"review" | "sending" | "done">("review");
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
        if (!current(vm) || action === "start" || action === "stop") {
          update(vm, {});
          continue;
        }
        try {
          const report = await administration(vm, abort.signal);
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
    for (const { vm, skip } of decisions) {
      if (!mounted.current) return;
      const live = current(vm),
        why = skip || reason(vm, live);
      if (why || !live) {
        update(vm, { outcome: "Skipped · " + why });
        continue;
      }
      update(vm, { pending: true });
      try {
        await powerVM(live, action, rows[vm.uid].report);
        update(vm, { outcome: "Accepted", pending: false });
      } catch (e) {
        update(vm, {
          outcome: e instanceof Error ? e.message : "Unable to confirm request",
          pending: false,
        });
      }
    }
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
      <p className="hint">
        Each request runs independently. Check VM status after acceptance. Close
        this review after all requests finish.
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
                  row?.outcome === "Accepted"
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
