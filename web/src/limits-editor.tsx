import { useEffect, useId, useRef, useState, type FormEvent } from "react";
import { Plus, X } from "lucide-react";
import type {
  NamespacePolicy,
  NamespacePolicyChange,
  NamespacePolicyChangeEntry,
  NamespacePolicyChangeResult,
} from "./api/generated";
import { Drawer } from "./components";
import { submit } from "./workload-api";

type Kind = NamespacePolicy["kind"];
type Entry = NamespacePolicyChangeEntry;
export type PolicyEdit =
  | { action: "create" }
  | { action: "update" | "delete"; policy: NamespacePolicy };

const titles = {
  create: "Create policy",
  update: "Edit policy",
  delete: "Remove policy",
};
const fields: Record<string, string> = {
  min: "Minimum",
  max: "Maximum",
  default: "Default limit",
  defaultRequest: "Default request",
  maxLimitRequestRatio: "Maximum limit / request ratio",
};
export const policyField = (field?: string) =>
  field ? (fields[field] ?? field) : "";
const entryKey = ({ type, field, resource }: Entry) =>
  [type, field, resource].join(" ");
const entryLabel = ({ type, field, resource }: Entry) =>
  [type, policyField(field), resource].filter(Boolean).join(" · ");

const quotaResources = [
  "pods",
  "cpu",
  "memory",
  "requests.cpu",
  "limits.cpu",
  "requests.memory",
  "limits.memory",
  "requests.storage",
  "requests.ephemeral-storage",
  "limits.ephemeral-storage",
  "persistentvolumeclaims",
  "services",
  "services.nodeports",
  "services.loadbalancers",
  "configmaps",
  "secrets",
  "replicationcontrollers",
  "resourcequotas",
];
const quotaOptions = quotaResources.map((resource) => ({
  resource,
  value: "",
}));
const rangeOptions = [
  ...["Container", "Pod"].flatMap((type) =>
    ["cpu", "memory"].flatMap((resource) =>
      (type === "Container"
        ? ["defaultRequest", "default", "min", "max", "maxLimitRequestRatio"]
        : ["min", "max", "maxLimitRequestRatio"]
      ).map((field) => ({ type, field, resource, value: "" })),
    ),
  ),
  ...["min", "max"].map((field) => ({
    type: "PersistentVolumeClaim",
    field,
    resource: "storage",
    value: "",
  })),
];
const options: Record<Kind, Entry[]> = {
  ResourceQuota: quotaOptions,
  LimitRange: rangeOptions,
};
const policyName =
  /^[a-z0-9](?:[-a-z0-9]*[a-z0-9])?(?:\.[a-z0-9](?:[-a-z0-9]*[a-z0-9])?)*$/;

type DraftRow = { id: number; entry: Entry };

function initialEntries(policy?: NamespacePolicy) {
  if (!policy) return [];
  if (policy.kind === "LimitRange")
    return (policy.entries ?? [])
      .filter((entry) => entry.editable)
      .map(({ resource, value, type, field }) => ({
        resource,
        value,
        type,
        field,
      }));
  return (policy.quota ?? []).flatMap(({ resource, hard, editable }) =>
    hard !== undefined && editable ? [{ resource, value: hard }] : [],
  );
}

function ReviewedValues({ result }: { result: NamespacePolicyChangeResult }) {
  const previous = new Map(
    result.previous?.map((entry) => [entryKey(entry), entry.value]),
  );
  const deleting = result.action === "delete";
  const rows = deleting
    ? (result.previous ?? [])
    : result.entries.filter(
        (entry) => previous.get(entryKey(entry)) !== entry.value,
      );
  if (!rows.length) return null;
  return (
    <>
      <h3>{deleting ? "Rules to remove" : "Reviewed values"}</h3>
      <dl className="policy-reviewed">
        {rows.map((entry) => {
          const old = previous.get(entryKey(entry));
          return (
            <div key={entryKey(entry)}>
              <dt>{entryLabel(entry)}</dt>
              <dd>
                {!deleting && old !== undefined && (
                  <>
                    <del>{old}</del>
                    {" → "}
                  </>
                )}
                {entry.value}
              </dd>
            </div>
          );
        })}
      </dl>
    </>
  );
}

export function PolicyDrawer({
  scope,
  edit,
  kinds,
  close,
  accepted,
}: {
  scope: string;
  edit: PolicyEdit;
  kinds: Kind[];
  close: () => void;
  accepted: (result: NamespacePolicyChangeResult) => void;
}) {
  const policy = edit.action === "create" ? undefined : edit.policy;
  const [kind, setKind] = useState<Kind>(
    policy?.kind ?? kinds[0] ?? "ResourceQuota",
  );
  const [name, setName] = useState(policy?.name ?? "");
  const [original] = useState(() => initialEntries(policy));
  const [rows, setRows] = useState<DraftRow[]>(() =>
    (original.length ? original : options[kind].slice(0, 1)).map(
      (entry, id) => ({ id, entry }),
    ),
  );
  const nextID = useRef(rows.length);
  const [draftReview, setDraftReview] = useState<{
    result: NamespacePolicyChangeResult;
    intent: NamespacePolicyChange;
  }>();
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [applyFailed, setApplyFailed] = useState(false);
  const confirmation = useRef<HTMLInputElement>(null);
  const formID = useId();
  useEffect(() => {
    if (draftReview) confirmation.current?.focus();
  }, [draftReview]);
  const chosen = new Set(rows.map(({ entry }) => entryKey(entry)));
  const next = options[kind].find((entry) => !chosen.has(entryKey(entry)));
  const initial = new Map(
    original.map((entry) => [entryKey(entry), entry.value]),
  );
  const entries = rows.map(({ entry }) => ({
    ...entry,
    value: entry.value.trim(),
  }));
  const changes = entries.filter(
    (entry) => initial.get(entryKey(entry)) !== entry.value,
  );
  const deleting = edit.action === "delete";
  const formReady =
    policyName.test(name) &&
    (deleting ||
      (changes.length > 0 && changes.every((entry) => !!entry.value)));
  const ready =
    !busy && (draftReview ? typed === name && !applyFailed : formReady);

  function updateRow(id: number, patch: Entry) {
    setRows((previous) =>
      previous.map((row) => (row.id === id ? { id, entry: patch } : row)),
    );
  }
  function chooseKind(value: Kind) {
    setKind(value);
    setRows([{ id: nextID.current++, entry: options[value][0] }]);
  }
  function back() {
    setDraftReview(undefined);
    setTyped("");
    setError("");
    setApplyFailed(false);
  }
  async function save(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (!ready) return;
    setBusy(true);
    setError("");
    try {
      const url = `/api/v1/namespaces/${encodeURIComponent(scope)}/operations/limits/change`;
      if (draftReview) {
        const { token, expires } = draftReview.result;
        if (
          !token ||
          typeof expires !== "number" ||
          expires * 1000 <= Date.now()
        )
          throw new Error(
            "The review expired. Close and refresh before reviewing again.",
          );
        const result = await submit<NamespacePolicyChangeResult>(url, {
          ...draftReview.intent,
          confirm: { name: typed, token, expires },
        });
        if (result.state !== "accepted")
          throw new Error(
            "Kubernetes did not confirm the change. Check the live policy.",
          );
        accepted(result);
      } else {
        const intent: NamespacePolicyChange = {
          kind,
          name,
          action: edit.action,
          targetUid: policy?.uid,
          targetRevision: policy?.resourceVersion,
          entries: deleting ? undefined : changes,
        };
        const result = await submit<NamespacePolicyChangeResult>(url, intent);
        if (result.state !== "review" || !result.token || !result.expires)
          throw new Error(
            "A complete review was unavailable. Refresh and try again.",
          );
        setDraftReview({ result, intent });
      }
    } catch (failure) {
      setError(
        failure instanceof Error
          ? failure.message
          : "The policy request failed.",
      );
      if (draftReview) setApplyFailed(true);
    } finally {
      setBusy(false);
    }
  }
  const title = draftReview
    ? deleting
      ? "Review policy removal"
      : "Review policy change"
    : titles[edit.action];

  return (
    <Drawer
      title={title}
      onClose={() => {
        if (!busy) close();
      }}
      footer={
        <>
          <button onClick={close} disabled={busy}>
            {applyFailed ? "Close and refresh" : "Cancel"}
          </button>
          {draftReview && !applyFailed && (
            <button onClick={back} disabled={busy}>
              Back
            </button>
          )}
          <button
            className={draftReview && deleting ? "policy-danger" : "primary"}
            type="submit"
            form={formID}
            disabled={!ready}
          >
            {busy
              ? "Submitting…"
              : draftReview
                ? deleting
                  ? "Remove policy"
                  : "Apply change"
                : "Review change"}
          </button>
        </>
      }
    >
      <form
        id={formID}
        className="policy-form"
        onSubmit={save}
        aria-busy={busy}
      >
        <p>
          {scope}
          {name ? ` · ${name}` : ""}
          {policy || draftReview ? ` · ${kind}` : ""}
        </p>
        {draftReview ? (
          <>
            <ul>
              {draftReview.result.impact.map((line) => (
                <li key={line}>{line}</li>
              ))}
            </ul>
            <ReviewedValues result={draftReview.result} />
            <label className="field">
              Confirm policy name
              <input
                ref={confirmation}
                autoComplete="off"
                spellCheck={false}
                value={typed}
                disabled={busy || applyFailed}
                onChange={(e) => setTyped(e.target.value)}
              />
              <small>Type {name} to apply the reviewed change.</small>
            </label>
          </>
        ) : deleting ? (
          <p className="policy-warning">
            Removal changes the rules Kubernetes applies to future requests in{" "}
            {scope}.
          </p>
        ) : (
          <fieldset disabled={busy}>
            {edit.action === "create" && (
              <>
                <label className="field">
                  Policy kind
                  <select
                    value={kind}
                    onChange={(e) => chooseKind(e.target.value as Kind)}
                  >
                    {kinds.map((value) => (
                      <option key={value}>{value}</option>
                    ))}
                  </select>
                </label>
                <label className="field">
                  Policy name
                  <input
                    autoFocus
                    autoComplete="off"
                    spellCheck={false}
                    required
                    maxLength={253}
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                  />
                  <small>Use lowercase letters, digits, hyphens or dots.</small>
                </label>
              </>
            )}
            <p className="policy-help">
              Use values such as 250m for CPU, 512Mi for memory, or 5 for a
              resource count.
            </p>
            {rows.map(({ id, entry }) => (
              <div key={id} className="policy-draft-row">
                <label className="field">
                  Resource
                  <select
                    value={entryKey(entry)}
                    disabled={initial.has(entryKey(entry))}
                    onChange={(e) => {
                      const choice = options[kind].find(
                        (option) => entryKey(option) === e.target.value,
                      );
                      if (choice)
                        updateRow(id, { ...choice, value: entry.value });
                    }}
                  >
                    {options[kind]
                      .filter(
                        (option) =>
                          entryKey(option) === entryKey(entry) ||
                          !chosen.has(entryKey(option)),
                      )
                      .map((option) => (
                        <option key={entryKey(option)} value={entryKey(option)}>
                          {entryLabel(option)}
                        </option>
                      ))}
                  </select>
                </label>
                <label className="field">
                  Quantity
                  <input
                    value={entry.value}
                    maxLength={32}
                    autoComplete="off"
                    spellCheck={false}
                    onChange={(e) =>
                      updateRow(id, { ...entry, value: e.target.value })
                    }
                  />
                </label>
                {!initial.has(entryKey(entry)) && rows.length > 1 && (
                  <button
                    className="icon-button"
                    type="button"
                    aria-label={`Discard ${entryLabel(entry)}`}
                    onClick={() =>
                      setRows((previous) =>
                        previous.filter((row) => row.id !== id),
                      )
                    }
                  >
                    <X size={16} aria-hidden />
                  </button>
                )}
              </div>
            ))}
            <button
              disabled={!next || rows.length >= 32}
              type="button"
              onClick={() => {
                if (next) {
                  const row = { id: nextID.current++, entry: next };
                  setRows((previous) => [...previous, row]);
                }
              }}
            >
              <Plus size={16} aria-hidden /> Add resource
            </button>
          </fieldset>
        )}
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
      </form>
    </Drawer>
  );
}
