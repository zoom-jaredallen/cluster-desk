import {
  Play,
  Square,
  RotateCw,
  SquareTerminal,
  Settings2,
  Ellipsis,
  Trash2,
  Pause,
  Tags,
  X,
} from "lucide-react";
import { useTasks } from "./vm-tasks";
import { guestURL, query, listURL } from "./vm-route";
import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { Drawer } from "./components";
import { DeleteReview, OpenDeletion } from "./vm-delete";
import { ToolButton } from "./vm-tool-button";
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
import "./vm-toolbar.css";

type Props = {
  hidden?: number;
  single?: boolean;
  selection: VM[];
  inventory: VM[];
  admin: boolean;
  canManage: (namespace: string) => boolean;
  clear: () => void;
  refresh: () => void;
  children?: ReactNode;
};
const labelsKey = "clusterdesk.vm.actionLabels";
function initialLabels() {
  try {
    const saved = localStorage.getItem(labelsKey);
    if (saved !== null) return saved === "true";
  } catch {}
  return matchMedia("(pointer: coarse)").matches;
}
function possible(v: VM, a: Power) {
  return a === "start" || a === "stop"
    ? available(v, a)
    : v.status === (a === "resume" ? "Paused" : "Running");
}
const powerIcons = {
  start: Play,
  stop: Square,
  restart: RotateCw,
  pause: Pause,
  resume: Play,
};
export function VMToolbar(props: Props) {
  const [labels, setLabels] = useState(initialLabels);
  const [review, setReview] = useState<
    Power | "more" | { deleteUID: string }
  >();
  const chosen = props.selection;
  const live = chosen.map((v) => props.inventory.find((x) => sameVM(v, x)));
  const one = chosen.length === 1 ? live[0] : undefined;
  const singleReason =
    chosen.length !== 1
      ? "Select exactly one virtual machine."
      : !one
        ? "VM changed, disappeared or was replaced. Select it again."
        : props.hidden
          ? "The selected VM is outside this page. Show it before continuing."
          : "";
  const tasks = useTasks();
  const access =
    one && tasks.deleting(one.uid)
      ? "Deletion already requested. Follow removal in Recent tasks."
      : !props.admin || !one || !props.canManage(one.namespace)
        ? "Deletion requires administrator access in this namespace."
        : "";
  const openDelete = () => {
    if (one && !singleReason && !tasks.deleting(one.uid))
      setReview({ deleteUID: one.uid });
  };
  // A review belongs to the visible object that opened it, even across refreshes.
  const deleting = typeof review === "object";
  const currentReview =
    deleting && review.deleteUID === one?.uid && !singleReason;
  useLayoutEffect(() => {
    if (deleting && !currentReview) setReview(undefined);
  }, [deleting, currentReview]);
  const dismiss = () => setReview(undefined);
  function go(pane: "Console" | "Settings") {
    if (one) {
      dismiss();
      location.hash = guestURL(
        one,
        pane,
        props.single && query().get("inspect") === "1",
      );
    }
  }
  function power(a: Power) {
    const count = live.filter(
      (v, i) =>
        v &&
        v.instanceUID === chosen[i].instanceUID &&
        props.canManage(v.namespace) &&
        possible(v, a),
    ).length;
    const Icon = powerIcons[a];
    return {
      name: title(a),
      icon: <Icon />,
      styleName: a,
      description:
        impact[a] +
        " Review " +
        count +
        " possible target" +
        (count === 1 ? "" : "s") +
        ".",
      blocked: !chosen.length
        ? "Select a virtual machine first."
        : !count
          ? chosen.length === 1 && !one
            ? singleReason
            : !live.some((v) => v && props.canManage(v.namespace))
              ? "No selected VM is writable."
              : live.some(
                    (v, i) => !v || v.instanceUID !== chosen[i].instanceUID,
                  )
                ? "The selection changed. Select the current guest again."
                : {
                    start: "Select a stopped VM.",
                    stop: "Select a running, paused, starting or failed guest.",
                    restart: "Select a running VM.",
                    pause: "Select a running VM.",
                    resume: "Select a paused VM.",
                  }[a]
          : "",
      run: () => setReview(a),
    };
  }
  const consoleAction = {
    name: "Console",
    icon: <SquareTerminal />,
    description: "Open the guest console.",
    blocked:
      singleReason ||
      (one?.status !== "Running"
        ? "Start the guest to use its console."
        : one.graphicsDisabled && one.serialDisabled
          ? "Both console devices are disabled."
          : ""),
    run: () => go("Console"),
  };
  const settings = {
    name: "Settings",
    icon: <Settings2 />,
    description: "Open VM settings.",
    blocked: singleReason,
    run: () => go("Settings"),
  };
  const deletion = {
    name: "Review VM deletion",
    label: "Delete VM",
    icon: <Trash2 />,
    styleName: "trash",
    description:
      access ||
      (one?.status !== "Stopped" || one.instanceUID
        ? "Review why deletion is blocked. Stop the guest separately."
        : "Review disks and confirm the VM name."),
    blocked: singleReason || (one && tasks.deleting(one.uid) ? access : ""),
    run: openDelete,
  };
  function toggleLabels() {
    setLabels(!labels);
    try {
      localStorage.setItem(labelsKey, String(!labels));
    } catch {}
  }
  function accepted() {
    if (!one) return;
    dismiss();
    props.clear();
    props.refresh();
    if (props.single && query().get("uid") === one.uid)
      location.hash = listURL();
    requestAnimationFrame(() => {
      const next =
        document.querySelector<HTMLElement>(
          '[data-guest]:not([data-guest="' + CSS.escape(one.uid) + '"])',
        ) ?? document.querySelector<HTMLElement>(".vm-body input[type=search]");
      next?.focus({ preventScroll: true });
    });
  }
  return (
    <>
      <div
        className={"fleet-power vm-toolbar" + (labels ? " with-labels" : "")}
        role="group"
        aria-label="VM actions"
      >
        <div className="vm-command">
          <div className="vm-tools">
            {(["start", "stop", "restart"] as const).map((a) => (
              <ToolButton key={a} {...power(a)} />
            ))}
          </div>
          <div className="vm-tools">
            <ToolButton {...consoleAction} />
            <ToolButton {...settings} styleName="settings" />
            <ToolButton
              name="More"
              icon={<Ellipsis />}
              description="All actions, including pause and resume."
              run={() => setReview("more")}
            />
          </div>
          <div className="vm-tools vm-danger-group">
            <ToolButton {...deletion} />
          </div>
        </div>
        <div className="vm-selection">
          {!props.single && (
            <>
              <span aria-live="polite">
                {chosen.length ? (
                  <>
                    <strong>{chosen.length} selected</strong>
                    {chosen.length === 1
                      ? " · " + chosen[0].namespace + "/" + chosen[0].name
                      : ""}
                    {props.hidden
                      ? " · " + props.hidden + " outside this page"
                      : ""}
                    {chosen.length === 50 ? " · Selection limit reached" : ""}
                  </>
                ) : (
                  "Select VMs to act"
                )}
              </span>
              {chosen.length > 0 && (
                <ToolButton
                  name="Clear selection"
                  label="Clear"
                  icon={<X />}
                  description="Deselect all virtual machines."
                  run={props.clear}
                />
              )}
            </>
          )}
          <ToolButton
            name="Show action labels"
            label="Labels"
            pressed={labels}
            icon={<Tags />}
            description={
              labels
                ? "Hide labels beside the icons."
                : "Show labels beside the icons."
            }
            run={toggleLabels}
          />
        </div>
      </div>
      {review === "more" ? (
        <Drawer title="VM actions" onClose={dismiss}>
          <div className="vm-more">
            {[
              power("start"),
              power("stop"),
              power("restart"),
              power("pause"),
              power("resume"),
              consoleAction,
              settings,
              deletion,
            ].map((item) => (
              <button
                key={item.name}
                disabled={!!item.blocked}
                onClick={item.run}
                aria-label={item.name}
              >
                {item.icon}
                <span>
                  {item === deletion ? "Delete VM" : item.name}
                  <small>{item.blocked || item.description}</small>
                </span>
              </button>
            ))}
          </div>
        </Drawer>
      ) : currentReview && one ? (
        <DeleteReview
          key={[one.uid, one.status, one.instanceUID].join("/")}
          vm={one}
          blocked={
            singleReason ||
            (!props.admin || !props.canManage(one.namespace) ? access : "")
          }
          close={dismiss}
          stop={() => setReview("stop")}
          accepted={accepted}
        />
      ) : review && !deleting ? (
        <BulkReview {...props} action={review} close={dismiss} />
      ) : null}
      <OpenDeletion.Provider
        value={one && tasks.deleting(one.uid) ? null : openDelete}
      >
        {props.children}
      </OpenDeletion.Provider>
    </>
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
