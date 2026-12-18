import { applicationName } from "./brand";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import {
  Check,
  Copy,
  Download,
  KeyRound,
  Plus,
  Upload,
  RefreshCw,
  Monitor,
} from "lucide-react";
import type { SSHKey, SSHAccess, SSHLibrary, VM } from "./api/generated";
import { Drawer, Pair, Badge, PageActions, NameList } from "./components";
import { NamespaceField } from "./access";
import { validNamespace, arch } from "./model";
import { useData } from "./use-data";
import { RowTable, useRows } from "./resource-table";
import { inspectPublic } from "./ssh-format";
import "./ssh-keys.css";

type Mode = "Generated" | "Imported";
const message = (e: unknown) =>
  e instanceof Error ? e.message : "Request failed";
const base = (ns: string) => "/api/v1/namespaces/" + encodeURIComponent(ns);
const library = (ns: string) =>
  "/api/v1/ssh-keys?namespace=" + encodeURIComponent(ns);
const short = (fp: string) => fp.slice(7, 17) + "…" + fp.slice(-6);
const fileName = (name: string) =>
  name.replace(/[^a-zA-Z0-9_-]+/g, "-") || "clusterdesk";
async function request<T>(
  url: string,
  method: string,
  body?: unknown,
  uid?: string,
  signal?: AbortSignal,
): Promise<T> {
  const response = await fetch(url, {
    method,
    signal,
    cache: "no-store",
    headers: {
      "Content-Type": "application/json",
      "X-ClusterDesk-Request": "1",
      ...(uid ? { "X-ClusterDesk-VM-UID": uid } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  });
  if (!response.ok) {
    const detail = await response.json().catch(() => ({}));
    throw Error(
      detail.message ||
        detail.error?.message ||
        "Request failed (" + response.status + ")",
    );
  }
  return response.status === 204 ? (undefined as T) : response.json();
}
function download(name: string, text: string) {
  const link = document.createElement("a"),
    url = URL.createObjectURL(
      new Blob([text], { type: "application/octet-stream" }),
    );
  link.href = url;
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 30000);
}
function CopyValue({ value, label }: { value: string; label: string }) {
  const [msg, set] = useState("");
  return (
    <div className="ssh-copy">
      <code>{value}</code>
      <button
        type="button"
        title={"Copy " + label}
        aria-label={"Copy " + label}
        onClick={async () => {
          try {
            await navigator.clipboard.writeText(value);
            set("Copied");
          } catch {
            set("Select the text to copy manually.");
          }
        }}
      >
        <Copy size={15} />
      </button>
      <small role="status">{msg}</small>
    </div>
  );
}
function KeyName({ item }: { item: SSHKey }) {
  const seed = Array.from(item.fingerprint.slice(7), (x) => x.charCodeAt(0));
  return (
    <span className="ssh-name">
      <svg aria-hidden="true" viewBox="-1 -1 7 7">
        {Array.from({ length: 25 }, (_, i) => {
          const x = i % 5,
            y = Math.floor(i / 5);
          return seed[y * 3 + Math.min(x, 4 - x)] % 2 ? (
            <rect key={i} x={x} y={y} width="1" height="1" />
          ) : null;
        })}
      </svg>
      <span>
        <strong>{item.name}</strong>
        <small>
          {item.algorithm.replace(/^ssh-/, "")} · {item.source}
        </small>
      </span>
    </span>
  );
}
function Actions({
  start,
  disabled = false,
}: {
  start: (m: Mode) => void;
  disabled?: boolean;
}) {
  return (
    <div className="ssh-actions">
      <button
        type="button"
        disabled={disabled}
        onClick={() => start("Imported")}
      >
        <Upload size={16} /> Import key
      </button>
      <button
        type="button"
        disabled={disabled}
        className="primary"
        onClick={() => start("Generated")}
      >
        <Plus size={16} /> Create key
      </button>
    </div>
  );
}
function ExportKey({
  item,
  close,
  assign,
}: {
  item: SSHKey;
  close: () => void;
  assign?: () => void;
}) {
  return (
    <Drawer
      title="Public key details"
      onClose={close}
      footer={
        <>
          {assign && <button onClick={assign}>Assign to VM</button>}
          <button
            className="primary"
            onClick={() =>
              download(fileName(item.name) + ".pub", item.publicKey + "\n")
            }
          >
            <Download size={16} /> Download .pub
          </button>
        </>
      }
    >
      <div className="ssh-stack">
        <KeyName item={item} />
        <Pair name="Namespace">{item.namespace}</Pair>
        <Pair name="Added">{new Date(item.added).toLocaleString()}</Pair>
        <h3>SHA256 fingerprint</h3>
        <CopyValue label="fingerprint" value={item.fingerprint} />
        <h3>OpenSSH public key</h3>
        <CopyValue label="public key" value={item.publicKey} />
        {!!item.assignments.length && (
          <div>
            Managed VMs ·{" "}
            <NameList items={item.assignments} label="assignments" />
          </div>
        )}
        {!!item.firstBoot.length && (
          <div>
            First-boot copies ·{" "}
            <NameList items={item.firstBoot} label="copies" />
          </div>
        )}
        <p className="ssh-info">
          Only the public key can be exported. If you lose a private key, create
          a replacement and verify access before removing the old key.
        </p>
      </div>
    </Drawer>
  );
}
function AddKey({
  mode,
  namespace,
  allowed,
  fixed = false,
  close,
  saved,
}: {
  mode: Mode;
  namespace: string;
  allowed?: string[];
  fixed?: boolean;
  close: () => void;
  saved: (k: SSHKey) => void;
}) {
  const gen = mode === "Generated";
  const [ns, setNS] = useState(namespace || allowed?.[0] || "default"),
    [name, setName] = useState(""),
    [pass, setPass] = useState(""),
    [repeat, setRepeat] = useState(""),
    [raw, setRaw] = useState(""),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [downloaded, setDownloaded] = useState(false),
    [ack, setAck] = useState(false);
  const [key, setKey] = useState<{ publicKey: string; fingerprint: string }>();
  const secret = useRef(""),
    worker = useRef<Worker | null>(null),
    sequence = useRef(0);
  useEffect(
    () => () => {
      worker.current?.terminate();
      secret.current = "";
    },
    [],
  );
  async function inspect(input: string) {
    const id = ++sequence.current;
    setKey(undefined);
    setError("");
    setRaw(/PRIVATE KEY/i.test(input) ? "" : input.slice(0, 8192));
    if (!input) return;
    try {
      const result = await inspectPublic(input);
      if (id === sequence.current) setKey(result);
    } catch (e) {
      if (id === sequence.current) setError(message(e));
    }
  }
  function generate() {
    setError("");
    setBusy(true);
    try {
      const w = new Worker("/ssh-worker.js");
      worker.current = w;
      const finish = () => {
        w.terminate();
        worker.current = null;
        setBusy(false);
        setPass("");
        setRepeat("");
      };
      const fail = () => {
        finish();
        setError(
          "Local generation failed. Check the secure connection and browser WebAssembly support.",
        );
      };
      w.onerror = fail;
      w.onmessage = ({ data }) => {
        if (!data?.encrypted) return fail();
        secret.current = data.encrypted;
        setKey({ publicKey: data.publicKey, fingerprint: data.fingerprint });
        finish();
      };
      w.postMessage(pass);
    } catch (e) {
      setBusy(false);
      setError(message(e));
    }
  }
  async function save() {
    if (!key || (gen && (!ack || !downloaded))) return;
    setBusy(true);
    setError("");
    try {
      const k = await request<SSHKey>(base(ns) + "/ssh-keys", "POST", {
        name: name.trim(),
        source: mode,
        publicKey: key.publicKey,
      });
      saved(k);
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  }
  const handoff = gen && !!key;
  const canSave = !!name.trim() && !!ns && validNamespace(ns) && !busy;
  const secure = window.isSecureContext && !!crypto.subtle;
  function dismiss() {
    if (
      !busy &&
      (!handoff ||
        window.confirm(
          "Discard this unsaved public key? The private download cannot be reopened.",
        ))
    )
      close();
  }
  return createPortal(
    <Drawer
      title={
        handoff
          ? "Save your private key"
          : gen
            ? "Create SSH key"
            : "Import public key"
      }
      onClose={dismiss}
      footer={
        <>
          <button type="button" disabled={busy} onClick={dismiss}>
            Cancel
          </button>
          {gen && !handoff ? (
            <button
              type="button"
              className="primary"
              disabled={
                !secure ||
                !canSave ||
                pass.length < 12 ||
                pass !== repeat ||
                new TextEncoder().encode(pass).length > 512
              }
              onClick={generate}
            >
              {busy ? "Generating…" : "Generate locally"}
            </button>
          ) : (
            <button
              type="button"
              className="primary"
              disabled={!canSave || !key || (gen && !ack)}
              onClick={save}
            >
              {busy ? "Saving…" : gen ? "Save public key" : "Import key"}
            </button>
          )}
        </>
      }
    >
      <div className="ssh-stack">
        <label className="field">
          Key name
          <input
            maxLength={96}
            value={name}
            disabled={busy}
            placeholder="e.g. Travel laptop"
            onChange={(e) => setName(e.target.value)}
          />
        </label>
        <NamespaceField
          value={ns}
          onChange={setNS}
          allowed={allowed}
          disabled={busy || fixed || handoff}
        />
        {!secure && (
          <p role="alert">Use HTTPS or localhost for browser cryptography.</p>
        )}
        {handoff ? (
          <>
            <p className="ssh-warn">
              Download the encrypted OpenSSH private file once on this device.
              Keep it and the passphrase safe. {applicationName()} cannot recover
              either.
            </p>
            <button
              type="button"
              disabled={downloaded}
              onClick={() => {
                if (!secret.current) return;
                download(fileName(name) + "-ed25519", secret.current);
                secret.current = "";
                setDownloaded(true);
              }}
            >
              <Download size={16} />
              {downloaded ? "Download requested" : "Download private key"}
            </button>
            <label className="ssh-check">
              <input
                type="checkbox"
                disabled={!downloaded}
                checked={ack}
                onChange={(e) => setAck(e.target.checked)}
              />
              I saved the private file. Only the public key will be available
              later.
            </label>
          </>
        ) : gen ? (
          <>
            <Pair name="Key type">Ed25519</Pair>
            {["Passphrase", "Confirm passphrase"].map((label, i) => (
              <label className="field" key={label}>
                {label}
                <input
                  type="password"
                  disabled={busy}
                  autoComplete="new-password"
                  maxLength={128}
                  value={i ? repeat : pass}
                  onChange={(e) => (i ? setRepeat : setPass)(e.target.value)}
                />
              </label>
            ))}
            <small>
              Use at least 12 characters.
              {repeat && repeat !== pass ? " The passphrases differ." : ""}
            </small>
            <p className="ssh-info">
              Your browser generates and encrypts the key locally. Only the
              public key is sent to {applicationName()}.
            </p>
          </>
        ) : (
          <>
            <label className="field">
              Public key file
              <input
                type="file"
                accept=".pub"
                disabled={busy}
                onChange={async (e) => {
                  const f = e.target.files?.[0];
                  await inspect("");
                  if (!f) return;
                  if (f.size > 8192) {
                    setError("Choose a .pub file up to 8 KiB.");
                    return;
                  }
                  try {
                    await inspect(await f.text());
                  } catch {
                    setError("Could not read this file.");
                  }
                }}
              />
            </label>
            <label className="field">
              Or paste an OpenSSH public key
              <textarea
                rows={4}
                value={raw}
                disabled={busy}
                spellCheck={false}
                autoComplete="off"
                placeholder="ssh-ed25519 …"
                onChange={(e) => void inspect(e.target.value)}
              />
            </label>
            <small>
              One public key only. Comments are discarded. Never paste a private
              key.
            </small>
          </>
        )}
        {key && (
          <>
            <h3>SHA256 fingerprint</h3>
            <CopyValue label="fingerprint" value={key.fingerprint} />
          </>
        )}
        {error && (
          <p role="alert" className="error">
            {error}
          </p>
        )}
      </div>
    </Drawer>,
    document.body,
  );
}

export function BootReview({ value }: { value: string }) {
  const [fp, set] = useState("");
  useEffect(() => {
    let current = true;
    set("");
    inspectPublic(value)
      .then((k) => {
        if (current) set(k.fingerprint);
      })
      .catch(() => {});
    return () => {
      current = false;
    };
  }, [value]);
  return (
    <Pair name="First-boot key">
      <span style={{ overflowWrap: "anywhere" }}>
        Image default account
        <br />
        <code>{fp || value.trim().split(/\s+/).slice(0, 2).join(" ")}</code>
      </span>
    </Pair>
  );
}
export function BootKeys({
  namespace,
  value,
  choose,
}: {
  namespace: string;
  value: string;
  choose: (s: string) => void;
}) {
  const [rev, refresh] = useState(0),
    [mode, start] = useState<Mode>();
  const { data, error } = useData<SSHLibrary>(
    namespace && validNamespace(namespace) ? library(namespace) : "",
    rev,
  );
  const selected = data?.items.find((k) => k.publicKey === value);
  return (
    <div className="ssh-stack">
      <div className="ssh-bar">
        <h3>SSH access</h3>
        <Actions start={start} />
      </div>
      <label className="field">
        Saved public key
        <select
          value={selected?.fingerprint || ""}
          onChange={(e) =>
            choose(
              data?.items.find((k) => k.fingerprint === e.target.value)
                ?.publicKey || "",
            )
          }
        >
          <option value="">Use manual entry or skip</option>
          {data?.items.map((k) => (
            <option key={k.fingerprint} value={k.fingerprint}>
              {k.name} · {short(k.fingerprint)}
            </option>
          ))}
        </select>
      </label>
      {error && (
        <p role="status">
          Library unavailable. {error} Manual entry is still available.
        </p>
      )}
      {selected && (
        <CopyValue label="fingerprint" value={selected.fingerprint} />
      )}
      <small>
        Cloud-init copies the public key to the image’s default account on first
        boot. Later library changes do not update this copy.
      </small>
      {mode && (
        <AddKey
          mode={mode}
          namespace={namespace}
          fixed
          close={() => start(undefined)}
          saved={(k) => {
            choose(k.publicKey);
            refresh((v) => v + 1);
            start(undefined);
          }}
        />
      )}
    </div>
  );
}

function AccessEditor({
  vm,
  initial,
  writable,
  done,
  close,
}: {
  vm: VM;
  initial?: SSHKey;
  writable: boolean;
  done: () => void;
  close: () => void;
}) {
  const url =
    base(vm.namespace) + "/vms/" + encodeURIComponent(vm.name) + "/ssh-access";
  const [rev, refresh] = useState(0),
    [access, setAccess] = useState<SSHAccess>(),
    [account, setAccount] = useState(""),
    [chosen, setChosen] = useState<string[]>([]),
    [confirmed, confirm] = useState(false),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [notice, setNotice] = useState(""),
    [detail, inspect] = useState<SSHKey>(),
    [filter, search] = useState("");
  const { data, error: libraryError } = useData<SSHLibrary>(
    library(vm.namespace),
    rev,
  );
  useEffect(() => {
    const control = new AbortController();
    setAccess(undefined);
    confirm(false);
    setError("");
    request<SSHAccess>(url, "GET", undefined, vm.uid, control.signal)
      .then((a) => {
        if (control.signal.aborted) return;
        setAccess(a);
        setAccount(a.account);
        setChosen([
          ...new Set([
            ...a.fingerprints,
            ...(initial && rev === 0 ? [initial.fingerprint] : []),
          ]),
        ]);
      })
      .catch((e) => {
        if (!control.signal.aborted) setError(message(e));
      });
    return () => control.abort();
  }, [url, vm.uid, rev, initial]);
  const items = data?.items || [],
    missing = chosen.filter((fp) => !items.some((k) => k.fingerprint === fp));
  const removing =
    access?.fingerprints.filter((fp) => !chosen.includes(fp)) || [];
  const changed =
    !!access &&
    (removing.length > 0 ||
      chosen.some((fp) => !access.fingerprints.includes(fp)));
  const enabled = writable && !!access && !access.blocked && !busy;
  async function save() {
    if (!access || !enabled || !confirmed) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await request(
        url,
        "PATCH",
        {
          version: access.version,
          revision: access.revision,
          account,
          fingerprints: chosen,
          confirmed,
        },
        vm.uid,
      );
      setNotice(
        "Configuration saved. No restart was requested. Verify delivery and SSH access independently.",
      );
      done();
      refresh((v) => v + 1);
    } catch (e) {
      setError(message(e));
      confirm(false);
    } finally {
      setBusy(false);
    }
  }
  return (
    <Drawer
      title="SSH access"
      onClose={() => {
        if (!busy) close();
      }}
      footer={
        <>
          <button disabled={busy} onClick={close}>
            Close
          </button>
          {writable && (
            <button
              className="primary"
              disabled={
                !enabled ||
                !confirmed ||
                !changed ||
                !!missing.length ||
                !chosen.length ||
                chosen.length > 32 ||
                !/^[a-z_][a-z0-9_-]{0,31}$/.test(account)
              }
              onClick={save}
            >
              {busy ? "Saving…" : "Save assignment"}
            </button>
          )}
        </>
      }
    >
      <div className="ssh-stack">
        <div className="ssh-bar">
          <strong>{vm.name}</strong>
          <Badge value={vm.guestArch} />
          <button
            disabled={busy}
            title="Reload and discard unsaved choices"
            onClick={() => refresh((v) => v + 1)}
          >
            <RefreshCw size={15} /> Refresh
          </button>
        </div>
        <small>
          {vm.namespace} · {vm.status}
        </small>
        {notice && (
          <p role="status" className="ssh-info">
            {notice}
          </p>
        )}
        {(error || libraryError) && (
          <p role="alert" className="error">
            {error || libraryError}
          </p>
        )}
        {!access && !error && (
          <p role="status">Checking guest compatibility…</p>
        )}
        {access && (
          <>
            <Pair name="QEMU guest agent">{access.agent}</Pair>
            <Pair name="SSH login">Unverified</Pair>
            {access.blocked ? (
              <p className="ssh-warn">{access.blocked}</p>
            ) : (
              <p className="ssh-info">{access.delivery}</p>
            )}
            {access.firstBoot && (
              <>
                <h3>First-boot fingerprint</h3>
                <CopyValue
                  label="first-boot fingerprint"
                  value={access.firstBoot}
                />
                <small>
                  This records the original cloud-init selection. It does not
                  establish current guest access.
                </small>
              </>
            )}
            <label className="field">
              Existing Linux account
              <input
                value={account}
                disabled={!enabled || !!access.account}
                placeholder="e.g. ubuntu"
                maxLength={32}
                onChange={(e) => {
                  setAccount(e.target.value);
                  confirm(false);
                }}
              />
            </label>
            <h3>Managed public keys</h3>
            <small>
              Select the complete set for this account. Clear a selection to
              remove its assignment. Keep at least one replacement key.
            </small>
            <input
              type="search"
              aria-label="Filter public keys"
              placeholder="Search names or fingerprints"
              value={filter}
              onChange={(e) => search(e.target.value)}
            />
            {items
              .filter((k) =>
                (k.name + " " + k.fingerprint)
                  .toLowerCase()
                  .includes(filter.toLowerCase()),
              )
              .map((k) => (
                <div className="ssh-choice" key={k.fingerprint}>
                  <label className="ssh-check">
                    <input
                      type="checkbox"
                      disabled={!enabled}
                      checked={chosen.includes(k.fingerprint)}
                      onChange={(e) => {
                        setChosen(
                          e.target.checked
                            ? [...chosen, k.fingerprint]
                            : chosen.filter((f) => f !== k.fingerprint),
                        );
                        confirm(false);
                      }}
                    />
                    <KeyName item={k} />
                  </label>
                  <button className="text" onClick={() => inspect(k)}>
                    {short(k.fingerprint)} ·{" "}
                    {access.fingerprints.includes(k.fingerprint)
                      ? "Assigned"
                      : "Details"}
                  </button>
                </div>
              ))}
            {!items.length && data && (
              <p>
                Create or import a key in the SSH key library for {vm.namespace}
                .
              </p>
            )}
            {missing.map((fp) => (
              <p key={fp} className="ssh-warn">
                Missing library entry · {fp}. Restore the public key or
                explicitly remove it.{" "}
                <button
                  disabled={!enabled}
                  onClick={() => {
                    setChosen(chosen.filter((f) => f !== fp));
                    confirm(false);
                  }}
                >
                  Remove from selection
                </button>
              </p>
            ))}
            {enabled && changed && (
              <>
                <h3>Review changes for {account || "the guest account"}</h3>
                {items
                  .filter(
                    (k) =>
                      chosen.includes(k.fingerprint) ||
                      removing.includes(k.fingerprint),
                  )
                  .map((k) => (
                    <Pair
                      key={k.fingerprint}
                      name={
                        removing.includes(k.fingerprint)
                          ? "Remove"
                          : access.fingerprints.includes(k.fingerprint)
                            ? "Keep"
                            : "Add"
                      }
                    >
                      {k.name} · {short(k.fingerprint)}
                    </Pair>
                  ))}
                <p className="ssh-warn">
                  The agent can replace this account’s authorised keys file,
                  including manually installed and first-boot keys. Preserve
                  every key you need. Removal may take time and independent
                  copies may remain.
                </p>
                <label className="ssh-check">
                  <input
                    type="checkbox"
                    checked={confirmed}
                    onChange={(e) => confirm(e.target.checked)}
                  />
                  I verified this Linux account supports guest agent key
                  delivery, reviewed the full set and have another way to sign
                  in.
                </label>
              </>
            )}
            <small>
              Use the VM’s existing network route and your saved private file.
              Assignment does not expose a port or test a login.
            </small>
          </>
        )}
        {detail && <ExportKey item={detail} close={() => inspect(undefined)} />}
      </div>
    </Drawer>
  );
}
export function VMKeys({ vm, writable }: { vm: VM; writable: boolean }) {
  const [open, set] = useState(false);
  return (
    <>
      <button className="ssh-open" disabled={!vm.uid} onClick={() => set(true)}>
        <KeyRound size={16} /> SSH access
      </button>
      {open && (
        <AccessEditor
          vm={vm}
          writable={writable}
          done={() => {}}
          close={() => set(false)}
        />
      )}
    </>
  );
}

export function KeyLibrary({
  namespace,
  allowed,
  writable,
  vms,
  revision,
}: {
  namespace: string;
  allowed?: string[];
  writable: boolean;
  vms: VM[];
  revision: number;
}) {
  const [rev, refresh] = useState(0),
    [mode, start] = useState<Mode>(),
    [item, inspect] = useState<SSHKey>(),
    [assign, setAssign] = useState<SSHKey>(),
    [vm, target] = useState<VM>(),
    [notice, setNotice] = useState("");
  const { data, error, busy } = useData<SSHLibrary>(
    library(namespace) + "&usage=true",
    revision + rev,
  );
  const candidates = vms.filter(
    (v) => v.namespace === assign?.namespace && !!v.uid,
  );
  const can = (ns: string) => writable && (!allowed || allowed.includes(ns));
  function pick(k: SSHKey) {
    inspect(undefined);
    setAssign(k);
  }
  const view = useRows({
    name: "SSH keys",
    rows: data?.items || [],
    initialSize: 10,
    placeholder: "Search keys, fingerprints or VMs…",
    extra: (k) => [k.algorithm, k.source, ...k.assignments, ...k.firstBoot],
    facets: [
      {
        key: "source",
        label: "Key source",
        all: "All sources",
        value: (k) => k.source,
      },
      {
        key: "usage",
        label: "Assignment",
        all: "All assignments",
        value: (k) =>
          k.assignments.length ? "Assigned" : "No managed assignment",
      },
    ],
    columns: [
      {
        key: "name",
        label: "Key name",
        value: (k) => k.name,
        render: (k) => (
          <button className="text" onClick={() => inspect(k)}>
            <KeyName item={k} />
          </button>
        ),
      },
      { key: "namespace", label: "Namespace", value: (k) => k.namespace },
      {
        key: "fingerprint",
        label: "Fingerprint",
        value: (k) => k.fingerprint,
        render: (k) => (
          <button
            className="text"
            title={k.fingerprint}
            onClick={() => inspect(k)}
          >
            <code>{short(k.fingerprint)}</code>
          </button>
        ),
      },
      {
        key: "usageCount",
        label: "Virtual machines",
        value: (k) => k.assignments.length,
        render: (k) => (
          <span>
            {k.assignments.length} managed
            {!!k.firstBoot.length && (
              <small>{k.firstBoot.length} first boot</small>
            )}
          </span>
        ),
      },
      {
        key: "added",
        label: "Added",
        value: (k) => k.added,
        render: (k) => new Date(k.added).toLocaleDateString(),
      },
      {
        key: "actions",
        label: "Actions",
        value: () => "",
        render: (k) => (
          <div className="ssh-actions">
            <button
              className="text"
              disabled={!can(k.namespace)}
              onClick={() => pick(k)}
            >
              Assign
            </button>
            <button
              aria-label={"Export " + k.name}
              title="Export public key"
              onClick={() => inspect(k)}
            >
              <Download size={16} />
            </button>
          </div>
        ),
      },
    ],
  });
  return (
    <section className="ssh-library">
      {writable && (
        <PageActions>
          <Actions start={start} />
        </PageActions>
      )}
      {busy && !data && <p role="status">Reading public keys…</p>}
      {notice && (
        <p role="status" className="notice">
          {notice}
        </p>
      )}
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {data?.warnings.map((w) => (
        <p key={w} className="ssh-warn">
          {w}
        </p>
      ))}
      {data && (
        <div className="panel">
          <RowTable
            view={view}
            rowKey={(k) => k.namespace + k.fingerprint}
            empty={
              writable
                ? "No public keys in this scope. Create a key or import a .pub file."
                : "No public keys in this scope."
            }
          />
        </div>
      )}
      <p className="hint">
        Only public keys are stored. Managed assignments and original first-boot
        selections do not prove current guest access.
      </p>
      {mode && (
        <AddKey
          mode={mode}
          namespace={namespace}
          allowed={allowed}
          close={() => start(undefined)}
          saved={(k) => {
            start(undefined);
            setNotice(k.name + " saved in " + k.namespace + ".");
            refresh((v) => v + 1);
          }}
        />
      )}
      {item && (
        <ExportKey
          item={item}
          close={() => inspect(undefined)}
          assign={can(item.namespace) ? () => pick(item) : undefined}
        />
      )}
      {assign && !vm && (
        <Drawer title="Assign SSH key" onClose={() => setAssign(undefined)}>
          <div className="ssh-stack">
            <KeyName item={assign} />
            <CopyValue label="fingerprint" value={assign.fingerprint} />
            <h3>Choose a VM in {assign.namespace}</h3>
            <small>
              Review compatibility and the full account key set before saving.
            </small>
            {candidates.map((v) => (
              <button
                className="ssh-target"
                key={v.uid}
                onClick={() => target(v)}
              >
                <Monitor size={16} />
                {v.name} · {arch(v.guestArch)} · {v.status}
                {assign.assignments.includes(v.name) && <Check size={16} />}
              </button>
            ))}
            {!candidates.length && <p>No visible VMs in this namespace.</p>}
          </div>
        </Drawer>
      )}
      {assign && vm && (
        <AccessEditor
          vm={vm}
          initial={assign}
          writable={can(vm.namespace)}
          close={() => {
            target(undefined);
            setAssign(undefined);
          }}
          done={() => refresh((v) => v + 1)}
        />
      )}
    </section>
  );
}
