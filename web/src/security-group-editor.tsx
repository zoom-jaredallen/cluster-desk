import { useState } from "react";
import { Plus, Trash2, Shield, Network } from "lucide-react";
import type {
  SGGroup,
  SGInterface,
  SGMember,
  SGRule,
  SGState,
} from "./api/generated";
import { Badge, Drawer } from "./components";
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
  " · " +
  (r.direction === "Ingress" ? "from " : "to ") +
  (r.peer ? groupName(groups, r.peer) : r.cidr);
export const newGroup = (): SGGroup => ({
  id: crypto.randomUUID().replaceAll("-", ""),
  name: "",
  description: "",
  revision: 0,
  ingress: true,
  egress: false,
  rules: [],
  members: [],
});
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
  return (
    <span className={"sg-signal " + (managedPath(nic) ? "" : "sg-amber")}>
      {nic.status}
    </span>
  );
}
function RuleEditor({
  rule,
  groups,
  change,
  remove,
}: {
  rule: SGRule;
  groups: SGGroup[];
  change: (r: SGRule) => void;
  remove: () => void;
}) {
  const [kind, setKind] = useState(rule.peer ? "group" : "cidr");
  return (
    <div className="sg-rule">
      <div className="sg-fields">
        <label className="field">
          Direction
          <select
            value={rule.direction}
            onChange={(e) => change({ ...rule, direction: e.target.value })}
          >
            <option>Ingress</option>
            <option>Egress</option>
          </select>
        </label>
        <label className="field">
          Protocol
          <select
            value={rule.protocol}
            onChange={(e) => change({ ...rule, protocol: e.target.value })}
          >
            <option>TCP</option>
            <option>UDP</option>
          </select>
        </label>
        <label className="field">
          Port
          <input
            type="number"
            min={1}
            max={65535}
            required
            value={rule.port || ""}
            onChange={(e) => change({ ...rule, port: Number(e.target.value) })}
          />
        </label>
      </div>
      <label className="field">
        {rule.direction === "Ingress" ? "Allow from" : "Allow to"}
        <select
          value={kind}
          onChange={(e) => {
            setKind(e.target.value);
            change({
              ...rule,
              cidr: "",
              peer: e.target.value === "group" ? groups[0]?.id || "" : "",
            });
          }}
        >
          <option value="cidr">IPv4 range</option>
          <option value="group">Security group</option>
        </select>
      </label>
      {kind === "group" ? (
        <label className="field">
          Peer group
          <select
            required
            value={rule.peer}
            onChange={(e) => change({ ...rule, peer: e.target.value })}
          >
            <option value="">Choose group</option>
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
      <button className="text sg-remove" type="button" onClick={remove}>
        <Trash2 size={15} /> Remove rule
      </button>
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
export function GroupEditor({
  state,
  initial,
  assign,
  writable,
  close,
  save,
  busy,
  error,
}: EditProps & { initial: SGGroup; assign: boolean; writable: boolean }) {
  const [group, set] = useState(initial),
    [tab, choose] = useState(assign ? "members" : "rules"),
    [query, search] = useState(""),
    [deleting, remove] = useState(false);
  const exists = initial.revision > 0;
  const others = state.groups.filter((g) => g.id !== initial.id);
  const references = others.filter((g) =>
    g.rules.some((r) => r.peer === initial.id),
  );
  const byID = new Map(state.interfaces.map((n) => [memberID(n.member), n]));
  const stale = group.members.filter((m) => !byID.has(memberID(m)));
  const rows = state.interfaces.filter((n) =>
    [memberName(n.member), n.architecture, n.provider, n.attachment]
      .join(" ")
      .toLowerCase()
      .includes(query.toLowerCase()),
  );
  const valid =
    group.name &&
    validNamespace(group.name) &&
    (group.ingress || group.egress) &&
    group.rules.every(
      (r) =>
        Number.isInteger(r.port) &&
        r.port >= 1 &&
        r.port <= 65535 &&
        (r.cidr || r.peer),
    );
  function updateRules(rules: SGRule[]) {
    set({
      ...group,
      rules,
      ingress: group.ingress || rules.some((r) => r.direction === "Ingress"),
      egress: group.egress || rules.some((r) => r.direction === "Egress"),
    });
  }
  function toggle(m: SGMember, on: boolean) {
    set({
      ...group,
      members: on
        ? [...group.members, m]
        : group.members.filter((item) => memberID(item) !== memberID(m)),
    });
  }
  const next = exists
    ? state.groups.map((g) => (g.id === group.id ? group : g))
    : [...state.groups, group];
  return (
    <Drawer
      title={
        deleting
          ? "Delete security group"
          : exists
            ? initial.name
            : "Create security group"
      }
      onClose={close}
      footer={
        <>
          <button
            disabled={busy}
            onClick={deleting ? () => remove(false) : close}
          >
            {deleting ? "Back" : "Close"}
          </button>
          {writable && (
            <button
              className="primary"
              disabled={busy || (!deleting && !valid)}
              onClick={() => save(deleting ? others : next)}
            >
              {busy
                ? "Checking…"
                : deleting
                  ? "Review deletion"
                  : "Review changes"}
            </button>
          )}
        </>
      }
    >
      <div className="sg-stack">
        {error && (
          <p role="alert" className="error">
            {error}
          </p>
        )}
        {deleting ? (
          <p className="sg-warn">
            Delete {initial.name} from the central library. Review the rollout
            afterwards to retire any remaining generated policies.
          </p>
        ) : (
          <>
            <div className="sg-switch">
              <button
                aria-pressed={tab === "rules"}
                onClick={() => choose("rules")}
              >
                Rules · {group.rules.length}
              </button>
              <button
                aria-pressed={tab === "members"}
                onClick={() => choose("members")}
              >
                Interfaces · {group.members.length}
              </button>
            </div>
            <fieldset disabled={!writable || busy} className="sg-stack">
              {tab === "rules" ? (
                <>
                  <label className="field">
                    Group name
                    <input
                      maxLength={63}
                      placeholder="web-tier"
                      value={group.name}
                      onChange={(e) => set({ ...group, name: e.target.value })}
                    />
                    <small>
                      Lowercase letters, numbers and internal hyphens
                    </small>
                  </label>
                  <label className="field">
                    Description
                    <input
                      maxLength={240}
                      value={group.description}
                      onChange={(e) =>
                        set({ ...group, description: e.target.value })
                      }
                    />
                  </label>
                  <h3>Isolation</h3>
                  {(["Ingress", "Egress"] as const).map((direction) => {
                    const key = direction === "Ingress" ? "ingress" : "egress";
                    return (
                      <label className="sg-check" key={key}>
                        <input
                          type="checkbox"
                          checked={group[key]}
                          disabled={group.rules.some(
                            (r) => r.direction === direction,
                          )}
                          onChange={(e) =>
                            set({ ...group, [key]: e.target.checked })
                          }
                        />
                        Isolate {key === "ingress" ? "inbound" : "outbound"}{" "}
                        traffic
                      </label>
                    );
                  })}
                  <p className="sg-info">
                    An isolated direction with zero rules grants no traffic
                    through this group. Other matching policies can still allow
                    traffic. Unchecked directions inherit existing policy.
                  </p>
                  <div className="sg-bar">
                    <h3>Allow rules</h3>
                    <button
                      onClick={() =>
                        updateRules([
                          ...group.rules,
                          {
                            direction: group.ingress ? "Ingress" : "Egress",
                            protocol: "TCP",
                            port: 443,
                            peer: "",
                            cidr: "",
                          },
                        ])
                      }
                    >
                      <Plus size={16} /> Add rule
                    </button>
                  </div>
                  {group.rules.map((r, j) => (
                    <RuleEditor
                      key={j + "-" + (r.peer ? "group" : "cidr")}
                      rule={r}
                      groups={next}
                      change={(rule) =>
                        updateRules(
                          group.rules.map((v, k) => (k === j ? rule : v)),
                        )
                      }
                      remove={() =>
                        updateRules(group.rules.filter((_, k) => j !== k))
                      }
                    />
                  ))}
                  {exists && (
                    <>
                      <h3>Delete group</h3>
                      {!!initial.members.length && (
                        <small>
                          Save an empty assignment list before deleting this
                          group.
                        </small>
                      )}
                      {!!references.length && (
                        <small>
                          Referenced by{" "}
                          {references.map((g) => g.name).join(", ")}.
                        </small>
                      )}
                      <button
                        className="sg-remove"
                        disabled={
                          !!initial.members.length || !!references.length
                        }
                        onClick={() => remove(true)}
                      >
                        Delete group
                      </button>
                    </>
                  )}
                </>
              ) : (
                <>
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
                          n.provider === "unknown" && !contains(group, n.member)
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
                  {!rows.length && <p>No matching interfaces.</p>}
                </>
              )}
            </fieldset>
          </>
        )}
      </div>
    </Drawer>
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
            <p className={managedPath(nic) ? "sg-info" : "sg-warn"}>
              {nic.detail}
            </p>
            <h3>Membership on {nic.member.network}</h3>
            {!groups.length && (
              <p>Create a group in the security group library first.</p>
            )}
            {groups.map((g) => (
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
