import { GroupHistory } from "./group-history";
import { starters } from "./group-templates";
import { useEvidence } from "./group-evidence";
import {
  groupURL,
  libraryURL,
  libraryTabs,
  type LibraryTab,
  type GroupRoute,
} from "./group-route";
import { useEffect, useState } from "react";
import { Shield, Plus } from "lucide-react";
import type {
  SGChange,
  SGGroup,
  SGState,
  SGResource,
  SGInterface,
} from "./api/generated";
import { Drawer, Badge, PageActions, NameList } from "./components";
import { useRows, RowTable } from "./resource-table";
import { useData } from "./use-data";
import {
  GroupEditor,
  InterfaceEditor,
  GroupTitle,
  Signal,
  contains,
  memberID,
  memberName,
  ruleName,
  groupName,
} from "./security-group-editor";
import "./security-groups.css";

function VerificationSchedule({
  run: s,
}: {
  run: NonNullable<SGState["schedule"]>;
}) {
  const query = new URLSearchParams({ namespace: s.namespace, q: s.name });
  const warning = [
    "Needs attention",
    "Run overdue",
    "Reports unavailable",
    "Invalid run summary",
  ].includes(s.status);
  return (
    <section className="sg-schedule" aria-label="Scheduled verification">
      <div>
        <strong>Scheduled verification</strong>{" "}
        <span className={"sg-signal" + (warning ? " sg-amber" : "")}>
          {s.status}
        </span>
        <p>
          {s.mode === "runner" ? "Application runner" : "External measurements"}{" "}
          · Every {s.interval} {s.interval === 1 ? "minute" : "minutes"}
          {s.at > 0 && (
            <>
              {" "}
              · Last report{" "}
              <time dateTime={new Date(s.at * 1000).toISOString()}>
                {new Date(s.at * 1000).toLocaleString()}
              </time>
            </>
          )}
        </p>
        {s.status === "Waiting for measurements" ? (
          <p>
            The job ran without samples. Supply paired allow and deny results to
            verify an interface.
          </p>
        ) : (
          s.at > 0 && (
            <p>
              {s.accepted} processed · {s.failed} failed · {s.rejected} rejected
            </p>
          )
        )}
        {s.accepted > 0 && (
          <p>
            {s.matched} of {s.accepted} results currently apply to accessible
            interfaces.
            {s.matched < s.accepted &&
              " Check the policy, guest identity and sample time."}
          </p>
        )}
        {warning && <p>Review the latest job and its measurement source.</p>}
      </div>
      <a href={"#/workloads?" + query}>View jobs</a>
    </section>
  );
}

const endpoint = "/api/v1/security-groups";
const changed = (r: SGResource) => r.action !== "Current";
const resourceID = (r: SGResource) => [r.namespace, r.kind, r.name].join("/");
type Edit = { state: SGState; uid: string; network: string };
type Review = { before: SGState; after: SGState; input: SGChange };

function Messages({ state }: { state: SGState }) {
  return (
    <>
      {state.blockers.map((b) => (
        <p key={b} className="sg-warn">
          Rollout blocked · {b}
        </p>
      ))}
      {state.warnings.map((w) => (
        <p key={w} className="sg-warn">
          {w}
        </p>
      ))}
    </>
  );
}
function Manifest({ row }: { row: SGResource }) {
  return (
    <div className="sg-stack">
      <p>{row.status}</p>
      {[
        ["Current", row.before],
        ["Proposed", row.after],
      ].map(([title, value]) => (
        <div key={title}>
          <b>{title}</b>
          <pre>{value || "Absent"}</pre>
        </div>
      ))}
    </div>
  );
}
function Definition({ state, id }: { state: SGState; id: string }) {
  const g = state.groups.find((g) => g.id === id);
  if (!g) return <p>Absent</p>;
  return (
    <div>
      <GroupTitle group={g} />
      <p>
        {g.template ? "Template" : "Group"} · Revision {g.revision} · Isolate{" "}
        {[g.ingress ? "ingress" : "", g.egress ? "egress" : ""]
          .filter(Boolean)
          .join(" and ")}
      </p>
      {g.rules.map((r, i) => (
        <p key={i}>{ruleName(state.groups, r)}</p>
      ))}
      {!g.rules.length && <p>No allowances</p>}
      {g.members.map((m) => (
        <p key={memberID(m)}>
          {memberName(m)}{" "}
          <small>
            {m.uid} {m.attachmentUID}
          </small>
        </p>
      ))}
      {!g.members.length && <p>No assignments</p>}
    </div>
  );
}
function ReviewDrawer({
  review,
  close,
  confirm,
  busy,
}: {
  review: Review;
  close: () => void;
  confirm: () => void;
  busy: boolean;
}) {
  const [agree, set] = useState(false);
  const { before, after, input } = review,
    apply = input.operation === "rollout";
  const ids = Array.from(
    new Set([...before.groups, ...after.groups].map((g) => g.id)),
  ).filter(
    (id) =>
      JSON.stringify(before.groups.find((g) => g.id === id)) !==
      JSON.stringify(after.groups.find((g) => g.id === id)),
  );
  const rows = after.resources.filter(changed);
  const namespaces = Array.from(new Set(rows.map((r) => r.namespace))).sort();
  const intentOnly = after.interfaces.filter(
    (n) =>
      n.provider === "multus" &&
      after.groups.some((g) => contains(g, n.member)),
  );
  return (
    <Drawer
      title={apply ? "Review rollout" : "Review library changes"}
      onClose={close}
      footer={
        <>
          <button disabled={busy} onClick={close}>
            Back
          </button>
          <button
            className="primary"
            disabled={!agree || busy}
            onClick={confirm}
          >
            {busy
              ? "Working…"
              : apply
                ? "Apply rollout"
                : input.operation === "rollback"
                  ? "Restore library"
                  : "Save library"}
          </button>
        </>
      }
    >
      <div className="sg-stack">
        <p className="sg-info">
          {apply
            ? "Kubernetes dry run passed · " +
              (input.namespace || "All accessible namespaces") +
              ". Changes run sequentially. If interrupted, refresh and review the remaining work."
            : "This saves the central library across namespaces. Apply policy and VM template changes separately in Rollout."}
        </p>
        {ids.map((id) => (
          <div className="sg-rule" key={id}>
            <b>Before</b>
            <Definition state={before} id={id} />
            <b>After</b>
            <Definition state={after} id={id} />
          </div>
        ))}
        <h3>
          {apply ? "Reviewed changes" : "Pending rollout after save"} ·{" "}
          {rows.length}
        </h3>
        {!!namespaces.length && (
          <div>
            Resource changes in{" "}
            <NameList items={namespaces} label="namespaces" />
          </div>
        )}
        {rows.map((r) => (
          <details key={resourceID(r)}>
            <summary>
              {r.action} · {resourceID(r)}
            </summary>
            <Manifest row={r} />
          </details>
        ))}
        <Messages state={after} />
        <p className="sg-warn">
          Policies on the same network combine with other allowances. First
          isolation can interrupt DNS, management or migration. Removing the
          last isolation can reopen traffic. Keep a separate isolation group
          assigned if needed. Cross-namespace peers can be affected during
          staged rollout. Running guests may need a separately scheduled
          restart.
        </p>
        <label className="sg-check">
          <input
            type="checkbox"
            checked={agree}
            onChange={(e) => set(e.target.checked)}
          />
          I reviewed the affected namespaces and interface coverage.{" "}
          {apply &&
            intentOnly.length > 0 &&
            "I understand that intent-only interfaces remain outside this rollout."}
        </label>
        <small>
          Review expires at{" "}
          {new Date(after.expires * 1000).toLocaleTimeString()}.
        </small>
      </div>
    </Drawer>
  );
}
function Directory({
  tab,
  state,
  namespace,
  writable,
  open,
  preview,
  busy,
}: {
  state: SGState;
  namespace: string;
  writable: boolean;
  tab: LibraryTab;
  open: (e: Edit) => void;
  preview: (op: string, scope?: string) => void;
  busy: boolean;
}) {
  const [scope, setScope] = useState(namespace),
    [inspect, show] = useState<SGResource>();
  const providers = new Map(
    state.interfaces.map((n) => [memberID(n.member), n.provider]),
  );
  function coverage(g: SGGroup) {
    const paths = new Set(g.members.map((m) => providers.get(memberID(m))));
    if (!paths.size) return "Unassigned";
    if (paths.has(undefined) || paths.has("unknown")) return "Needs review";
    if (paths.size > 1) return "Mixed coverage";
    if (paths.has("multi-network-policy")) return "Multus provider";
    if (!paths.has("primary")) return "Intent only";
    return "Primary only";
  }
  const evidence = useEvidence(state.interfaces);
  const templates = useRows({
    name: "Group templates",
    rows: state.groups.filter((g) => g.template),
    extra: (g) => [
      g.description,
      ...g.rules.map((r) => ruleName(state.groups, r)),
    ],
    columns: [
      {
        key: "name",
        label: "Template",
        value: (g) => g.name,
        render: (g) => (
          <a className="sg-link" href={groupURL(namespace, g.id)}>
            <GroupTitle group={g} />
          </a>
        ),
      },
      { key: "rules", label: "Rules", value: (g) => g.rules.length },
      { key: "revision", label: "Revision", value: (g) => g.revision },
      {
        key: "use",
        label: "Action",
        value: () => (writable ? "Use template" : "View"),
        render: (g) => (
          <a href={groupURL(namespace, writable ? "copy-" + g.id : g.id)}>
            {writable ? "Use template" : "View"}
          </a>
        ),
      },
    ],
  });
  const groups = useRows({
    name: "Security groups",
    rows: state.groups.filter((g) => !g.template),
    placeholder: "Search groups, rules or VMs",
    extra: (g) => [
      g.description,
      ...g.members.map(memberName),
      ...g.rules.map((r) => ruleName(state.groups, r)),
    ],
    facets: [
      {
        key: "coverage",
        label: "Coverage",
        all: "All coverage",
        value: coverage,
      },
    ],
    columns: [
      {
        key: "name",
        label: "Group",
        value: (g) => g.name,
        render: (g) => (
          <a className="sg-link" href={groupURL(namespace, g.id)}>
            <GroupTitle group={g} />
          </a>
        ),
      },
      { key: "rev", label: "Revision", value: (g) => g.revision },
      {
        key: "inbound",
        label: "Inbound",
        value: (g) => g.rules.filter((r) => r.direction === "Ingress").length,
        render: (g) =>
          g.ingress
            ? g.rules.filter((r) => r.direction === "Ingress").length +
              " allowed"
            : "Inherited",
      },
      {
        key: "outbound",
        label: "Outbound",
        value: (g) => g.rules.filter((r) => r.direction === "Egress").length,
        render: (g) =>
          g.egress
            ? g.rules.filter((r) => r.direction === "Egress").length +
              " allowed"
            : "Inherited",
      },
      {
        key: "ns",
        label: "Namespaces",
        value: (g) => new Set(g.members.map((m) => m.namespace)).size,
      },
      { key: "coverage", label: "Target paths", value: coverage },
      {
        key: "members",
        label: "Interfaces",
        value: (g) => g.members.length,
        render: (g) => (
          <a href={groupURL(namespace, g.id, "interfaces")}>
            {g.members.length} · {writable ? "Assign" : "View"}
          </a>
        ),
      },
    ],
  });
  const membership = (n: SGInterface) =>
    state.groups.filter((g) => contains(g, n.member)).map((g) => g.name);
  const interfaces = useRows({
    name: "VM interfaces",
    rows: state.interfaces.filter(
      (n) => !namespace || n.member.namespace === namespace,
    ),
    extra: (n) => [n.attachment, n.status, n.binding, ...n.policies],
    facets: [
      {
        key: "enforcement",
        label: "Filter enforcement",
        all: "All enforcement states",
        value: evidence.label,
      },
      {
        key: "provider",
        label: "Provider",
        all: "All paths",
        value: (n) => n.provider,
      },
      {
        key: "ns",
        label: "Namespace",
        all: "All namespaces",
        value: (n) => n.member.namespace,
      },
      {
        key: "arch",
        label: "Architecture",
        all: "All architectures",
        value: (n) => n.architecture || "Unknown",
      },
    ],
    columns: [
      {
        key: "vm",
        label: "Virtual machine",
        value: (n) => n.member.vm,
        render: (n) => (
          <button
            className="text"
            onClick={() =>
              open({ state, uid: n.member.uid, network: n.member.network })
            }
          >
            {n.member.vm}
          </button>
        ),
      },
      { key: "ns", label: "Namespace", value: (n) => n.member.namespace },
      {
        key: "arch",
        label: "Architecture",
        value: (n) => n.architecture,
        render: (n) => <Badge value={n.architecture} />,
      },
      {
        key: "network",
        label: "Interface",
        value: (n) => n.member.network,
        render: (n) => (
          <>
            {n.member.network}
            <small>
              {n.attachment || "Pod network"} · {n.binding}
            </small>
          </>
        ),
      },
      {
        key: "groups",
        label: "Groups",
        value: (n) => membership(n).join(", "),
        render: (n) => <NameList items={membership(n)} label="groups" />,
      },
      {
        key: "status",
        label: "Enforcement",
        value: evidence.label,
        render: (n) => <Signal nic={n} />,
      },
    ],
  });
  const rows = state.resources.filter((r) => !scope || r.namespace === scope);
  const resources = useRows({
    name: "Rollout resources",
    rows,
    facets: [
      {
        key: "action",
        label: "Action",
        all: "All actions",
        value: (r) => r.action,
      },
    ],
    columns: [
      { key: "ns", label: "Namespace", value: (r) => r.namespace },
      { key: "kind", label: "Kind", value: (r) => r.kind },
      {
        key: "name",
        label: "Resource",
        value: (r) => r.name,
        render: (r) => (
          <button className="text" onClick={() => show(r)}>
            {r.name}
          </button>
        ),
      },
      {
        key: "group",
        label: "Group",
        value: (r) => groupName(state.groups, r.group) || "—",
      },
      { key: "action", label: "Action", value: (r) => r.action },
      { key: "status", label: "Status", value: (r) => r.status },
    ],
  });
  const scopes = Array.from(
    new Set(
      [scope, ...state.resources.map((r) => r.namespace)].filter(Boolean),
    ),
  ).sort();
  return (
    <>
      <PageActions>
        {writable && state.hasPrevious && (
          <button disabled={busy} onClick={() => preview("rollback")}>
            Restore previous
          </button>
        )}
        {writable && tab !== "Templates" && tab !== "History" && (
          <button
            className="primary"
            disabled={busy}
            onClick={() => {
              location.hash = groupURL(namespace, "new");
            }}
          >
            <Plus size={16} />
            Create group
          </button>
        )}
      </PageActions>
      <div className="sg-tabs">
        {libraryTabs.map((t) => (
          <button
            key={t}
            aria-pressed={tab === t}
            onClick={() => {
              location.hash = libraryURL(namespace, t);
            }}
          >
            {t}
            {t === "Rollout"
              ? " · " + state.resources.filter(changed).length
              : ""}
          </button>
        ))}
      </div>
      {tab === "History" ? (
        <GroupHistory entries={state.history || []} />
      ) : tab === "Groups" ? (
        <>
          <div className="panel">
            <RowTable
              view={groups}
              rowKey={(g) => g.id}
              empty="No security groups in this scope."
            />
          </div>
          <p className="library-location">
            Library namespace <strong>{state.namespace}</strong>
          </p>
        </>
      ) : tab === "Templates" ? (
        <>
          {writable && (
            <section className="sg-stack">
              <h2>Starter templates</h2>
              <p>
                Choose a starting point, then specify the allowed addresses or
                groups. Each copy starts without VM assignments.
              </p>
              <div className="starter-list">
                {starters.map((t) => (
                  <a key={t.id} href={groupURL(namespace, "starter-" + t.id)}>
                    <strong>{t.name}</strong>
                    <small>{t.description}</small>
                  </a>
                ))}
              </div>
            </section>
          )}
          <div className="sg-bar">
            <h2>Shared templates</h2>
            {writable && (
              <button
                onClick={() =>
                  (location.hash = groupURL(namespace, "new-template"))
                }
              >
                <Plus size={16} />
                Create template
              </button>
            )}
          </div>
          <div className="panel">
            <RowTable
              view={templates}
              rowKey={(g) => g.id}
              empty="No shared templates. Save a group as a template to reuse its rules."
            />
          </div>
        </>
      ) : tab === "Interfaces" ? (
        <>
          {state.schedule && <VerificationSchedule run={state.schedule} />}
          <p>
            Showing {namespace || "all accessible namespaces"}. Policy status
            refreshes every 30 seconds while this list is visible. Open an
            interface to see the source of a traffic check.
          </p>
          <div className="panel">
            <RowTable
              view={interfaces}
              rowKey={(n) => memberID(n.member)}
              empty="No matching VM interfaces."
            />
          </div>
        </>
      ) : (
        <>
          <div className="sg-bar">
            <label className="field">
              Rollout scope
              <select value={scope} onChange={(e) => setScope(e.target.value)}>
                <option value="">All accessible namespaces</option>
                {scopes.map((ns) => (
                  <option key={ns}>{ns}</option>
                ))}
              </select>
            </label>
            {writable && (
              <button
                className="primary"
                disabled={
                  busy || !!state.blockers.length || !rows.some(changed)
                }
                onClick={() => preview("rollout", scope)}
              >
                Review rollout · {rows.filter(changed).length}
              </button>
            )}
          </div>
          <p>
            Review includes every pending change in the selected scope,
            including filtered rows. Open a resource to compare YAML. Refresh
            after rollout to check launcher labels.
          </p>
          <Messages state={state} />
          <div className="panel">
            <RowTable
              view={resources}
              rowKey={resourceID}
              empty="No managed resources in this scope."
            />
          </div>
          {inspect && (
            <Drawer
              title={inspect.namespace + "/" + inspect.name}
              onClose={() => show(undefined)}
            >
              <Manifest row={inspect} />
            </Drawer>
          )}
        </>
      )}
    </>
  );
}
export function VMGroups({
  vm,
  writable,
}: {
  vm: { uid?: string };
  writable: boolean;
}) {
  const [open, set] = useState(false);
  return (
    <>
      <button disabled={!vm.uid} onClick={() => set(true)}>
        <Shield size={16} />
        Security groups
      </button>
      {open && vm.uid && (
        <Workspace
          uid={vm.uid}
          close={() => set(false)}
          writable={writable}
          namespace=""
          revision={0}
        />
      )}
    </>
  );
}
type Props = { namespace: string; writable: boolean; revision: number };
export function SecurityGroups(props: Props & { route: GroupRoute }) {
  return <Workspace key={props.namespace} {...props} />;
}
function Workspace({
  namespace,
  writable,
  revision,
  uid,
  close,
  route,
}: Props & { uid?: string; close?: () => void; route?: GroupRoute }) {
  const [tick, refresh] = useState(0),
    [edit, setEdit] = useState<Edit>(),
    [review, setReview] = useState<Review>(),
    [busy, setBusy] = useState(false),
    [error, fail] = useState(""),
    [notice, report] = useState("");
  const result = useData<SGState>(endpoint, revision + tick);
  const state = edit?.state || result.data;
  const monitor =
    route?.view === "Interfaces" && !route.id && !edit && !review && !busy;
  useEffect(() => {
    if (!monitor) return;
    const update = () => {
      if (!document.hidden) refresh((n) => n + 1);
    };
    const timer = setInterval(update, 30000);
    document.addEventListener("visibilitychange", update);
    return () => {
      clearInterval(timer);
      document.removeEventListener("visibilitychange", update);
    };
  }, [monitor]);
  useEffect(() => {
    setReview(undefined);
    setEdit(undefined);
    fail("");
    if (route?.id) report("");
  }, [route?.id]);
  function dismiss() {
    if (busy) return;
    fail("");
    setEdit(undefined);
    close?.();
  }
  async function submit(before: SGState, input: SGChange) {
    setBusy(true);
    fail("");
    report("");
    try {
      const response = await fetch(endpoint, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-ClusterDesk-Request": "1",
        },
        body: JSON.stringify(input),
      });
      if (!response.ok) {
        const detail = await response.json().catch(() => ({}));
        throw new Error(detail.message || response.statusText);
      }
      if (!input.confirm) {
        setReview({ before, input, after: await response.json() });
        return;
      }
      setEdit(undefined);
      setReview(undefined);
      const target = route?.id;
      const isTemplate =
        target &&
        (target === "new-template" ||
          target.startsWith("template-") ||
          before.groups.some((g) => g.id === target && g.template));
      if (route?.id) {
        route.dirty.current = "saved";
        location.replace(
          libraryURL(namespace, isTemplate ? "Templates" : "Groups"),
        );
      }
      refresh((n) => n + 1);
      report(
        input.operation === "rollout"
          ? "Rollout submitted. Check the refreshed resources and active launchers."
          : isTemplate
            ? "Template library updated. Existing groups are unchanged."
            : "Library saved. Review pending changes in Rollout.",
      );
    } catch (e) {
      setReview(undefined);
      fail(e instanceof Error ? e.message : "Request failed");
      if (input.confirm) refresh((n) => n + 1);
    } finally {
      setBusy(false);
    }
  }
  if (!state) {
    const text = result.error || "Loading security groups…";
    return close ? (
      <Drawer title="Security groups" onClose={close}>
        {text}
      </Drawer>
    ) : (
      <p>{text}</p>
    );
  }
  function preview(operation: string, scope = "", groups: SGGroup[] = []) {
    if (state)
      void submit(state, {
        operation,
        version: state.version,
        groups,
        namespace: scope,
        confirm: false,
        token: "",
        expires: 0,
      });
  }
  const props = {
    state,
    writable,
    close: dismiss,
    save: (groups: SGGroup[]) => preview("save", "", groups),
    busy,
    error,
  };
  return (
    <section className="sg-stack">
      {!uid && !route?.id && (
        <>
          {notice && (
            <p role="status" className="sg-info">
              {notice}
            </p>
          )}
          {error && !edit && (
            <p role="alert" className="error">
              {error}
            </p>
          )}
          <Directory
            tab={route?.view ?? "Groups"}
            state={result.data || state}
            namespace={namespace}
            writable={writable}
            open={(e) => {
              fail("");
              setEdit(e);
            }}
            preview={preview}
            busy={busy}
          />
        </>
      )}
      {route?.id ? (
        <GroupEditor
          key={route.id}
          state={state}
          route={route}
          namespace={namespace}
          writable={writable}
          busy={busy}
          error={error}
          save={(before, groups) =>
            void submit(before, {
              operation: "save",
              version: before.version,
              groups,
              namespace: "",
              confirm: false,
              token: "",
              expires: 0,
            })
          }
        />
      ) : uid || edit ? (
        <InterfaceEditor
          key={state.version}
          network={edit?.network}
          {...props}
          uid={uid || edit!.uid}
          notice={notice}
        />
      ) : null}
      {review && (
        <ReviewDrawer
          review={review}
          busy={busy}
          close={() => {
            if (!busy) setReview(undefined);
          }}
          confirm={() =>
            submit(review.before, {
              ...review.input,
              confirm: true,
              token: review.after.token,
              expires: review.after.expires,
            })
          }
        />
      )}
    </section>
  );
}
