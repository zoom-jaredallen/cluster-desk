import { applicationName } from "./brand";
import { useState } from "react";
import type { WorkspaceEntry } from "./api/generated";
import { deskRequest } from "./desk-profile";
import { workspaces } from "./workspace-host";
import { ArrowLeft } from "lucide-react";

export default function WorkspaceSettings({
  entry,
  name,
  publisher,
  close,
}: {
  entry: WorkspaceEntry;
  name: string;
  publisher: string;
  close: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [intent, choose] = useState("");
  const [candidate, setCandidate] = useState<WorkspaceEntry>();
  const [bundle, setBundle] = useState("");
  const { id, revision, state } = entry;
  const base = workspaces[id];
  const actions: Record<string, string> = {
    install: "Install workspace",
    upgrade: "Upgrade workspace",
    enable: "Enable workspace",
    disable: "Disable workspace",
    remove: "Remove workspace",
    restore: "Restore bundled version",
    rollback: "Roll back to " + entry.previous,
  };
  const send = (action: string, data = "") =>
    deskRequest<WorkspaceEntry>("workspaces", "POST", {
      id,
      revision,
      action,
      bundle: data,
    });
  async function review(file: File) {
    setBusy(true);
    setError("");
    try {
      if (file.size > 1950000)
        throw Error("Select a signed workspace file smaller than 1.95 MB.");
      const data = (await file.text()).trim();
      const checked = await send("review", data);
      setCandidate(checked);
      setBundle(data);
      choose(state === "removed" ? "install" : "upgrade");
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  async function apply() {
    setBusy(true);
    setError("");
    try {
      await send(intent, bundle);
      window.location.reload();
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  }
  const active = state === "bundled" || state === "installed";
  return (
    <section
      className="infra workspace-settings"
      aria-label={name + " workspace"}
    >
      <button onClick={close} disabled={busy}>
        <ArrowLeft size={16} aria-hidden />
        Infrastructure
      </button>
      <h2>{name} workspace</h2>
      <p>
        Changes apply to all {applicationName()} users. Controllers, workloads and
        persistent data stay in place.
      </p>
      <div className="infra-list">
        <article>
          <div>
            <h3>Current version</h3>
            <small>
              {state} {entry.version}
            </small>
          </div>
          <div>
            <h3>Bundled version</h3>
            <small>
              <a href={"/workspaces/" + id + "/manifest.json"} download>
                Manifest {base.version}
              </a>{" "}
              · Host ABI {base.host}
            </small>
          </div>
        </article>
        {state === "blocked" && (
          <p role="alert">
            The installed signature could not be verified. Check the publisher
            key or restore the bundled version.
          </p>
        )}
        {intent ? (
          <article>
            <div>
              <h3>{actions[intent]}?</h3>
              {candidate && (
                <p>
                  Verified {candidate.version} ·{" "}
                  {Math.ceil(candidate.bytes / 1024)} KiB · Host ABI {base.host}
                </p>
              )}
              {candidate && <small>Publisher SHA-256 · {publisher}</small>}
              <p>
                {intent === "rollback"
                  ? "Restore the previous signed workspace for all users. This discards the current update."
                  : intent === "remove"
                    ? "This discards the installed update and hides the workspace. You can restore the bundled version later."
                    : intent === "disable"
                      ? "The installed version stays available for reactivation."
                      : intent === "restore"
                        ? "This replaces any installed update with the version shipped with " + applicationName() + "."
                        : candidate
                          ? "This code will run with each signed-in user’s access."
                          : ""}
              </p>
              <small>
                This tab will reload. Other tabs pick up the change when
                reloaded.
              </small>
            </div>
            <div className="infra-links">
              <button
                disabled={busy}
                onClick={() => {
                  choose("");
                  setCandidate(undefined);
                  setBundle("");
                  setError("");
                }}
              >
                Cancel
              </button>
              <button
                disabled={busy}
                className={
                  intent === "rollback"
                    ? "Restore the previous signed workspace for all users. This discards the current update."
                    : intent === "remove"
                      ? "danger"
                      : "primary"
                }
                onClick={apply}
              >
                {actions[intent]}
              </button>
            </div>
          </article>
        ) : (
          <>
            {(active || state === "removed") && (
              <article>
                <div>
                  <h3>Signed package</h3>
                  {publisher ? (
                    <small>Publisher SHA-256 · {publisher}</small>
                  ) : (
                    <small>
                      Configure a trusted Ed25519 workspace key in the
                      deployment to accept updates.
                    </small>
                  )}
                </div>
                {publisher && (
                  <label>
                    Review package
                    <input
                      type="file"
                      disabled={busy}
                      onChange={(e) => {
                        const f = e.target.files?.[0];
                        e.target.value = "";
                        if (f) void review(f);
                      }}
                    />
                  </label>
                )}
              </article>
            )}
            <article>
              <div>
                <h3>Availability</h3>
                <small>
                  Disabling keeps the current version. Removal discards
                  installed updates.
                </small>
              </div>
              <div className="infra-links">
                {[
                  active ? "disable" : state === "disabled" ? "enable" : "",
                  entry.previous ? "rollback" : "",
                  state !== "bundled" ? "restore" : "",
                  state !== "removed" ? "remove" : "",
                ]
                  .filter(Boolean)
                  .map((action) => (
                    <button
                      key={action}
                      disabled={busy}
                      onClick={() => choose(action)}
                    >
                      {actions[action]}
                    </button>
                  ))}
              </div>
            </article>
          </>
        )}
      </div>
      {busy && <p role="status">Checking workspace…</p>}
      {error && <p role="alert">{error}</p>}
    </section>
  );
}
