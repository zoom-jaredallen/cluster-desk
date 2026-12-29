import { useEffect, useState } from "react";
import type {
  ImageDeploymentDraftV1 as Draft,
  ImageHTTPProbe,
  StorageClassDirectory,
  StorageClaimList,
} from "./api/generated";
import { useData } from "./use-data";
import {
  ChevronDown,
  HardDrive,
  Settings2,
  Network,
  SlidersHorizontal,
  Plus,
  X,
} from "lucide-react";

export function DeploymentSettings({
  draft: d,
  patch,
  storageClass,
  setStorage,
  requiresPull,
  hostname,
  setHostname,
}: {
  draft: Draft;
  patch: (v: Partial<Draft>) => void;
  storageClass: string;
  setStorage: (s: string) => void;
  requiresPull: boolean;
  hostname: string;
  setHostname: (s: string) => void;
}) {
  const [wide, setWide] = useState(
    () => window.matchMedia("(min-width: 2220px)").matches,
  );
  useEffect(() => {
    const query = window.matchMedia("(min-width: 2220px)");
    const resize = () => setWide(query.matches);
    query.addEventListener("change", resize);
    return () => query.removeEventListener("change", resize);
  }, []);
  const [storageOpen, open] = useState(wide);
  const needStorage = storageOpen || !!d.mounts.length;
  const classes = useData<StorageClassDirectory>(
    needStorage ? "/api/v1/storage/classes" : "",
    0,
  );
  const claims = useData<StorageClaimList>(
    needStorage && d.namespace
      ? "/api/v1/storage/claims?" +
          new URLSearchParams({ namespace: d.namespace })
      : "",
    0,
  );
  const defaults = classes.data?.items.filter((c) => c.isDefault);
  const preferred = defaults?.length === 1 ? defaults[0].name : undefined;
  const options =
    claims.data?.items.filter(
      (v) =>
        v.namespace === d.namespace &&
        v.volumeMode !== "Block" &&
        (!storageClass || storageClass === v.storageClass),
    ) || [];
  options.sort(
    (a, b) =>
      Number(b.storageClass === preferred) -
      Number(a.storageClass === preferred),
  );
  const [extra, setExtra] = useState(d.ports.slice(1).join(", "));
  const first = d.ports[0];
  function extraPorts(value: string) {
    return value.trim() ? value.split(",").map(Number) : [];
  }
  function probe(key: "readiness" | "liveness") {
    const p = d[key];
    const edit = (change: Partial<ImageHTTPProbe>) =>
      patch({ [key]: { ...p, ...change } });
    return (
      <div key={key}>
        <label className="deploy-check">
          <input
            type="checkbox"
            checked={!!p}
            onChange={(e) =>
              patch({
                [key]: e.target.checked
                  ? {
                      path: "/",
                      port: first || 8080,
                      initialDelaySeconds: key === "readiness" ? 0 : 10,
                      periodSeconds: 10,
                    }
                  : undefined,
                ports: e.target.checked && !first ? [8080] : d.ports,
              })
            }
          />
          {key === "readiness" ? "Readiness" : "Liveness"} probe
        </label>
        {p && (
          <div className="deploy-fields">
            <label>
              HTTP path
              <input
                value={p.path}
                onChange={(e) => edit({ path: e.target.value })}
              />
            </label>
            <label>
              Probe port
              <select
                value={p.port}
                onChange={(e) => edit({ port: +e.target.value })}
              >
                {!d.ports.includes(p.port) && (
                  <option disabled value={p.port}>Choose a listed port</option>
                )}
                {d.ports.map((port, i) => (
                  <option key={i}>{port}</option>
                ))}
              </select>
            </label>
            <label>
              Delay (s)
              <input
                type="number"
                min="0"
                value={p.initialDelaySeconds}
                onChange={(e) => edit({ initialDelaySeconds: +e.target.value })}
              />
            </label>
            <label>
              Interval (s)
              <input
                type="number"
                min="1"
                value={p.periodSeconds}
                onChange={(e) => edit({ periodSeconds: +e.target.value })}
              />
            </label>
          </div>
        )}
      </div>
    );
  }
  const mount = (i: number, v: Partial<Draft["mounts"][number]>) =>
    patch({ mounts: d.mounts.map((m, n) => (i === n ? { ...m, ...v } : m)) });
  const env = (i: number, v: Partial<Draft["environment"][number]>) =>
    patch({
      environment: d.environment.map((m, n) => (i === n ? { ...m, ...v } : m)),
    });
  return (
    <>
      <details
        className="deploy-section"
        open={wide || requiresPull || !!d.environment.length}
      >
        <summary>
          <Settings2 />
          <span>
            Configuration
            <small>
              {d.environment.length
                ? d.environment.length +
                  (d.environment.length === 1
                    ? " key reference"
                    : " key references")
                : "No environment overrides"}{" "}
              · {d.pullSecret ? "Pull secret selected" : "Node credentials"}
            </small>
          </span>
          <ChevronDown />
        </summary>
        <label>
          Image pull Secret{requiresPull ? " · required" : ""}
          <input
            value={d.pullSecret || ""}
            placeholder="Optional name in this namespace"
            onChange={(e) => patch({ pullSecret: e.target.value || undefined })}
          />
        </label>
        {d.environment.map((v, i) => (
          <div className="deploy-fields" key={i}>
            <label>
              Variable name
              <input
                value={v.name}
                onChange={(e) => env(i, { name: e.target.value })}
              />
            </label>
            <label>
              Reference
              <select
                value={v.kind}
                onChange={(e) =>
                  env(i, { kind: e.target.value, source: "", key: "" })
                }
              >
                <option>ConfigMap</option>
                <option>Secret</option>
              </select>
            </label>
            <label>
              {v.kind} name
              <input
                value={v.source}
                onChange={(e) => env(i, { source: e.target.value })}
              />
            </label>
            <label>
              Key
              <input
                value={v.key}
                onChange={(e) => env(i, { key: e.target.value })}
              />
            </label>
            <button
              onClick={() =>
                patch({ environment: d.environment.filter((_, n) => n !== i) })
              }
            >
              <X size={14} />
              Remove reference
            </button>
          </div>
        ))}
        <button
          onClick={() =>
            patch({
              environment: [
                ...d.environment,
                { name: "", kind: "ConfigMap", source: "", key: "" },
              ],
            })
          }
        >
          <Plus size={15} />
          Add environment reference
        </button>
        <small>Use names and keys only. Values stay in Kubernetes.</small>
      </details>
      <details
        className="deploy-section"
        open={wide || !!d.mounts.length}
        onToggle={(e) => open(e.currentTarget.open)}
      >
        <summary>
          <HardDrive />
          <span>
            Storage
            <small>
              {d.mounts.length
                ? d.mounts
                    .map(
                      (m) => (m.claim || "Select claim") + " → " + m.mountPath,
                    )
                    .join(" · ")
                : "Ephemeral · No claim attached"}
            </small>
          </span>
          <ChevronDown />
        </summary>
        <label>
          Storage class
          <select
            value={storageClass}
            onChange={(e) => {
              setStorage(e.target.value);
              patch({ mounts: d.mounts.map((v) => ({ ...v, claim: "" })) });
            }}
          >
            <option value="">
              All classes{preferred ? " · " + preferred + " first" : ""}
            </option>
            {[
              ...new Set([
                ...(classes.data?.items.map((v) => v.name) || []),
                ...(claims.data?.items.map((v) => v.storageClass) || []),
                storageClass,
              ]),
            ]
              .filter(Boolean)
              .map((c) => (
                <option key={c} value={c}>
                  {c}
                  {defaults?.some((v) => v.name === c) ? " · default" : ""}
                </option>
              ))}
          </select>
        </label>
        {defaults && defaults.length > 1 && (
          <small>Multiple defaults. Choose a class to filter claims.</small>
        )}
        {(claims.error ||
          (claims.data?.state !== "available" && !claims.busy)) && (
          <p>
            Claim discovery is limited. Enter an existing claim name for review.
          </p>
        )}
        {d.mounts.map((m, i) => (
          <div key={i} className="deploy-fields">
            <label>
              Existing claim
              <input
                list="deployment-claims"
                placeholder="Choose or enter claim"
                value={m.claim}
                onChange={(e) => mount(i, { claim: e.target.value })}
              />
            </label>
            <label>
              Mount path
              <input
                value={m.mountPath}
                onChange={(e) => mount(i, { mountPath: e.target.value })}
              />
            </label>
            <label className="deploy-check">
              <input
                type="checkbox"
                checked={m.readOnly}
                onChange={(e) => mount(i, { readOnly: e.target.checked })}
              />
              Read only
            </label>
            <button
              onClick={() =>
                patch({ mounts: d.mounts.filter((_, n) => n !== i) })
              }
            >
              Remove mount
            </button>
          </div>
        ))}
        <datalist id="deployment-claims">
          {options.map((c) => (
            <option key={c.name} value={c.name}>
              {c.storageClass} · {c.phase} · {c.accessModes.join(", ")}
            </option>
          ))}
        </datalist>
        <button
          onClick={() =>
            patch({
              mounts: [
                ...d.mounts,
                {
                  mountPath: d.mounts.length
                    ? "/data-" + (d.mounts.length + 1)
                    : "/data",
                  claim: "",
                  readOnly: false,
                },
              ],
            })
          }
        >
          <Plus size={15} />
          Mount existing claim
        </button>
        <small>
          Existing data stays on the claim after workload deletion.{" "}
          <a href={"#/storage?namespace=" + encodeURIComponent(d.namespace)}>
            Manage claims
          </a>
        </small>
      </details>
      <details className="deploy-section" open={wide}>
        <summary>
          <SlidersHorizontal />
          <span>
            Resources and placement
            <small>
              {d.replicas} {d.replicas === 1 ? "replica" : "replicas"} ·{" "}
              {d.cpuRequest} CPU · {d.memoryRequest} each ·{" "}
              {d.architecture || "Automatic"}
            </small>
          </span>
          <ChevronDown />
        </summary>
        <div className="deploy-fields">
          <label>
            Replicas
            <input
              type="number"
              min="1"
              max="1000"
              value={d.replicas || ""}
              onChange={(e) => patch({ replicas: +e.target.value })}
            />
          </label>
          <label>
            Architecture
            <select
              value={d.architecture || ""}
              onChange={(e) =>
                patch({ architecture: e.target.value || undefined })
              }
            >
              <option value="">Automatic</option>
              <option value="arm64">ARM64</option>
              <option value="amd64">AMD64</option>
            </select>
          </label>
          {(
            ["cpuRequest", "memoryRequest", "cpuLimit", "memoryLimit"] as const
          ).map((k, i) => (
            <label key={k}>
              {
                ["CPU request", "Memory request", "CPU limit", "Memory limit"][
                  i
                ]
              }
              <input
                placeholder={i > 1 ? "No explicit limit" : ""}
                value={d[k] || ""}
                onChange={(e) =>
                  patch({ [k]: e.target.value || (i > 1 ? undefined : "") })
                }
              />
            </label>
          ))}
        </div>
        <label className="deploy-check">
          <input
            type="checkbox"
            checked={!!d.workersOnly}
            onChange={(e) => patch({ workersOnly: e.target.checked })}
          />
          Keep replicas off control-plane nodes
        </label>
      </details>
      <details className="deploy-section" open={wide}>
        <summary>
          <Network />
          <span>
            Networking and health
            <small>
              {d.servicePort
                ? "Private Service · " + d.servicePort + " → " + d.targetPort
                : "No Service"}{" "}
              · {d.readiness || d.liveness ? "HTTP checks" : "No probes"}
            </small>
          </span>
          <ChevronDown />
        </summary>
        <label className="deploy-check">
          <input
            type="checkbox"
            checked={d.servicePort !== undefined}
            onChange={(e) =>
              patch(
                e.target.checked
                  ? {
                      ports: first ? d.ports : [8080],
                      targetPort: first || 8080,
                      servicePort: 80,
                    }
                  : { servicePort: undefined, targetPort: undefined },
              )
            }
          />
          Create a private ClusterIP Service
        </label>
        <div className="deploy-fields">
          <label>
            Container port
            <input
              type="number"
              min="1"
              max="65535"
              value={first || ""}
              placeholder="Optional"
              onChange={(e) => {
                const n = +e.target.value;
                patch({
                  ports: n ? [n, ...extraPorts(extra)] : [],
                  readiness: d.readiness && d.readiness.port === (first || 0)
                    ? { ...d.readiness, port: n } : d.readiness,
                  liveness: d.liveness && d.liveness.port === (first || 0)
                    ? { ...d.liveness, port: n } : d.liveness,
                  targetPort:
                    d.targetPort === (first || 0) && d.servicePort !== undefined
                      ? n
                      : d.targetPort,
                });
              }}
            />
          </label>
          <label>
            Additional ports
            <input
              placeholder="9090, 9100"
              disabled={!first}
              value={extra}
              onChange={(e) => {
                const s = e.target.value;
                setExtra(s);
                patch({
                  ports: [first, ...extraPorts(s)],
                });
              }}
            />
          </label>
          {d.servicePort !== undefined && (
            <>
              <label>
                Service port
                <input
                  type="number"
                  min="1"
                  max="65535"
                  value={d.servicePort || ""}
                  onChange={(e) => patch({ servicePort: +e.target.value })}
                />
              </label>
              <label>
                Target port
                <select
                  value={d.targetPort}
                  onChange={(e) => patch({ targetPort: +e.target.value })}
                >
                  {!d.ports.includes(d.targetPort!) && (
                    <option disabled value={d.targetPort}>Choose a listed port</option>
                  )}
                  {d.ports.map((p, i) => (
                    <option key={i}>{p}</option>
                  ))}
                </select>
              </label>
            </>
          )}
        </div>
        {probe("readiness")}
        {probe("liveness")}
        <label>
          Planned HTTPS hostname
          <input
            placeholder="Optional · requires separate review"
            value={hostname}
            onChange={(e) => setHostname(e.target.value)}
          />
        </label>
        <small>
          External addresses, routes and certificates require separate reviews.
        </small>
      </details>
    </>
  );
}
