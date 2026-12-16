import { useEffect, useRef, useState } from "react";
import type {
  ApplicationOperation,
  ApplicationProfileGuide,
  ApplicationUpdatePlan,
} from "./api/generated";
import { installPath, owner, samePin } from "./market-intent";
import { useData } from "./use-data";

type Profile = ApplicationProfileGuide;

function matches(plan: ApplicationUpdatePlan, expected: ApplicationOperation) {
  const { operation: op, current, candidate } = plan;
  const latest = current.versions[0];
  const pin = expected.package;
  if (
    !op.uid ||
    op.uid !== expected.uid ||
    op.namespace !== expected.namespace ||
    op.name !== expected.name ||
    op.id !== expected.id ||
    op.profile !== expected.profile ||
    op.delivery !== expected.delivery ||
    op.planDigest !== expected.planDigest ||
    op.state !== "endpointsReady" ||
    !samePin(op.package, pin) ||
    !samePin(current.summary, pin) ||
    !latest ||
    !current.versions.some(
      (v) => v.digest === pin.digest && v.version === pin.version,
    )
  )
    return false;
  const head = { ...pin, version: latest.version, digest: latest.digest };
  return candidate
    ? latest.version !== pin.version && samePin(candidate.summary, head)
    : samePin(head, pin);
}

function list(values?: string[]) {
  return values?.length ? values.join(", ") : "None declared";
}

function access(p: Profile) {
  return list(
    p.endpoints.flatMap((e) =>
      e.options.map((o) =>
        [
          e.endpoint,
          e.protocol.toUpperCase(),
          o.preferred ? "preferred" : o.option,
          e.defaultAudience ? "default audience " + e.defaultAudience : "",
          ...e.ports.map((port) => port.servicePort + "/" + port.transport),
          o.serviceType,
          o.audience === "lan" ? "LAN" : o.audience,
          o.route === "none" ? "no Ingress" : "Ingress",
          o.termination === "none"
            ? "no TLS termination"
            : "TLS policy " + o.tls,
          o.termination && o.termination !== "none"
            ? "termination " + o.termination
            : "",
          ...o.certificateSources,
          ...o.requirements,
        ]
          .filter(Boolean)
          .join(" · "),
      ),
    ),
  );
}

function compareProfiles(a: Profile, b: Profile) {
  const rows: string[][] = [];
  function row(label: string, read: (p: Profile) => string) {
    rows.push([label, read(a), read(b)]);
  }
  for (const id of new Set([...a.storage, ...b.storage].map((m) => m.input))) {
    row("Volume · " + id, (p) => {
      const m = p.storage.find((m) => m.input === id);
      return m
        ? [
            m.mount,
            m.readOnly ? "read-only" : "writable",
            m.purpose,
            m.accessMode,
            m.minimumCapacity,
          ]
            .filter(Boolean)
            .join(" · ")
        : "No mount declared";
    });
  }
  row("Retain claims", (p) => list(p.retainExistingClaims));
  row("Back up", (p) => list(p.backupInputs));
  row("Migration", (p) => p.migration || "Unknown");
  row("Access options", access);
  row("Runtime API", (p) =>
    p.runtimeApiAccess ? "Requested" : "No access requested",
  );
  row("Installer resources", (p) => list(p.installerResources));
  row("Host reads", (p) => list(p.hostReads));
  row("Elevated access", (p) => list(p.elevatedAccess));
  row("Dependencies", (p) =>
    list(
      p.dependencies.map((d) =>
        [
          d.id,
          d.kind,
          d.capability,
          d.class,
          d.minimumVersion,
          ...d.providers,
          d.conditionField,
          d.conditionEqualsJson,
        ]
          .filter(Boolean)
          .join(" · "),
      ),
    ),
  );
  row("Recovery", (p) => p.recovery || "Unknown");
  return rows;
}

function Comparison({ plan }: { plan: ApplicationUpdatePlan }) {
  const { operation: op, current, candidate } = plan;
  const a = current.guidance?.profiles.find((p) => p.profile === op.profile);
  const b = candidate?.guidance?.profiles.find((p) => p.profile === op.profile);
  if (!candidate)
    return (
      <p role="status">No newer package is listed for this installation.</p>
    );
  const rows = a && b ? compareProfiles(a, b) : [];
  const changed = rows.filter(([, before, after]) => before !== after);
  const unchanged = rows.filter(([, before, after]) => before === after);
  return (
    <>
      <div>
        <h3>
          {current.summary.title} · {current.summary.version} →{" "}
          {candidate.summary.version}
        </h3>
        <p>
          Helm chart {current.guidance?.chartVersion || "unknown"} →{" "}
          {candidate.guidance?.chartVersion || "unknown"}
        </p>
      </div>
      {op.privateService && op.privatePort && (
        <p>
          Observed private service · {op.privateService} · TCP {op.privatePort}
        </p>
      )}
      <div className="guide-note">
        <strong>Update unavailable</strong>
        {plan.blockers.map((reason) => (
          <div key={reason}>{reason}</div>
        ))}
      </div>
      <section className="guide-section">
        <h3>Data and access changes</h3>
        <p>
          These are options declared by each package. The live routes and
          permissions can differ. Backup status is unknown.
        </p>
        {!a || !b ? (
          <p role="alert">
            The installed profile is missing from one of these packages. No
            comparison is available.
          </p>
        ) : (
          <>
            {changed.length ? (
              <dl className="guide-diff">
                {changed.map(([label, before, after]) => (
                  <div key={label}>
                    <dt>{label}</dt>
                    <dd>
                      <small>Installed package</small>
                      {before}
                    </dd>
                    <dd>
                      <small>New package</small>
                      <span>{after}</span>
                    </dd>
                  </div>
                ))}
              </dl>
            ) : (
              <p>No differences in the listed data and access declarations.</p>
            )}
            {!!unchanged.length && (
              <details>
                <summary>Unchanged declarations ({unchanged.length})</summary>
                <dl>
                  {unchanged.map(([label, value]) => (
                    <div key={label}>
                      <dt>{label}</dt>
                      <dd>{value}</dd>
                    </div>
                  ))}
                </dl>
              </details>
            )}
          </>
        )}
      </section>
      <details>
        <summary>Recovery and removal</summary>
        <p>
          After a migration, an older chart may be unable to read the data.
          Restore a backup into separate storage and verify its contents before
          switching access. Keep the original claims and shared routes until the
          restored copy works.
        </p>
        <p>
          Restore, downgrade and removal are unavailable for this profile.
          Reviewing this update leaves the installation and its data untouched.
        </p>
      </details>
      <details>
        <summary>Signed package details</summary>
        <p>
          {current.summary.publisher} / {current.summary.repository} · Catalog
          revision {plan.sourceRevision}
        </p>
        <code>{plan.sourceDigest}</code>
        {[current, candidate].map((d) => (
          <dl key={d.summary.version}>
            <div>
              <dt>Package {d.summary.version}</dt>
              <dd>{d.summary.digest}</dd>
            </div>
            <div>
              <dt>Chart archive</dt>
              <dd>{d.guidance?.chartDigest || "Unknown"}</dd>
            </div>
            <div>
              <dt>Image digests</dt>
              <dd>{list(d.guidance?.imageDigests)}</dd>
            </div>
          </dl>
        ))}
      </details>
    </>
  );
}

export function Maintenance({
  op,
  cluster,
  close,
}: {
  op: ApplicationOperation;
  cluster?: string;
  close: () => void;
}) {
  const [tick, refresh] = useState(0);
  const heading = useRef<HTMLHeadingElement>(null);
  const result = useData<ApplicationUpdatePlan>(
    installPath(op.namespace) +
      "/operations/" +
      encodeURIComponent(op.id) +
      "/update-plan?" +
      new URLSearchParams({ uid: op.uid || "" }),
    tick,
    undefined,
    12000,
  );
  useEffect(() => {
    heading.current?.focus();
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape") close();
    };
    document.addEventListener("keydown", key);
    return () => document.removeEventListener("keydown", key);
  }, [close]);
  const plan =
    !result.busy && !result.error && result.data && matches(result.data, op)
      ? result.data
      : undefined;
  return (
    <section
      className="guide-panel guide-maintenance"
      aria-label="Update review"
    >
      <div>
        <h2 ref={heading} tabIndex={-1}>
          Review update
        </h2>
        <p>
          {cluster || "Current cluster"} · Namespace {op.namespace} · Release{" "}
          {op.name} · {owner(op.delivery)} · {op.profile}
        </p>
      </div>
      {result.busy ? (
        <p role="status">Checking the installation and signed versions…</p>
      ) : plan ? (
        <Comparison plan={plan} />
      ) : (
        <p role="alert">
          {result.error ||
            "The installation or package changed. Return to the installation and verify its identity."}
        </p>
      )}
      <div className="guide-actions">
        {plan?.candidate && <button disabled>Apply update</button>}
        <button disabled={result.busy} onClick={() => refresh((n) => n + 1)}>
          Check again
        </button>
        <button className="primary" onClick={close}>
          Back to installation
        </button>
      </div>
    </section>
  );
}
