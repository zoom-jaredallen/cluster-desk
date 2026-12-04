import {
  groupTabs,
  groupURL,
  libraryURL,
  type GroupRoute,
  type GroupTab,
} from "./group-route";
import { useState, useEffect, useLayoutEffect, useRef } from "react";
import { Evidence, useEvidence } from "./group-evidence";
import { draftFor, duplicateRule } from "./group-templates";
import { Plus, Trash2, Shield, Network, Copy } from "lucide-react";
import type {
  SGGroup,
  SGInterface,
  SGMember,
  SGRule,
  SGState,
} from "./api/generated";
import { Badge, Drawer, NameList } from "./components";
import { validNamespace } from "./model";

export const memberID = (m: SGMember) =>
  [m.namespace, m.vm, m.uid, m.network, m.attachmentUID].join("/");
export const memberName = (m: SGMember) =>
  m.namespace + "/" + m.vm + " · " + m.network;
export const contains = (g: SGGroup, m: SGMember) =>
  g.members.some((item) => memberID(item) === memberID(m));
export const groupName = (groups: SGGroup[], id: string) =>
  groups.find((g) => g.id === id)?.name || id;
export const ruleName = (groups: SGGroup[], r: SGRule) =>
  r.direction +
  " · " +
  r.protocol +
  " " +
  r.port +
  (r.endPort !== undefined ? "–" + r.endPort : "") +
  " · " +
  (r.direction === "Ingress" ? "from " : "to ") +
  (r.peer ? groupName(groups, r.peer) : r.cidr) +
  (r.description ? " · " + r.description : "");
export function GroupTitle({ group }: { group: SGGroup }) {
  return (
    <span className="sg-title">
      <span className="sg-emblem">
        <Shield size={20} />
      </span>
      <span>
        <strong>{group.name}</strong>
        {group.description && <small>{group.description}</small>}
      </span>
    </span>
  );
}
const managedPath = (nic: SGInterface) =>
  nic.provider === "primary" || nic.provider === "multi-network-policy";
export function Signal({ nic }: { nic: SGInterface }) {
  const evidence = useEvidence([nic]),
    result = evidence.result(nic),
    label = evidence.label(nic);
  const tone =
    label === "Verified"
      ? "verified"
      : label === "Failed" || label === "Blocked"
        ? "failed"
        : label === "Policy applied"
          ? "applied"
          : label === "Unassigned"
            ? "neutral"
            : "pending";
  return (
    <>
      <span className={"sg-signal evidence-" + tone}>{label}</span>
      {label !== nic.status && (
        <small>
          {nic.status}
          {result
            ? "source" in result
              ? " · Automated check"
              : " · Manual check in this tab"
            : ""}
        </small>
      )}
    </>
  );
}
const services = [
  ["SSH", "TCP", 22],
  ["HTTP", "TCP", 80],
  ["HTTPS", "TCP", 443],
  ["HTTP/3", "UDP", 443],
  ["DNS", "UDP", 53],
  ["DNS", "TCP", 53],
  ["NTP", "UDP", 123],
  ["RDP", "TCP", 3389],
  ["RDP", "UDP", 3389],
  ["SMTP", "TCP", 25],
  ["SMTP submission", "TCP", 587],
  ["IMAPS", "TCP", 993],
  ["LDAP", "TCP", 389],
  ["LDAPS", "TCP", 636],
  ["SMB", "TCP", 445],
  ["NFS", "TCP", 2049],
  ["PostgreSQL", "TCP", 5432],
  ["MySQL", "TCP", 3306],
  ["Redis", "TCP", 6379],
  ["Kubernetes API", "TCP", 6443],
  ["WireGuard", "UDP", 51820],
] as const;
function validPorts(r: SGRule) {
  return (
    ["TCP", "UDP"].includes(r.protocol) &&
    Number.isInteger(r.port) &&
    r.port >= 1 &&
    r.port <= 65535 &&
    (r.endPort === undefined ||
      (Number.isInteger(r.endPort) && r.endPort > r.port && r.endPort <= 65535))
  );
}
function RuleEditor({
  rule,
  groups,
  change,
  remove,
  duplicate,
  index,
}: {
  rule: SGRule;
  groups: SGGroup[];
  change: (r: SGRule) => void;
  remove: () => void;
  duplicate: () => void;
  index: number;
}) {
  const preset = services.find(
    ([, protocol, port]) =>
      rule.protocol === protocol &&
      rule.port === port &&
      rule.endPort === undefined,
  );
  const peerLabel = rule.direction === "Ingress" ? "Source" : "Destination";
  return (
    <div className="rule-line" role="group" aria-label={"Rule " + index}>
      <label className="field">
        Service and protocol
        <select
          value={preset ? preset[1] + preset[2] : rule.protocol}
          onChange={(e) => {
            const value = e.target.value;
            const match = services.find(([, p, n]) => p + n === value);
            change({
              ...rule,
              protocol: match?.[1] ?? value,
              port: match?.[2] ?? 0,
              endPort: undefined,
            });
          }}
        >
          <option value="TCP">Custom TCP</option>
          <option value="UDP">Custom UDP</option>
          <option disabled value="ICMP">
            ICMP · unsupported
          </option>
          <optgroup label="Common services">
            {services.map(([name, p, n]) => (
              <option key={p + n} value={p + n}>
                {name} · {p} {n}
              </option>
            ))}
          </optgroup>
        </select>
      </label>
      <div className="rule-ports">
        <label className="field">
          Port
          <input
            type="number"
            min={1}
            max={65535}
            required
            placeholder="1–65535"
            value={rule.port || ""}
            onChange={(e) => change({ ...rule, port: Number(e.target.value) })}
          />
        </label>
        <label className="field">
          End port
          <input
            type="number"
            min={rule.port + 1}
            max={65535}
            placeholder="Optional"
            value={rule.endPort ?? ""}
            aria-invalid={rule.endPort !== undefined && !validPorts(rule)}
            onChange={(e) =>
              change({
                ...rule,
                endPort:
                  e.target.value === "" ? undefined : Number(e.target.value),
              })
            }
          />
        </label>
      </div>
      <label className="field">
        {peerLabel} type
        <select
          value={rule.peer ? "group" : "cidr"}
          onChange={(e) =>
            change({
              ...rule,
              cidr: "",
              peer: e.target.value === "group" ? "unselected" : "",
            })
          }
        >
          <option value="cidr">IPv4 CIDR</option>
          <option value="group">Security group</option>
        </select>
      </label>
      {rule.peer ? (
        <label className="field">
          {peerLabel} group
          <select
            value={rule.peer}
            onChange={(e) => change({ ...rule, peer: e.target.value })}
          >
            <option value="unselected" disabled>
              Choose group
            </option>
            {groups.map((g) => (
              <option key={g.id} value={g.id}>
                {g.name || "This group"}
              </option>
            ))}
          </select>
        </label>
      ) : (
        <label className="field">
          IPv4 CIDR
          <input
            required
            placeholder="192.0.2.0/24"
            value={rule.cidr}
            onChange={(e) => change({ ...rule, cidr: e.target.value.trim() })}
          />
        </label>
      )}
      <div className="rule-actions">
        <button
          title="Duplicate rule"
          aria-label={"Duplicate rule " + index}
          onClick={duplicate}
        >
          <Copy size={16} />
        </button>
        <button
          className="sg-remove"
          title="Remove rule"
          aria-label={"Remove rule " + index}
          onClick={remove}
        >
          <Trash2 size={16} />
        </button>
      </div>
      <label className="field rule-description">
        Rule description
        <input
          maxLength={240}
          placeholder="Optional purpose or change reference"
          value={rule.description || ""}
          onChange={(e) =>
            change({ ...rule, description: e.target.value || undefined })
          }
        />
      </label>
      {(rule.port !== 0 || rule.endPort !== undefined) && !validPorts(rule) && (
        <small className="rule-invalid" role="alert">
          Use ports 1–65535. Leave the end blank for one port or enter a larger
          final port.
        </small>
      )}
    </div>
  );
}
type EditProps = {
  state: SGState;
  close: () => void;
  save: (groups: SGGroup[]) => void;
  busy: boolean;
  error: string;
};
type GroupProps = {
  state: SGState;
  route: GroupRoute;
  namespace: string;
  writable: boolean;
  busy: boolean;
  error: string;
  save: (before: SGState, groups: SGGroup[]) => void;
};
export function GroupEditor(props: GroupProps) {
  // Bind the complete draft to the version originally opened, even after Refresh.
  const [before] = useState(props.state);
  const [initial] = useState(() => draftFor(props.route.id, before.groups));
  if (!initial)
    return (
      <section className="panel scope-prompt">
        <h1>Group unavailable</h1>
        <p>This group is missing or outside your access.</p>
        <a href={groupURL(props.namespace)}>Return to security groups</a>
      </section>
    );
  return (
    <GroupForm
      {...props}
      initial={initial}
      state={before}
      changed={before.version !== props.state.version}
    />
  );
}
function GroupForm({
  state,
  initial,
  route,
  namespace,
  writable,
  busy,
  error,
  save,
  changed,
}: GroupProps & { initial: SGGroup; changed: boolean }) {
  const [group, set] = useState(initial),
    [query, search] = useState(""),
    [deleting, remove] = useState(false);
  const exists = initial.revision > 0,
    tab =
      (!exists && route.tab === "settings") ||
      (group.template && route.tab === "interfaces")
        ? "inbound"
        : route.tab;
  const dirty = JSON.stringify(group) !== JSON.stringify(initial);
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    heading.current?.focus();
  }, []);
  useLayoutEffect(() => {
    route.template(!!initial.template);
    route.title(
      exists
        ? initial.name
        : initial.template
          ? "Create template"
          : "Create group",
    );
  }, [route.title, route.template, initial, exists]);
  useLayoutEffect(() => {
    if (route.dirty.current !== "saved")
      route.dirty.current = busy ? "busy" : dirty;
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = true;
    };
    if (dirty || busy) window.addEventListener("beforeunload", warn);
    return () => {
      if (route.dirty.current !== "saved") route.dirty.current = false;
      window.removeEventListener("beforeunload", warn);
    };
  }, [dirty, busy, route.dirty]);
  const other = state.groups.filter((g) => g.id !== initial.id);
  const references = other.filter((g) =>
    g.rules.some((r) => r.peer === initial.id),
  );
  const next = exists
    ? state.groups.map((g) => (g.id === group.id ? group : g))
    : [...state.groups, group];
  const byID = new Map(state.interfaces.map((n) => [memberID(n.member), n]));
  const stale = group.members.filter((m) => !byID.has(memberID(m)));
  const rows = state.interfaces.filter((n) =>
    [memberName(n.member), n.architecture, n.provider, n.attachment]
      .join(" ")
      .toLowerCase()
      .includes(query.toLowerCase()),
  );
  const validName =
    !!group.name &&
    validNamespace(group.name) &&
    !other.some((g) => g.name === group.name);
  const incomplete = group.rules.find(
    (r) => !validPorts(r) || !(r.cidr || next.some((g) => g.id === r.peer)),
  );
  const issue = !validName
    ? "Enter a unique group name in " +
      (exists ? "Settings." : "the group details.")
    : duplicateRule(group.rules)
      ? "Change or remove duplicate rules. Descriptions alone do not distinguish allowances."
      : !group.ingress && !group.egress
        ? "Isolate at least one direction."
        : incomplete
          ? "Complete the " +
            (incomplete.direction === "Ingress" ? "inbound" : "outbound") +
            " rules before review."
          : "";
  const direction = tab === "outbound" ? "Egress" : "Ingress",
    key = direction === "Ingress" ? "ingress" : "egress";
  const rules = group.rules.filter((r) => r.direction === direction);
  const tabs = {
    inbound:
      "Inbound rules · " +
      group.rules.filter((r) => r.direction === "Ingress").length,
    outbound:
      "Outbound rules · " +
      group.rules.filter((r) => r.direction === "Egress").length,
    interfaces: "Interfaces · " + group.members.length,
    settings: "Settings",
  };
  function toggle(m: SGMember, on: boolean) {
    set({
      ...group,
      members: on
        ? [...group.members, m]
        : group.members.filter((item) => memberID(item) !== memberID(m)),
    });
  }
  function choose(t: GroupTab) {
    remove(false);
    location.hash = groupURL(namespace, route.id, t);
  }
  const fields = (
    <fieldset disabled={!writable || busy} className="group-fields">
      <label className="field">
        Group name
        <input
          maxLength={63}
          required
          placeholder="web-tier"
          value={group.name}
          onChange={(e) => set({ ...group, name: e.target.value })}
        />
        <small>Use lowercase letters, digits and internal hyphens.</small>
      </label>
      <label className="field">
        Description
        <input
          maxLength={240}
          value={group.description}
          placeholder="What traffic does this group allow?"
          onChange={(e) => set({ ...group, description: e.target.value })}
        />
      </label>
    </fieldset>
  );
  return (
    <section className="sg-workspace">
      <div className="pagehead">
        <div>
          <h1 ref={heading} tabIndex={-1}>
            {deleting
              ? group.template
                ? "Delete template"
                : "Delete security group"
              : exists
                ? initial.name
                : group.template
                  ? "Create group template"
                  : "Create security group"}
          </h1>
          <p>
            {exists ? "Revision " + initial.revision + " · " : ""}Shared across
            namespaces ·{" "}
            {dirty
              ? "Unsaved changes"
              : writable
                ? group.template
                  ? "Reusable definition"
                  : "Save changes before applying them in Rollout"
                : "Read only"}
          </p>
          {exists && group.description && <p>{group.description}</p>}
        </div>
        <div className="page-actions">
          {exists && writable && !deleting && (
            <>
              <button
                disabled={busy || dirty || changed}
                onClick={() =>
                  (location.hash = groupURL(namespace, "copy-" + initial.id))
                }
              >
                <Copy size={16} />
                {group.template ? "Use template" : "Duplicate group"}
              </button>
              {!group.template && (
                <button
                  disabled={busy || dirty || changed}
                  onClick={() =>
                    (location.hash = groupURL(
                      namespace,
                      "template-" + initial.id,
                    ))
                  }
                >
                  Save as template
                </button>
              )}
            </>
          )}
          <button
            disabled={busy}
            onClick={() =>
              deleting
                ? remove(false)
                : (location.hash = libraryURL(
                    namespace,
                    group.template ? "Templates" : "Groups",
                  ))
            }
          >
            {deleting
              ? "Back"
              : dirty
                ? "Cancel"
                : group.template
                  ? "Back to templates"
                  : "Back to groups"}
          </button>
          {writable && (
            <button
              className="primary"
              disabled={busy || changed || (!deleting && (!dirty || !!issue))}
              onClick={() => save(state, deleting ? other : next)}
            >
              {busy
                ? "Checking…"
                : deleting
                  ? "Review deletion"
                  : "Review changes"}
            </button>
          )}
        </div>
      </div>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {changed && (
        <p role="alert" className="sg-warn">
          The library changed. Reopen this group and review the latest revision
          before saving.
        </p>
      )}
      {deleting ? (
        <p className="sg-warn">
          Delete {initial.name} from the central library.{" "}
          {!group.template &&
            "Review the rollout afterwards to retire remaining policies."}
        </p>
      ) : (
        <>
          {group.template && (
            <p className="sg-info">
              Templates store reusable rules in the shared library. Create a
              group from a template to assign VM interfaces. Later template
              edits leave existing groups unchanged.
            </p>
          )}
          {!exists && route.id.startsWith("starter-") && (
            <p className="sg-info">
              Choose an explicit address range or peer group for each rule.
              Review isolation in both directions.
            </p>
          )}
          {!exists &&
            (route.id.startsWith("copy-") ||
              route.id.startsWith("template-")) && (
              <p className="sg-info">
                Choose a new name. Rules and isolation were copied without
                interface assignments. References to the original group now
                point to this copy.
              </p>
            )}
          {!exists && fields}
          <div
            className="sg-tabs group-tabs"
            role="tablist"
            aria-label="Security group sections"
          >
            {groupTabs
              .filter(
                (t) =>
                  (exists || t !== "settings") &&
                  (!group.template || t !== "interfaces"),
              )
              .map((t) => (
                <button
                  key={t}
                  id={"tab-" + t}
                  role="tab"
                  aria-selected={tab === t}
                  tabIndex={tab === t ? 0 : -1}
                  aria-controls="group-panel"
                  onClick={() => choose(t)}
                  onKeyDown={(e) => {
                    const keys = ["ArrowLeft", "ArrowRight", "Home", "End"];
                    if (!keys.includes(e.key)) return;
                    e.preventDefault();
                    const buttons = Array.from(
                      e.currentTarget.parentElement!.querySelectorAll("button"),
                    );
                    const i = buttons.indexOf(e.currentTarget);
                    const target =
                      buttons[
                        e.key === "Home"
                          ? 0
                          : e.key === "End"
                            ? buttons.length - 1
                            : (i +
                                (e.key === "ArrowRight" ? 1 : -1) +
                                buttons.length) %
                              buttons.length
                      ];
                    target.focus();
                    target.click();
                  }}
                >
                  {tabs[t]}
                </button>
              ))}
          </div>
          <section
            id="group-panel"
            role="tabpanel"
            aria-labelledby={"tab-" + tab}
            className="panel group-panel"
          >
            {tab === "settings" ? (
              <>
                {exists && fields}
                {writable && exists && (
                  <div className="group-delete">
                    <h3>Delete {group.template ? "template" : "group"}</h3>
                    {!!initial.members.length && (
                      <p>
                        Save an empty assignment list before deleting this
                        group.
                      </p>
                    )}
                    {!!references.length && (
                      <div>
                        Referenced by{" "}
                        <NameList
                          items={references.map((g) => g.name)}
                          label="groups"
                        />
                      </div>
                    )}
                    <button
                      className="sg-remove"
                      disabled={
                        busy || !!initial.members.length || !!references.length
                      }
                      onClick={() => remove(true)}
                    >
                      Delete {group.template ? "template" : "group"}
                    </button>
                  </div>
                )}
              </>
            ) : tab === "interfaces" ? (
              <fieldset className="sg-stack member-list">
                <p>
                  Choose interfaces across accessible namespaces. Multus
                  policies apply only to configured attachments. Other Multus
                  selections record intent only.
                </p>
                <input
                  type="search"
                  aria-label="Search interfaces"
                  placeholder="Search VMs, networks or namespaces"
                  value={query}
                  onChange={(e) => search(e.target.value)}
                />
                {stale.map((m) => (
                  <label key={memberID(m)} className="sg-choice">
                    <input
                      type="checkbox"
                      checked
                      disabled={!writable || busy}
                      onChange={() => toggle(m, false)}
                    />
                    {memberName(m)} · Missing or replaced. Clear to remove.
                  </label>
                ))}
                {rows.map((n) => (
                  <label key={memberID(n.member)} className="sg-choice">
                    <input
                      type="checkbox"
                      checked={contains(group, n.member)}
                      disabled={
                        !writable ||
                        busy ||
                        (n.provider === "unknown" && !contains(group, n.member))
                      }
                      onChange={(e) => toggle(n.member, e.target.checked)}
                    />
                    <span>
                      <b>{memberName(n.member)}</b>
                      <small>
                        {n.attachment || "Pod network"} · {n.binding}
                      </small>
                      <Signal nic={n} />
                    </span>
                    <Badge value={n.architecture} />
                  </label>
                ))}
                {!rows.length && <p>No matching interfaces.</p>}{" "}
              </fieldset>
            ) : (
              <>
                <div className="sg-bar direction-head">
                  <label className="sg-check">
                    <input
                      type="checkbox"
                      checked={group[key]}
                      disabled={!writable || busy || rules.length > 0}
                      onChange={(e) =>
                        set({ ...group, [key]: e.target.checked })
                      }
                    />
                    Isolate {tab} traffic
                  </label>
                  {writable && (
                    <button
                      disabled={busy}
                      onClick={() =>
                        set({
                          ...group,
                          [key]: true,
                          rules: [
                            ...group.rules,
                            {
                              direction,
                              protocol: "TCP",
                              port: 443,
                              peer: "",
                              cidr: "",
                            },
                          ],
                        })
                      }
                    >
                      <Plus size={16} />
                      Add rule
                    </button>
                  )}
                </div>
                <p className="direction-hint">
                  {!group[key]
                    ? "This group leaves " +
                      tab +
                      " traffic to other policies. Adding a rule enables isolation."
                    : rules.length
                      ? "Other matching policies can also allow traffic. Remove these rules before clearing isolation."
                      : "This group grants no " +
                        tab +
                        " access. Other matching policies can still allow traffic."}
                </p>
                <fieldset className="rule-list" disabled={!writable || busy}>
                  {rules.map((r, i) => (
                    <RuleEditor
                      key={direction + i}
                      index={i + 1}
                      rule={r}
                      groups={next.filter(
                        (g) => !g.template || g.id === group.id,
                      )}
                      duplicate={() =>
                        set({
                          ...group,
                          rules: group.rules.flatMap((old) =>
                            old === r ? [old, { ...r }] : [old],
                          ),
                        })
                      }
                      change={(value) =>
                        set({
                          ...group,
                          rules: group.rules.map((old) =>
                            old === r ? value : old,
                          ),
                        })
                      }
                      remove={() =>
                        set({
                          ...group,
                          rules: group.rules.filter((old) => old !== r),
                        })
                      }
                    />
                  ))}
                  {!rules.length && <p className="empty">No {tab} rules</p>}
                </fieldset>
                <p className="protocol-note">
                  Use a single port or an inclusive range. Kubernetes
                  NetworkPolicy cannot express ICMP rules.
                </p>
                {rules.some((r) => r.endPort !== undefined) && (
                  <p className="sg-info">
                    Primary networks require a plugin that supports endPort.
                    Configured Multus policies expand ranges to individual
                    ports, up to 256 expanded ports per group.
                  </p>
                )}
              </>
            )}
          </section>
          {issue && writable && (
            <p className="draft-hint" role="status">
              {issue}
            </p>
          )}
        </>
      )}
    </section>
  );
}
export function InterfaceEditor({
  state,
  uid,
  writable,
  save,
  close,
  busy,
  error,
  notice,
  network,
}: EditProps & {
  uid: string;
  writable: boolean;
  notice: string;
  network?: string;
}) {
  const interfaces = state.interfaces.filter((n) => n.member.uid === uid);
  const [selected, select] = useState(
      Math.max(
        0,
        interfaces.findIndex((n) => n.member.network === network),
      ),
    ),
    [groups, set] = useState(state.groups);
  const nic = interfaces[selected];
  const assigned = nic ? groups.filter((g) => contains(g, nic.member)) : [];
  function toggle(g: SGGroup, on: boolean) {
    const m = nic.member;
    set(
      groups.map((x) =>
        x.id !== g.id
          ? x
          : {
              ...x,
              members: on
                ? [...x.members, m]
                : x.members.filter((v) => memberID(v) !== memberID(m)),
            },
      ),
    );
  }
  return (
    <Drawer
      title="VM security groups"
      onClose={close}
      footer={
        <>
          <button disabled={busy} onClick={close}>
            Close
          </button>
          {writable && (
            <button
              className="primary"
              disabled={busy || !nic || groups === state.groups}
              onClick={() => save(groups)}
            >
              Review assignments
            </button>
          )}
        </>
      }
    >
      <div className="sg-stack">
        {notice && (
          <p role="status" className="sg-info">
            {notice}
          </p>
        )}
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        {!nic ? (
          <p>
            No visible VM interfaces in the enrolled scope. Refresh if this VM
            was replaced.
          </p>
        ) : (
          <>
            <div className="sg-bar">
              <h3>
                {nic.member.namespace}/{nic.member.vm}
              </h3>
              <Badge value={nic.architecture} />
            </div>
            <div className="sg-list">
              {interfaces.map((n, j) => (
                <button
                  key={memberID(n.member)}
                  className="sg-network"
                  aria-pressed={selected === j}
                  onClick={() => select(j)}
                >
                  <Network size={19} />
                  <span>
                    <b>{n.member.network}</b>
                    <small>
                      {n.attachment || "Pod network"} · {n.binding}
                    </small>
                    <Signal nic={n} />
                  </span>
                </button>
              ))}
            </div>
            {nic.detail && (
              <p className={managedPath(nic) ? "sg-info" : "sg-warn"}>
                {nic.detail}
              </p>
            )}
            {nic.provider === "multi-network-policy" &&
              nic.binding === "Bridge" && (
                <p className="sg-warn">
                  Verify both directions inside the guest. In our bridge test,
                  the iptables provider applied the policies but allowed traffic
                  that should have been blocked.
                </p>
              )}
            <Evidence nic={nic} />
            <h3>Membership on {nic.member.network}</h3>
            {!groups.some((g) => !g.template) && (
              <p>Create a group in the security group library first.</p>
            )}
            {groups
              .filter((g) => !g.template)
              .map((g) => (
                <label key={g.id} className="sg-choice">
                  <input
                    type="checkbox"
                    disabled={
                      !writable ||
                      busy ||
                      (nic.provider === "unknown" && !contains(g, nic.member))
                    }
                    checked={contains(g, nic.member)}
                    onChange={(e) => toggle(g, e.target.checked)}
                  />
                  <GroupTitle group={g} />
                </label>
              ))}
            <h3>Requested allowances</h3>
            {assigned.map((g) => (
              <div className="sg-rule" key={g.id}>
                <b>{g.name}</b>
                <small>
                  {[
                    g.ingress ? "Ingress requested" : "",
                    g.egress ? "Egress requested" : "",
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </small>
                {g.rules.map((r, j) => (
                  <div key={j}>{ruleName(groups, r)}</div>
                ))}
              </div>
            ))}
            {!assigned.length && (
              <small>No group assigned to this interface.</small>
            )}
            {managedPath(nic) && (
              <>
                <h3>Policies selecting current launchers</h3>
                <p>{nic.policies.join(", ") || "No observed matches"}</p>
                <small>
                  Matching allowances combine. Check independent policies and
                  the active guest path before relying on isolation.
                </small>
              </>
            )}
          </>
        )}
      </div>
    </Drawer>
  );
}
