import { Consumers } from "./config-consumers";
import { useState } from "react";
import { useRows, RowTable } from "./resource-table";
import { Plus, FolderTree } from "lucide-react";
import { Drawer, Pair, PageActions } from "./components";

import { useData } from "./use-data";
import { submit } from "./workload-api";
import type {
  ManagedChange,
  ManagedItem,
  ManagedList,
  WorkloadResult,
} from "./api/generated";
import { sections, type Kind } from "./platform-sections";

const noun = {
  helmreleases: "release",
  configmaps: "ConfigMap",
  secrets: "Secret",
};
export function Platform({
  deliveryEnabled,
  kind,
  ns,
  choose,
  allowed,
  revision,
}: {
  kind: Kind;
  ns: string;
  choose: () => void;
  allowed?: string[];
  deliveryEnabled?: boolean;
  revision: number;
}) {
  const [rev, refresh] = useState(0),
    [notice, say] = useState(""),
    [changed, change] = useState<ManagedItem>(),
    [selected, select] = useState<ManagedItem | null | undefined>();

  const url =
    ns && (!allowed || allowed.includes(ns))
      ? "/api/v1/namespaces/" + encodeURIComponent(ns) + "/management/" + kind
      : "";
  const list = useData<ManagedList>(url, revision + rev);
  if (!url)
    return (
      <section className="panel scope-prompt">
        <FolderTree size={26} aria-hidden />
        <h2>
          {ns
            ? "Management unavailable in this namespace"
            : "Select a namespace"}
        </h2>
        <p>
          {ns
            ? "Choose a namespace your account can manage."
            : sections[kind] +
              " are managed one namespace at a time. Your selection follows you across pages."}
        </p>
        <button className="primary" onClick={choose}>
          Choose namespace
        </button>
      </section>
    );
  return (
    <>
      {list.data?.canCreate && (
        <PageActions>
          <button className="primary" onClick={() => select(null)}>
            <Plus size={16} />
            {kind === "helmreleases" ? "Install chart" : "Create " + noun[kind]}
          </button>
        </PageActions>
      )}
      {notice && (
        <p role="status" className="notice">
          {notice}
        </p>
      )}
      {changed && kind !== "helmreleases" && <Consumers key={ns+changed.uid} namespace={ns}
        kind={kind === "secrets" ? "Secret" : "ConfigMap"} name={changed.name} uid={changed.uid} writable />}
      <div className="panel platform-list">
        {list.error ? (
          <p role="alert">{list.error}</p>
        ) : !list.data ? (
          <p role="status">Loading {sections[kind]}…</p>
        ) : (
          <ManagementTable
            key={ns}
            kind={kind}
            rows={list.data.items}
            select={select}
          />
        )}
      </div>
      {selected !== undefined && (
        <ResourceDrawer
          deliveryEnabled={deliveryEnabled}
          kind={kind}
          url={url}
          ns={ns}
          sources={list.data?.sources || []}
          selected={selected}
          close={() => select(undefined)}
          done={(name, action) => {
            change(action === "update" && selected ? selected : undefined);
            select(undefined);
            say(
              "Change accepted for " + name + ". Refresh to check its status.",
            );
            refresh((n) => n + 1);
          }}
        />
      )}
    </>
  );
}
function ResourceDrawer({
  deliveryEnabled,
  sources,
  kind,
  url,
  ns,
  selected,
  close,
  done,
}: {
  kind: Kind;
  url: string;
  ns: string;
  sources: string[];
  deliveryEnabled?: boolean;
  selected: ManagedItem | null;
  close: () => void;
  done: (name: string, action: string) => void;
}) {
  const secret = kind === "secrets",
    config = kind === "configmaps",
    helm = kind === "helmreleases";

  const detail = useData<ManagedList>(
    selected ? url + "?name=" + encodeURIComponent(selected.name) : "",
    0,
  );
  const item = detail.data?.items[0];
  const [action, choose] = useState(selected ? "" : "create"),
    [draft, set] = useState<ManagedChange>({ action: "create", name: "" }),
    [pairs, entries] = useState<Array<[string, string, boolean?]>>([["", ""]]),
    [review, show] = useState(false),
    [confirm, type] = useState(""),
    [busy, wait] = useState(false),
    [error, fail] = useState("");
  const labels: Record<string, string> = {
    update: secret ? "Replace keys" : helm ? "Upgrade" : "Edit",
    delete: helm ? "Uninstall" : "Delete",
    rollback: "Restore chart version",
    suspend: "Suspend",
    resume: "Resume",
    reconcile: "Reconcile now",
    create: helm ? "Install chart" : "Create " + noun[kind],
  };
  const edit = action === "create" || action === "update";
  const canMask = !secret || CSS.supports("-webkit-text-security", "disc");
  const invalidValue = secret && edit && (!canMask || pairs.some(([, , invalid]) => invalid));
  function changeValue(index: number, value: string, invalid = false) {
    entries((current) => current.map((pair, j) =>
      j === index ? [pair[0], value, invalid] : pair,
    ));
  }
  function begin(a: string, v: ManagedItem) {
    choose(a);
    fail("");
    type("");
    show(false);
    set({
      action: a,
      name: v.name,
      uid: v.uid,
      resourceVersion: v.resourceVersion,
      confirmName: v.name,
      ...(helm
        ? {
            chart: v.chart,
            version: a === "rollback" ? v.history?.[0] : v.version,
            source: v.source,
            values: v.values || "",
          }
        : {}),
    });
    entries(config && v.data ? Object.entries(v.data) : [["", ""]]);
  }
  function field(
    key: "name" | "chart" | "version" | "source" | "values" | "description",
    label: string,
    placeholder = "",
    required = true,
    locked = false,
  ) {
    return (
      <label>
        {label}
        <input
          required={required}
          list={key === "source" ? "helm-sources" : undefined}
          disabled={locked}
          placeholder={placeholder}
          value={draft[key] || ""}
          onChange={(e) => set({ ...draft, [key]: e.target.value })}
        />
      </label>
    );
  }
  async function apply() {
    if (busy) return;
    wait(true);
    fail("");
    try {
      const result = await submit<WorkloadResult>(url, draft);
      done(result.name, action);
    } catch (e) {
      fail((e as Error).message + " Close and reopen to refresh the review.");
    } finally {
      wait(false);
    }
  }
  return (
    <Drawer
      title={selected?.name || labels.create}
      onClose={() => {
        if (!busy) close();
      }}
      footer={
        <>
          <button
            disabled={busy}
            onClick={() => (review ? show(false) : close())}
          >
            {review ? "Back" : "Close"}
          </button>
          {action &&
            (review ? (
              <button
                className="primary"
                disabled={busy || confirm !== draft.name}
                onClick={() => void apply()}
              >
                Apply change
              </button>
            ) : (
              <button className="primary" form="platform-change" disabled={invalidValue}>
                Review change
              </button>
            ))}
        </>
      }
    >
      <section className="work-form">
        <Pair name="Namespace">{ns}</Pair>
        {item && !helm && <Consumers namespace={ns} name={item.name} uid={item.uid} kind={secret ? "Secret" : "ConfigMap"} writable={false}/>}
        {error && (
          <p role="alert" className="error">
            {error}
          </p>
        )}
        {!action ? (
          !item || item.uid !== selected?.uid ? (
            <p>
              {detail.error ||
                (detail.busy
                  ? "Loading current resource…"
                  : "Resource changed. Refresh inventory.")}
            </p>
          ) : (
            <>
              <Pair name="Status">{item.status}</Pair>
              {item.detail && <p>{item.detail}</p>}
              {helm && (
                <>
                  {deliveryEnabled && (
                    <a
                      className="ns-jump"
                      onClick={close}
                      href={
                        "#/gitops?" +
                        new URLSearchParams({
                          namespace: ns,
                          scope: ns,
                          kind: "HelmRelease",
                          name: item.name,
                          uid: item.uid,
                        })
                      }
                    >
                      Release diagnostics and reconciliation
                    </a>
                  )}
                  <Pair name="Repository">{item.source}</Pair>
                  <Pair name="Chart">
                    {item.chart} {item.version}
                  </Pair>
                  <Pair name="Values">
                    {item.values || "Chart defaults or external configuration"}
                  </Pair>
                  <Pair name="Earlier versions">
                    {item.history?.join(", ") || "None retained"}
                  </Pair>
                </>
              )}
              {config &&
                Object.entries(item.data || {}).map(([k, v]) => (
                  <div key={k}>
                    <b>{k}</b>
                    <pre className="platform-data">{v}</pre>
                  </div>
                ))}
              {!item.actions.length && (
                <p>
                  This resource is read-only here. Check ownership and
                  permissions.
                </p>
              )}
              <div className="work-buttons">
                {item.actions.map((a) => (
                  <button
                    key={a}
                    className={a === "delete" ? "work-danger" : ""}
                    onClick={() => begin(a, item)}
                  >
                    {labels[a]}
                  </button>
                ))}
              </div>
            </>
          )
        ) : review ? (
          <>
            <h3>{labels[action]}</h3>
            <Pair name="Name">{draft.name}</Pair>

            {helm && (edit || action === "rollback") && (
              <>
                <Pair name="Repository">{draft.source}</Pair>
                <Pair name="Chart">
                  {draft.chart} {draft.version}
                </Pair>
                <Pair name="Values">{draft.values || "Chart defaults"}</Pair>
              </>
            )}
            {edit &&
              (config || secret) &&
              Object.entries(draft.data || {}).map(([k, v]) => (
                <Pair key={k} name={k}>
                  {secret ? "Value hidden" : <code className="platform-review-value">{v}</code>}
                </Pair>
              ))}
            {action === "update" && (secret || config) && (
              <p role="alert">
                This replaces all text keys. Omitted keys are removed.
              </p>
            )}
            {action === "delete" && (
              <p role="alert">
                {helm
                  ? "Flux will uninstall this release and remove its managed resources."
                  : "Workloads that reference this resource may stop working."}
              </p>
            )}
            <label>
              Confirm name
              <input
                autoComplete="off"
                value={confirm}
                onChange={(e) => type(e.target.value)}
              />
            </label>
          </>
        ) : (
          <form
            id="platform-change"
            className="work-form"
            autoComplete="off"
            onSubmit={(e) => {
              e.preventDefault();
              if (invalidValue) return;
              fail("");
              type("");
              if (edit && (secret || config)) {
                if (new Set(pairs.map(([k]) => k)).size !== pairs.length) {
                  fail("Use each key once.");
                  return;
                }
                set({ ...draft, data: Object.fromEntries(pairs) });
              }
              show(true);
            }}
          >
            {action !== "create" && <h3>{labels[action]}</h3>}
            {action === "create" &&
              field("name", "Name", helm ? "desk-example" : "settings")}

            {edit && helm && (
              <>
                {field(
                  "source",
                  "Flux HelmRepository",
                  "flux-system/repository",
                  true,
                  !!selected,
                )}
                <datalist id="helm-sources">
                  {sources.map((s) => (
                    <option key={s} value={s} />
                  ))}
                </datalist>
                {field("chart", "Chart", "podinfo", true, !!selected)}
                {field("version", "Exact chart version", "6.9.2")}
                {field(
                  "values",
                  "Values ConfigMap (optional)",
                  "settings",
                  false,
                )}
                <small>
                  Use a desk- release name and an existing repository in this
                  namespace or flux-system. The optional ConfigMap must contain
                  values.yaml. Flux installs with the namespace installer. Hooks
                  and CRD installation are disabled.
                </small>
              </>
            )}
            {action === "rollback" && (
              <label>
                Earlier chart version
                <select
                  value={draft.version}
                  onChange={(e) => set({ ...draft, version: e.target.value })}
                >
                  {item?.history?.map((v) => (
                    <option key={v}>{v}</option>
                  ))}
                </select>
                <small>
                  Reapplies the chart with current values. Persistent data and
                  earlier values are unchanged by this selection.
                </small>
              </label>
            )}
            {edit && (secret || config) && (
              <>
                <small>
                  {secret
                    ? "Supply the complete Opaque Secret. Existing values cannot be retrieved. Use a separate key for each value."
                    : "Text keys support multiline values. Use Secrets for sensitive data."}
                </small>
                {!canMask && <p role="alert">This browser cannot mask multiline Secret values. Use a browser that supports text masking.</p>}
                {pairs.map(([k, v, invalid], i) => (
                  <fieldset key={i} className="platform-pair">
                    <label>
                      Key {i + 1}
                      <input
                        required
                        value={k}
                        onChange={(e) =>
                          entries(
                            pairs.map((p, j) =>
                              i === j ? [e.target.value, v, invalid] : p,
                            ),
                          )
                        }
                      />
                    </label>
                    <label>
                      Value {i + 1}
                      {secret ? (
                        <textarea
                          className="secret-value"
                          aria-label={"Value " + (i + 1)}
                          rows={3}
                          autoComplete="off"
                          autoCapitalize="none"
                          autoCorrect="off"
                          spellCheck={false}
                          disabled={!canMask || invalid}
                          aria-invalid={invalid}
                          value={v}
                          onCopy={(e) => e.preventDefault()}
                          onCut={(e) => e.preventDefault()}
                          onDragStart={(e) => e.preventDefault()}
                          onDrop={(e) => e.preventDefault()}
                          onPaste={(e) => {
                            if (e.clipboardData.getData("text/plain").includes("\r")) {
                              e.preventDefault();
                              changeValue(i, "", true);
                            }
                          }}
                          ref={(element) => {
                            // Read native input before textarea normalizes CRLF to LF.
                            if (element) element.onbeforeinput = (event) => {
                              if (event.data?.includes("\r")) {
                                event.preventDefault();
                                changeValue(i, "", true);
                              }
                            };
                          }}
                          onChange={(e) => changeValue(i, e.target.value)}
                        />
                      ) : (
                        <textarea
                          rows={4}
                          value={v}
                          onChange={(e) =>
                            entries(
                              pairs.map((p, j) =>
                                i === j ? [k, e.target.value] : p,
                              ),
                            )
                          }
                        />
                      )}
                    </label>
                    {invalid && (
                      <>
                        <p role="alert">Value {i + 1} contains a carriage return. Clear the field and enter text with LF line breaks, or use the API for exact CRLF values.</p>
                        <button type="button" onClick={() => changeValue(i, "")}>Clear value</button>
                      </>
                    )}
                    <button
                      type="button"
                      disabled={secret && pairs.length === 1}
                      onClick={() => entries(pairs.filter((_, j) => i !== j))}
                    >
                      Remove key
                    </button>
                  </fieldset>
                ))}
                <button
                  type="button"
                  onClick={() => entries([...pairs, ["", ""]])}
                >
                  Add key
                </button>
              </>
            )}
            {action === "suspend" && (
              <p>Pause reconciliation. Running resources remain in place.</p>
            )}
            {action === "resume" && (
              <p>Resume reconciliation of the declared chart and values.</p>
            )}
            {action === "reconcile" && (
              <p>Ask Flux to reconcile the current release now.</p>
            )}
            {action === "delete" && <p>Review the removal of {draft.name}.</p>}
          </form>
        )}
      </section>
    </Drawer>
  );
}

function ManagementTable({
  kind,
  rows,
  select,
}: {
  kind: Kind;
  rows: ManagedItem[];
  select: (v: ManagedItem) => void;
}) {
  const access = (item: ManagedItem) =>
    item.actions.length ? "Manage" : "View";
  const view = useRows({
    name: sections[kind],
    rows,
    columns: [
      {
        key: "name",
        label: "Name",
        value: (i) => i.name,
        render: (i) => (
          <button className="resource-name" onClick={() => select(i)}>
            {i.name}
          </button>
        ),
      },
      { key: "status", label: "Status", value: (i) => i.status },
      {
        key: "detail",
        label: kind === "helmreleases" ? "Chart" : "Details",
        value: (i) => (i.chart ? [i.chart, i.version].join(" ") : i.detail),
        render: (i) =>
          i.chart ? [i.chart, i.version].join(" ") : i.detail || "—",
      },
      { key: "access", label: "Access", value: access },
    ],
    facets: [
      {
        key: "status",
        label: "Filter status",
        all: "All statuses",
        value: (i) => i.status,
      },
      {
        key: "access",
        label: "Filter access",
        all: "All access levels",
        value: access,
      },
    ],
    extra: (i) => [i.source, i.values, i.detail],
  });
  return (
    <RowTable
      view={view}
      rowKey={(i) => i.uid}
      empty={"No " + sections[kind] + " in this scope."}
    />
  );
}
