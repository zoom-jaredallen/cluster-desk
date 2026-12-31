import type {
  ApplicationDetail, ApplicationIntent, ApplicationProfileGuide, ApplicationReview, Identity,
} from "./api/generated";
import { stringify } from "yaml";
import { owner } from "./market-intent";
import { Findings } from "./market-fields";
import { CodePane, Manifest } from "./market-helm";

export function InstallationReview({ detail, profile, identity, ns, current, intent, fields }: {
  detail: ApplicationDetail;
  profile: ApplicationProfileGuide;
  identity?: Identity;
  ns: string;
  current: ApplicationReview;
  intent: ApplicationIntent;
  fields: ApplicationDetail["fields"];
}) {
  const { summary } = detail;
  return (
    <>
      <h3>
        {summary.title} · {profile.profile}
      </h3>
      <p>
        {summary.publisher} / {summary.repository} · Chart{" "}
        {detail.guidance?.chartVersion}{" "}
        {detail.appVersion && " · App " + detail.appVersion}
      </p>
      <dl>
        <div>
          <dt>Cluster</dt>
          <dd>{identity?.clusterName || "Current cluster"}</dd>
        </div>
        <div>
          <dt>Namespace</dt>
          <dd>{ns}</dd>
        </div>
        <div>
          <dt>Release</dt>
          <dd>{intent.name}</dd>
        </div>
        <div>
          <dt>Managed by</dt>
          <dd>{owner(current.delivery)}</dd>
        </div>
        {fields
          .filter((f) => intent.answers[f.id]?.value !== undefined)
          .map((f) => (
            <div key={f.id}>
              <dt>{f.label}</dt>
              <dd>{intent.answers[f.id].value}</dd>
            </div>
          ))}
      </dl>
      <h3>Access and storage</h3>
      <Findings
        assessment={current.assessment}
        profile={profile}
        reviewed
      />
      {profile.endpoints.some(
        (ep) => ep.protocol === "http" && ep.ports.length === 1,
      ) &&
        intent.access.every((a) => a.audience === "cluster") && (
          <p>
            No LAN route. For private HTTP services, use a temporary local
            port-forward after verification.
          </p>
        )}
      <dl>
        {profile.storage.map((m) => (
          <div key={m.mount}>
            <dt>{m.purpose}</dt>
            <dd>
              {intent.answers[m.input]?.name} → {m.mount} ·{" "}
              {m.readOnly ? "read-only" : "writable"}
            </dd>
          </div>
        ))}
      </dl>
      <p>
        Retained on removal ·{" "}
        {current.retainClaims.join(", ") || "No existing claims"}
      </p>
      {current.delivery === "k3s" && (
        <p className="guide-note">
          <strong>The K3s installer uses cluster-admin.</strong>{" "}
          {profile.runtimeApiAccess
            ? "The app requests Kubernetes API access."
            : "The app needs no API token."}
        </p>
      )}
      {current.assessment.manifestPreview && (
        <details>
          <summary>Manifest preview</summary>
          <Manifest text={current.assessment.manifestPreview} />
        </details>
      )}
      {current.assessment.helmValuesJson && (
        <details>
          <summary>Helm values</summary>
          <CodePane
            label="values.yaml"
            text={stringify(
              JSON.parse(current.assessment.helmValuesJson),
              { lineWidth: 0 },
            )}
          />
        </details>
      )}
      <details>
        <summary>Reviewed resources and source</summary>
        <p>Package {summary.version}</p>
        <p>{current.objects.join(", ")}</p>
        <p>Chart {current.chartDigest}</p>
        <p>Settings {current.valuesDigest}</p>
        <p>Manifest {current.renderDigest}</p>
        <p>{current.installerImage}</p>
      </details>
      <small>
        Review expires at{" "}
        {new Date(current.expiresAt).toLocaleTimeString()}
      </small>
    </>
  );
}
