import { useState, lazy, Suspense } from "react";
import { IconButton } from "./vm-tool-button";
import { Package, ArrowUpRight, Info } from "lucide-react";
import type { ExtensionInventory, MarketPackage } from "./api/generated";
import { Drawer } from "./components";
import { canReviewOffer } from "./viewer-versions";
import {
  marketParams,
  marketURL,
  openPackage,
  closePackage,
} from "./market-navigation";
import { PackageFacts } from "./market-registry";

import type { ViewerSelection } from "./extension-review";
const Review = lazy(() =>
  import("./extension-review").then((m) => ({ default: m.ExtensionWorkspace })),
);
export const normalize = (s: string) =>
  s
    .toLowerCase()
    .replace(/[-_.\s]+/g, " ")
    .trim();
export function discover(
  packages: MarketPackage[],
  query: string,
  controllers: Set<string>,
) {
  const groups = new Map<string, MarketPackage[]>();
  for (const p of packages) {
    if (
      p.kind === "infrastructure" &&
      controllers.has(p.id) &&
      p.repository === "controllers" &&
      p.source === "Bundled"
    )
      continue;
    const key = JSON.stringify([
      p.kind,
      p.source,
      p.repository,
      p.id,
      p.publisher,
      p.signer,
    ]);
    const versions = groups.get(key) ?? [];
    versions.push(p);
    groups.set(key, versions);
  }
  return [...groups.values()].filter((versions) =>
    versions.some((p) =>
      normalize(
        [
          p.title,
          p.id,
          p.publisher,
          p.kind,
          p.repository,
          p.version,
          ...p.architectures,
        ].join(" "),
      ).includes(normalize(query)),
    ),
  );
}

export function DiscoverPackages({
  groups,
  inventory,
  installed,
  openModule,
  refresh,
  busy,
}: {
  groups: MarketPackage[][];
  inventory: ExtensionInventory;
  installed: Set<string>;
  openModule: (id: string) => void;
  refresh: () => void;
  busy: boolean;
}) {
  const [, redraw] = useState(0);
  const [review, select] = useState<ViewerSelection>();
  const params = marketParams();
  const digest = params.get("digest");
  const selected =
    params.get("kind") === "registry" ? params.get("package") : null;
  const candidates = groups.filter((group) =>
    group.some((p) => p.id === selected && p.digest === digest),
  );
  const versions = candidates.length === 1 ? candidates[0] : undefined;
  const active = versions?.find((p) => p.digest === digest);
  const current = (p: MarketPackage) =>
    p.kind === "viewer" && p.source === "Bundled" && p.repository === "viewers"
      ? inventory.items.find(
          (i) => i.name === p.id && i.signer === p.signer && i.verified,
        )
      : undefined;
  const offer =
    active?.kind === "viewer" &&
    active.source === "Bundled" &&
    active.repository === "viewers" &&
    inventory.offers?.find(
      (o) =>
        o.name === active.id &&
        o.version === active.version &&
        o.signer === active.signer,
    );
  return (
    <>
      {groups.length > 0 && (
        <section aria-label="Catalog packages" className="app-directory">
          {groups.map((versions) => {
            const p = versions[0],
              item = current(p);
            return (
              <section
                className="app-entry"
                key={JSON.stringify([
                  p.source,
                  p.repository,
                  p.id,
                  p.signer,
                  p.digest,
                ])}
              >
                <div className="app-logo">
                  <Package aria-hidden />
                </div>
                <div className="package-name">
                  <h3>{p.id === "flux-sources" ? "Flux Sources" : p.title}</h3>
                  <p>
                    {p.publisher} · {p.kind} · {versions.length}{" "}
                    {versions.length === 1 ? "version" : "versions"}
                  </p>
                  <small>
                    {item ? "Installed " + item.version + " · " : ""}
                    {p.id} · {p.repository}
                  </small>
                </div>
                <div className="market-actions">
                  {item?.enabled && installed.has(p.id) && (
                    <IconButton
                      name={
                        "Open " +
                        (p.id === "flux-sources" ? "Flux Sources" : p.title)
                      }
                      icon={<ArrowUpRight />}
                      onClick={() => openModule(p.id)}
                    />
                  )}
                  <IconButton
                    name={"Inspect " + p.id}
                    icon={<Info />}
                    onClick={() => openPackage("registry", p.id, p.digest)}
                  />
                </div>
              </section>
            );
          })}
        </section>
      )}
      {selected && review && active && offer ? (
        <Suspense fallback={<p role="status">Opening review…</p>}>
          <Review
            selection={review}
            inventory={inventory}
            inventoryUnavailable={false}
            inventoryDenied={false}
            busy={busy}
            refresh={refresh}
            select={select}
            openModule={openModule}
            installed={installed}
          />
        </Suspense>
      ) : (
        selected && (
          <Drawer
            title={active?.title ?? "Package unavailable"}
            onClose={closePackage}
          >
            <div className="market-sheet">
              {active && versions ? (
                <>
                  <div>
                    <p>
                      {active.publisher} · {active.kind}
                    </p>
                    <label>
                      Package version
                      <select
                        value={active.digest}
                        onChange={(e) => {
                          history.replaceState(
                            history.state,
                            "",
                            marketURL({ digest: e.target.value }),
                          );
                          redraw((n) => n + 1);
                        }}
                      >
                        {versions.map((v) => (
                          <option key={v.digest} value={v.digest}>
                            {v.version}
                            {current(v)?.version === v.version
                              ? " · Installed"
                              : ""}
                          </option>
                        ))}
                      </select>
                    </label>
                    <h3>Access and requirements</h3>
                    <p>
                      Compare the requested access before reviewing a change.
                      Reviewing does not grant permissions.
                    </p>
                    {current(active)?.version === active.version ? (
                      <p>Installed version</p>
                    ) : offer && canReviewOffer(inventory, offer) ? (
                      <button
                        disabled={busy}
                        className="primary"
                        onClick={() =>
                          select({
                            kind: "offer",
                            name: offer.name,
                            version: offer.version,
                          })
                        }
                      >
                        Review version {active.version}
                      </button>
                    ) : (
                      <p className="hint">
                        Inspection only. No authorized offer matches this
                        version.
                      </p>
                    )}
                  </div>
                  <PackageFacts active={active} />
                </>
              ) : (
                <p role="alert">
                  This version is no longer in the current results. Close
                  details and search again.
                </p>
              )}
            </div>
          </Drawer>
        )
      )}
    </>
  );
}
