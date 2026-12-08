import { useRef, useState } from "react";
import { GitBranch, ExternalLink, ShieldCheck } from "lucide-react";
import type { GitConnection, VMGitChange } from "./api/generated";
import type { VM } from "./model";
import { Drawer } from "./components";
import { useData } from "./use-data";
import "./git-vm.css";

const endpoint = "/api/v1/git/connection";
async function post<T>(url: string, body: unknown, uid?: string): Promise<T> {
  const r = await fetch(url, {
    method: "POST",
    cache: "no-store",
    redirect: "error",
    signal: AbortSignal.timeout(35000),
    headers: {
      "Content-Type": "application/json",
      "X-ClusterDesk-Request": "1",
      ...(uid ? { "X-ClusterDesk-VM-UID": uid } : {}),
    },
    body: JSON.stringify(body),
  }).catch(() => {
    throw Error("Outcome unknown. Check the repository before trying again.");
  });
  if (!r.ok) {
    const e = await r.json().catch(() => ({}));
    throw Error(
      e.message ||
        "Git request failed. Check repository history before retrying.",
    );
  }
  return r.json();
}
export function FluxMark({ owner }: { owner?: string }) {
  if (!owner) return null;
  const title = "Managed by Flux · " + owner;
  return (
    <span
      className="flux-mark"
      role="img"
      aria-label={title}
      title={title}
      tabIndex={0}
    >
      <GitBranch size={15} aria-hidden="true" />
    </span>
  );
}
function Commit({ repository, id }: { repository: string; id: string }) {
  return (
    <p role="status">
      Committed{" "}
      <a
        href={"https://github.com/" + repository + "/commit/" + id}
        target="_blank"
        rel="noreferrer"
      >
        {id.slice(0, 10)} <ExternalLink size={13} />
      </a>
      . Waiting for Flux. Check <a href="#/gitops">GitOps</a> and refresh the
      resource to confirm.
    </p>
  );
}
export function GitSettings() {
  const [rev, refresh] = useState(0),
    { data, error, busy } = useData<GitConnection>(endpoint, rev);
  const token = useRef<HTMLInputElement>(null);
  const [entered, setEntered] = useState(false);
  const [name, setName] = useState(""),
    [saving, save] = useState(false),
    [err, fail] = useState(""),
    [id, done] = useState("");
  if (error || !data)
    return <p role="status">{error || "Reading Git configuration…"}</p>;
  if (!data.enabled)
    return (
      <p>
        Enable Git integration in the deployment and pin the GitHub repository,
        branch, manifest directory and Sealed Secrets public certificate.
      </p>
    );
  async function submit() {
    if (!data || saving || name !== data.repository || !token.current?.value)
      return;
    save(true);
    fail("");
    done("");
    const value = token.current.value;
    token.current.value = "";
    setEntered(false);
    try {
      const result = await post<GitConnection>(endpoint, {
        token: value,
        confirmRepository: name,
      });
      done(result.commit);
      setName("");
      refresh((v) => v + 1);
    } catch (e) {
      fail((e as Error).message);
    } finally {
      save(false);
    }
  }
  return (
    <section className="panel git-settings git-flow">
      <h2>
        <GitBranch size={20} /> GitHub connection
      </h2>
      <p>
        <strong>{data.repository}</strong> · {data.branch}
      </p>
      <p>
        <ShieldCheck size={16} />{" "}
        {data.configured
          ? "Secret mounted. Access is checked on each Git request."
          : "Waiting for a credential."}{" "}
        <button disabled={busy || saving} onClick={() => refresh((v) => v + 1)}>
          Refresh
        </button>
      </p>
      <h3>{data.configured ? "Rotate token" : "Connect GitHub"}</h3>
      <p>
        Use a fine-grained personal access token limited to this repository with
        Contents read and write. Cluster administrators can use this connection
        to commit reviewed VM changes directly to {data.branch}.
      </p>
      <label className="field">
        GitHub personal access token
        <input
          ref={token}
          onChange={(e) => setEntered(!!e.target.value.trim())}
          type="password"
          autoComplete="new-password"
          spellCheck={false}
          disabled={saving}
        />
      </label>
      <p>
        Cluster Desk uses the token to commit its encrypted SealedSecret at{" "}
        <code>{data.path}</code>. Flux applies it. The controller creates a
        Kubernetes Secret in <strong>{data.namespace}</strong>. Protect access
        to that Secret and the application pod. Revoke the old token in GitHub
        after verifying rotation.
      </p>
      <label className="field">
        Type {data.repository} to confirm
        <input
          autoComplete="off"
          value={name}
          disabled={saving}
          onChange={(e) => setName(e.target.value)}
        />
      </label>
      {err && (
        <p role="alert" className="error">
          {err}
        </p>
      )}
      {id && <Commit repository={data.repository} id={id} />}
      <button
        className="primary"
        disabled={saving || !entered || name !== data.repository}
        onClick={() => void submit()}
      >
        {saving ? "Sealing and committing…" : "Save as SealedSecret"}
      </button>
    </section>
  );
}
type Action = "start" | "stop" | "delete";
export function GitReview({
  vm,
  initial,
  close,
  admin,
}: {
  vm: VM;
  initial: Action;
  close: () => void;
  admin: boolean;
}) {
  const [action, setAction] = useState(initial),
    [file, setFile] = useState("apps/" + vm.namespace + "/virtualmachine.yaml"),
    [name, confirm] = useState("");
  const [review, setReview] = useState<VMGitChange>(),
    [err, fail] = useState(""),
    [busy, setBusy] = useState(false);
  const sending = useRef(false);
  const { data, error } = useData<GitConnection>(admin ? endpoint : "", 0);
  const needsStop = action === "delete" && !!vm.instanceUID;
  const committed = !!review?.commit;
  const url =
    "/api/v1/namespaces/" +
    encodeURIComponent(vm.namespace) +
    "/vms/" +
    encodeURIComponent(vm.name) +
    "/git-change";
  async function submit() {
    if (
      sending.current ||
      committed ||
      !file ||
      needsStop ||
      (review && name !== vm.name)
    )
      return;
    sending.current = true;
    setBusy(true);
    fail("");
    try {
      setReview(
        await post<VMGitChange>(
          url,
          {
            action,
            file,
            ...(review ? { review: review.review, confirmName: name } : {}),
          },
          vm.uid,
        ),
      );
    } catch (e) {
      setReview(undefined);
      fail((e as Error).message);
    } finally {
      confirm("");
      sending.current = false;
      setBusy(false);
    }
  }
  const dismiss = () => {
    if (!sending.current) close();
  };
  return (
    <Drawer
      title={
        action === "delete"
          ? "Remove VM through Flux"
          : action === "stop"
            ? "Stop VM through Flux"
            : "Start VM through Flux"
      }
      onClose={dismiss}
      footer={
        <>
          <button disabled={busy} onClick={dismiss}>
            {committed ? "Close" : "Cancel"}
          </button>
          {admin && needsStop && (
            <button onClick={() => setAction("stop")}>
              Review stop in Git
            </button>
          )}
          {admin && !needsStop && data?.configured && !committed && (
            <button
              className={
                review && action === "delete" ? "vm-delete-confirm" : "primary"
              }
              disabled={busy || !file || (!!review && name !== vm.name)}
              onClick={() => void submit()}
            >
              {busy
                ? "Checking…"
                : review
                  ? "Commit to " + review.branch
                  : "Review Git change"}
            </button>
          )}
        </>
      }
    >
      <div className="git-flow">
        <h3>
          {vm.namespace}/{vm.name}
        </h3>
        <p>
          <FluxMark owner={vm.fluxOwner} /> Flux · {vm.fluxOwner}
        </p>
        {!admin ? (
          <p>Ask a cluster administrator to change this VM in Git.</p>
        ) : needsStop ? (
          <p>
            Stop this guest in Git first. Wait for the instance to disappear,
            then open a separate removal review.
          </p>
        ) : committed && review ? (
          <Commit repository={review.repository} id={review.commit} />
        ) : (
          <>
            <p>
              {action === "delete"
                ? "Remove the VM reference from Kustomize. Flux will prune the VM. Its source file stays in Git. Verify backups and check any DNS, Services and other dependents."
                : action === "stop"
                  ? "Set the run strategy to Halted. Flux will stop the guest. Unsaved work may be lost. Pending disk uploads remain separate."
                  : "Set the run strategy to Always. Flux will start the guest when its disks are ready and keep it running."}
            </p>
            {error ? (
              <p role="alert">{error}</p>
            ) : !data ? (
              <p>Checking Git connection…</p>
            ) : !data.configured ? (
              <p>
                Set up the sealed token in{" "}
                <a href="#/settings?section=git" onClick={dismiss}>
                  Settings → Git
                </a>{" "}
                and wait for Flux to apply it.
              </p>
            ) : (
              <>
                <p>
                  <strong>{data.repository}</strong> · {data.branch}
                </p>
                <label className="field">
                  VM manifest relative to the Flux root
                  <input
                    value={file}
                    disabled={busy}
                    onChange={(e) => {
                      setFile(e.target.value);
                      setReview(undefined);
                      confirm("");
                      fail("");
                    }}
                  />
                </label>
                {err && (
                  <p className="error" role="alert">
                    {err}
                  </p>
                )}
                {review && (
                  <>
                    <section className="git-diff">
                      <small>Direct commit · {review.base.slice(0, 10)}</small>
                      <strong>{review.path}</strong>
                      <del>{review.before}</del>
                      <ins>{review.after}</ins>
                    </section>
                    {action === "delete" && (
                      <p>
                        Independent storage to keep ·{" "}
                        {review.disks.join(", ") ||
                          "No persistent disk references found"}
                        . Flux pruning can remove other dependents. Recheck
                        ownership before committing.
                      </p>
                    )}
                    <label className="field">
                      Type {vm.name} to confirm
                      <input
                        aria-label="Confirm VM name"
                        value={name}
                        disabled={busy}
                        autoComplete="off"
                        onChange={(e) => confirm(e.target.value)}
                      />
                    </label>
                  </>
                )}
              </>
            )}
          </>
        )}
      </div>
    </Drawer>
  );
}
