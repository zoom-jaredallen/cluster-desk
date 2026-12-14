import { MarketRegistry } from "./market-registry";
import { useEffect, useRef, useState } from "react";
import { RefreshCw } from "lucide-react";
import type { ExtensionInfo, ExtensionInventory } from "./api/generated";
import { PageActions, Status } from "./components";
import { RowTable, useRows } from "./resource-table";
import type { useData } from "./use-data";
import { ExtensionWorkspace } from "./extension-review";
import type { ViewerSelection } from "./extension-review";
import "./extensions.css";

import { canReviewOffer, newer } from "./viewer-versions";

export default function ExtensionDirectory({
  mode,
  focusSources = false,
  result,
  refresh,
  openModule,
  installed,
}: {
  mode: "directory" | "sources" | "updates" | "repositories";
  focusSources?: boolean;
  result: ReturnType<typeof useData<ExtensionInventory>>;
  refresh: () => void;
  openModule: (id: string) => void;
  installed: Set<string>;
}) {
  const [selection, select] = useState<ViewerSelection>();
  const inventory = result.data;
  const directory = mode === "directory" || mode === "sources";
  const offers =
    inventory?.offers?.filter(
      (offer) =>
        mode !== "updates" ||
        inventory.items.some(
          (item) =>
            item.name === offer.name && newer(offer.version, item.version),
        ),
    ) ?? [];
  const offersHeading = useRef<HTMLHeadingElement>(null);
  const focused = useRef(false);
  useEffect(() => {
    if (focusSources && !focused.current && offersHeading.current) {
      offersHeading.current.focus();
      focused.current = true;
    }
  }, [focusSources, inventory]);
  const rows = useRows<ExtensionInfo>({
    name: "resource viewers",
    share: true,
    sharePage: true,
    queryPrefix: "viewers",
    initialOrder: "name:asc",
    rows: inventory?.items ?? [],
    columns: [
      {
        key: "name",
        label: "Viewer",
        value: (viewer) => viewer.name,
        render: (viewer) => (
          <button
            className="resource-name extension-name"
            onClick={() => select({ kind: "inspect", name: viewer.name })}
          >
            {viewer.name}
          </button>
        ),
      },
      {
        key: "version",
        label: "Version",
        value: (viewer) => viewer.version || "Legacy",
      },
      {
        key: "state",
        label: "Loaded state",
        value: (viewer) => (viewer.enabled ? "Enabled" : "Disabled"),
        render: (viewer) => (
          <Status value={viewer.enabled ? "Enabled" : "Disabled"} />
        ),
      },
      {
        key: "signed",
        label: "Verification",
        value: (viewer) => (viewer.verified ? "Verified" : "Unverified"),
      },
      {
        key: "scope",
        label: "Resource types",
        value: (viewer) => viewer.permissions.length,
      },
    ],
    extra: (viewer) =>
      viewer.permissions.map((permission) => permission.resource),
  });

  return (
    <section aria-label="Resource viewers" className="extension-directory">
      <PageActions>
        {inventory?.canReview && (
          <button
            className="primary"
            disabled={result.busy}
            onClick={() => select({ kind: "upload" })}
          >
            Review signed viewer
          </button>
        )}
      </PageActions>
      <div className="extension-heading">
        <div>
          <h2>
            {directory
              ? "Loaded viewers"
              : mode === "updates"
                ? "Viewer updates"
                : "Package sources"}
          </h2>
          <p className="hint">
            {directory
              ? "Inspect installed viewers and their namespace access."
              : mode === "updates"
                ? "Compare installed versions with signed offers in this release."
                : "Inspect the bundled catalog or review signed files from an offline source."}
          </p>
        </div>
        <button disabled={result.busy} onClick={refresh}>
          <RefreshCw size={15} aria-hidden /> Refresh viewers
        </button>
      </div>

      {result.busy && !inventory && (
        <p className="panel empty" role="status">
          Loading resource viewers…
        </p>
      )}
      {result.error && (
        <div className="error" role="alert">
          {result.status === 403
            ? "Viewer inventory access is denied for this session."
            : "Unable to load resource viewers. Refresh viewers to retry."}
        </div>
      )}
      {inventory && (
        <>
          {!inventory.signer &&
          !inventory.canReview &&
          !inventory.policyDigest ? (
            <p className="extension-note">
              No viewer trust key configured. Set{" "}
              <code>moduleTrustConfigMap</code> to a separate ConfigMap
              containing <code>public.pem</code> to review signed viewers.
            </p>
          ) : !inventory.canReview ? (
            <p className="extension-note">
              Viewer review requires a write-enabled administrator with access
              to all namespaces.
            </p>
          ) : null}
          {directory && (
            <RowTable
              view={rows}
              rowKey={(viewer) => viewer.name}
              empty="No resource viewers loaded."
            />
          )}
          {mode === "updates" && !offers.length && (
            <p className="empty" role="status">
              No newer viewer versions in the bundled catalog.
            </p>
          )}
          {mode === "repositories" &&
            (inventory.packages ||
              inventory.publishers ||
              inventory.registryError) && (
              <MarketRegistry inventory={inventory} />
            )}
          {mode === "repositories" && (
            <section className="extension-note">
              <strong>Offline packages</strong>
              <p>
                <a
                  href="https://github.com/zoom-jaredallen/cluster-desk/blob/main/docs/developer-kit.md"
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  Build a resource viewer with the developer kit
                </a>
              </p>
              <p>
                Import a signed JSON manifest and its detached signature using
                Review signed viewer. The deployment owner configures the
                trusted public key separately.
              </p>
              <p>
                Default viewer signer:{" "}
                <code style={{ overflowWrap: "anywhere" }}>
                  {inventory.signer || "Not configured"}
                </code>
              </p>
            </section>
          )}
          <details className="extension-observed">
            <summary>Loaded configuration</summary>
            <dl>
              <dt>Loaded revision</dt>
              <dd>
                <code>{inventory.revision}</code>
              </dd>
              {inventory.signer && (
                <>
                  <dt>Trusted signer fingerprint</dt>
                  <dd>
                    <code>{inventory.signer}</code>
                  </dd>
                </>
              )}
            </dl>
          </details>
          {!!offers.length && (
            <section
              className="extension-offers"
              aria-labelledby="curated-viewers-title"
            >
              <h2 id="curated-viewers-title" ref={offersHeading} tabIndex={-1}>
                {mode === "updates" ? "Available updates" : "Curated viewers"}
              </h2>
              <ul>
                {offers.map((offer) => (
                  <li key={offer.name + "/" + offer.version}>
                    <div>
                      <strong>
                        {offer.name} <span>{offer.version}</span>
                      </strong>
                      <p className="hint">{offer.description}</p>
                    </div>
                    {canReviewOffer(inventory, offer) ? (
                      <button
                        aria-label={
                          "Review " + offer.version + " of " + offer.name
                        }
                        disabled={result.busy}
                        onClick={() =>
                          select({
                            kind: "offer",
                            name: offer.name,
                            version: offer.version,
                          })
                        }
                      >
                        Review {offer.version}
                      </button>
                    ) : (
                      <span className="hint">
                        {!inventory.signer
                          ? "Viewer trust key required"
                          : inventory.signer !== offer.signer
                            ? "Signed by a different trust key"
                            : "Administrator access required"}
                      </span>
                    )}
                  </li>
                ))}
              </ul>
            </section>
          )}
        </>
      )}
      {selection && (
        <ExtensionWorkspace
          selection={selection}
          inventory={inventory}
          inventoryUnavailable={!!result.error}
          inventoryDenied={result.status === 401 || result.status === 403}
          busy={result.busy}
          refresh={refresh}
          select={select}
          openModule={openModule}
          installed={installed}
        />
      )}
    </section>
  );
}
