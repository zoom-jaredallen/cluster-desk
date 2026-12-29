import { useEffect, useState } from "react";
import { ArrowRight, RefreshCw, ShieldCheck } from "lucide-react";
import type {
  WorkspaceList,
  WorkspaceEntry,
  WorkspaceOffer,
  WorkspaceUpdates,
} from "./api/generated";
import { deskRequest, DeskResponseError } from "./desk-profile";
import { useData } from "./use-data";
import "./infrastructure.css";

const labels: Record<string, string> = {
  longhorn: "Longhorn",
  kubevirt: "KubeVirt",
  "cert-manager": "cert-manager",
  cdi: "CDI",
};

export default function Updates({ revision }: { revision: number }) {
  const [tick, setTick] = useState(0);
  const inventory = useData<WorkspaceList>(
    "/api/v1/desk/workspaces",
    revision + tick,
  );
  const [updates, setUpdates] = useState<WorkspaceOffer[]>();
  const [pending, setPending] = useState("");
  const [error, setError] = useState("");
  const [review, setReview] = useState<{
    entry: WorkspaceEntry;
    offer: WorkspaceOffer;
    preview: WorkspaceEntry;
  }>();
  const current = inventory.data?.items.find((entry) => entry.id === review?.entry.id);
  const changed = !!review && (!inventory.data?.canManage ||
    !inventory.data.publisher || current?.revision !== review.entry.revision ||
    current?.version !== review.entry.version || !!inventory.error);
  useEffect(() => {
    if (!changed) return;
    setReview(undefined);
    setUpdates(undefined);
    setError("Workspace changed. Check for updates again.");
  }, [changed]);
  if (inventory.error)
    return <p role="alert">Workspace status unavailable. {inventory.error}</p>;
  const list = inventory.data;
  if (!list?.canManage) return null;
  async function check() {
    setError("");
    setUpdates(undefined);
    setPending("Checking GitHub releases…");
    try {
      const data = await deskRequest<WorkspaceUpdates>("workspace-updates");
      setUpdates(data.items);
      setTick((t) => t + 1);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setPending("");
    }
  }
  async function change(
    entry: WorkspaceEntry,
    offer: WorkspaceOffer,
    action: "review" | "upgrade",
  ) {
    setError("");
    setPending(
      action === "review"
        ? "Verifying signature and source…"
        : "Applying verified update…",
    );
    try {
      const { id, release, source, digest } = offer;
      const preview = await deskRequest<WorkspaceEntry>("workspaces", "POST", {
        id,
        revision: entry.revision,
        action,
        bundle: "",
        release,
        source,
        digest,
      });
      if (action === "review") setReview({ entry, offer, preview });
      else window.location.reload();
    } catch (e) {
      if (e instanceof DeskResponseError && e.status === 409) {
        setReview(undefined);
        setUpdates(undefined);
        setTick((t) => t + 1);
      }
      setError((e as Error).message);
    } finally {
      setPending("");
    }
  }
  return (
    <section className="infra workspace-updates" aria-label="Workspace updates">
      <header>
        <h2>Workspace updates</h2>
        {!review && list.publisher && (
          <button disabled={!!pending || inventory.busy} onClick={check}>
            <RefreshCw size={15} aria-hidden />
            Check for updates
          </button>
        )}
      </header>
      {!list.publisher ? (
        <p>Configure a trusted publisher to check for workspace releases.</p>
      ) : review ? (
        <div className="infra-list">
          <article>
            <div>
              <h3>{labels[review.entry.id]}</h3>
              <p className="workspace-versions">
                {review.entry.version} <ArrowRight size={16} aria-label="to" />{" "}
                {review.preview.version}
              </p>
              <strong>
                <ShieldCheck size={16} aria-hidden /> Signature verified
              </strong>
              <small>
                Host ABI 2 · {Math.ceil(review.preview.bytes / 1024)} KiB
              </small>
              <details>
                <summary>Publisher and package details</summary>
                <small>Publisher SHA-256 · {list.publisher}</small>
                <small>Package SHA-256 · {review.offer.digest}</small>
                <a
                  href={
                    "https://github.com/zoom-jaredallen/cluster-desk/commit/" +
                    review.offer.source
                  }
                  target="_blank"
                  rel="noreferrer"
                >
                  Source {review.offer.source.slice(0, 12)}
                </a>
              </details>
            </div>
            <div>
              <h3>GitHub release notes</h3>
              <p>{review.offer.notes || "No release notes provided."}</p>
              <small>
                This updates the interface for everyone and reloads this tab.
                Other tabs update on reload. Controllers and workloads stay in
                place.
              </small>
              <small>
                Recover {review.entry.version} in Infrastructure → Workspace.
              </small>
            </div>
            <div className="infra-links">
              <button
                disabled={!!pending}
                onClick={() => {
                  setReview(undefined);
                  setError("");
                }}
              >
                Cancel
              </button>
              <button
                className="primary"
                disabled={!!pending || inventory.busy || changed}
                onClick={() => change(review.entry, review.offer, "upgrade")}
              >
                Apply update
              </button>
            </div>
          </article>
        </div>
      ) : (
        <>
          <p className="hint">
            Check GitHub for signed releases compatible with this console. For
            offline updates, open Infrastructure → Workspace.
          </p>
          {updates && updates.length === 0 && (
            <p role="status">
              No newer compatible releases found for active workspaces.
            </p>
          )}
          {!!updates?.length && (
            <div className="infra-list">
              {updates.map((offer) => {
                const entry = list.items.find((x) => x.id === offer.id);
                if (!entry) return null;
                return (
                  <article key={offer.id}>
                    <div>
                      <h3>{labels[offer.id]}</h3>
                      <small>Installed · {entry.version}</small>
                    </div>
                    <div>
                      <strong>{offer.release}</strong>
                      <small>Available on GitHub</small>
                    </div>
                    <div className="infra-links">
                      <button
                        aria-label={"Review " + labels[offer.id] + " update"}
                        disabled={!!pending || inventory.busy}
                        onClick={() => change(entry, offer, "review")}
                      >
                        Review update <ArrowRight size={15} aria-hidden />
                      </button>
                    </div>
                  </article>
                );
              })}
            </div>
          )}
        </>
      )}
      {pending && <p role="status">{pending}</p>}
      {error && <p role="alert">{error}</p>}
    </section>
  );
}
