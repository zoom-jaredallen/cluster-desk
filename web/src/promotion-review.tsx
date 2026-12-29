import { Activity, ArrowLeft, ArrowRight, Boxes, CircleAlert, GitCompareArrows, History } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { FleetSite, PromotionInput, PromotionReport } from "./api/generated";
import { Drawer, Pair, Status } from "./components";
import { appKey, deploymentLink, siteLabel, type FleetTarget } from "./fleet-data";
import { FleetSearch } from "./fleet-search";
import { ExchangeUnavailable, requestJSON } from "./json-request";
import {
  displayPromotion, lookupPromotion, phaseLabel, PromotionFailure, promotionEndpoint, ReceiptDetails, ReceiptReferences,
  type PromotionEvidence, type PromotionLedger,
} from "./promotion-history";
import "./promotion-review.css";

type Review = { value: PromotionEvidence; draft: PromotionInput };
type ApplyIntent = { body: PromotionInput & { requestId: string }; expires: number };
type Props = {
  target: FleetTarget;
  revision: number;
  sites: FleetSite[];
  ledger: PromotionLedger;
  initialReceipt?: PromotionEvidence;
  chooseTarget: () => void;
  showHistory: () => void;
};

const message = (cause: unknown) =>
  cause instanceof Error ? cause.message : "The destination could not complete this request.";

export function PromotionReview({ target, revision, sites, ledger, initialReceipt, chooseTarget, showHistory }: Props) {
  const { app, site } = target;
  const [source, setSource] = useState<FleetTarget>();
  const [pickSource, setPickSource] = useState(false);
  const [review, setReview] = useState<Review>();
  const [blocked, setBlocked] = useState<PromotionEvidence>();
  const [typed, setTyped] = useState("");
  const [expiredDeadline, setExpiredDeadline] = useState<number>();
  const [receipt, setReceipt] = useState<PromotionEvidence | undefined>(initialReceipt);
  const [intent, setIntent] = useState<ApplyIntent>();
  const [lookupId, setLookupId] = useState(initialReceipt?.requestId ?? "");
  const [retryable, setRetryable] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState<"review" | "apply" | "receipt">();
  const active = useRef<AbortController>(null);
  const title = useRef<HTMLHeadingElement>(null);
  const result = useRef<HTMLHeadingElement>(null);
  const confirm = useRef<HTMLInputElement>(null);
  const reviewOpener = useRef<HTMLButtonElement>(null);
  const afterClose = useRef<"opener" | "result" | undefined>(undefined);
  const previousResult = useRef(false);
  const showingResult = !!(lookupId || receipt);
  const expires = review ? Date.parse(review.value.expiresAt || "") : intent?.expires ?? NaN;
  const expired = expiredDeadline === expires || Date.now() >= expires;
  const canApply = !!review?.value.confirmation && Number.isFinite(expires) && !expired &&
    typed === review.value.confirmation && !busy;

  useEffect(() => () => active.current?.abort(), []);
  useEffect(() => { title.current?.focus(); }, []);
  useLayoutEffect(() => {
    if (!review && afterClose.current === "opener") reviewOpener.current?.focus();
    else if (showingResult && (!previousResult.current || (!review && afterClose.current === "result")))
      result.current?.focus();
    if (!review) afterClose.current = undefined;
    previousResult.current = showingResult;
  }, [showingResult, review]);
  useEffect(() => { if (review) confirm.current?.focus(); }, [review]);
  useEffect(() => {
    if (!Number.isFinite(expires)) return;
    const remaining = Math.max(0, Math.min(expires - Date.now(), 2 ** 31 - 1));
    const timer = window.setTimeout(() => setExpiredDeadline(expires), remaining);
    return () => window.clearTimeout(timer);
  }, [expires]);

  function matches(value: PromotionEvidence) {
    return value.destinationId === site.id && value.namespace === app.namespace &&
      value.name === app.name && value.uid === app.uid && value.container === app.container;
  }

  function clearReview() {
    setReview(undefined);
    setBlocked(undefined);
    setTyped("");
  }

  function cancelReview() {
    afterClose.current = "opener";
    clearReview();
  }

  function selectSource(next: FleetTarget) {
    setPickSource(false);
    setSource(next);
    setError("");
    clearReview();
  }

  function take(kind: typeof busy) {
    if (active.current) return;
    const controller = new AbortController();
    active.current = controller;
    setBusy(kind);
    setError("");
    return controller;
  }

  function end(controller: AbortController) {
    if (active.current === controller && !controller.signal.aborted) {
      active.current = null;
      setBusy(undefined);
    }
  }

  async function getReview(reverseOf?: string) {
    if (!source && !reverseOf) return;
    const controller = take("review");
    if (!controller) return;
    clearReview();
    const draft: PromotionInput = {
      destinationId: site.id, name: app.name, uid: app.uid, container: app.container,
      ...(reverseOf ? { reverseOf } : source && {
        sourceId: source.site.id, sourceNamespace: source.app.namespace, sourceName: source.app.name,
        sourceUid: source.app.uid, sourceContainer: source.app.container,
      }),
    };
    try {
      const value = await requestJSON<PromotionReport>(promotionEndpoint(app.namespace) + "/review", {
        method: "POST", body: draft, signal: controller.signal,
        failure: (status, text) => new PromotionFailure(status, text),
      });
      controller.signal.throwIfAborted();
      if (!matches(value))
        throw new Error("The review refers to a different Deployment. Select the destination again.");
      if (value.phase === "blocked" || value.blockers?.length) {
        setBlocked(displayPromotion(value));
      } else if (value.phase === "reviewed" && value.reviewId && value.confirmation && value.expiresAt) {
        if (value.confirmation !== site.id + "/" + app.namespace)
          throw new Error("The review returned a different confirmation scope. Select the destination again.");
        if (source && !reverseOf && (!value.source || value.source.sourceId !== source.site.id ||
          value.source.namespace !== source.app.namespace || value.source.uid !== source.app.uid ||
          value.source.name !== source.app.name || value.source.container !== source.app.container))
          throw new Error("The source release changed. Choose the source again.");
        setReview({ value: displayPromotion(value), draft });
      } else {
        throw new Error("The destination returned an incomplete review. Refresh and try again.");
      }
    } catch (cause) {
      if (!controller.signal.aborted) setError(message(cause));
    } finally {
      end(controller);
    }
  }

  async function apply(replay?: ApplyIntent) {
    if (!Number.isFinite(expires) || Date.now() >= expires) {
      setExpiredDeadline(expires);
      return;
    }
    if (replay ? !retryable : !review || !canApply) return;
    const controller = take("apply");
    if (!controller) return;
    const body = replay?.body ?? {
      ...review!.draft, reviewId: review!.value.reviewId,
      requestId: crypto.randomUUID(), confirmation: typed,
    };
    setIntent({ body, expires });
    setRetryable(false);
    ledger.remember({ installation: site.id, namespace: app.namespace, uid: app.uid, container: app.container, id: body.requestId });
    try {
      const value = await requestJSON<PromotionReport>(promotionEndpoint(app.namespace) + "/apply", {
        method: "POST", body, signal: controller.signal,
        failure: (status, text) => new PromotionFailure(status, text),
      });
      controller.signal.throwIfAborted();
      if (!matches(value) || value.requestId !== body.requestId)
        throw new ExchangeUnavailable("The acknowledgement had a different identity. Check the original request.");
      afterClose.current = "result";
      setLookupId(body.requestId);
      setReceipt(displayPromotion(value));
      if (value.phase !== "unconfirmed") setIntent(undefined);
      clearReview();
    } catch (cause) {
      if (controller.signal.aborted) return;
      clearReview();
      if (cause instanceof PromotionFailure && cause.status >= 400 && cause.status < 500 && cause.status !== 408) {
        afterClose.current = "opener";
        setIntent(undefined);
        setError(message(cause));
      } else {
        afterClose.current = "result";
        setReceipt(undefined);
        setLookupId(body.requestId);
        setError("Check the destination receipt before taking another action.");
      }
    } finally {
      end(controller);
    }
  }

  async function readReceipt(id: string) {
    const controller = take("receipt");
    if (!controller) return;
    clearReview();
    setRetryable(false);
    if (id !== intent?.body.requestId) setIntent(undefined);
    setLookupId(id);
    setReceipt(undefined);
    try {
      const value = await lookupPromotion(site.id, app.namespace, id, controller.signal);
      if (!matches(value))
        throw new Error("The receipt does not belong to this Deployment and container.");
      controller.signal.throwIfAborted();
      setReceipt(value);
      if (value.phase === "unconfirmed" && id === intent?.body.requestId) {
        setRetryable(true);
      } else {
        setIntent(undefined);
      }
    } catch (cause) {
      if (!controller.signal.aborted) {
        setRetryable(cause instanceof PromotionFailure && cause.status === 404 && id === intent?.body.requestId);
        setError(message(cause));
      }
    } finally {
      end(controller);
    }
  }

  function startAnother() {
    setLookupId("");
    setReceipt(undefined);
    setIntent(undefined);
    setError("");
    clearReview();
    title.current?.focus();
  }

  const related = ledger.entries.filter(entry =>
    entry.installation === site.id && entry.namespace === app.namespace && entry.uid === app.uid && entry.container === app.container
  );
  const reviewTitle = review?.draft.reverseOf ? "Review restore" : "Review promotion";

  return <div className="promotion-workspace">
    <header className="promotion-heading">
      <div className="promotion-identity">
        <Boxes size={34} aria-hidden />
        <div>
          <h2 tabIndex={-1} ref={title}>{app.name}</h2>
          <p>{siteLabel(site)} · {app.namespace} · {app.container}</p>
        </div>
      </div>
      <button type="button" onClick={chooseTarget} disabled={busy === "apply"}>
        <ArrowLeft size={16} aria-hidden /> Choose another destination
      </button>
    </header>
    <div className="fleet-split promotion-split">
      <section className="panel fleet-panel promotion-decision">
        {showingResult ? <>
          <div className="fleet-line">
            <h2 tabIndex={-1} ref={result}>{receipt ? phaseLabel(receipt.phase) : intent ? "Acknowledgement lost" : "Check promotion receipt"}</h2>
            {receipt?.canReverse && <button ref={reviewOpener} className="primary" type="button" onClick={() => void getReview(receipt.requestId)} disabled={!!busy}>Review restore</button>}
          </div>
          {!receipt && <p>Request <code>{lookupId}</code></p>}
          {error && <p role="alert" className="error">{error}</p>}
          {blocked && <ReviewBlockers value={blocked} />}
          {receipt && <ReceiptDetails value={receipt} />}
          {busy && <p role="status">{busy === "receipt" ? "Checking receipt…" : busy === "apply" ? "Sending the original request…" : "Reviewing restore…"}</p>}
          {intent && expired && !review && <p role="status">This review expired. Check the receipt before starting a new comparison.</p>}
          <div className="promotion-actions">
            <button type="button" tabIndex={0} onClick={() => void readReceipt(lookupId)} disabled={!!busy}>Check receipt</button>
            {retryable && intent && !expired && <button type="button" onClick={() => void apply(intent)} disabled={!!busy}>Retry original request</button>}
            {((receipt && receipt.phase !== "unconfirmed") || (intent && expired)) &&
              <button type="button" onClick={startAnother} disabled={!!busy}>Compare another release</button>}
          </div>
        </> : <>
          <div className="fleet-line">
            <h2><GitCompareArrows size={19} aria-hidden /> Change release</h2>
            <button type="button" onClick={() => setPickSource(true)} disabled={!!busy}>
              {source ? "Change source release" : "Choose source release"}
            </button>
          </div>
          <div className="promotion-images">
            <ImageValue label="Destination image" image={blocked?.currentImage || app.image} />
            <ArrowRight size={19} aria-hidden />
            <ImageValue label={source ? "From " + siteLabel(source.site) : "Source image"}
              image={blocked?.proposedImage || source?.app.image}
              description={source && source.app.namespace + " / " + source.app.name + " · " + source.app.container} />
          </div>
          {!source && <p className="fleet-muted">Choose the source Deployment and container. The destination checks the image and its platform before confirmation.</p>}
          {error && <p className="error" role="alert">{error}</p>}
          {blocked && <ReviewBlockers value={blocked} />}
          {busy === "review" && <p role="status">Checking the live source and destination…</p>}
          <div className="promotion-actions">
            {blocked && <button type="button" onClick={clearReview}>Clear review</button>}
            <button ref={reviewOpener} className="primary" type="button" onClick={() => void getReview()} disabled={!source || !!busy}>Review promotion</button>
          </div>
        </>}
      </section>
      <div className="promotion-support">
        <section className="panel fleet-panel">
          <div className="fleet-line">
            <h2><Activity size={19} aria-hidden /> Destination at selection</h2>
            <Status value={app.healthy ? "Ready" : "Degraded"} />
          </div>
          <div className="fleet-facts">
            <Pair name="Observed Pods">{app.ready} of {app.replicas} ready at selection</Pair>
            <Pair name="Deployment UID">{app.uid}</Pair>
            <Pair name="Installation">{site.id}</Pair>
          </div>
          <div className="promotion-actions">
            <a href={deploymentLink(app)}>Open Deployment</a>
            <a href={deploymentLink(app, "Network")}>Inspect route</a>
          </div>
        </section>
        <section className="panel fleet-panel">
          <div className="fleet-line">
            <h2><History size={19} aria-hidden /> Release history</h2>
            <button type="button" onClick={showHistory}>View history</button>
          </div>
          <ReceiptReferences entries={related.slice(0, 4)} open={entry => void readReceipt(entry.id)} />
        </section>
      </div>
    </div>
    {pickSource && <Drawer title="Choose source release" onClose={() => setPickSource(false)}>
      <FleetSearch sites={sites} localId={site.id} revision={revision}
        namespace="" initialQuery={app.name} focus
        eligible={candidate => appKey(candidate) !== appKey(target)}
        actions={candidate => <button type="button" onClick={() => selectSource(candidate)}
          aria-label={["Choose " + candidate.app.name, candidate.app.namespace, candidate.app.container, siteLabel(candidate.site)].join(" · ")}>
          Use this release
        </button>} />
    </Drawer>}
    {review && <Drawer title={reviewTitle} onClose={cancelReview} dismissible={busy !== "apply"}
      footer={<>
        <button type="button" onClick={cancelReview} disabled={busy === "apply"}>Cancel</button>
        <button className="primary" type="submit" form="promotion-confirm" disabled={!canApply}>
          {busy === "apply" ? "Submitting…" : review.draft.reverseOf ? "Confirm restore" : "Confirm promotion"}
        </button>
      </>}>
      <form className="promotion-confirm" id="promotion-confirm" onSubmit={event => { event.preventDefault(); void apply(); }}>
        <ReceiptDetails value={review.value} />
        {review.value.source && <details className="promotion-retained">
          <summary>Verified image details</summary>
          <div className="fleet-facts">
            <Pair name="Source">{review.value.source.sourceId} · {review.value.source.namespace} / {review.value.source.name}</Pair>
            <Pair name="Image index">{review.value.source.indexDigest}</Pair>
            <Pair name="Platforms">{review.value.source.platforms.join(", ")}</Pair>
          </div>
        </details>}
        <Retained value={review.value} />
        {expired && <p className="error" role="alert">This review expired. Close it and run a new review.</p>}
        <label className="fleet-field">
          <span>Destination confirmation</span>
          <span className="fleet-muted">Enter <code>{review.value.confirmation}</code> to continue.</span>
          <input ref={confirm} value={typed} onChange={event => setTyped(event.target.value)} readOnly={busy === "apply"}
            aria-label="Destination confirmation" autoComplete="off" spellCheck={false} />
        </label>
        {busy === "apply" && <p role="status">Waiting for the destination to acknowledge the request…</p>}
      </form>
    </Drawer>}
  </div>;
}

function ImageValue({ label, image, description }: { label: string; image?: string; description?: string }) {
  return <div>
    <span>{label}</span>
    <code>{image || "Choose a release"}</code>
    {description && <small>{description}</small>}
  </div>;
}

function Retained({ value }: { value: PromotionEvidence }) {
  return !!value.retained?.length && <details className="promotion-retained">
    <summary>Keep destination settings</summary>
    <ul>{value.retained.map((item, index) => <li key={index}>{item}</li>)}</ul>
  </details>;
}

function exportComparison(value: PromotionEvidence) {
  const comparison = {
    destination: { installation: value.destinationId, namespace: value.namespace, deployment: value.name,
      uid: value.uid, container: value.container },
    currentImage: value.currentImage,
    proposedImage: value.proposedImage,
    platformDigest: value.platformDigest,
    observedRevision: value.source?.resourceVersion,
    validUntil: value.source?.expiresAt,
    retained: value.retained,
    owner: "Git stack",
  };
  const url = URL.createObjectURL(new Blob([JSON.stringify(comparison, null, 2) + "\n"], { type: "application/json" }));
  const link = document.createElement("a");
  link.download = "image-comparison.json";
  link.href = url;
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function ReviewBlockers({ value }: { value: PromotionEvidence }) {
  return <div className="promotion-blocked" role="alert">
    <h3><CircleAlert size={18} aria-hidden /> Review blocked</h3>
    <ReceiptDetails value={value} />
    <Retained value={value} />
    {value.owner === "flux-stack" && value.source && value.proposedImage &&
      <button type="button" onClick={() => exportComparison(value)}>Export comparison</button>}
  </div>;
}
