import { VirtualizationPlan } from "./virtualization-plan";
import { useState } from "react";
import type {
  InfrastructurePackage,
  InfrastructureReview,
} from "./api/generated";
import { Status } from "./components";
import { useData } from "./use-data";

const version = "1.12.1";
const hash = "c8cf4b35a9d872cd5f7e44fd26d8e6ac7c2abaee42f4e2f2a0b0ebbc6e3a6116";
const values = `persistence:
  defaultClass: false
  defaultClassReplicaCount: 1
defaultSettings:
  defaultReplicaCount: 1
  upgradeChecker: false
csi:
  attacherReplicaCount: 1
  provisionerReplicaCount: 1
  resizerReplicaCount: 1
  snapshotterReplicaCount: 1
longhornUI:
  replicas: 1
`;
const manifest = `apiVersion: v1
kind: Namespace
metadata:
  name: longhorn-system
---
apiVersion: source.toolkit.fluxcd.io/v1
kind: HelmRepository
metadata:
  name: longhorn
  namespace: longhorn-system
spec:
  interval: 24h
  url: https://charts.longhorn.io
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata:
  name: longhorn
  namespace: longhorn-system
spec:
  releaseName: longhorn
  interval: 30m
  timeout: 15m
  chart:
    spec:
      chart: longhorn
      version: "${version}"
      sourceRef:
        kind: HelmRepository
        name: longhorn
  values:
${values
  .trimEnd()
  .split("\n")
  .map((line) => "    " + line)
  .join("\n")}
`;
export function Download({ name, body }: { name: string; body: string }) {
  return (
    <button
      onClick={() => {
        const url = URL.createObjectURL(
          new Blob([body], { type: "text/plain" }),
        );
        const el = document.createElement("a");
        el.download = name;
        el.href = url;
        el.click();
        setTimeout(() => URL.revokeObjectURL(url), 30000);
      }}
    >
      Download {name}
    </button>
  );
}
function LonghornPlan({
  pkg,
  review,
}: {
  pkg: InfrastructurePackage;
  review: InfrastructureReview;
}) {
  const [approved, agree] = useState(false);
  const [flux, select] = useState(true);
  const checks = review.checks;
  const ready =
    checks.length === 8 && checks.every((c) => c.state === "Not found");
  const fresh =
    pkg.state === "Not found" && ready && pkg.namespace === "longhorn-system";
  const used = checks.some((c) => c.state === "In use");
  const clean =
    checks.length === 8 &&
    checks.every(
      (c) =>
        c.state === (c.name.startsWith("longhorn-") ? "Available" : "Empty"),
    );
  const known =
    pkg.owner === "Helm · longhorn" || pkg.owner === "Flux · longhorn";
  const patch =
    pkg.state === "Available" &&
    known &&
    pkg.namespace === "longhorn-system" &&
    pkg.image.endsWith(":v1.12.0") &&
    checks.every((c) => ["Available", "Empty", "In use"].includes(c.state));
  return (
    <>
      <h3>Storage lifecycle</h3>
      {fresh ? (
        <>
          <p>
            Single-node lab profile · Longhorn {version}. One replica offers no
            node redundancy. Keeps the existing default StorageClass. Requires
            privileged controllers, mount propagation, iSCSI and adequate local
            disk. Check NFS support for shared volumes.
          </p>
          <label className="field">
            Delivery
            <select
              value={flux ? "flux" : "helm"}
              onChange={(e) => {
                select(e.target.value === "flux");
                agree(false);
              }}
            >
              <option value="flux">Flux · reviewed YAML</option>
              <option value="helm">Standalone · Helm</option>
            </select>
          </label>
          <label>
            <input
              type="checkbox"
              checked={approved}
              onChange={(e) => agree(e.target.checked)}
            />{" "}
            I checked node prerequisites, existing owners, storage classes and
            available capacity.
          </label>
          {approved && (
            <>
              <details>
                <summary>Review configuration</summary>
                <pre>{flux ? manifest : values}</pre>
              </details>
              <Download
                name={flux ? "longhorn-flux.yaml" : "longhorn-values.yaml"}
                body={flux ? manifest : values}
              />
              {flux ? (
                <p>
                  Review the chart source and commit the manifest to the
                  reconciled path. Verify the HelmRelease before creating a
                  claim.
                </p>
              ) : (
                <pre>{`helm pull longhorn --repo https://charts.longhorn.io --version ${version}
echo "${hash}  longhorn-${version}.tgz" | sha256sum -c - &&
helm install longhorn ./longhorn-${version}.tgz -n longhorn-system --create-namespace -f longhorn-values.yaml --wait --timeout 15m`}</pre>
              )}
            </>
          )}
        </>
      ) : !pkg.uid ? (
        <p>
          Installation paused. Resolve missing access, custom locations or
          leftover controller resources before planning installation.
        </p>
      ) : (
        <>
          <p>
            {used
              ? "Removal blocked by existing storage objects."
              : clean
                ? "Review backup recovery and confirm no claims or snapshots remain before removal."
                : "Removal blocked until all storage checks are complete."}{" "}
            Use the storage owner to perform maintenance.
          </p>
          {patch ? (
            <>
              <p>
                Review a patch upgrade to {version}. Verify all volumes are
                healthy and backups recoverable. Preserve existing release
                values. Engine upgrades require a separate review.
              </p>
              {pkg.owner.startsWith("Flux") ? (
                <Download
                  name="longhorn-version-patch.yaml"
                  body={`apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata:
  name: longhorn
  namespace: longhorn-system
spec:
  chart:
    spec:
      version: "${version}"
`}
                />
              ) : (
                <p>
                  Verify the chart archive against SHA-256 {hash} before
                  upgrading the current Helm release with its existing values.
                </p>
              )}
            </>
          ) : (
            <p>
              Compare the installed image with the reviewed chart version{" "}
              {version}. Never downgrade or replace a release based on image
              tags alone.
            </p>
          )}
        </>
      )}
      <a
        href="https://longhorn.io/docs/1.12.1/deploy/uninstall/"
        target="_blank"
        rel="noreferrer"
      >
        Longhorn removal guide
      </a>
    </>
  );
}
export default function ControllerReview({
  pkg,
  back,
  revision,
  refresh,
}: {
  pkg: InfrastructurePackage;
  back: () => void;
  revision: number;
  refresh: () => void;
}) {
  const { data, busy, error } = useData<InfrastructureReview>(
    "/api/v1/infrastructure/" + pkg.id + "/review",
    revision,
  );
  return (
    <section className="infra infra-plan" aria-label="Controller review">
      <button onClick={back}>All infrastructure</button>
      <header>
        <h2>{pkg.name} lifecycle</h2>
        <button onClick={refresh} disabled={busy}>
          Refresh checks
        </button>
      </header>
      <p>
        {pkg.namespace} · {pkg.owner} · {pkg.state}
      </p>
      {error ? (
        <p role="alert">{error}</p>
      ) : busy || !data ? (
        <p role="status">Checking dependencies…</p>
      ) : (
        <>
          <div className="infra-list">
            {data.checks.map((c) => (
              <article key={c.name}>
                <strong>{c.name}</strong>
                <Status value={c.state} />
                <span>{c.detail}</span>
              </article>
            ))}
          </div>
          {pkg.id === "longhorn" ? (
            <LonghornPlan pkg={pkg} review={data} />
          ) : (
            <VirtualizationPlan pkg={pkg} review={data} />
          )}
        </>
      )}
    </section>
  );
}
