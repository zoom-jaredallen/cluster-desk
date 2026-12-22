import { requestJSON } from "./json-request";
import type {
  ApplicationAnswer,
  ApplicationDetail,
  ApplicationField,
  ApplicationIntent,
  ApplicationPin,
  ApplicationOperation,
  ApplicationProfileGuide,
  ApplicationSummary,
  Identity,
} from "./api/generated";
import { validNamespace } from "./model";

export function packagePin({
  publisher,
  repository,
  id,
  version,
  digest,
}: ApplicationSummary): ApplicationPin {
  return { publisher, repository, id, version, digest };
}

export function initialNamespace(d: ApplicationDetail) {
  const chart = d.guidance?.chartDefault;
  return chart && validNamespace(chart) ? chart : d.summary.id.toLowerCase();
}

// Discovery has no target yet. Setup must check the chosen namespace again.
export function canConfigureApplication(identity: Identity | undefined) {
  return (
    !!identity?.writable &&
    (identity.mode === "local" ||
      (identity.mode === "managed" &&
        identity.role === "administrator" &&
        (identity.allNamespaceAdmin || !!identity.writeNamespaces?.length)))
  );
}

export function allowed(identity: Identity | undefined, namespace: string) {
  return (
    canConfigureApplication(identity) &&
    (identity?.mode === "local" ||
      identity?.allNamespaceAdmin ||
      !!identity?.writeNamespaces?.includes(namespace))
  );
}

export function installationListPath(namespace: string) {
  return namespace ? installPath(namespace) : "/api/v1/management/app-installs";
}

export function installPath(namespace: string) {
  return (
    "/api/v1/namespaces/" +
    encodeURIComponent(namespace) +
    "/management/app-installs"
  );
}

export function defaultAnswer(f: ApplicationField) {
  if (f.defaultJson === undefined) return "";
  const parsed = JSON.parse(f.defaultJson);
  return typeof parsed === "string" ||
    typeof parsed === "number" ||
    typeof parsed === "boolean"
    ? String(parsed)
    : "";
}

export function initialIntent(
  d: ApplicationDetail,
  profile: ApplicationProfileGuide,
): ApplicationIntent {
  const answers: Record<string, ApplicationAnswer> = {};
  for (const f of d.fields)
    if (f.profile === profile.profile && defaultAnswer(f) !== "")
      answers[f.id] = { value: defaultAnswer(f) };
  return {
    action: "install",
    package: packagePin(d.summary),
    name: d.summary.id,
    profile: profile.profile,
    access: profile.endpoints.map((e) => ({
      endpoint: e.endpoint,
      audience: e.defaultAudience === "cluster" ? "cluster" : "",
    })),
    answers,
  };
}

export function visibleFields(
  fields: ApplicationField[],
  draft: ApplicationIntent,
) {
  const active = new Set<string>();
  return fields.filter((f) => {
    if (f.profile !== draft.profile) return false;
    if (
      f.conditionField &&
      (!active.has(f.conditionField) ||
        draft.answers[f.conditionField]?.value !==
          String(JSON.parse(f.conditionEqualsJson!)))
    )
      return false;
    active.add(f.id);
    return true;
  });
}

export function cleanIntent(
  fields: ApplicationField[],
  draft: ApplicationIntent,
) {
  const active = visibleFields(fields, draft);
  return {
    ...draft,
    answers: Object.fromEntries(
      active.flatMap((f) => {
        const a = draft.answers[f.id];
        return a?.uid || a?.value ? [[f.id, a]] : [];
      }),
    ),
  };
}

export const audiences: Record<string, string> = {
  cluster: "Cluster only",
  lan: "Home network",
  vpn: "VPN",
  public: "Internet",
};
export function operationStatus(state: string) {
  const names: Record<string, string> = {
    endpointsReady: "Service endpoints ready",
    suspended: "Schedule suspended",
    failed: "Installation failed",
    pendingGit: "Waiting for Git reconciliation",
    reconciling: "Waiting for the controller",
    denied: "Installation denied",
    reserved: "Request reserved",
    investigate: "Review required",
    unknown: "Outcome unknown",
    superseded: "Replaced by a recovery request",
  };
  return names[state] ?? "Check installation";
}
export function samePin(a: ApplicationPin, b: ApplicationPin) {
  return (
    a.id === b.id &&
    a.publisher === b.publisher &&
    a.repository === b.repository &&
    a.digest === b.digest &&
    a.version === b.version
  );
}
export function sameOperation(
  initial: ApplicationOperation,
  latest: ApplicationOperation,
) {
  return (
    latest.id === initial.id &&
    latest.name === initial.name &&
    latest.namespace === initial.namespace &&
    samePin(latest.package, initial.package) &&
    latest.profile === initial.profile &&
    latest.planDigest === initial.planDigest &&
    (!initial.uid || initial.uid === latest.uid)
  );
}

export function privateHTTP(
  op: ApplicationOperation,
): op is ApplicationOperation & {
  privateService: string;
  privatePort: number;
} {
  return !!(
    op.state === "endpointsReady" &&
    op.uid &&
    op.privateService &&
    validNamespace(op.privateService) &&
    op.namespace &&
    validNamespace(op.namespace) &&
    op.privatePort &&
    Number.isInteger(op.privatePort) &&
    op.privatePort > 0 &&
    op.privatePort <= 65535
  );
}

export function operationURL(op: ApplicationOperation) {
  return (
    "#/marketplace?" +
    new URLSearchParams({
      namespace: op.namespace,
      view: "history",
      guided: "1",
      operation: op.id,
    })
  );
}
export function owner(delivery?: string) {
  return delivery === "k3s"
    ? "K3s Helm controller"
    : delivery === "flux"
      ? "Flux"
      : delivery === "git"
        ? "Git proposal"
        : "To be verified";
}

export async function request<T>(
  url: string,
  body: unknown,
  signal?: AbortSignal,
): Promise<T> {
  return requestJSON<T>(url, {
    method: "POST",
    body,
    signal,
    failure: (status, message) =>
      new ResponseError(
        status,
        message ||
          "Could not verify this request. Check the cluster and try again.",
      ),
  });
}
export class ResponseError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}
