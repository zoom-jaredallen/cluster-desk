import { applicationName } from "./brand";
import { useEffect, useId, useRef, useState } from "react";
import type {
  DNSApply,
  DNSDestination,
  DNSIntent,
  DNSRecord,
  DNSResult,
  DNSReview,
  LBList,
  Snapshot,
} from "./api/generated";
import { Drawer, Pair, Warnings } from "./components";
import { NamespaceField } from "./access";
import { useData } from "./use-data";
import { namespaced } from "./model";
import { request } from "./dns-api";
import {
  fullName,
  mode,
  removal,
  reviewAllowed,
  safeGit,
  title,
} from "./dns-model";

export type Change = {
  action: "create" | "update" | "delete" | "bootstrap";
  destination: string;
  row?: DNSRecord;
  preset?: { name: string; type: string; values: string[] };
};

function AddressPicker({
  namespace,
  vms,
  type,
  choose,
}: {
  namespace: string;
  vms: boolean;
  type: string;
  choose: (address: string) => void;
}) {
  const [open, show] = useState(false),
    [cursor, page] = useState("");
  const services = useData<LBList>(
    open
      ? "/api/v1/load-balancers?" +
          new URLSearchParams({ namespace, cursor, limit: "100" })
      : "",
    0,
  );
  const guests = useData<Snapshot>(
    open && vms ? "/api/v1/inventory" + namespaced(namespace) : "",
    0,
  );
  const matches = (value: string) =>
    type === "A"
      ? /^\d+(\.\d+){3}$/.test(value)
      : value.includes(":") && /^[a-f\d:]+$/i.test(value);
  const options = [
    ...(services.data?.items ?? []).flatMap((s) =>
      [...new Set([s.clusterIP, ...(s.addresses ?? [])])]
        .filter((ip) => ip && matches(ip))
        .map((ip) => ({
          ip,
          label:
            "Service " +
            s.namespace +
            "/" +
            s.name +
            (ip === s.clusterIP ? " · cluster IP" : " · allocated address"),
        })),
    ),
    ...(guests.data?.vms ?? []).flatMap((vm) =>
      (vm.interfaces ?? []).flatMap((n) =>
        n.address && matches(n.address)
          ? [
              {
                ip: n.address,
                label:
                  "VM " +
                  vm.namespace +
                  "/" +
                  vm.name +
                  " · " +
                  n.name +
                  " · may change",
              },
            ]
          : [],
      ),
    ),
  ];
  return (
    <details
      className="dns-address"
      onToggle={(e) => show(e.currentTarget.open)}
    >
      <summary>Copy an address from a Service{vms ? " or VM" : ""}</summary>
      <p>
        Choose a stable address. This copies a static value. DHCP, VM restarts
        and Service replacement can change it. Cluster IPs normally work only
        inside the cluster.
      </p>
      <Warnings
        items={[
          services.error,
          guests.error,
          ...(services.data?.warnings ?? []),
          ...(guests.data?.warnings ?? []),
        ].filter((x): x is string => !!x)}
      />
      <label className="field">
        Available addresses
        <select value="" onChange={(e) => choose(e.target.value)}>
          <option value="">
            {services.busy || guests.busy
              ? "Loading addresses…"
              : options.length
                ? "Choose an address"
                : "No matching addresses on this page"}
          </option>
          {options.map(({ ip, label }, i) => (
            <option key={i} value={ip}>
              {ip} · {label}
            </option>
          ))}
        </select>
      </label>
      {services.data?.cursor && (
        <button type="button" onClick={() => page(services.data!.cursor)}>
          Next Services
        </button>
      )}
      {cursor && (
        <button type="button" onClick={() => page("")}>
          First Services
        </button>
      )}
    </details>
  );
}

function Handoff({ review, core }: { review: DNSReview; core: boolean }) {
  const [message, set] = useState("");
  return (
    <>
      <h3>Manual merge</h3>
      <p>
        Compare the prior values and revision with the current source. Merge
        only the intended changes, preserve unrelated settings and submit the
        diff for review. {applicationName()} has made no live change.
      </p>
      {core && (
        <p>
          Use a zone serial newer than both Git and the live zone. Prepare the
          change again if another edit is pending.
        </p>
      )}
      {safeGit(review.gitURL) ? (
        <a href={safeGit(review.gitURL)} target="_blank" rel="noreferrer">
          Open Git source
        </a>
      ) : (
        <p>
          Locate the owning manifest in your deployment configuration or follow
          the Flux Kustomization to its repository and path.
        </p>
      )}
      <pre tabIndex={0} aria-label="Merge fragment">
        {review.fragment}
      </pre>
      <button
        type="button"
        onClick={async () => {
          try {
            await navigator.clipboard.writeText(review.fragment!);
            set("Fragment copied.");
          } catch {
            set("Select and copy the fragment above.");
          }
        }}
      >
        Copy fragment
      </button>
      <p role="status">{message}</p>
      <p>
        Publication is pending until the source reconciles. Refresh Records and
        check the answer in Diagnostics.
      </p>
    </>
  );
}

export function Editor({
  change,
  destinations,
  live,
  loading,
  writable,
  namespace,
  vms,
  refresh,
  close,
  done,
}: {
  change: Change;
  destinations: DNSDestination[];
  live?: DNSRecord;
  loading: boolean;
  writable: boolean;
  namespace: string;
  vms: boolean;
  refresh: () => void;
  close: () => void;
  done: (message: string, intent: DNSIntent) => void;
}) {
  const { action, row } = change,
    setup = action === "bootstrap",
    remove = action === "delete";
  const [destination, select] = useState(change.destination);
  const d = destinations.find((item) => item.id === destination);
  const [base, setBase] = useState(row),
    [name, setName] = useState(row?.name ?? change.preset?.name ?? ""),
    [type, setType] = useState(
      row?.type ?? change.preset?.type ?? d?.types?.[0] ?? "A",
    );
  const [scope, setScope] = useState(
    row?.namespace ??
      (d?.namespaces?.includes(namespace)
        ? namespace
        : (d?.namespaces?.[0] ?? "")),
  );
  const [values, setValues] = useState(
      row?.values?.join("\n") ?? change.preset?.values.join("\n") ?? "",
    ),
    [ttl, setTTL] = useState(String(row?.ttl ?? 300));
  const [review, setReview] = useState<DNSReview>(),
    [confirm, typeConfirm] = useState(""),
    [busy, wait] = useState(false),
    [error, fail] = useState("");
  const form = useId(),
    heading = useRef<HTMLHeadingElement>(null),
    alert = useRef<HTMLParagraphElement>(null);
  useEffect(() => {
    heading.current?.focus();
  }, [review]);
  useEffect(() => {
    if (error) alert.current?.focus();
  }, [error]);
  if (!d || !reviewAllowed(d, writable))
    return (
      <Drawer title="Review unavailable" onClose={close}>
        Access or the destination changed. Close and refresh.
      </Drawer>
    );
  const git = d.mode === "git",
    fqdn = fullName(name, d.zone);
  const changed =
    !!row &&
    (!live?.editable ||
      live.uid !== base?.uid ||
      live.revision !== base?.revision);
  const intent: DNSIntent = {
    destination,
    action,
    name: fqdn,
    type,
    values: remove
      ? base!.values
      : values
          .trim()
          .split(/[\s,]+/)
          .filter(Boolean),
    ttl: remove ? base!.ttl : Number(ttl),
    namespace: base?.namespace ?? (d.kind === "external" ? scope : undefined),
    uid: base?.uid,
    revision: base?.revision,
    sourceName: base?.sourceName,
  };
  const required =
    review?.confirm ||
    ((remove || d.audience === "public") && (git || review) ? fqdn : "");
  const blocked =
    busy ||
    loading ||
    changed ||
    (!!required && required !== confirm) ||
    (!setup &&
      (!fqdn || !intent.values.length || (d.kind === "external" && !scope)));
  async function submit() {
    if (blocked) return;
    wait(true);
    fail("");
    try {
      if (review) {
        if (
          git ||
          !review.ticket ||
          review.mode !== "direct" ||
          setup ||
          !writable
        )
          return;
        const body: DNSApply = {
          ticket: review.ticket,
          confirm: required ? confirm : undefined,
        };
        // A submitted change still completes if the operator leaves. Only the
        // original, open review may navigate to its verification screen.
        const route = location.hash;
        const result = await request<DNSResult>("apply", body);
        if (heading.current && location.hash === route)
          done(result.message || "Source saved.", intent);
      } else {
        const result = await request<DNSReview>(
          "review",
          setup ? { destination, action } : intent,
        );
        if (
          git
            ? result.mode !== "git" || !result.fragment
            : result.mode !== "direct" || !result.ticket || setup
        )
          throw Error(
            result.warning ||
              result.summary ||
              "Review unavailable. Refresh the destination.",
          );
        setReview(result);
      }
    } catch (e) {
      fail(
        (e instanceof Error ? e.message : "DNS request failed.") +
          (review
            ? " Check the source and Activity before trying again. Review your draft again before saving."
            : ""),
      );
      setReview(undefined);
      typeConfirm("");
      refresh();
    } finally {
      wait(false);
    }
  }
  const label = setup
    ? "Prepare zone setup"
    : remove
      ? removal(d)
      : row
        ? "Edit record"
        : "Create record";
  return (
    <Drawer
      title={review ? "Review DNS change" : label}
      onClose={() => {
        if (!busy) close();
      }}
      footer={
        <>
          <button type="button" disabled={busy} onClick={close}>
            {review && git ? "Done" : "Cancel"}
          </button>
          {review && (
            <button
              type="button"
              disabled={busy}
              onClick={() => {
                setReview(undefined);
                typeConfirm("");
              }}
            >
              Back
            </button>
          )}
          {!(review && git) && (
            <button
              form={form}
              className={review && remove ? "dns-danger" : "primary"}
              disabled={blocked}
            >
              {busy
                ? "Working…"
                : review
                  ? remove
                    ? removal(d)
                    : "Apply record"
                  : git
                    ? "Prepare Git change"
                    : "Review change"}
            </button>
          )}
        </>
      }
    >
      <form
        className="dns-form"
        id={form}
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        {error && (
          <p ref={alert} tabIndex={-1} role="alert" className="error">
            {error}
          </p>
        )}
        {changed && !loading && (
          <div role="alert">
            <p>This source changed. Your draft is still here.</p>
            {live?.editable && live.uid === base?.uid ? (
              <>
                <p>
                  Revision {live.revision} requests {live.values.join(", ")}{" "}
                  with TTL {live.ttl} s. Check these values before reviewing
                  your draft again.
                </p>
                <button
                  type="button"
                  onClick={() => {
                    setBase(live);
                    setReview(undefined);
                    typeConfirm("");
                    fail("");
                  }}
                >
                  Keep draft and use latest source
                </button>
              </>
            ) : (
              <p>
                Close and reopen the source to check its identity and
                permissions.
              </p>
            )}
          </div>
        )}
        {review ? (
          <>
            <h3 ref={heading} tabIndex={-1}>
              {review.summary}
            </h3>
            <Pair name="Destination">{title(d)}</Pair>
            {!setup && (
              <Pair name="Record">
                {fqdn} · {type}
              </Pair>
            )}
            <Pair name="Change path">{mode(d)}</Pair>
            {base?.owner && <Pair name="Owner">{base.owner}</Pair>}
            {review.warning && <p role="alert">{review.warning}</p>}
            <h3>Before</h3>
            <pre tabIndex={0}>{review.before || "Absent"}</pre>
            <h3>After</h3>
            <pre tabIndex={0}>{review.after || "Absent"}</pre>
            {git && <Handoff review={review} core={d.kind === "core"} />}
          </>
        ) : (
          <fieldset disabled={busy}>
            {action === "create" ? (
              <label className="field">
                Destination
                <select
                  value={destination}
                  onChange={(e) => {
                    const next = destinations.find(
                      (x) => x.id === e.target.value,
                    )!;
                    select(next.id);
                    setScope(
                      next.namespaces?.includes(namespace)
                        ? namespace
                        : (next.namespaces?.[0] ?? ""),
                    );
                    setType(next.types?.[0] ?? "A");
                    setValues("");
                    fail("");
                  }}
                >
                  {destinations
                    .filter(
                      (x) =>
                        reviewAllowed(x, writable) && x.policy !== "bootstrap",
                    )
                    .map((x) => (
                      <option key={x.id} value={x.id}>
                        {title(x)}
                      </option>
                    ))}
                </select>
              </label>
            ) : (
              <Pair name="Destination">{title(d)}</Pair>
            )}
            <p>{mode(d)}</p>
            {d.audience === "public" && (
              <p role="alert">
                This name and its targets may become publicly visible. Enter the
                intended public target manually.
              </p>
            )}
            {setup ? (
              <p>
                CoreDNS will answer for the entire suffix, shadowing matching
                upstream names. Verify that this zone is unused and dedicated to
                pods. Merge only the two reviewed keys into the custom
                ConfigMap.
              </p>
            ) : (
              <>
                {row ? (
                  <Pair name="Record">
                    {fqdn} · {type}
                    {d.kind === "external" && " · " + scope}
                  </Pair>
                ) : (
                  <>
                    {d.kind === "external" && (
                      <NamespaceField
                        value={scope}
                        onChange={setScope}
                        allowed={d.namespaces ?? []}
                      />
                    )}
                    <label className="field">
                      Name
                      <input
                        required
                        value={name}
                        onChange={(e) => setName(e.target.value)}
                        readOnly={!!change.preset}
                        placeholder="Relative or full name"
                      />
                    </label>
                    {fqdn && (
                      <p>
                        Full name · <strong>{fqdn}</strong>
                      </p>
                    )}
                    <label className="field">
                      Type
                      <select
                        value={type}
                        onChange={(e) => {
                          setType(e.target.value);
                          setValues("");
                        }}
                      >
                        {(d.types ?? []).map((t) => (
                          <option key={t}>{t}</option>
                        ))}
                      </select>
                    </label>
                  </>
                )}
                {remove ? (
                  <Pair name="Current request">
                    {base?.values.join(", ")} · {base?.ttl} s
                  </Pair>
                ) : (
                  <>
                    <label className="field">
                      Targets
                      <textarea
                        required
                        rows={3}
                        value={values}
                        onChange={(e) => setValues(e.target.value)}
                        aria-label="Targets"
                      />
                      <small>
                        {type === "CNAME"
                          ? "One absolute name ending in a dot, such as host.example."
                          : "One " +
                            (type === "AAAA" ? "IPv6" : "IPv4") +
                            " address per line."}
                      </small>
                    </label>
                    {type !== "CNAME" && d.audience !== "public" && (
                      <AddressPicker
                        namespace={namespace}
                        vms={vms}
                        type={type}
                        choose={(ip) =>
                          setValues((old) =>
                            [old.trim(), ip].filter(Boolean).join("\n"),
                          )
                        }
                      />
                    )}
                    <label className="field">
                      TTL (seconds)
                      <input
                        type="number"
                        required
                        min={30}
                        max={86400}
                        step={1}
                        value={ttl}
                        onChange={(e) => setTTL(e.target.value)}
                      />
                    </label>
                  </>
                )}
              </>
            )}
          </fieldset>
        )}
        {remove && d.kind === "external" && (
          <p>
            Removing the source may leave provider records, especially with
            upsert-only. Check the provider record and its ownership marker
            before manual cleanup.
          </p>
        )}
        {required && !(review && git) && (
          <label className="field">
            Type {required} to confirm
            <input
              required
              autoComplete="off"
              value={confirm}
              onChange={(e) => typeConfirm(e.target.value)}
            />
          </label>
        )}
      </form>
    </Drawer>
  );
}
