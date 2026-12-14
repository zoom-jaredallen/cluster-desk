import { marketParams, marketURL } from "./market-navigation";
import { ApplicationWorkspace } from "./application-workspace";
import { lazy, Suspense, useState, useEffect } from "react";
import { Globe, ShieldCheck, House, RefreshCw } from "lucide-react";
import { NamespaceField } from "./access";
import { Drawer, Pair } from "./components";
import { useData } from "./use-data";
import { submit } from "./workload-api";
import type {
  ManagedList,
  ManagedItem,
  ManagedChange,
  WorkloadResult,
} from "./api/generated";
import "./market-apps.css";

const Recovery = lazy(() => import("./application-recovery"));
const apps = [
  {
    id: "nginx",
    name: "NGINX",
    icon: Globe,
    description: "Serve a welcome page or test a web route.",
    ports: "HTTP 80",
    image: "docker.io/library/nginx",
  },
  {
    id: "pihole",
    name: "Pi-hole",
    icon: ShieldCheck,
    description: "Filter DNS queries from cluster workloads.",
    ports: "DNS 53 TCP/UDP · HTTP 80",
    image: "docker.io/pihole/pihole",
  },
  {
    id: "home-assistant",
    name: "Home Assistant",
    icon: House,
    description: "Run home automation with manually configured devices.",
    ports: "HTTP 8123",
    image: "ghcr.io/home-assistant/home-assistant",
  },
];
const sizes: Record<string, string> = {
  small: "100m CPU · 128 MiB",
  standard: "500m CPU · 1 GiB",
};
const verbs: Record<string, string> = {
  create: "Install",
  update: "Update",
  delete: "Remove",
  rollback: "Roll back",
};
export default function Applications({
  namespace,
  revision,
}: {
  namespace: string;
  revision: number;
}) {
  const [recover, selectRecovery] = useState(false);
  const [ns, setNS] = useState(namespace);
  const [tick, refresh] = useState(0);
  const [message, setMessage] = useState("");
  const [draft, setDraft] = useState<ManagedChange>();
  const url = ns
    ? "/api/v1/namespaces/" + encodeURIComponent(ns) + "/management/marketapps"
    : "";
  const release = marketParams().get("release") ?? "";
  const uid = marketParams().get("releaseUID") ?? "";
  const detail = !!(release && uid);
  const readURL =
    detail && url
      ? url + "?" + new URLSearchParams({ name: release, uid })
      : url;
  useEffect(() => {
    if (!detail || draft || !url) return;
    const timer = setInterval(() => {
      if (!document.hidden) refresh((n) => n + 1);
    }, 20000);
    return () => clearInterval(timer);
  }, [detail, draft, url]);
  const query = useData<ManagedList>(readURL, revision + tick);
  const list = query.url === readURL ? query.data : undefined;
  function edit(item: ManagedItem, action: string) {
    const { chart, version, data } =
      action === "rollback" ? JSON.parse(item.values!) : item;
    setDraft({
      action,
      chart,
      version,
      data,
      name: item.name,
      uid: item.uid,
      resourceVersion: item.resourceVersion,
    });
  }
  const selected = list?.items.find((i) => i.uid === uid && i.name === release);
  return (
    <div className="helm-apps">
      {detail ? (
        <>
          <a href={marketURL({ release: "", releaseUID: "" })}>
            All applications
          </a>
          {message && <p role="status">{message}</p>}
          {query.error ? (
            <p role="alert">{query.error}</p>
          ) : selected ? (
            <ApplicationWorkspace
              key={uid}
              item={selected}
              ns={ns}
              manager={list?.sources?.[0] ?? ""}
              install={setDraft}
              edit={edit}
              refresh={() => refresh((n) => n + 1)}
              sampled={query.sampled}
            />
          ) : (
            <p role="status">
              {list || !ns
                ? "Release unavailable in this namespace."
                : "Loading release…"}
            </p>
          )}
        </>
      ) : (
        <>
          <div className="helm-target">
            <div>
              <h2>Helm applications</h2>
              <p>Cluster Desk charts for ARM64 and AMD64</p>
            </div>
            <button
              disabled={!ns}
              aria-pressed={recover}
              onClick={() => selectRecovery(!recover)}
            >
              {recover ? "Back to applications" : "Recover application"}
            </button>
            <NamespaceField
              value={ns}
              onChange={(v) => {
                setNS(v);
                setMessage("");
              }}
            />
            <button
              aria-label="Refresh releases"
              title="Refresh releases"
              onClick={() => refresh((n) => n + 1)}
            >
              <RefreshCw size={16} />
            </button>
          </div>
          {message && <p role="status">{message}</p>}
          {!ns ? (
            <p>
              Choose an application namespace to install or manage releases.
            </p>
          ) : query.error ? (
            <p role="alert">{query.error}</p>
          ) : !list ? (
            <p role="status">Checking releases…</p>
          ) : !list.canCreate ? (
            <p role="alert">
              The approved chart repository is unavailable. Check the Flux
              source cluster-desk-apps.
            </p>
          ) : null}
          {recover && ns ? (
            <Suspense fallback={<p>Loading recovery…</p>}>
              <Recovery key={ns} ns={ns} install={setDraft} />
            </Suspense>
          ) : (
            <>
              {!!list?.items.length && (
                <>
                  <h3>Installed in {ns}</h3>
                  <div className="app-directory">
                    {list.items.map((item) => (
                      <div key={item.uid} className="app-entry">
                        <div>
                          <h3>
                            <a
                              href={marketURL({
                                namespace: ns,
                                release: item.name,
                                releaseUID: item.uid,
                              })}
                            >
                              {item.name}
                            </a>
                          </h3>
                          <p>
                            {item.chart} · {item.version} · {item.status}
                          </p>
                          <small>
                            {item.name}.{ns}.svc · {item.data?.service}
                          </small>
                        </div>
                        <div className="market-actions">
                          {["update", "rollback", "delete"]
                            .filter((a) => item.actions.includes(a))
                            .map((a) => (
                              <button key={a} onClick={() => edit(item, a)}>
                                {verbs[a]}
                              </button>
                            ))}
                        </div>
                      </div>
                    ))}
                  </div>
                </>
              )}
              <div className="app-directory">
                {apps.map((a) => (
                  <div key={a.id} className="app-entry">
                    <a.icon size={26} aria-hidden />
                    <div>
                      <h3>{a.name}</h3>
                      <p>{a.description}</p>
                      <small>
                        {a.ports} ·{" "}
                        {a.id === "nginx" ? "Stateless" : "Existing volume"}
                      </small>
                    </div>
                    <div className="market-actions">
                      <button
                        disabled={!list?.canCreate}
                        aria-label={"Configure " + a.name}
                        onClick={() =>
                          setDraft({
                            action: "create",
                            name: "desk-" + a.id,
                            chart: a.id,
                            version: "1.1.0",
                            data: {
                              service: "ClusterIP",
                              size:
                                a.id === "home-assistant"
                                  ? "standard"
                                  : "small",
                            },
                          })
                        }
                      >
                        Configure
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            </>
          )}
        </>
      )}
      {draft && (
        <Editor
          initial={draft}
          ns={ns}
          manager={list?.sources?.[0] ?? ""}
          url={url}
          close={() => setDraft(undefined)}
          done={(name) => {
            if (draft.action === "create") selectRecovery(false);
            if (detail && draft.action === "delete")
              location.hash = marketURL({ release: "", releaseUID: "" });
            setDraft(undefined);
            setMessage(
              name + " submitted. Refresh releases to check progress.",
            );
            refresh((n) => n + 1);
          }}
        />
      )}
    </div>
  );
}
function Editor({
  initial,
  url,
  ns,
  manager,
  close,
  done,
}: {
  initial: ManagedChange;
  url: string;
  ns: string;
  manager: string;
  close: () => void;
  done: (name: string) => void;
}) {
  const [inpt, set] = useState(initial);
  const [token, review] = useState("");
  const [busy, wait] = useState(false);
  const [error, fail] = useState("");
  const [confirm, type] = useState("");
  const { name, action, version } = inpt;
  const app = apps.find((a) => a.id === inpt.chart)!;
  const data = inpt.data!;
  const change = (key: string, value: string) =>
    set({ ...inpt, data: { ...data, [key]: value } });
  const fixed = action === "delete" || action === "rollback";
  async function send() {
    wait(true);
    fail("");
    try {
      const result = await submit<WorkloadResult>(url, {
        ...inpt,
        confirmName: name,
        reviewToken: token,
      });
      if (token) done(name);
      else if (result.reviewToken) review(result.reviewToken);
      else
        fail("The controller did not return a review. Refresh and try again.");
    } catch (e) {
      fail((e as Error).message);
      review("");
    } finally {
      wait(false);
    }
  }
  return (
    <Drawer
      title={verbs[action] + " " + app.name}
      onClose={() => {
        if (!busy) close();
      }}
      footer={
        <>
          <button
            disabled={busy}
            onClick={() => (token ? review("") : close())}
          >
            {token ? "Back" : "Cancel"}
          </button>
          <button
            className={action === "delete" ? "danger" : "primary"}
            disabled={
              busy || (!!token && action === "delete" && confirm !== name)
            }
            onClick={send}
          >
            {busy
              ? "Checking…"
              : token
                ? verbs[action] + " " + app.name
                : action === "create"
                  ? "Review installation"
                  : "Review change"}
          </button>
        </>
      }
    >
      <Pair name="Namespace">{ns}</Pair>
      <Pair name="Controller">{manager}</Pair>
      {token || fixed ? (
        <>
          <Pair name="Release">{name}</Pair>
          <Pair name="Chart version">{version}</Pair>
          <Pair name="Requests">{sizes[data.size]}</Pair>
          <Pair name="Network">
            {data.service} · {app.ports}
          </Pair>
          {data.claim && <Pair name="Retained volume">{data.claim}</Pair>}
          {data.secret && <Pair name="Secret">{data.secret} · password</Pair>}
          <p>
            {action === "delete" ? "Removes" : "Applies"} one Deployment and one
            Service.{" "}
            {manager === "Flux"
              ? "Flux uses cluster-desk-helm."
              : "K3s runs a privileged Helm installer. Only use trusted namespaces."}
          </p>
          <Pair name="Application permissions">No Kubernetes API access</Pair>
          <p>Digest-pinned image from {app.image}</p>
          {action === "delete" && token && (
            <label>
              Type {name} to remove this release
              <input value={confirm} onChange={(e) => type(e.target.value)} />
            </label>
          )}
        </>
      ) : (
        <fieldset disabled={busy} className="helm-settings">
          <label>
            Release name
            <input
              disabled={action !== "create"}
              value={name}
              maxLength={45}
              onChange={(e) => set({ ...inpt, name: e.target.value })}
            />
          </label>
          <label>
            Chart version
            <select
              value={version}
              onChange={(e) => set({ ...inpt, version: e.target.value })}
            >
              <option value="1.1.0">1.1.0 · Startup probe</option>
              <option value="1.0.0">1.0.0 · Readiness probe only</option>
            </select>
          </label>
          <label>
            Resource requests
            <select
              value={data.size}
              onChange={(e) => change("size", e.target.value)}
            >
              {app.id !== "home-assistant" && (
                <option value="small">{sizes.small}</option>
              )}
              <option value="standard">{sizes.standard}</option>
            </select>
          </label>
          <label>
            Network
            <select
              value={data.service}
              onChange={(e) => change("service", e.target.value)}
            >
              <option value="ClusterIP">Cluster only</option>
              {app.id === "nginx" && (
                <option value="LoadBalancer">External load balancer</option>
              )}
            </select>
          </label>
          {app.id !== "nginx" && (
            <>
              <label>
                Existing filesystem claim
                <input
                  disabled={action !== "create"}
                  value={data.claim ?? ""}
                  onChange={(e) => change("claim", e.target.value)}
                />
              </label>
              <small>Use a dedicated volume. Removal keeps its contents.</small>
            </>
          )}
          {app.id === "pihole" && (
            <label>
              Existing Secret with key “password”
              <input
                value={data.secret ?? ""}
                onChange={(e) => change("secret", e.target.value)}
              />
            </label>
          )}
        </fieldset>
      )}
      {data.service === "LoadBalancer" && action !== "delete" && (
        <p role="alert">
          This can expose HTTP port 80 outside the cluster and reserve node
          ports.
        </p>
      )}
      {action !== "create" && (
        <p>
          This interrupts service. Volume contents stay unchanged by Helm.
          Rolling back settings cannot reverse application data migrations.
        </p>
      )}
      {error && <p role="alert">{error}</p>}
    </Drawer>
  );
}
