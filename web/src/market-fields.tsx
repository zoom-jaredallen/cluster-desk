import { applicationName } from "./brand";
import type {
  ApplicationAssessment,
  ApplicationDetail,
  ApplicationIntent,
  ApplicationProfileGuide,
  ApplicationSizing,
  StorageClaim,
} from "./api/generated";
import { audiences, cleanIntent, visibleFields } from "./market-intent";

function size(s?: ApplicationSizing) {
  return s
    ? [
        s.cpu + " CPU",
        s.memory + " memory",
        s.storage && s.storage + " storage",
        s.scope,
      ]
        .filter(Boolean)
        .join(" · ")
    : "Not established";
}
export function Requirements({
  profile: p,
}: {
  profile: ApplicationProfileGuide;
}) {
  return (
    <div className="guide-section">
      <h3>Requirements</h3>
      <p>{p.workload}</p>
      {!!p.exclusions.length && (
        <p>Excluded from this profile · {p.exclusions.join(", ")}</p>
      )}
      <dl>
        <div>
          <dt>Minimum</dt>
          <dd>{size(p.minimum)}</dd>
        </div>
        <div>
          <dt>Recommended</dt>
          <dd>{size(p.recommended)}</dd>
        </div>
        {p.storage.map((m) => (
          <div key={m.mount}>
            <dt>{m.purpose}</dt>
            <dd>
              {m.mount} · {m.readOnly ? "read-only" : "writable"}{" "}
              {m.minimumCapacity && " · at least " + m.minimumCapacity}
            </dd>
          </div>
        ))}
        {p.dependencies.map((d) => (
          <div key={d.id}>
            <dt>{d.class}</dt>
            <dd>
              {d.capability} {d.minimumVersion} {d.providers.join(", ")}{" "}
              {d.conditionField &&
                "when " + d.conditionField + " equals " + d.conditionEqualsJson}
            </dd>
          </div>
        ))}
      </dl>
      <details>
        <summary>Requested permissions</summary>
        <p>
          {applicationName()} reads{" "}
          {p.hostReads.join(", ") || "no additional resources"}.
        </p>
        <p>
          The installer manages{" "}
          {p.installerResources.join(", ") || "no declared resources"}.
        </p>
        <p>
          {p.runtimeApiAccess
            ? "The application requests Kubernetes API access."
            : "No application API access requested."}
        </p>
        {!!p.elevatedAccess.length && (
          <p className="guide-note">{p.elevatedAccess.join(", ")}</p>
        )}
      </details>
    </div>
  );
}

export function Findings({
  assessment: a,
  profile,
  reviewed = false,
}: {
  assessment: ApplicationAssessment;
  profile: ApplicationProfileGuide;
  reviewed?: boolean;
}) {
  return (
    <div className="guide-section" role="status">
      {reviewed ? null : a.state === "eligible" ? (
        <strong>Ready for review</strong>
      ) : (
        <strong>Plan · {a.state}</strong>
      )}
      {a.selected.map((m) => {
        const ep = profile.endpoints.find((e) => e.endpoint === m.endpoint);
        const choice = ep?.options.find(
          (o) => o.option === m.option && o.tls === m.tls,
        );
        return (
          <p key={m.endpoint}>
            <strong>
              {audiences[m.audience]} · {m.serviceType} ·
            </strong>{" "}
            {ep?.protocol !== "tcp" &&
              (ep?.protocol.toUpperCase() ?? m.endpoint)}{" "}
            {ep?.ports.map((p) => p.transport + " " + p.servicePort).join(", ")}{" "}
            · {m.route === "none" ? "no route" : m.route} ·{" "}
            {choice?.termination === "none"
              ? "no TLS"
              : choice?.termination
                ? "TLS at " + choice.termination
                : "check TLS policy"}
          </p>
        );
      })}
      {Array.from(
        new Set([...a.blockers, ...a.warnings].map((r) => r.remedy)),
      ).map((remedy, i) => (
        <p className="guide-note" key={i}>
          {remedy}
        </p>
      ))}
      {a.pending.map((x) => (
        <p key={x}>{x}</p>
      ))}
      {!!(a.evidence.length + a.permissions.length + a.alternatives.length) && (
        <details>
          <summary>Checks, alternatives and permissions</summary>
          {a.alternatives.map((alt, i) => (
            <p key={i}>
              {alt.endpoint} · {alt.option} · {alt.state}{" "}
              {alt.reasons.map((r) => r.remedy).join(" ")}
            </p>
          ))}
          {[...a.evidence, ...a.permissions].map((x, i) => (
            <p key={i}>{x}</p>
          ))}
        </details>
      )}
    </div>
  );
}

type Props = {
  detail: ApplicationDetail;
  profile: ApplicationProfileGuide;
  intent: ApplicationIntent;
  edit: (i: ApplicationIntent) => void;
  include?: Set<string>;
  claims: StorageClaim[];
};
export function GuidanceFields({
  detail,
  profile,
  intent,
  edit,
  claims,
  include,
}: Props) {
  function update(id: string, value: string) {
    const claim = claims.find((c) => c.uid === value);
    const answer = detail.fields.some(
      (f) =>
        f.profile === profile.profile &&
        f.id === id &&
        f.type === "existingFilesystemClaim",
    )
      ? claim
        ? { uid: claim.uid, name: claim.name }
        : {}
      : { value };
    edit(
      cleanIntent(detail.fields, {
        ...intent,
        answers: { ...intent.answers, [id]: answer },
      }),
    );
  }
  return (
    <>
      {profile.endpoints.map((ep) => {
        const value =
          intent.access.find((a) => a.endpoint === ep.endpoint)?.audience || "";
        const options = ep.options.filter((o) => o.audience === value);
        const choice = options.find((o) => o.preferred) ?? options[0];
        return (
          <div key={ep.endpoint} className="guide-section">
            <label>
              Who needs access?
              {profile.endpoints.length > 1 ? " · " + ep.endpoint : ""}
              <select
                value={value}
                onChange={(e) =>
                  edit({
                    ...intent,
                    access: intent.access.map((a) =>
                      a.endpoint === ep.endpoint
                        ? { endpoint: a.endpoint, audience: e.target.value }
                        : a,
                    ),
                  })
                }
              >
                <option disabled value="">
                  Choose an audience
                </option>
                {Object.entries(audiences).map(([id, label]) => (
                  <option
                    key={id}
                    value={id}
                    disabled={!ep.options.some((o) => o.audience === id)}
                  >
                    {label}
                    {!ep.options.some((o) => o.audience === id)
                      ? " (unavailable)"
                      : ""}
                  </option>
                ))}
              </select>
            </label>
            {choice ? (
              <>
                <p>
                  <strong>
                    {choice.preferred ? "Suggested" : "Available"} ·{" "}
                    {choice.serviceType}.
                  </strong>{" "}
                  {value === "cluster" && choice.route === "none"
                    ? "Available inside the cluster only."
                    : "The planner must verify the requested route and certificate."}
                </p>
                <details>
                  <summary>Ports, routes and certificates</summary>
                  <p>
                    {ep.protocol.toUpperCase()} ·{" "}
                    {ep.ports
                      .map((p) => p.transport + " " + p.servicePort)
                      .join(", ")}
                  </p>
                  {options.map((o) => (
                    <p key={o.option}>
                      {o.serviceType} ·{" "}
                      {o.route === "none" ? "no route" : o.route} ·{" "}
                      {o.termination === "none" ? "no TLS" : o.tls}{" "}
                      {o.certificateSources.join(", ")}{" "}
                      {o.requirements.join(", ")}
                    </p>
                  ))}
                </details>
              </>
            ) : (
              value && (
                <p className="guide-note" role="alert">
                  This profile has no {audiences[value].toLowerCase()} option.
                  Choose a supported audience.
                </p>
              )
            )}
          </div>
        );
      })}
      {visibleFields(detail.fields, intent)
        .filter((f) => !include || include.has(f.id))
        .map((f) => {
          const answer = intent.answers[f.id];
          if (f.type === "existingSecret" || f.type === "configMapRef") {
            const kind = f.type === "existingSecret" ? "Secret" : "ConfigMap";
            return (
              <div className="guide-section" key={f.id}>
                <strong>{f.label}</strong>
                <p>The plan checks the {kind} approved for this namespace.</p>
              </div>
            );
          }
          const mount = profile.storage.find((m) => m.input === f.id);
          const value = answer?.value ?? "";
          const volume = f.type === "existingFilesystemClaim";
          const selection = claims.find(
            (c) => c.uid === answer?.uid && c.name === answer?.name,
          );
          const supported = [
            "enum",
            "text",
            "quantity",
            "integer",
            "boolean",
          ].includes(f.type);
          return (
            <div className="guide-section" key={f.id}>
              <label>
                <span>
                  {f.label}
                  {f.required && <span aria-hidden="true"> · Required</span>}
                </span>
                {volume ? (
                  <select
                    required={f.required}
                    value={selection?.uid || ""}
                    onChange={(e) => update(f.id, e.target.value)}
                  >
                    <option value="">Choose a volume</option>
                    {claims.map((c) => (
                      <option
                        key={c.uid}
                        value={c.uid}
                        disabled={Object.entries(intent.answers).some(
                          ([id, a]) => id !== f.id && a.uid === c.uid,
                        )}
                      >
                        {c.name} · {c.capacity || c.requested}
                        {c.phase === "Pending" ? " · Pending" : ""}
                      </option>
                    ))}
                  </select>
                ) : !supported ? (
                  <span className="guide-note">
                    This reference needs a supported binding. Do not enter
                    credentials here.
                  </span>
                ) : f.type === "enum" || f.type === "boolean" ? (
                  <select
                    required={f.required}
                    value={value}
                    onChange={(e) => update(f.id, e.target.value)}
                  >
                    <option value="">Choose a value</option>
                    {(f.choices ?? ["true", "false"]).map((v) => (
                      <option key={v}>{v}</option>
                    ))}
                  </select>
                ) : (
                  <input
                    required={f.required}
                    type={f.type === "integer" ? "number" : "text"}
                    value={value}
                    readOnly={
                      f.minimum !== undefined && f.minimum === f.maximum
                    }
                    min={f.minimum}
                    max={f.maximum}
                    maxLength={256}
                    onChange={(e) => update(f.id, e.target.value)}
                  />
                )}
              </label>
              <p>
                {f.help}{" "}
                {mount && (
                  <strong>
                    {mount.mount} · {mount.readOnly ? "read-only" : "writable"}
                  </strong>
                )}
              </p>
              {volume && selection && (
                <small>Volume identity · {selection.uid}</small>
              )}
              {volume && answer?.uid && !selection && (
                <p className="guide-note" role="alert">
                  Volume {answer.name} changed. Previously {answer.uid}. Select
                  its replacement explicitly.
                </p>
              )}
            </div>
          );
        })}
    </>
  );
}
