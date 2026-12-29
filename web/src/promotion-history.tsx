import { Clock3, ExternalLink, History } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { PromotionReport } from "./api/generated";
import { Pair, Status } from "./components";
import { requestJSON } from "./json-request";
import { preferenceKey } from "./preference-key";

type ReceiptReference = { id: string; namespace: string; installation: string; uid: string; container?: string };
export type PromotionEvidence = Omit<PromotionReport, "source"> & {
  source?: Omit<NonNullable<PromotionReport["source"]>, "proof">;
};

export function displayPromotion({ source, ...rest }: PromotionReport): PromotionEvidence {
  if (!source) return rest;
  const { proof: _, ...evidence } = source;
  return { ...rest, source: evidence };
}
const validId = (id: string) => /^[a-zA-Z0-9_-]{1,128}$/.test(id);
const validNamespace = (namespace: string) => /^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$/.test(namespace);

export function usePromotionLedger(sessionKey?: string) {
  const key = preferenceKey("promotion-receipts." + (sessionKey || ""));
  const [entries, setEntries] = useState<ReceiptReference[]>(() => {
    try {
      const entries: unknown = JSON.parse(sessionStorage.getItem(key) ?? "[]");
      return Array.isArray(entries) ? entries.slice(0, 20).filter(entry =>
        typeof entry?.id === "string" && validId(entry.id) &&
        typeof entry?.namespace === "string" && validNamespace(entry.namespace) &&
        typeof entry?.installation === "string" &&
        typeof entry?.uid === "string" &&
        (entry.container === undefined || typeof entry.container === "string")
      ) : [];
    } catch {
      return [];
    }
  });
  return {
    entries,
    remember(entry: ReceiptReference) {
      const rest = entries.filter(item => !(item.id === entry.id && item.installation === entry.installation));
      const next = [entry, ...rest].slice(0, 20);
      setEntries(next);
      try {
        sessionStorage.setItem(key, JSON.stringify(next));
      } catch {
        // Lookup is also available with a request ID.
      }
    },
  };
}

export type PromotionLedger = ReturnType<typeof usePromotionLedger>;

export class PromotionFailure extends Error {
  constructor(readonly status: number, message: string) {
    super(message || "The destination could not complete this request.");
  }
}

export const promotionEndpoint = (namespace: string) =>
  "/api/v1/namespaces/" + encodeURIComponent(namespace) + "/promotions";

export async function lookupPromotion(
  installation: string,
  namespace: string,
  id: string,
  signal: AbortSignal,
) {
  const result = await requestJSON<PromotionReport>(
    promotionEndpoint(namespace) + "/operations/" + encodeURIComponent(id),
    { method: "GET", signal, failure: (status, message) => new PromotionFailure(status, message) },
  );
  if (result.requestId !== id || result.namespace !== namespace || result.destinationId !== installation)
    throw new Error("The receipt belongs to a different destination. Check its installation, namespace and request ID.");
  return displayPromotion(result);
}

export function phaseLabel(phase: string) {
  return {
    reviewed: "Ready for confirmation",
    blocked: "Review blocked",
    pending: "Pending",
    "waiting-for-git": "Waiting for Git",
    "rolling-out": "Rollout pending",
    verified: "Verified",
    failed: "Verification failed",
    unconfirmed: "Outcome unconfirmed",
  }[phase] || "Status unknown";
}

export function ReceiptDetails({ value }: { value: PromotionEvidence }) {
  const proposal = safeProposal(value.proposalUrl);
  return <>
    <div className="fleet-facts">
      <Pair name="Destination">{value.destinationId} · {value.namespace} / {value.name} · {value.container}</Pair>
      <Pair name="Previous image">{value.currentImage || "Unknown"}</Pair>
      <Pair name="Requested image">{value.proposedImage || "Unknown"}</Pair>
      <Pair name="Delivery owner">{value.owner || "Unknown"}</Pair>
      {value.platformDigest && <Pair name="Platform manifest">{value.platformDigest}</Pair>}
      {value.requestId && <Pair name="Request ID"><code>{value.requestId}</code></Pair>}
    </div>
    {value.message && <p>{value.message}</p>}
    {!!value.blockers?.length && <ul className="promotion-checks">
      {value.blockers.map((text, index) => <li key={index}>{text}</li>)}
    </ul>}
    {!!value.checks?.length && <ul className="promotion-checks">
      {value.checks.map((text, index) => <li key={index}>{text}</li>)}
    </ul>}
    {proposal && <a className="fleet-link" href={proposal} target="_blank" rel="noopener noreferrer">
      Open proposal <ExternalLink size={14} aria-hidden />
    </a>}
  </>;
}

function safeProposal(value?: string) {
  if (!value) return undefined;
  try {
    const link = new URL(value);
    if (link.protocol === "https:" && !link.username && !link.password) return link.href;
  } catch {
    // The report does not contain a usable web link.
  }
}

export function ReceiptReferences({
  entries, open,
}: {
  entries: ReceiptReference[];
  open: (entry: ReceiptReference) => void;
}) {
  return entries.length ? <ol className="promotion-timeline">
    {entries.map(entry => <li key={JSON.stringify([entry.installation, entry.namespace, entry.id])}>
      <Clock3 size={17} aria-hidden />
      <div><button type="button" className="fleet-text-button" onClick={() => open(entry)}>{entry.id}</button>
        <small>{entry.installation} · {entry.namespace}</small>
      </div>
    </li>)}
  </ol> : <p className="fleet-muted">No promotion requests saved in this tab.</p>;
}

export function PromotionHistory({
  localId, namespace, revision, ledger, reopen,
}: {
  localId: string;
  namespace: string;
  revision: number;
  ledger: PromotionLedger;
  reopen: (record: PromotionEvidence) => void;
}) {
  const [id, setId] = useState("");
  const [ns, setNamespace] = useState(namespace);
  const [entry, setEntry] = useState<ReceiptReference>();
  const [response, setResponse] = useState<{
    entry: ReceiptReference; revision: number; record?: PromotionEvidence; error?: string;
  }>();
  const heading = useRef<HTMLHeadingElement>(null);
  const focusRevision = useRef<number | undefined>(undefined);
  const canLookup = !!localId && validNamespace(ns.trim()) && validId(id.trim());
  const active = entry && entry.installation === localId;
  const current = active && response?.entry === entry && response.revision === revision ? response : undefined;
  const record = current?.record;
  const error = current?.error;
  const busy = active && !current;

  useEffect(() => {
    if (!entry || entry.installation !== localId) return;
    const controller = new AbortController();
    async function read(reference: ReceiptReference) {
      try {
        const value = await lookupPromotion(reference.installation, reference.namespace, reference.id, controller.signal);
        if (reference.uid && value.uid !== reference.uid)
          throw new Error("The receipt does not match the original Deployment UID.");
        if (reference.container && value.container !== reference.container)
          throw new Error("The receipt does not match the original container.");
        controller.signal.throwIfAborted();
        setResponse({ entry: reference, revision, record: value });
      } catch (cause) {
        if (!controller.signal.aborted)
          setResponse({ entry: reference, revision, error: cause instanceof Error ? cause.message : "Receipt unavailable." });
      }
    }
    void read(entry);
    return () => controller.abort();
  }, [entry, localId, revision]);

  useEffect(() => {
    if (record && focusRevision.current === revision) {
      focusRevision.current = undefined;
      heading.current?.focus();
    }
  }, [record, revision]);

  function open(reference: ReceiptReference) {
    focusRevision.current = revision;
    setEntry({ ...reference });
  }

  return <div className="fleet-split">
    <section className="panel fleet-panel">
      <h2><History size={19} aria-hidden /> Promotion history</h2>
      {localId && <p className="fleet-muted">Receipts for {localId} · Current installation</p>}
      <form className="fleet-search-form" onSubmit={event => {
        event.preventDefault();
        if (canLookup)
          open({ id: id.trim(), namespace: ns.trim(), installation: localId, uid: "" });
      }}>
        <label className="fleet-field"><span>Request ID</span>
          <input value={id} maxLength={128} onChange={event => { setEntry(undefined); setId(event.target.value); }} />
        </label>
        <label className="fleet-field"><span>Namespace</span>
          <input value={ns} maxLength={63} onChange={event => { setEntry(undefined); setNamespace(event.target.value); }} />
        </label>
        <button type="submit" disabled={!canLookup || busy}>Look up receipt</button>
      </form>
      <ReceiptReferences entries={ledger.entries.filter(item => item.installation === localId)}
        open={item => { setId(item.id); setNamespace(item.namespace); open(item); }} />
    </section>
    <section className="panel fleet-panel">
      <h2 tabIndex={-1} ref={heading}>Promotion receipt</h2>
      {busy && <p role="status">Checking the destination receipt…</p>}
      {error && <p className="error" role="alert">{error}</p>}
      {!entry && <p className="fleet-muted">Choose a request or enter its ID to check the latest status.</p>}
      {record && <>
        <Status value={phaseLabel(record.phase)} />
        <ReceiptDetails value={record} />
      </>}
      {entry && active && !busy && <div className="fleet-line">
        <button type="button" onClick={() => open(entry)}>Refresh receipt</button>
        {record?.canReverse && <button className="primary" type="button" onClick={() => reopen(record)}>Open restore workspace</button>}
        {record && <a href={"#/workloads?" + new URLSearchParams({
          namespace: record.namespace, item: record.name, target: record.namespace,
          itemKind: "Deployment", uid: record.uid,
        })}>Open Deployment</a>}
      </div>}
    </section>
  </div>;
}
