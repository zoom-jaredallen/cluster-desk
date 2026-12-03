import { useState } from "react";
import { Search } from "lucide-react";

import type { ActivityEntry as Entry } from "./api/generated";

// Keep the original route in request details, including future module operations.
const names: Record<string, string> = {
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
  return Object.hasOwn(names, key) ? names[key] : action;
}
function outcome(status: number) {
  if (status === 202) return ["amber", "Accepted"];
  if (status === 401 || status === 403) return ["red", "Denied"];
  if (status === 409) return ["amber", "Conflict"];
  if (status >= 200 && status < 300) return ["green", "Succeeded"];
  if (status >= 400) return ["red", "Failed"];
  return ["neutral", "Recorded"];
}

export function Activity({
  items,
  namespace,
}: {
  items: Entry[];
  namespace: string;
}) {
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState("");
  const [limit, setLimit] = useState(50);
  const matches = items.filter(
    (item) =>
      (!namespace || item.namespace === namespace) &&
      (!filter || outcome(item.status)[1] === filter) &&
      [
        item.actor,
        item.action,
        actionName(item.action),
        item.resource,
        item.namespace,
        item.requestId,
        String(item.status),
      ]
        .join(" ")
        .toLowerCase()
        .includes(query.trim().toLowerCase()),
  );
  return (
    <section className="panel">
      <div className="toolbar">
        <label className="search">
          <Search size={16} />
          <input
            aria-label="Search activity"
            placeholder="Search actor, resource or request ID…"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setLimit(50);
            }}
          />
        </label>
        <select
          aria-label="Filter outcome"
          value={filter}
          onChange={(e) => {
            setFilter(e.target.value);
            setLimit(50);
          }}
        >
          <option value="">All outcomes</option>
          {[
            "Accepted",
            "Succeeded",
            "Denied",
            "Conflict",
            "Failed",
            "Recorded",
          ].map((x) => (
            <option key={x}>{x}</option>
          ))}
        </select>
      </div>
      {matches.length ? (
        <ol className="activity-list">
          {matches.slice(0, limit).map((item, i) => {
            const [color, label] = outcome(item.status);
            return (
              <li key={item.requestId + "-" + i}>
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
                    <time dateTime={item.time}>
                      {new Date(item.time).toLocaleString()}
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
                  <small>
                    <code>{item.action}</code>
                  </small>
                  <code>{item.requestId || "Unavailable"}</code>
                </details>
              </li>
            );
          })}
        </ol>
      ) : (
        <p className="empty">
          {query || filter
            ? "No requests match these filters."
            : "No recorded requests in this scope."}
        </p>
      )}
      <footer className="table-foot">
        <span>
          {Math.min(limit, matches.length)} of {matches.length} requests
        </span>
        {matches.length > limit && (
          <button onClick={() => setLimit(limit + 50)}>Show more</button>
        )}
      </footer>
    </section>
  );
}
