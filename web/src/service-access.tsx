import { applicationName } from "./brand";
import { PermissionButton } from "./permission-button";
import { useLayoutEffect, useRef, useState } from "react";
import { ArrowRight, Plus, RefreshCw } from "lucide-react";
import type {
  VM,
  VMService,
  VMServices,
  VMPublishService,
  VMWithdrawService,
} from "./api/generated";
import "./service-access.css";

type Change = VMPublishService | VMWithdrawService;
async function request(vm: VM, change?: Change) {
  const response = await fetch(
    `/api/v1/namespaces/${encodeURIComponent(vm.namespace)}/vms/${encodeURIComponent(vm.name)}/services`,
    {
      method: !change ? "GET" : "serviceUID" in change ? "DELETE" : "POST",
      headers: {
        "X-ClusterDesk-VM-UID": vm.uid,
        ...(change && {
          "Content-Type": "application/json",
          "X-ClusterDesk-Request": "1",
        }),
      },
      body: change && JSON.stringify(change),
    },
  );
  if (!response.ok) {
    const error = await response.json().catch(() => ({}));
    throw Error(
      error.message ||
        `Service request failed (${response.status}). Refresh access and check permissions.`,
    );
  }
  return response;
}
const address = (host: string, port: number) =>
  `${host.includes(":") ? "[" + host + "]" : host}:${port}`;
function ServiceRow({
  vm,
  row,
  node,
  withdraw,
}: {
  vm: VM;
  row: VMService;
  node?: string;
  withdraw?: () => void;
}) {
  const count = row.readyEndpoints;
  const dns = `${row.name}.${vm.namespace}.svc`;
  const local =
    row.targetPort === 22 ? 2222 : row.targetPort === 3389 ? 13389 : 18080;
  return (
    <article className="service-row">
      <div className="service-line">
        <a
          href={
            "#/load-balancers?namespace=" +
            encodeURIComponent(vm.namespace) +
            "&service=" +
            encodeURIComponent(row.name)
          }
        >
          {row.name}
        </a>
        <span className={count ? "service-ready" : "hint"}>
          {count === undefined
            ? "Readiness unknown"
            : `${count} ready endpoint${count === 1 ? "" : "s"}`}
        </span>
      </div>
      <p>
        {row.type} · {row.protocol} {row.port}{" "}
        <ArrowRight aria-label="to guest port" size={14} /> {row.targetPort}
      </p>
      <dl>
        <dt>Cluster DNS</dt>
        <dd>
          <code>{address(dns, row.port)}</code>
        </dd>
        {row.clusterIP && (
          <>
            <dt>Cluster IP</dt>
            <dd>
              <code>{address(row.clusterIP, row.port)}</code>
            </dd>
          </>
        )}
        {row.nodePort && (
          <>
            <dt>Node port</dt>
            <dd>
              {row.nodePort} on reachable nodes{node && ` · Guest on ${node}`}
            </dd>
          </>
        )}
        {row.type === "LoadBalancer" && (
          <>
            <dt>External</dt>
            <dd>
              {row.externalAddresses.length
                ? row.externalAddresses.map((host) => (
                    <code key={host}>{address(host, row.port)}</code>
                  ))
                : "Waiting for an address"}
            </dd>
          </>
        )}
        <dt>Lifetime</dt>
        <dd>
          {row.lifetime === "vm"
            ? "Across VM starts"
            : row.lifetime === "instance"
              ? "Current instance"
              : "Check ownership"}
        </dd>
      </dl>
      {count === 0 && (
        <p className="hint">
          Start the guest or check launcher readiness and Service selectors,
          then refresh.
        </p>
      )}
      <details>
        <summary>How to connect</summary>
        <p>
          Check that the guest listens on {row.protocol} port {row.targetPort}{" "}
          and allows traffic. Endpoint readiness only describes the backing pod.
        </p>
        {row.protocol === "TCP" ? (
          <>
            <p>
              For local access, use your Kubernetes account to forward a free
              local port. This requires pod lookup and port forwarding
              permissions.
            </p>
            <code className="service-command">
              kubectl -n {vm.namespace} port-forward service/{row.name} {local}:
              {row.port}
            </code>
            <p>
              {row.targetPort === 22 ? (
                <>
                  Connect with <code>ssh -p {local} user@127.0.0.1</code> using
                  your guest username.
                </>
              ) : row.targetPort === 3389 ? (
                `Enter 127.0.0.1:${local} in your Remote Desktop client.`
              ) : (
                `Connect your client to 127.0.0.1:${local}.`
              )}
            </p>
          </>
        ) : (
          <p>
            Use a UDP client from a network that can reach the listed address.
            Kubernetes port forwarding supports TCP only.
          </p>
        )}
      </details>
      {row.removalReason ? (
        <p className="hint">{row.removalReason}</p>
      ) : (
        withdraw && (
          <PermissionButton
            namespace={vm.namespace}
            permission="withdraw"
            resourceName={row.name}
            aria-label={`Withdraw ${row.name}`}
            onClick={withdraw}
          >
            Withdraw
          </PermissionButton>
        )
      )}
    </article>
  );
}

const presets = { ssh: 22, rdp: 3389, custom: 8080 };
type Preset = keyof typeof presets;
const defaultName = (vm: VM, app: Preset) =>
  `vm-${vm.name.replace(/\./g, "-").slice(0, 52)}-${app}`;
const exposure = {
  ClusterIP: "Reachable on the cluster network. Network policy still applies.",
  NodePort:
    "Opens an allocated port on reachable cluster nodes. Check firewall rules first.",
  LoadBalancer:
    "Requests an external address and may allocate node ports. Depending on your provider this can be public and billable.",
};

function Publish({
  vm,
  data,
  back,
  review,
}: {
  vm: VM;
  data: VMServices;
  back: () => void;
  review: (change: VMPublishService) => void;
}) {
  const [preset, setPreset] = useState<Preset>("ssh");
  const [name, setName] = useState(defaultName(vm, "ssh"));
  const [type, setType] = useState<VMService["type"]>("ClusterIP");
  const [protocol, setProtocol] = useState<VMService["protocol"]>("TCP");
  const [port, setPort] = useState("22"),
    [target, setTarget] = useState("22");
  const duplicate = data.services.some((s) => s.name === name);
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        if (!duplicate)
          review({
            name,
            type,
            protocol,
            port: Number(port),
            targetPort: Number(target),
            resourceVersion: data.resourceVersion,
            instanceUID: data.instanceUID,
            confirmName: vm.name,
            allowExternal: type !== "ClusterIP",
            allowTemplateLabel: !data.instanceUID,
          });
      }}
    >
      <h4 tabIndex={-1}>Publish a guest port</h4>
      <p>
        {data.instanceUID
          ? "Access ends when this instance stops or restarts. For persistent access, publish while the VM is stopped."
          : "This Service will work across VM starts. Traffic begins when the launcher is ready."}
      </p>
      <label className="field">
        Guest application
        <select
          value={preset}
          onChange={(e) => {
            const next = e.target.value as Preset;
            if (name === defaultName(vm, preset))
              setName(defaultName(vm, next));
            setPreset(next);
            setProtocol("TCP");
            setPort(String(presets[next]));
            setTarget(String(presets[next]));
          }}
        >
          <option value="ssh">SSH</option>
          <option value="rdp">Remote Desktop (RDP)</option>
          <option value="custom">Custom port</option>
        </select>
      </label>
      <label className="field">
        Service name
        <input
          required
          maxLength={63}
          pattern="[a-z](([a-z0-9]|-)*[a-z0-9])?"
          title="Start with a lowercase letter. Use lowercase letters, digits and internal hyphens."
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
      </label>
      {duplicate && <p role="alert">This Service name is already in use.</p>}
      <label className="field">
        Service type
        <select
          value={type}
          onChange={(e) => setType(e.target.value as VMService["type"])}
        >
          <option value="ClusterIP">ClusterIP · Internal</option>
          <option value="NodePort">NodePort · Node addresses</option>
          <option value="LoadBalancer">LoadBalancer · External address</option>
        </select>
      </label>
      <p className="hint" role="status">
        {exposure[type]}
      </p>
      {preset === "custom" && (
        <label className="field">
          Protocol
          <select
            value={protocol}
            onChange={(e) =>
              setProtocol(e.target.value as VMService["protocol"])
            }
          >
            <option>TCP</option>
            <option>UDP</option>
          </select>
        </label>
      )}
      <div className="service-ports">
        <label className="field">
          Service port
          <input
            type="number"
            required
            min={1}
            max={65535}
            value={port}
            onChange={(e) => setPort(e.target.value)}
          />
        </label>
        <label className="field">
          Guest port
          <input
            type="number"
            required
            min={1}
            max={65535}
            value={target}
            onChange={(e) => setTarget(e.target.value)}
          />
        </label>
      </div>
      <div className="service-buttons">
        <button type="button" onClick={back}>
          Cancel
        </button>
        <button className="primary" disabled={duplicate}>
          Review access
        </button>
      </div>
    </form>
  );
}

function Review({
  vm,
  change,
  busy,
  back,
  save,
}: {
  vm: VM;
  change: Change;
  busy: boolean;
  back: () => void;
  save: () => void;
}) {
  const [name, setName] = useState(""),
    [external, setExternal] = useState(false),
    [label, setLabel] = useState(false);
  const remove = "serviceUID" in change;
  const ready =
    name === change.confirmName &&
    (remove ||
      ((!change.allowExternal || external) &&
        (!change.allowTemplateLabel || label)));
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        if (ready && !busy) save();
      }}
    >
      <h4 tabIndex={-1}>
        {remove ? "Withdraw service access" : "Review service access"}
      </h4>
      <dl>
        <dt>Guest</dt>
        <dd>
          {vm.namespace}/{vm.name}
        </dd>
        <dt>Service</dt>
        <dd>{change.name}</dd>
        {!remove && (
          <>
            <dt>Route</dt>
            <dd>
              {change.type} · {change.protocol} {change.port} to guest port{" "}
              {change.targetPort}
            </dd>
            <dt>Lifetime</dt>
            <dd>
              {change.instanceUID ? "Current instance" : "Across VM starts"}
            </dd>
          </>
        )}
      </dl>
      {remove ? (
        <p>
          Deleting this Service interrupts access through its addresses. The VM,
          guest configuration and any template label remain.
        </p>
      ) : (
        <>
          <p>{exposure[change.type]}</p>
          {change.allowTemplateLabel && (
            <label className="service-consent">
              <input
                type="checkbox"
                checked={label}
                onChange={(e) => setLabel(e.target.checked)}
              />
              Allow the VM template label used for persistent routing. It
              remains if creation fails. Withdraw this Service before deleting
              the VM.
            </label>
          )}
          {change.allowExternal && (
            <label className="service-consent">
              <input
                type="checkbox"
                checked={external}
                onChange={(e) => setExternal(e.target.checked)}
              />
              Allow external access to this guest port.
            </label>
          )}
        </>
      )}
      <label className="field">
        Confirm {remove ? "Service" : "VM"} name · {change.confirmName}
        <input
          autoComplete="off"
          required
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
      </label>
      <div className="service-buttons">
        <button type="button" disabled={busy} onClick={back}>
          {remove ? "Cancel" : "Back"}
        </button>
        <PermissionButton
          namespace={vm.namespace}
          permission={remove ? "withdraw" : "publish"}
          resourceName={change.name}
          className={remove ? "service-remove" : "primary"}
          disabled={!ready || busy}
        >
          {remove ? "Withdraw Service" : "Publish Service"}
        </PermissionButton>
      </div>
    </form>
  );
}

export function ServiceAccess({ vm, writable }: { vm: VM; writable: boolean }) {
  const [data, setData] = useState<VMServices>(),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [notice, setNotice] = useState("");
  const [editing, setEditing] = useState(false),
    [review, setReview] = useState<Change>();
  const publishButton = useRef<HTMLButtonElement>(null),
    root = useRef<HTMLElement>(null),
    refreshButton = useRef<HTMLButtonElement>(null);
  const stage = review ? "review" : editing ? "edit" : "list";
  const previous = useRef(stage);
  useLayoutEffect(() => {
    if (stage === previous.current) return;
    const from = previous.current;
    previous.current = stage;
    if (stage === "list")
      (from === "edit"
        ? publishButton.current
        : refreshButton.current
      )?.focus();
    else
      root.current
        ?.querySelector<HTMLElement>(
          stage === "review" ? ":scope > form h4" : ":scope > div form h4",
        )
        ?.focus();
  }, [stage]);
  async function refresh(change?: Change) {
    if (busy) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      if (change) {
        await request(vm, change);
        setNotice(
          "serviceUID" in change
            ? "Withdrawal requested. Refresh to confirm removal."
            : "Service created. Refresh to check endpoint readiness.",
        );
      }
      const response = await request(vm);
      setData(await response.json());
    } catch (e) {
      setData(undefined);
      setError(
        e instanceof Error
          ? e.message
          : "Could not confirm the Service state. Refresh before retrying.",
      );
    } finally {
      setBusy(false);
      setEditing(false);
      setReview(undefined);
    }
  }
  function back() {
    if (busy) return;
    if (review) setReview(undefined);
    else setEditing(false);
  }
  return (
    <section
      ref={root}
      className="service-access"
      aria-label="Guest service access"
      onKeyDown={(e) => {
        if (e.key === "Escape" && stage !== "list") {
          e.preventDefault();
          e.stopPropagation();
          back();
        }
      }}
    >
      <h3>Service access</h3>
      <a
        href={
          "#/load-balancers?namespace=" +
          encodeURIComponent(vm.namespace) +
          "&q=" +
          encodeURIComponent(vm.name)
        }
      >
        View all VM services and port mappings
      </a>
      <div hidden={stage !== "list"}>
        <div className="service-buttons">
          <button
            ref={refreshButton}
            onClick={() => void refresh()}
            disabled={!vm.uid || busy}
          >
            {data && <RefreshCw size={14} aria-hidden />}
            {data || error ? "Refresh access" : "View service access"}
          </button>
          {writable && data && !data.publishReason && (
            <PermissionButton
              namespace={vm.namespace}
              permission="publish"
              ref={publishButton}
              className="primary"
              disabled={busy}
              onClick={() => {
                setEditing(true);
                setNotice("");
              }}
            >
              <Plus size={15} aria-hidden />
              Publish a port
            </PermissionButton>
          )}
        </div>
      </div>
      {busy && <p role="status">Updating service access…</p>}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {notice && <p role="status">{notice}</p>}
      {data && stage === "list" && (
        <>
          {data.endpointWarning && (
            <p className="hint">{data.endpointWarning}</p>
          )}
          {data.publishReason && <p className="hint">{data.publishReason}</p>}
          {!data.services.length && (
            <p className="hint">No {applicationName()} Services for this VM.</p>
          )}
          {data.services.map((row) => (
            <ServiceRow
              key={row.uid}
              vm={vm}
              row={row}
              node={data.node}
              withdraw={
                writable
                  ? () => {
                      setNotice("");
                      setReview({
                        name: row.name,
                        resourceVersion: data.resourceVersion,
                        serviceUID: row.uid,
                        serviceVersion: row.resourceVersion,
                        confirmName: row.name,
                      });
                    }
                  : undefined
              }
            />
          ))}
        </>
      )}
      {editing && data && writable && (
        <div hidden={!!review}>
          <Publish vm={vm} data={data} back={back} review={setReview} />
        </div>
      )}
      {review && writable && (
        <Review
          vm={vm}
          change={review}
          busy={busy}
          back={back}
          save={() => void refresh(review)}
        />
      )}
    </section>
  );
}
