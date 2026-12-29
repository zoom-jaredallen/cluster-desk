import { marketParams, openPackage, closePackage } from "./market-navigation";
import { useRef, useEffect } from "react";
import type { ExtensionInventory, MarketPackage } from "./api/generated";
import { RowTable, useRows } from "./resource-table";

const identity = (p: MarketPackage) =>
  JSON.stringify([
    p.source,
    p.repository,
    p.id,
    p.version,
    p.architectures,
    p.digest,
    p.signer,
  ]);
const arch = (p: MarketPackage) =>
  p.architectures.map((a) => a.toUpperCase()).join(", ") || "Unspecified";
export function MarketRegistry({
  inventory,
}: {
  inventory: ExtensionInventory;
}) {
  const params = marketParams();
  const packages = inventory.packages ?? [];
  const matches = packages.filter(
    (p) => p.id === params.get("package") && p.digest === params.get("digest"),
  );
  const active =
    params.get("kind") === "repository" && matches.length === 1
      ? matches[0]
      : undefined;
  const selected = active ? identity(active) : "";
  const opener = useRef<HTMLButtonElement | null>(null);
  const inventoryHeading = useRef<HTMLHeadingElement>(null);
  const panel = useRef<HTMLElement>(null);
  function close() {
    closePackage();
    const destination = opener.current?.isConnected ? opener.current : inventoryHeading.current;
    destination?.focus();
    opener.current = null;
  }
  useEffect(() => {
    if (selected) {
      panel.current?.focus();
      panel.current?.scrollIntoView({ block: "nearest" });
    }
  }, [selected]);

  const rows = useRows<MarketPackage>({
    name: "registry packages",
    rows: packages,
    initialOrder: "title:asc",
    columns: [
      {
        key: "title",
        label: "Package",
        value: (p) => p.title,
        render: (p) => (
          <button
            className="resource-name"
            aria-expanded={identity(p) === selected}
            onClick={(event) => {
              opener.current = event.currentTarget;
              if (active === p) close();
              else openPackage("repository", p.id, p.digest);
            }}
          >
            {p.title}
          </button>
        ),
      },
      { key: "version", label: "Version", value: (p) => p.version },
      { key: "kind", label: "Type", value: (p) => p.kind },
      { key: "arch", label: "Architecture", value: arch },
      {
        key: "repository",
        label: "Repository",
        value: (p) => p.source + " · " + p.repository,
      },
      { key: "publisher", label: "Publisher", value: (p) => p.publisher },
    ],
    facets: [
      {
        key: "kind",
        label: "Filter package type",
        all: "All types",
        value: (p) => p.kind,
      },
      {
        key: "repository",
        label: "Filter repository",
        all: "All repositories",
        value: (p) => p.source + " · " + p.repository,
      },
    ],
    extra: (p) => [p.id, p.digest, p.signer],
    share: true,
    sharePage: true,
    queryPrefix: "registry",
    searchLabel: "Search registry packages",
    placeholder: "Search packages or publishers…",
  });
  return (
    <section className="market-registry" aria-label="Package inventory">
      <h3 ref={inventoryHeading} tabIndex={-1}>Package inventory</h3>
      {params.get("kind") === "repository" && params.has("package") && !active && (
        <div className="extension-note" role="status">
          The requested package revision is unavailable. Select a current package below to inspect it.
          <button onClick={close}>Clear package selection</button>
        </div>
      )}
      <p className="hint">
        Select a package name to inspect its source and requirements. Catalog
        signatures verify metadata. Installation requires a separate review.
      </p>
      {inventory.registryError && (
        <p className="error" role="alert">
          {inventory.registryError}
        </p>
      )}
      {active && (
        <section
          className="extension-note"
          ref={panel}
          tabIndex={-1}
          onKeyDown={(e) => {
            if (e.key === "Escape") close();
          }}
          aria-label="Package details"
        >
          <div className="extension-heading">
            <strong>
              {active.title} · {active.version}
            </strong>
            <button onClick={close}>Close details</button>
          </div>
          <PackageFacts active={active} />
        </section>
      )}
      <RowTable
        view={rows}
        rowKey={identity}
        empty="No verified package snapshots available."
      />
      <details className="extension-observed">
        <summary>
          Publisher grants ({inventory.publishers?.length ?? 0})
        </summary>
        <p className="hint">
          Grants come from the deployment’s independent trust policy. Bundled
          repositories use release keys.
        </p>
        {inventory.publishers?.map((a) => (
          <div key={a.repository + a.fingerprint} className="extension-note">
            <strong>
              {a.publisher} · {a.repository} ·{" "}
              {a.revoked ? "Revoked" : "Trusted"}
            </strong>
            <p>
              Minimum revision {a.minimumRevision} · {a.kinds.join(", ")}
            </p>
            <p>Viewer signing: {a.viewers.join(", ") || "No names granted"}</p>
            <code>{a.fingerprint}</code>
          </div>
        ))}
      </details>
    </section>
  );
}

export function PackageFacts({ active }: { active: MarketPackage }) {
  return (
    <dl>
      {Object.entries({
        Architecture: arch(active),
        "Minimum host": active.minHost || "Unspecified",
        "Requested resources":
          [
            active.cpuM ? active.cpuM + "m CPU" : "",
            active.memoryMiB ? active.memoryMiB + " MiB RAM" : "",
          ]
            .filter(Boolean)
            .join(", ") || "Unspecified",
        Dependencies: active.dependencies.join(", ") || "None declared",
        Permissions: active.permissions.join(", ") || "None declared",
        Source:
          active.source +
          " · " +
          active.repository +
          (active.revision ? " · revision " + active.revision : ""),
        Publisher: active.publisher,
        "Signing key": active.signer,
        Artifact: active.artifact,
        "SHA-256": active.digest.replace(/^sha256:/, ""),
      }).map(([name, val]) => (
        <div key={name}>
          <dt>{name}</dt>
          <dd>{val}</dd>
        </div>
      ))}
    </dl>
  );
}
