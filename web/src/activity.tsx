import { useEffect } from "react";
import { useRows } from "./resource-table";

import type {
  ActivityEntry as Entry,
  ExtensionReviewRecord,
} from "./api/generated";

// Keep the original route in request details, including future module operations.
const names: Record<string, string> = {
  "POST /api/v1/catalog/cert-manager/installation":
    "Request cert-manager installation",
  "Marketplace installation started": "Start cert-manager installation",
  "Marketplace installation ready": "Installation verified",
  "Marketplace installation failed": "Installation failed",
  "Marketplace installation unknown": "Installation check interrupted",
  "Marketplace installation reconciled: ready":
    "Installation verified after interruption",
  "Marketplace installation reconciled: failed":
    "Installation failure confirmed after interruption",
  "POST /api/v1/dns/review": "Review DNS change",
  "POST /api/v1/dns/apply": "Apply DNS change",
  "POST /api/v1/dns/lookup": "Check DNS answer",
  "POST /api/v1/extensions/review": "Viewer change review",
  "POST /api/v1/managed-namespaces": "Namespace request",
  "POST /api/v1/security-groups": "Security group request",
  "POST /api/v1/security-groups/save": "Review or save security groups",
  "POST /api/v1/security-groups/rollback": "Review or restore security groups",
  "POST /api/v1/security-groups/rollout": "Review or apply security policies",
  "POST ssh-keys": "SSH key request",
  "PATCH vms/{name}/ssh-access": "Update VM SSH access",
  "POST pools": "Create VM pool",
  "PATCH pools/{name}": "Change VM pool",
  "DELETE pools/{name}": "Delete VM pool",
  "DELETE vms/{name}/migration": "Cancel migration",
  "POST vms": "Create VM",
  "POST vms/{name}/start": "Start VM",
  "POST vms/{name}/stop": "Stop VM",
  "POST vms/{name}/restart": "Restart VM",
  "POST vms/{name}/pause": "Pause VM",
  "POST vms/{name}/resume": "Resume VM",
  "POST vms/{name}/attachments": "Attach disk",
  "POST vms/{name}/detachments": "Detach disk",
  "POST vms/{name}/consoles/{consoleMode}/tickets": "Request console access",
  "POST vms/{name}/recovery": "Request recovery operation",
  "POST vms/{name}/migrate": "Migrate VM",
  "POST vms/{name}/hotplug": "Change live storage",
  "POST vms/{name}/template-yaml": "Preview VM template",
  "PATCH vms/{name}/template-yaml": "Update VM template",
  "PATCH vms/{name}/settings": "Update VM hardware",
  "POST vms/{name}/services": "Publish guest Service",
  "DELETE vms/{name}/services": "Withdraw guest Service",
  "PATCH vms/{name}/networks": "Update VM networks",
  "PATCH vms/{name}/administration": "Update VM administration",
  "DELETE vms/{name}/administration": "Delete VM",
  "POST imports": "Import image",
  "POST disks/{name}/copies": "Copy disk",
  "PATCH disks/{name}/management": "Expand claim",
  "DELETE disks/{name}/management": "Delete disk",
  "POST disks": "Create blank disk",
  "POST uploads": "Create upload",
  "POST uploads/{name}/content": "Upload image",
  "POST uploads/{name}/bind": "Bind upload",
  "DELETE uploads/{name}": "Delete upload",
};
function actionName(action: string) {
  const key = action.replace("/api/v1/namespaces/{ns}/", "");
  if (Object.hasOwn(names, key)) return names[key];
  const git = key.match(
    /^POST \/api\/v1\/catalog\/cert-manager\/git-change\/(upgrade|rollback)\/(review|commit)$/,
  );
  if (git)
    return (
      (git[2] === "review" ? "Review" : "Commit") +
      " cert-manager " +
      git[1] +
      " in Git"
    );
  const change = key.match(/^Marketplace (upgrade|rollback|remove) (.+)$/);
  if (change)
    return (
      "cert-manager " +
      (change[1] === "remove" ? "removal" : change[1]) +
      " · " +
      change[2]
    );
  if (key.includes("/terminal/"))
    return key.endsWith("/tickets")
      ? "Request Pod terminal"
      : "Open Pod terminal";
  const match = key.match(
    /^(?:POST|PATCH|DELETE) (?:workloads|management)\/([a-z]+)(?:\/\{name\}\/actions)?(?:\/([a-z]+))?$/,
  );
  const namespace = action.match(
    /^POST \/api\/v1\/managed-namespaces\/([a-z]+)$/,
  );
  if (match || namespace) {
    const kinds: Record<string, string> = {
      pods: "Pod",
      deployments: "Deployment",
      statefulsets: "StatefulSet",
      daemonsets: "DaemonSet",
      jobs: "Job",
      cronjobs: "CronJob",
      configmaps: "ConfigMap",
      secrets: "Secret",
      helmreleases: "Helm release",
    };
    const kind = namespace ? "namespace" : kinds[match![1]];
    const verb = namespace?.[1] || match?.[2];
    if (kind && !verb) return kind + " request";
    if (kind && verb) {
      const words: Record<string, string> = {
        image: "Update image for",
        rollback: "Restore earlier version of",
        schedule: "Edit schedule for",
        run: "Run",
      };
      return (
        (Object.hasOwn(words, verb)
          ? words[verb]
          : verb[0].toUpperCase() + verb.slice(1)) +
        " " +
        kind
      );
    }
  }
  return "API request";
}
const localTime = new Intl.DateTimeFormat(undefined, {
  month: "short",
  day: "numeric",
  year: "numeric",
  hour: "numeric",
  minute: "2-digit",
  second: "2-digit",
});
function outcome({ action, status }: Entry) {
  const silence = action.match(/^POST \/api\/v1\/operations\/alerts\/silences\/(?:apply|receipt)\/(uncertain|accepted|not-submitted)$/);
  if (silence && status === 200) {
    if (silence[1] === "uncertain") return ["amber", "Interrupted"];
    if (silence[1] === "accepted") return ["amber", "Accepted"];
    return ["neutral", "Not submitted"];
  }
  if (
    /^Marketplace (installation|upgrade|rollback|remove) unknown$/.test(action)
  )
    return ["amber", "Interrupted"];
  if (status === 202) return ["amber", "Accepted"];
  if (status === 401 || status === 403) return ["red", "Denied"];
  if (status === 409) return ["amber", "Conflict"];
  if (status >= 200 && status < 300) return ["green", "Succeeded"];
  if (status >= 400) return ["red", "Failed"];
  return ["neutral", "Recorded"];
}

function ViewerReview({ review }: { review: ExtensionReviewRecord }) {
  return (
    <>
      <p>Proposed change · {review.action}</p>
      {(
        [
          ["Loaded", review.current],
          ["Proposed", review.candidate],
        ] as const
      ).map(([label, viewer]) => {
        if (!viewer) return null;
        return (
          <div key={label}>
            <strong>
              {label} · {viewer.version || viewer.apiVersion}
            </strong>
            {viewer.permissions.map((p) => (
              <p key={p.group + "/" + p.version + "/" + p.resource}>
                {p.verb} {p.resource}.{p.group} ({p.version})
                <small>
                  {Object.entries(p.columns)
                    .map(([title, path]) => title + " → " + path)
                    .join(", ")}
                </small>
              </p>
            ))}
            <small>Package SHA-256</small>
            <code>{viewer.digest}</code>
          </div>
        );
      })}
      <small>Signer</small>
      <code>{review.signer}</code>
      <small>Loaded revision</small>
      <code>{review.baseRevision}</code>
      <small>Expected revision after rollout</small>
      <code>{review.targetRevision}</code>
    </>
  );
}

// Preserve the six digits beyond Date's millisecond precision. The table's
// numeric collator compares these fixed-width UTC timestamps in time order.
function recordedTime(time: string) {
  const fraction = time.match(/\.(\d+)/)?.[1] ?? "";
  return new Date(time).toISOString().slice(0, 19) + "." + fraction.padEnd(9, "0").slice(0, 9);
}

export function Activity({
  items,
  namespace,
  loadAll,
  loadMore,
  cancelExpansion,
  error,
  retry,
}: {
  items?: Entry[];
  namespace: string;
  loadAll?: () => void;
  loadMore?: () => void;
  cancelExpansion?: () => void;
  error?: string;
  retry?: () => void;
}) {
  const view = useRows({
    name: "activity",
    loadMore,
    rows: (items ?? []).filter((i) => !namespace || i.namespace === namespace),
    initialOrder: "time:desc",
    alwaysOrder: true,
    placeholder: "Search actor, resource or request ID…",
    columns: [
      {
        key: "time",
        label: "Time",
        value: (i) => new Date(i.time).toLocaleString(),
        sort: (i) => recordedTime(i.time),
      },
      { key: "action", label: "Action", value: (i) => actionName(i.action) },
      { key: "actor", label: "Actor", value: (i) => i.actor },
      { key: "resource", label: "Resource", value: (i) => i.resource },
      { key: "status", label: "HTTP status", value: (i) => i.status },
    ],
    facets: [
      {
        key: "outcome",
        label: "Filter outcome",
        all: "All outcomes",
        // A possible outcome must stay selectable even if it occurs only
        // beyond the initial preview.
        options: loadAll || !items
          ? ["Interrupted", "Accepted", "Not submitted", "Denied", "Conflict", "Succeeded", "Failed", "Recorded"]
          : undefined,
        value: (i) => outcome(i)[1],
      },
    ],
    extra: (i) => [
      i.namespace,
      i.action,
      i.requestId,
      i.extension?.action ?? "",
      i.extension?.targetRevision ?? "",
    ],
  });
  useEffect(() => {
    if (view.needsAll) loadAll?.();
    else if (!view.globalView) cancelExpansion?.();
  }, [view.needsAll, view.globalView, loadAll, cancelExpansion]);
  const loading = !items || view.needsAll;
  return (
    <section className="panel activity-grid">
      {(view.globalView || view.shown.length > 0) && view.tools}
      {error ? (
        <div className="error" role="alert">
          <b>Unable to load activity</b>
          <p>{error}</p>
          {retry && <button onClick={retry}>Retry</button>}
        </div>
      ) : loading ? (
        <p role="status">Loading activity…</p>
      ) : view.shown.length ? (
        <ol className="activity-list">
          {view.shown.map((item, i) => {
            const [color, label] = outcome(item);
            return (
              <li key={`${item.requestId || i}:${item.time}:${item.action}`}>
                <div>
                  <strong>{actionName(item.action)}</strong>
                  <small>
                    {item.resource || "Collection request"}
                    {item.namespace && " · " + item.namespace}
                  </small>
                </div>
                <div>
                  {item.actor || "Unknown actor"}
                  <small>
                    <time dateTime={item.time} title={item.time}>
                      {Number.isFinite(Date.parse(item.time))
                        ? localTime.format(new Date(item.time))
                        : "Time unavailable"}
                    </time>
                  </small>
                </div>
                <div>
                  <span className={"status " + color}>
                    <i />
                    {label}
                  </span>{" "}
                  <small>HTTP {item.status}</small>
                </div>
                <details>
                  <summary>Request details</summary>
                  {item.extension && <ViewerReview review={item.extension} />}
                  <small>
                    <code>{item.action}</code>
                  </small>
                  <small>Request ID</small>
                  <code>{item.requestId || "Unavailable"}</code>
                </details>
              </li>
            );
          })}
        </ol>
      ) : (
        <p className="empty">
          {view.active
            ? "No requests match these filters."
            : "No recorded requests in this scope."}
        </p>
      )}
      {!loading && view.shown.length > 0 && view.footer}
    </section>
  );
}
