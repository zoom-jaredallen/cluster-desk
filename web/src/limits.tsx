import { applicationName } from "./brand";
import { IconButton } from "./vm-tool-button";
import { useState } from "react";
import { ArrowLeft, Pencil, Plus, Trash2 } from "lucide-react";
import type {
  NamespacePolicy,
  NamespacePolicyChangeResult,
  NamespacePolicyEntry,
  NamespacePolicyInventory,
  NamespaceQuotaResource,
} from "./api/generated";
import { PageActions, Status } from "./components";
import { PolicyDrawer, policyField, type PolicyEdit } from "./limits-editor";
import { RowTable, useRows } from "./resource-table";
import { useSelectedUID } from "./use-selected-uid";
import { useData } from "./use-data";
import "./limits.css";

const readQuery = () => new URLSearchParams(location.hash.split("?")[1]);

function policyLink(scope = "", policy?: NamespacePolicy) {
  const query = readQuery();
  for (const key of ["scope", "kind", "policy", "uid"]) query.delete(key);
  if (scope) query.set("scope", scope);
  if (policy) {
    query.set("kind", policy.kind);
    query.set("policy", policy.name);
    query.set("uid", policy.uid);
  }
  return "#/limits" + (query.size ? "?" + query : "");
}

const policyStatus = (p: NamespacePolicy) =>
  p.terminating ? "Removing" : p.managed ? applicationName() : "Read-only";

const availability: Record<NamespacePolicyInventory["quotaState"], string> = {
  available: "",
  partial: "Showing part of the inventory. Refresh or narrow the scope.",
  denied: "Kubernetes denied access.",
  missing: "Kubernetes could not find the API or namespace.",
  unavailable: "Kubernetes could not complete the read. Refresh to retry.",
};

function PolicyDirectory({
  rows,
  scope,
  complete,
}: {
  rows: NamespacePolicy[];
  scope: string;
  complete: boolean;
}) {
  const view = useRows<NamespacePolicy>({
    name: "Namespace policies",
    share: true,
    placeholder: "Search policies",
    searchLabel: "Search policies",
    initialOrder: "name:asc",
    rows,
    columns: [
      {
        key: "name",
        label: "Name",
        value: (p) => p.name,
        render: (p) => <a href={policyLink(p.namespace, p)}>{p.name}</a>,
      },
      ...(!scope
        ? [
            {
              key: "namespace",
              label: "Namespace",
              value: (p: NamespacePolicy) => p.namespace,
              render: (p: NamespacePolicy) => (
                <a href={policyLink(p.namespace)}>{p.namespace}</a>
              ),
            },
          ]
        : []),
      { key: "kind", label: "Kind", value: (p) => p.kind },
      {
        key: "owner",
        label: "Management",
        value: policyStatus,
        render: (p) => <Status value={policyStatus(p)} />,
      },
    ],
    facets: [
      {
        key: "policyKind",
        label: "Kind",
        all: "All policy kinds",
        value: (p) => p.kind,
        options: ["ResourceQuota", "LimitRange"],
      },
    ],
  });
  return (
    <RowTable
      view={view}
      rowKey={(p) => p.kind + "/" + p.uid}
      empty={
        complete
          ? "No namespace policies found."
          : "No policies could be shown."
      }
    />
  );
}

const quotaColumns = [
  {
    key: "resource",
    label: "Resource",
    value: (e: NamespaceQuotaResource) => e.resource,
  },
  {
    key: "hard",
    label: "Configured limit",
    value: (e: NamespaceQuotaResource) => e.hard,
  },
  {
    key: "enforced",
    label: "Enforced limit",
    value: (e: NamespaceQuotaResource) => e.enforced,
  },
  { key: "used", label: "Usage", value: (e: NamespaceQuotaResource) => e.used },
  {
    key: "headroom",
    label: "Headroom",
    value: (e: NamespaceQuotaResource) => e.headroom,
  },
];

function QuotaDetail({ policy }: { policy: NamespacePolicy }) {
  const view = useRows({
    name: "ResourceQuota usage and headroom",
    rows: policy.quota ?? [],
    columns: quotaColumns,
    placeholder: "Search quota resources",
  });
  const syncing = policy.quota?.some((e) => e.hard !== e.enforced);
  return (
    <>
      <p>
        Headroom comes from the enforced limit and observed usage for this
        quota. Missing observations appear as a dash. Other quotas can also
        constrain admission.
      </p>
      {policy.scoped && (
        <p>This quota applies to a subset of namespace resources.</p>
      )}
      {syncing && (
        <p className="notice" role="status">
          Configured and enforced limits differ. Refresh to check quota
          reconciliation.
        </p>
      )}
      <RowTable
        view={view}
        rowKey={(e) => e.resource}
        empty="No quota resources reported."
      />
    </>
  );
}

const limitColumns = [
  {
    key: "resource",
    label: "Resource",
    value: (e: NamespacePolicyEntry) => e.resource,
  },
  {
    key: "type",
    label: "Applies to",
    value: (e: NamespacePolicyEntry) => e.type,
  },
  {
    key: "field",
    label: "Rule",
    value: (e: NamespacePolicyEntry) => policyField(e.field),
  },
  {
    key: "value",
    label: "Quantity",
    value: (e: NamespacePolicyEntry) => e.value,
  },
];

function LimitRangeDetail({ policy }: { policy: NamespacePolicy }) {
  const view = useRows({
    name: "LimitRange defaults and bounds",
    rows: policy.entries ?? [],
    columns: limitColumns,
    placeholder: "Search limit rules",
  });
  return (
    <>
      <p>
        Defaults and bounds apply when Kubernetes admits new Pods or storage
        claims.
      </p>
      <RowTable
        view={view}
        rowKey={(e) => [e.type, e.field, e.resource].join("/")}
        empty="No resource rules reported."
      />
    </>
  );
}

function PolicyDetail({
  policy,
  writable,
  busy,
  edit,
}: {
  policy: NamespacePolicy;
  writable: boolean;
  busy: boolean;
  edit: (target: PolicyEdit) => void;
}) {
  return (
    <>
      {writable && policy.managed && !policy.terminating && (
        <PageActions>
          <IconButton
            name="Remove policy"
            icon={<Trash2 />}
            disabled={busy}
            onClick={() => edit({ action: "delete", policy })}
            className="destructive"
          />
          <IconButton
            name="Edit policy"
            icon={<Pencil />}
            className="primary"
            disabled={busy}
            onClick={() => edit({ action: "update", policy })}
          />
        </PageActions>
      )}
      <div className="policy-heading">
        <div>
          <h2>{policy.name}</h2>
          <p>
            {policy.kind} · {policy.namespace}
          </p>
        </div>
        <Status value={policyStatus(policy)} />
      </div>
      {!policy.managed && !policy.terminating && (
        <p className="notice">
          {applicationName()} ownership could not be verified. Change the policy at its
          source.
        </p>
      )}
      {policy.kind === "ResourceQuota" ? (
        <QuotaDetail policy={policy} />
      ) : (
        <LimitRangeDetail policy={policy} />
      )}
    </>
  );
}

export function Limits({
  namespace,
  revision,
  writable,
  chooseNamespace,
}: {
  namespace: string;
  revision: number;
  writable: boolean;
  chooseNamespace: () => void;
}) {
  const query = readQuery();
  const scope = query.get("scope") ?? "";
  const selected = query.get("policy") ?? "";
  const kind = query.get("kind") ?? "";
  const uid = query.get("uid") ?? "";
  return (
    <PolicyWorkspace
      key={JSON.stringify([namespace, scope, selected, kind, uid])}
      namespace={namespace}
      scope={scope}
      selected={selected}
      uid={uid}
      kind={kind}
      revision={revision}
      writable={writable}
      chooseNamespace={chooseNamespace}
    />
  );
}

function PolicyWorkspace({
  namespace,
  scope,
  selected,
  uid,
  kind,
  revision,
  writable,
  chooseNamespace,
}: {
  namespace: string;
  scope: string;
  selected: string;
  uid: string;
  kind: string;
  revision: number;
  writable: boolean;
  chooseNamespace: () => void;
}) {
  const [refresh, setRefresh] = useState(0);
  const [edit, setEdit] = useState<PolicyEdit>();
  const [notice, setNotice] = useState("");
  const ns = scope || namespace;
  const inventory = useData<NamespacePolicyInventory>(
    "/api/v1/operations/limits" +
      (ns ? "?namespace=" + encodeURIComponent(ns) : ""),
    revision + refresh,
  );
  const data = inventory.data;
  const policy = scope
    ? data?.items.find(
        (p) => p.name === selected && p.kind === kind && p.namespace === scope,
      )
    : undefined;
  const expected = useSelectedUID(uid, policy?.uid);
  const replaced = policy && (!expected || policy.uid !== expected);
  const complete =
    data?.quotaState === "available" && data?.limitRangeState === "available";
  const canWrite = writable && !!data?.writable && !!scope;
  function reload() {
    setRefresh((n) => n + 1);
  }
  function accepted(result: NamespacePolicyChangeResult) {
    setNotice(
      result.action === "delete"
        ? `Removal requested for ${result.name}. Refresh to check whether Kubernetes has removed it.`
        : `Kubernetes accepted ${result.name}. Refresh to check the current policy.`,
    );
    setEdit(undefined);
    reload();
  }
  return (
    <section
      className="policy-workspace"
      aria-label="Namespace policy workspace"
    >
      {scope && (
        <a className="policy-back" href={policyLink(selected ? scope : "")}>
          <ArrowLeft size={16} aria-hidden />
          {selected ? `Policies in ${scope}` : "All namespace policies"}
        </a>
      )}
      {!selected && (
        <div className="policy-heading">
          <div>
            {scope && <h2>Policies in {scope}</h2>}
            <p>
              Check quota at admission and see the defaults and bounds applied
              to new requests.
            </p>
          </div>
          {!scope && !namespace && writable && (
            <button onClick={chooseNamespace}>Choose namespace</button>
          )}
          {!scope && namespace && (
            <a href={policyLink(namespace)}>Open namespace workspace</a>
          )}
        </div>
      )}
      {canWrite &&
        !selected &&
        (data?.quotaState === "available" ||
          data?.limitRangeState === "available") && (
          <PageActions>
            <IconButton
              name="Create policy"
              icon={<Plus />}
              className="primary"
              disabled={inventory.busy}
              onClick={() => setEdit({ action: "create" })}
            />
          </PageActions>
        )}
      {notice && (
        <p className="notice" role="status">
          {notice}
        </p>
      )}
      {inventory.error ? (
        <div className="policy-recovery">
          <p className="error" role="alert">
            {inventory.error}
          </p>
          <button onClick={reload}>Retry inventory</button>
        </div>
      ) : !data ? (
        <p role="status">Loading namespace policies…</p>
      ) : (
        <>
          {data.quotaState !== "available" && (
            <p className="notice" role="status">
              ResourceQuota · {availability[data.quotaState]}
            </p>
          )}
          {data.limitRangeState !== "available" && (
            <p className="notice" role="status">
              LimitRange · {availability[data.limitRangeState]}
            </p>
          )}
          {selected ? (
            replaced ? (
              <p className="notice" role="alert">
                This policy was replaced. Return to the namespace and select the current policy.
              </p>
            ) : policy ? (
              <PolicyDetail
                policy={policy}
                busy={inventory.busy}
                writable={
                  canWrite &&
                  (policy.kind === "ResourceQuota"
                    ? data.quotaState
                    : data.limitRangeState) === "available"
                }
                edit={setEdit}
              />
            ) : (
              <p role="status">
                {complete
                  ? "This policy is no longer in the namespace inventory."
                  : "The current inventory could not verify this policy."}
              </p>
            )
          ) : (
            <>
              {scope && (!writable || !data.writable) && (
                <p className="notice">
                  This namespace is read-only for policy changes.
                </p>
              )}
              <PolicyDirectory
                rows={data.items}
                scope={scope}
                complete={complete}
              />
            </>
          )}
        </>
      )}
      {edit && data && !replaced && (
        <PolicyDrawer
          scope={scope}
          edit={edit}
          kinds={[
            ...(data.quotaState === "available"
              ? ["ResourceQuota" as const]
              : []),
            ...(data.limitRangeState === "available"
              ? ["LimitRange" as const]
              : []),
          ]}
          close={() => {
            setEdit(undefined);
            reload();
          }}
          accepted={accepted}
        />
      )}
    </section>
  );
}
