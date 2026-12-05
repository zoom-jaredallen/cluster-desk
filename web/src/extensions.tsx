import { useState } from "react";
import { RefreshCw } from "lucide-react";
import type {
  ExtensionInfo,
  ExtensionInventory,
  ExtensionOffer,
} from "./api/generated";
import { PageActions, Status } from "./components";
import { RowTable, useRows } from "./resource-table";
import { useData } from "./use-data";
import { ExtensionWorkspace } from "./extension-review";
import type { ViewerSelection } from "./extension-review";
import "./extensions.css";

function canReviewOffer(inventory: ExtensionInventory, offer: ExtensionOffer) {
  return (
    inventory.canReview &&
    !!inventory.signer &&
    inventory.signer === offer.signer
  );
}

export default function ExtensionDirectory({
  revision,
  openModule,
  installed,
}: {
  revision: number;
  openModule: (id: string) => void;
  installed: Set<string>;
}) {
  const [reload, setReload] = useState(0);
  const [selection, select] = useState<ViewerSelection>();
  const result = useData<ExtensionInventory>(
    "/api/v1/extensions",
    revision + reload,
  );
  const inventory = result.data;
  const refresh = () => setReload((previous) => previous + 1);
  const rows = useRows<ExtensionInfo>({
    name: "resource viewers",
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
          <h2>Loaded viewers</h2>
          <p className="hint">
            Namespaced Kubernetes reads with declared field projections.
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
          {!inventory.signer ? (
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
          <RowTable
            view={rows}
            rowKey={(viewer) => viewer.name}
            empty="No resource viewers loaded."
          />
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
          {!!inventory.offers?.length && (
            <section
              className="extension-offers"
              aria-labelledby="curated-viewers-title"
            >
              <h2 id="curated-viewers-title">Curated viewers</h2>
              <ul>
                {inventory.offers.map((offer) => (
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
