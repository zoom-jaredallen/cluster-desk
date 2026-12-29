import { preferenceKey } from "./preference-key";
import { pendingBoot } from "./vm-operations";
import {
  Play,
  Square,
  RotateCw,
  SquareTerminal,
  Settings2,
  Ellipsis,
  Trash2,
  Pause,
  Captions,
  ListChecks,
  Star,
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
import { GitReview } from "./git-vm";
import { DeleteReview, OpenDeletion } from "./vm-delete";
import { ToolButton } from "./vm-tool-button";
import type { VM, Disk } from "./model";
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
  pageSelection?: VM[];
  remove?: (vm: VM) => void;
  favourite?: () => void;
  single?: boolean;
  selection: VM[];
  inventory: VM[];
  disks: Disk[];
  admin: boolean;
  canManage: (namespace: string) => boolean;
  clear: () => void;
  refresh: () => void;
  children?: ReactNode;
};
const labelsKey = "clusterdesk.vm.actionLabels";
function initialLabels() {
  try {
    const saved =
      localStorage.getItem(preferenceKey(labelsKey)) ??
      localStorage.getItem(labelsKey);
    if (saved !== null) return saved === "true";
  } catch {}
  return false;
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
  const [showSelected, show] = useState(false);
  const deselect = useRef<(HTMLButtonElement | null)[]>([]);
  const [review, setReview] = useState<
    | Power
    | "more"
    | { uid: string; action: "start" | "stop" | "delete"; owner?: string }
  >();
  const chosen = props.selection;
  const live = chosen.map((v) => props.inventory.find((x) => sameVM(v, x)));
  const one = chosen.length === 1 ? live[0] : undefined;
  const primaryPower: Power =
    one?.status === "Running"
      ? "pause"
      : one?.status === "Paused"
        ? "resume"
        : "start";
  const powerActions: Power[] = [primaryPower, "stop", "restart"];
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
      setReview({ uid: one.uid, action: "delete", owner: one.fluxOwner });
  };
  // A review belongs to the visible object that opened it, even across refreshes.
  const targeted = typeof review === "object";
  const currentReview =
    targeted &&
    review.uid === one?.uid &&
    review.owner === one.fluxOwner &&
    !singleReason;
  useLayoutEffect(() => {
    if (targeted && !currentReview) setReview(undefined);
  }, [targeted, currentReview]);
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
    if (one?.fluxOwner && (a === "start" || a === "stop")) {
      const Icon = powerIcons[a];
      return {
        name: title(a),
        icon: <Icon />,
        styleName: a,
        description: "Review the run strategy in Git. Flux owns this VM.",
        blocked:
          singleReason ||
          (!props.admin || !props.canManage(one.namespace)
            ? "A cluster administrator must change this VM in Git."
            : !possible(one, a)
              ? "This action is unavailable in the current guest state."
              : ""),
        run: () => setReview({ uid: one.uid, owner: one.fluxOwner, action: a }),
      };
    }
    const count = live.filter(
      (v, i) =>
        v &&
        v.instanceUID === chosen[i].instanceUID &&
        props.canManage(v.namespace) &&
        !(v.fluxOwner && (a === "start" || a === "stop")) &&
        possible(v, a),
    ).length;
    const Icon = powerIcons[a];
    return {
      name: title(a),
      icon: <Icon />,
      styleName: a,
      description: props.single
        ? impact[a]
        : impact[a] +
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
                    stop: "Select a running, paused, starting, failed or pending provisioning guest. Review Flux guests individually.",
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
      (one?.fluxOwner ? "Review removal through Git and Flux." : "") ||
      (one?.status !== "Stopped" || one.instanceUID
        ? "Review why deletion is blocked. Stop the guest separately."
        : "Review disks and confirm the VM name."),
    blocked: singleReason || (one && tasks.deleting(one.uid) ? access : ""),
    run: openDelete,
  };
  function toggleLabels() {
    setLabels(!labels);
    try {
      localStorage.setItem(preferenceKey(labelsKey), String(!labels));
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
            {powerActions.map((a) => (
              <ToolButton key={a} {...power(a)} />
            ))}
          </div>
          <div className="vm-tools">
            <ToolButton {...consoleAction} />
            <ToolButton {...settings} styleName="settings" />
            <ToolButton
              name="More"
              icon={<Ellipsis />}
              description={
                props.single
                  ? "All VM actions and toolbar preferences."
                  : "All actions, including pause and resume."
              }
              run={() => setReview("more")}
            />
          </div>
          <div className="vm-tools vm-danger-group">
            <ToolButton {...deletion} />
          </div>
        </div>
        {!props.single && (
          <div className="vm-selection">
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
              <>
                <ToolButton
                  name="Show selected"
                  label="Selected"
                  icon={<ListChecks />}
                  description="Review selected VMs and remove individual targets."
                  run={() => show(true)}
                />
                {props.favourite && (
                  <ToolButton
                    name="Favourite selected VMs on this page"
                    label="Favourite"
                    icon={<Star />}
                    description="Add selected VMs on this page to favourites."
                    blocked={
                      props.hidden === chosen.length
                        ? "No selected VM is on this page."
                        : ""
                    }
                    run={props.favourite}
                  />
                )}
              </>
            )}
            {chosen.length > 0 && (
              <ToolButton
                name="Clear selection"
                label="Clear"
                icon={<X />}
                description="Deselect all virtual machines."
                run={props.clear}
              />
            )}
            <ToolButton
              name="Show action labels"
              label={labels ? "Hide labels" : "Show labels"}
              pressed={labels}
              icon={<Captions />}
              description={
                labels
                  ? "Hide labels beside the icons."
                  : "Show labels beside the icons."
              }
              run={toggleLabels}
            />
          </div>
        )}
      </div>
      {showSelected && (
        <Drawer
          title="Selected virtual machines"
          onClose={() => show(false)}
          footer={<button onClick={() => show(false)}>Done</button>}
        >
          <ul className="bulk-results">
            {chosen.map((vm, i) => (
              <li key={vm.uid}>
                <strong>
                  {vm.namespace}/{vm.name}
                </strong>
                <small>
                  {!live[i]
                    ? "Unavailable or replaced"
                    : props.pageSelection?.some((x) => sameVM(x, vm))
                      ? "On this page"
                      : "Outside this page"}
                </small>
                <button
                  ref={(node) => { deselect.current[i] = node; }}
                  aria-label={"Deselect " + vm.namespace + "/" + vm.name}
                  onClick={() => {
                    (deselect.current[i + 1] ?? deselect.current[i - 1])?.focus();
                    props.remove?.(vm);
                    if (chosen.length === 1) show(false);
                  }}
                >
                  Deselect
                </button>
              </li>
            ))}
          </ul>
        </Drawer>
      )}
      {one?.status === "Provisioning" && !singleReason && (
        <div className="vm-provisioning" role="status">
          <strong>Waiting for provisioning</strong>
          {(one.diskNames ?? []).map((name) => {
            const disk = props.disks.find(
              (d) => d.namespace === one.namespace && d.name === name,
            );
            return (
              <div key={name}>
                {name} ·{" "}
                {disk?.phase === "UploadReady"
                  ? "Waiting for an image upload. Open Disks to check this exact target."
                  : disk?.phase || "Check the claim and Events for details."}
              </div>
            );
          })}
          {one.fluxOwner && (
            <small>
              Flux manages the run strategy. Review Stop in Git before removing
              the VM.
            </small>
          )}
        </div>
      )}
      {review === "more" ? (
        <Drawer title="VM actions" onClose={dismiss}>
          <div className="vm-more">
            {props.single && (
              <button
                aria-pressed={labels}
                onClick={() => {
                  toggleLabels();
                  dismiss();
                }}
              >
                <Captions />
                {labels ? "Hide action labels" : "Show action labels"}
              </button>
            )}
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
      ) : targeted && currentReview && one && one.fluxOwner ? (
        <GitReview
          key={[one.uid, review.action].join("/")}
          vm={one}
          initial={review.action}
          admin={props.admin && props.canManage(one.namespace)}
          close={dismiss}
        />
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
      ) : review && !targeted ? (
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
  skipped?: boolean;
};
function BulkReview({
  selection: initialSelection,
  pageSelection,
  action,
  close,
  inventory,
  canManage,
  clear,
  refresh,
}: Props & { action: Power; close: () => void }) {
  const [selection] = useState(initialSelection);
  const [outside] = useState(() =>
    selection.filter(
      (v) => pageSelection && !pageSelection.some((x) => sameVM(x, v)),
    ),
  );
  const [includeOutside, include] = useState(false);
  const visible = useRef(pageSelection);
  useLayoutEffect(() => {
    visible.current = pageSelection;
  }, [pageSelection]);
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
        if (
          !current(vm) ||
          (vm.fluxOwner && (action === "start" || action === "stop"))
        ) {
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
          if (
            action === "start" ||
            (action === "stop" && !pendingBoot(vm.status))
          ) {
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
  function reason(vm: VM, live: VM | undefined, currentPage = pageSelection) {
    if (!live) return "VM changed, disappeared or is read-only.";
    if (outside.some((x) => sameVM(x, vm))) {
      if (!includeOutside)
        return "Outside this page. Excluded from this request.";
    } else if (currentPage && !currentPage.some((x) => sameVM(x, vm)))
      return "This VM left the page. Review it again.";
    if (live.fluxOwner !== vm.fluxOwner)
      return "Management changed. Select the VM again.";
    if (live.instanceUID !== vm.instanceUID)
      return "Guest instance changed. Select it again.";
    if (live.fluxOwner && (action === "start" || action === "stop"))
      return "Flux manages this guest. Review it individually in Git.";
    if (!rows[vm.uid]) return "Checking…";
    if (
      action === "stop" &&
      (pendingBoot(live.status) || pendingBoot(vm.status))
    ) {
      const r = rows[vm.uid].report;
      if (
        live.status !== vm.status ||
        !r?.resourceVersion ||
        !r.instanceVersion ||
        r.instanceUID !== live.instanceUID
      )
        return (
          rows[vm.uid].reason ||
          "The pending instance changed or cannot be verified. Review again."
        );
    }
    return (
      rows[vm.uid].reason ||
      (!available(live, action, rows[vm.uid].report)
        ? "Unavailable for this VM."
        : "")
    );
  }
  const [submitted, setSubmitted] = useState<{ vm: VM; skip: string }[]>();
  const decisions = submitted ?? selection.map((vm) => ({
    vm,
    skip: reason(
      vm,
      canManage(vm.namespace)
        ? inventory.find((x) => sameVM(vm, x))
        : undefined,
    ),
  }));
  const count = decisions.filter((x) => !x.skip).length;
  const skipped = selection.filter((vm) => rows[vm.uid]?.skipped).length;
  const ready = selection.every((vm) => !!rows[vm.uid]);
  async function submit() {
    setSubmitted(decisions);
    setPhase("sending");
    if (tasks.batch) {
      const eligible = decisions.filter(({ vm, skip }) => {
        const why = skip || reason(vm, current(vm), visible.current);
        if (why) update(vm, { skipped: true, outcome: "Skipped · " + why });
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
        why = skip || reason(vm, live, visible.current);
      if (why || !live) {
        tasks.set(id, "Skipped", why);
        update(vm, { skipped: true, outcome: "Skipped · " + why });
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
      {!!outside.length && (
        <label className="vm-check">
          <input
            type="checkbox"
            checked={includeOutside}
            disabled={phase !== "review"}
            onChange={(e) => include(e.target.checked)}
          />
          Include {outside.length} selected VM{outside.length === 1 ? "" : "s"}{" "}
          outside this page
        </label>
      )}
      <strong>
        {phase === "done"
          ? (selection.length - skipped) + " requested · " + skipped + " skipped"
          : ready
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
              <small>
                {vm.status} at selection
                {outside.some((x) => sameVM(x, vm))
                  ? " · Outside this page"
                  : ""}
              </small>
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
