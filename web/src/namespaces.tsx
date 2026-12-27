import { applicationName } from "./brand";
import {useVisitedResource} from "./visited-resource";
import { useEffect, useState, type ReactNode } from "react";
import { NamespaceProfiles } from "./namespace-profiles";
import {
  ArrowLeft,
  CheckCircle2,
  GitBranch,
  HardDrive,
  LockKeyhole,
  Monitor,
  Package,
  Pencil,
  Plus,
  ShieldCheck,
  Trash2,
} from "lucide-react";
import type {
  ManagedChange,
  ManagedItem,
  ManagedList,
  NamespaceSetupResult,
  WorkloadResult,
} from "./api/generated";
import { Drawer, Status } from "./components";
import { namespaced, validNamespace } from "./model";
import { useRows, RowTable } from "./resource-table";
import { useData } from "./use-data";
import { submit } from "./workload-api";
import "./namespaces.css";

const url = "/api/v1/managed-namespaces",
  root = "#/namespaces";
type Item = ManagedItem;
type Operation = "create" | "update" | "adopt" | "delete" | "enrol";
type Review = { action: Operation; item?: Item };
const titles = {
  create: "Create namespace",
  update: "Edit description",
  adopt: "Adopt namespace",
  delete: "Delete namespace",
  enrol: "Review Flux enrolment",
};
function bytes(n?: number) {
  if (n === undefined) return "Unavailable";
  const j = n ? Math.min(6, Math.max(0, Math.floor(Math.log2(n) / 10))) : 0;
  return (
    (n / 1024 ** j).toLocaleString(undefined, { maximumFractionDigits: 2 }) +
    " " +
    ["B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"][j]
  );
}
function age(t?: string) {
  if (!t) return "Unknown";
  const h = Math.max(0, (Date.now() - Date.parse(t)) / 3600000);
  return h < 1
    ? "<1h"
    : h < 24
      ? Math.floor(h) + "h"
      : Math.floor(h / 24) + "d";
}
const access = (v: Item, allowed?: string[]) =>
  !allowed
    ? "Kubernetes RBAC"
    : allowed.includes(v.name)
      ? "Enrolled"
      : "Outside scope";
const lifecycle = (v: Item) =>
  v.actions.includes("adopt")
    ? "Eligible for adoption"
    : v.actions.includes("delete")
      ? "Can delete"
      : v.actions.includes("update")
        ? "Can edit"
        : "View only";
function Directory({
  rows,
  allowed,
  open,
}: {
  rows: Item[];
  allowed?: string[];
  open: (name: string) => void;
}) {
  const view = useRows<Item>({
    name: "Namespaces",
    rows,
    share: true,
    initialSize: 25,
    extra: (v) => [v.detail, lifecycle(v)],
    columns: [
      {
        key: "name",
        label: "Namespace",
        value: (v) => v.name,
        render: (v) => (
          <div className="ns-name">
            <a
              href={root + namespaced(v.name)}
              onClick={(e) => {
                if (!e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey) {
                  e.preventDefault();
                  open(v.name);
                }
              }}
            >
              {v.name}
            </a>
            {v.detail && <small>{v.detail}</small>}
          </div>
        ),
      },
      {
        key: "status",
        label: "Status",
        value: (v) => v.status,
        render: (v) => <Status value={v.status} />,
      },
      {
        key: "owner",
        label: "Owner",
        value: (v) => v.owner,
        render: (v) => (
          <>
            {v.owner ?? "Unknown"}
            {v.actions.includes("adopt") && (
              <small>Eligible for adoption</small>
            )}
          </>
        ),
      },
      ...(allowed
        ? [
            {
              key: "workloads",
              label: "Workload access",
              value: (v: Item) => access(v, allowed),
              render: (v: Item) => (
                <span className="ns-inline">
                  {allowed.includes(v.name) ? (
                    <CheckCircle2 size={15} />
                  ) : (
                    <LockKeyhole size={15} />
                  )}
                  {access(v, allowed)}
                </span>
              ),
            },
          ]
        : []),
      {
        key: "storage",
        label: "Requested storage",
        value: (v) => bytes(v.requestedBytes),
        sort: (v) => v.requestedBytes,
      },
      {
        key: "age",
        label: "Age",
        value: (v) => age(v.createdAt),
        sort: (v) => (v.createdAt ? -Date.parse(v.createdAt) : null),
        render: (v) => <span title={v.createdAt}>{age(v.createdAt)}</span>,
      },
    ],
    facets: [
      {
        key: "owner",
        label: "Owner",
        all: "All owners",
        value: (v) => v.owner || "Unknown",
      },
      {
        key: "phase",
        label: "Status",
        all: "All statuses",
        value: (v) => v.status,
      },
      {
        key: "rights",
        label: "Namespace actions",
        all: "All actions",
        value: lifecycle,
      },
      ...(allowed
        ? [
            {
              key: "access",
              label: "Workload access",
              all: "All workload scopes",
              value: (v: Item) => access(v, allowed),
            },
          ]
        : []),
    ],
  });
  return (
    <div className="panel ns-directory">
      <RowTable
        view={view}
        rowKey={(v) => v.uid}
        empty="No namespaces found."
      />
    </div>
  );
}
const colors = ["blue", "green", "violet", "amber", "muted"].map((key) => "var(--chart-" + key + ")");
function Storage({ v }: { v: Item }) {
  const list = v.claims || [];
  return (
    <>
      <h3>Requested storage</h3>
      <p>
        <strong className="ns-size">{bytes(v.requestedBytes)}</strong>{" "}
        {v.claimCount === undefined
          ? "Claim inventory unavailable"
          : "across " +
            v.claimCount +
            " claim" +
            (v.claimCount === 1 ? "" : "s")}
      </p>
      {!!v.requestedBytes && (
        <div className="ns-bar" aria-hidden>
          {list.map((c, j) => (
            <span
              key={c.name}
              style={{
                flex: c.requestedBytes || 0,
                background: colors[j % colors.length],
              }}
            />
          ))}
        </div>
      )}
      {list.map((c, j) => (
        <div key={c.name} className="ns-line">
          <span
            className="ns-key"
            style={{ background: colors[j % colors.length] }}
          />
          <span>
            {c.name}
            <small>
              {c.reclaim === "Unbound"
                ? "Unbound claim"
                : "Volume reclaim policy · " + c.reclaim}
            </small>
          </span>
          <b>{bytes(c.requestedBytes)}</b>
        </div>
      ))}
    </>
  );
}
function Compute({ v }: { v: Item }) {
  return (
    <>
      <div className="ns-line">
        <Monitor size={17} />
        Virtual machines<b>{v.vmCount ?? "Unavailable"}</b>
      </div>
      <div className="ns-line">
        <Package size={17} />
        Pods<b>{v.podCount ?? "Unavailable"}</b>
      </div>
    </>
  );
}
function Workspace({
  v,
  allowed,
  review,
}: {
  v: Item;
  allowed?: string[];
  review: (r: Review) => void;
}) {
  const [tab, set] = useState("Storage"),
    scope = namespaced(v.name),
    enrolled = allowed?.includes(v.name),
    managed = v.owner === "Cluster Desk";
  const enrol = allowed && managed && v.status === "Active" && (
    <button onClick={() => review({ action: "enrol", item: v })}>
      <GitBranch size={16} />
      {enrolled ? "Review Flux removal" : "Review Flux enrolment"}
    </button>
  );
  return (
    <div className="ns-workspace">
      <section className="panel">
        <div className="ns-title">
          <h2>Resources</h2>
          <Status value={v.status} />
        </div>
        <div className="ns-tabs" role="group" aria-label="Workspace sections">
          {["Storage", "Compute", "Access"].map((t) => (
            <button key={t} aria-pressed={tab === t} onClick={() => set(t)}>
              {t}
            </button>
          ))}
        </div>
        {tab === "Storage" ? (
          <>
            <Storage v={v} />
            <a className="ns-jump" href={"#/disks" + scope}>
              <HardDrive size={16} />
              Open CDI disks
            </a>
          </>
        ) : tab === "Compute" ? (
          <>
            <Compute v={v} />
            <div className="ns-actions">
              <a href={"#/vms" + scope}>Virtual machines</a>
              {(!allowed || enrolled) && (
                <a href={"#/workloads" + scope}>Workloads</a>
              )}
            </div>
          </>
        ) : (
          <>
            <h3>Workload administration</h3>
            <p>
              {!allowed
                ? "Workload administration follows Kubernetes permissions and admission rules."
                : enrolled
                  ? "This namespace is in the managed workload scope. Kubernetes permissions still apply."
                  : "This namespace is outside the workload write scope. Namespace ownership and workload permissions are separate."}
            </p>
            {(!allowed || enrolled) && (
              <div className="ns-actions">
                {["ConfigMaps", "Secrets", "Helm releases"].map((t) => (
                  <a
                    key={t}
                    href={"#/" + t.replace(" ", "").toLowerCase() + scope}
                  >
                    {t}
                  </a>
                ))}
              </div>
            )}
          </>
        )}
      </section>
      <section className="panel">
        <h2>Namespace settings</h2>
        <dl>
          <dt>Owner</dt>
          <dd>{v.owner || "Unknown"}</dd>
          {v.adoptedBy && (
            <>
              <dt>Adopted by</dt>
              <dd>{v.adoptedBy}</dd>
            </>
          )}
          <dt>Workload access</dt>
          <dd>{access(v, allowed)}</dd>
          <dt>Created</dt>
          <dd>
            {v.createdAt ? new Date(v.createdAt).toLocaleString() : "Unknown"}
          </dd>
          <dt>Namespace actions</dt>
          <dd>
            {v.actions.includes("delete") && v.actions.includes("update")
              ? "Edit and delete"
              : lifecycle(v)}
          </dd>
        </dl>
        {v.reason && <p className="ns-note">{v.reason}</p>}
        <div className="ns-actions">
          {v.actions.includes("adopt") && (
            <button
              className="primary"
              onClick={() => review({ action: "adopt", item: v })}
            >
              <ShieldCheck size={16} />
              Review adoption
            </button>
          )}
          {v.actions.includes("update") && (
            <button onClick={() => review({ action: "update", item: v })}>
              <Pencil size={16} />
              Edit description
            </button>
          )}
          {enrol}
          {v.actions.includes("delete") && (
            <button
              className="ns-remove"
              onClick={() => review({ action: "delete", item: v })}
            >
              <Trash2 size={16} />
              Delete namespace
            </button>
          )}
        </div>
      </section>
    </div>
  );
}
function Enrolment({
  v,
  remove,
  close,
}: {
  v: Item;
  remove: boolean;
  close: () => void;
}) {
  const request = {
    version: 1,
    operation: remove ? "remove" : "enrol",
    namespace: v.name,
    uid: v.uid,
  };
  return (
    <Drawer
      title={remove ? "Remove workload enrolment" : "Review Flux enrolment"}
      onClose={close}
      footer={<button onClick={close}>Close</button>}
    >
      <div className="ns-form">
        <h3>{v.name}</h3>
        <p>
          {remove
            ? "Remove the workload write scope, management bindings and local Helm installer. Review active Helm releases first."
            : "Add this namespace to the workload write scope, bind the management role and configure the local Helm installer. Administrators could manage workloads, access Secrets and open terminals here."}
        </p>
        <h3>Prepare a Git change</h3>
        <ol>
          <li>Download the request for this namespace.</li>
          <li>
            In the Kubelab checkout, run the following command with the lab
            kubeconfig active.
          </li>
        </ol>
        <code>
          python3 scripts/cluster_desk_enrol.py ~/Downloads/{v.name}
          -workloads.json
        </code>
        <p>
          Review the generated changes, commit them and let Flux reconcile.
          Downloading the request leaves access unchanged.
        </p>
        <a
          className="ns-download"
          download={v.name + "-workloads.json"}
          href={
            "data:application/json;charset=utf-8," +
            encodeURIComponent(JSON.stringify(request, null, 2))
          }
        >
          Download request
        </a>
      </div>
    </Drawer>
  );
}
function FreshChange(props: Parameters<typeof Change>[0]) {
  const { item, action } = props.review;
  const fresh = useData<ManagedList>(
    item ? url + "?name=" + encodeURIComponent(item.name) : "",
    0,
  );
  if (!item) return <Change {...props} />;
  const v = fresh.data?.items[0];
  if (
    !v ||
    v.uid !== item.uid ||
    (action !== "enrol" && !v.actions.includes(action))
  )
    return (
      <Drawer
        title={titles[action]}
        onClose={props.close}
        footer={<button onClick={props.close}>Close</button>}
      >
        {fresh.busy ? (
          <p role="status">Checking the latest namespace…</p>
        ) : (
          <p role="alert">
            {fresh.error ||
              "Namespace identity or permissions changed. Close and review the latest state."}
          </p>
        )}
      </Drawer>
    );
  return <Change {...props} review={{ action, item: v }} />;
}
function Change({
  review,
  allowed,
  close,
  done,
}: {
  review: Review;
  allowed?: string[];
  close: () => void;
  done: (name: string, action: Operation) => void;
}) {
  const { action, item: v } = review,
    [name, setName] = useState(v?.name || ""),
    [description, setDescription] = useState(v?.detail || ""),
    [confirm, setConfirm] = useState(""),
    [ack, setAck] = useState(false),
    [busy, setBusy] = useState(false),
    [error, fail] = useState("");
  if (action === "enrol" && v)
    return (
      <Enrolment v={v} remove={!!allowed?.includes(v.name)} close={close} />
    );
  const create = action === "create",
    edit = action === "update",
    adopt = action === "adopt",
    del = action === "delete",
    valid =
      !!name &&
      validNamespace(name) &&
      !name.startsWith("kube-") &&
      name !== "default";
  const ready =
    !busy &&
    !error &&
    (create
      ? valid
      : edit
        ? description !== v?.detail
        : confirm === name && (adopt ? ack : !!v?.reviewToken));
  async function save() {
    if (!ready) return;
    setBusy(true);
    const body: ManagedChange = {
      action,
      name,
      ...(create || edit ? { description } : {}),
      ...(!create
        ? {
            uid: v?.uid,
            resourceVersion: v?.resourceVersion,
            confirmName: name,
          }
        : {}),
      ...(adopt ? { acknowledgeOwnership: ack } : {}),
      ...(del ? { reviewToken: v?.reviewToken } : {}),
    };
    try {
      await submit<WorkloadResult>(url, body);
      done(name, action);
    } catch (e) {
      fail(e instanceof Error ? e.message : "Change failed.");
      setBusy(false);
    }
  }
  return (
    <Drawer
      title={titles[action]}
      onClose={() => {
        if (!busy) close();
      }}
      footer={
        <>
          <button disabled={busy} onClick={close}>
            {error ? "Close and refresh" : "Cancel"}
          </button>
          <button
            className={del ? "ns-danger" : "primary"}
            disabled={!ready}
            onClick={save}
          >
            {busy ? "Submitting…" : edit ? "Save description" : titles[action]}
          </button>
        </>
      }
    >
      <div className="ns-form">
        {!create && <h3>{name}</h3>}
        {create && (
          <>
            <label className="field">
              Namespace name
              <input
                autoFocus
                required
                value={name}
                maxLength={63}
                placeholder="media-production"
                onChange={(e) => setName(e.target.value)}
                aria-describedby="ns-help"
              />
            </label>
            <small id="ns-help">
              Use up to 63 lowercase letters, digits and internal hyphens.
              System names are protected.
            </small>
          </>
        )}
        {(create || edit) && (
          <label className="field">
            Description (optional)
            <textarea
              value={description}
              maxLength={512}
              rows={4}
              onChange={(e) => setDescription(e.target.value)}
            />
          </label>
        )}
        {create && allowed && (
          <p className="ns-note">
            Creation grants namespace management. Review Flux enrolment
            separately to enable workload administration.
          </p>
        )}
        {adopt && (
          <>
            <p>
              Keep the namespace name and contents. {applicationName()} will record
              your identity and the namespace UID, allowing administrators to
              edit or delete it. Workload access stays unchanged.
            </p>
            <p className="ns-note">
              No recognised owner was found. External automation may still
              manage this namespace.
            </p>
            <label className="ns-check">
              <input
                type="checkbox"
                checked={ack}
                onChange={(e) => setAck(e.target.checked)}
              />
              I verified that no other owner or automation manages this
              namespace.
            </label>
          </>
        )}
        {del && v && (
          <>
            <p className="ns-warning">
              Deletion permanently removes this namespace and all resources
              inside it, including Secrets, configuration and storage claims.
              Back up required data first.
            </p>
            <h3>Known resources at risk</h3>
            <Compute v={v} />
            <Storage v={v} />
            <p>
              Other resources may also exist. A Delete reclaim policy can remove
              the backing volume. Verify unknown policies before proceeding.
            </p>
          </>
        )}
        {(adopt || del) && (
          <label className="field">
            Confirm namespace name
            <input
              autoComplete="off"
              placeholder={name}
              value={confirm}
              onChange={(e) => setConfirm(e.target.value)}
            />
          </label>
        )}
        {error && (
          <p className="error" role="alert">
            {error} Close and review the latest state before retrying.
          </p>
        )}
      </div>
    </Drawer>
  );
}
export function Namespaces({
  name,
  allowed,
  revision,
  receiptScope,
  renderResources,
}: {
  name: string;
  allowed?: string[];
  revision: number;
  receiptScope: string;
  renderResources?: (namespace: string) => ReactNode;
}) {
  const [rev, refresh] = useState(0),
    [review, setReview] = useState<Review>(),
    [creating, setCreating] = useState(false),
    [created, setCreated] = useState<NamespaceSetupResult>(),
    [notice, say] = useState(""),
    [pending, waitFor] = useState("");
  const list = useData<ManagedList>(
      url + (name ? "?name=" + encodeURIComponent(name) : ""),
      revision + rev,
    ),
    v = list.data?.items[0];
  const replaced=useVisitedResource(name?v?.uid:undefined);
  useEffect(() => {
    setReview(undefined);
    setCreating(false);
    setCreated(current => current?.namespace === name ? current : undefined);
  }, [name]);
  useEffect(() => {
    if (!pending || name || !list.data) return;
    if (!list.data.items.some((i) => i.name === pending)) {
      say(pending + " has been removed.");
      waitFor("");
      return;
    }
    const id = setTimeout(() => refresh((n) => n + 1), 3500);
    return () => clearTimeout(id);
  }, [pending, name, list.data, rev]);
  if(name&&v&&replaced)return <p role="alert">This namespace has been replaced. Open it again from Namespaces.</p>;
  function open(n: string) {
    say("");
    location.hash = "/namespaces" + namespaced(n);
  }
  function done(n: string, a: Operation) {
    setReview(undefined);
    refresh((r) => r + 1);
    if (a === "delete") {
      waitFor(n);
      open("");
      say("Deletion requested for " + n + ". Waiting for Kubernetes.");
    } else {
      open(n);
      say(
        n +
          (a === "create"
            ? " created."
            : a === "adopt"
              ? " adopted. Workload permissions are unchanged."
              : " updated."),
      );
    }
  }
  function createdWithProfile(record: NamespaceSetupResult) {
    setCreated(record);
    setCreating(false);
    refresh(n => n + 1);
    location.hash = "/namespaces" + namespaced(record.namespace) + "&uid=" + encodeURIComponent(record.uid!);
  }
  if (!name && creating) return <div className="ns-page">
    <NamespaceProfiles receiptScope={receiptScope} revision={revision}
      created={createdWithProfile} cancel={() => setCreating(false)} />
  </div>;
  return (
    <div className="ns-page">
      {name ? (
        <a className="ns-back" href={root} onClick={() => say("")}>
          <ArrowLeft size={16} />
          All namespaces
        </a>
      ) : (
        <div className="pagehead">
          <div>
            <h1>Namespaces</h1>
            <p>Find a namespace and check who manages it.</p>
          </div>
          <div className="page-actions np-actions">
            <button disabled={!list.data?.canCreate || list.busy}
              onClick={() => setReview({ action: "create" })}>
              Create namespace
            </button>
            <button className="primary" disabled={!list.data?.canCreate || list.busy}
              onClick={() => { say(""); setCreating(true); }}>
              <Plus size={16} />
              Create with profile
            </button>
          </div>
        </div>
      )}
      {notice && (
        <p className="notice" role="status">
          {notice}
        </p>
      )}
      {list.error ? (
        <p className="error" role="alert">
          {list.error}
        </p>
      ) : !list.data ? (
        <p role="status">Loading namespace information…</p>
      ) : name ? (
        v ? (
          <NamespaceProfiles key={v.uid} item={v} receiptScope={receiptScope} revision={revision}
            initial={created?.uid === v.uid ? created : undefined} renderResources={renderResources}
            policyAccess={!allowed || allowed.includes(v.name)}
            created={createdWithProfile} cancel={() => open("")}>
            <Workspace v={v} allowed={allowed} review={setReview} />
          </NamespaceProfiles>
        ) : (
          <p>Namespace unavailable. Return to the directory.</p>
        )
      ) : (
        <Directory rows={list.data.items} allowed={allowed} open={open} />
      )}
      {review && (
        <FreshChange
          review={review}
          allowed={allowed}
          close={() => {
            setReview(undefined);
            refresh((n) => n + 1);
          }}
          done={done}
        />
      )}
    </div>
  );
}
