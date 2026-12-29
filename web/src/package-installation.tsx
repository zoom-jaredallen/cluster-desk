import { useEffect, useEffectEvent, useState } from "react";
import {
  CircleAlert,
  CircleCheck,
  LoaderCircle,
  ShieldCheck,
} from "lucide-react";
import type {
  PackageInstallation,
  PackageInstallRequest,
} from "./api/generated";

const endpoint = "/api/v1/catalog/cert-manager/installation";

export function PackageSetup({
  initial,
  sending,
  setSending,
  open,
  refresh,
  refreshCatalog,
}: {
  initial: PackageInstallation;
  sending: boolean;
  setSending: (sending: boolean) => void;
  open?: () => void;
  refresh: () => void;
  refreshCatalog?: () => void;
}) {
  const [job, setJob] = useState(initial);
  const completed = useEffectEvent(() => refreshCatalog?.());
  const [events, setEvents] = useState<string[]>([]);
  useEffect(() => {
    if (job.state !== "running" || !job.message) return;
    setEvents((items) =>
      items.at(-1) === job.message ? items : [...items.slice(-11), job.message],
    );
  }, [job.state, job.message]);
  const action = initial.action;
  const removing = action === "remove";
  const initialInstall = !action;
  const confirm = removing ? "remove cert-manager" : "cert-manager";
  const verb = {
    install: "Install",
    upgrade: "Upgrade",
    rollback: "Roll back",
    remove: "Remove",
  }[action ?? "install"];
  const noun = {
    install: "installation",
    upgrade: "upgrade",
    rollback: "rollback",
    remove: "removal",
  }[action ?? "install"];
  const progress = {
    install: "Installing",
    upgrade: "Upgrading",
    rollback: "Rolling back",
    remove: "Removing",
  }[action ?? "install"];
  const [name, setName] = useState("");
  const [approved, setApproved] = useState(false);
  const [problem, setProblem] = useState("");
  const [expired, setExpired] = useState(false);
  useEffect(() => {
    if (!job.expiresAt || job.state !== "review") return;
    const timer = window.setTimeout(
      () => setExpired(true),
      Math.max(0, Date.parse(job.expiresAt) - Date.now()),
    );
    return () => window.clearTimeout(timer);
  }, [job.expiresAt, job.state]);

  // The server owns the job. Closing or hiding the drawer stops observation,
  // never an accepted Helm operation. Do not retry a POST after a lost response.
  useEffect(() => {
    if (job.state !== "running" || !job.id || problem) return;
    const controller = new AbortController();
    let timer: number | undefined;
    let busy = false;
    async function check() {
      if (busy || document.hidden || controller.signal.aborted) return;
      window.clearTimeout(timer);
      busy = true;
      try {
        const response = await fetch(endpoint, {
          cache: "no-store",
          credentials: "same-origin",
          signal: AbortSignal.any([
            controller.signal,
            AbortSignal.timeout(12000),
          ]),
        });
        if (!response.ok) throw new Error();
        const next: PackageInstallation = await response.json();
        if (next.id !== job.id || next.action !== action) throw new Error();
        if (controller.signal.aborted) return;
        setJob(next);
        if (next.state === "ready") completed();
        if (next.state === "running") timer = window.setTimeout(check, 2000);
      } catch {
        if (!controller.signal.aborted)
          setProblem(
            "Progress unavailable. Check the live release before starting another change.",
          );
      } finally {
        busy = false;
      }
    }
    void check();
    document.addEventListener("visibilitychange", check);
    return () => {
      controller.abort();
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", check);
    };
  }, [job.id, job.state, problem, action]);

  async function install() {
    if (
      !job.review ||
      sending ||
      expired ||
      !approved ||
      (!initialInstall && name !== confirm)
    )
      return;
    setSending(true);
    const request: PackageInstallRequest = {
      action,
      review: job.review,
      confirmName: initialInstall ? confirm : name,
      approveClusterScope: approved,
    };
    try {
      const response = await fetch(endpoint, {
        method: "POST",
        credentials: "same-origin",
        headers: {
          "Content-Type": "application/json",
          "X-ClusterDesk-Request": "1",
        },
        body: JSON.stringify(request),
        signal: AbortSignal.timeout(35000),
      });
      if (response.status !== 202) {
        setProblem(
          response.status === 409
            ? "This review is no longer current. Check the live plan again."
            : response.status === 403
              ? "This session cannot make that change."
              : "The change could not be confirmed. Check the live plan before retrying.",
        );
        return;
      }
      const result: PackageInstallation = await response.json();
      if (!result.id || result.state !== "running" || result.action !== action)
        throw new Error();
      setJob(result);
    } catch {
      setProblem(
        "The response was lost. Check the release status before retrying.",
      );
    } finally {
      setSending(false);
    }
  }

  const review = job.state === "review";
  const running = job.state === "running";
  const ready = job.state === "ready";
  const issue =
    problem ||
    (review && expired && !sending ? "The " + noun + " review expired." : "");
  const previous =
    running && !issue
      ? events.filter((event) => event !== job.message)
      : events;
  const Icon = issue
    ? CircleAlert
    : ready
      ? CircleCheck
      : running || sending
        ? LoaderCircle
        : review
          ? ShieldCheck
          : CircleAlert;
  return (
    <section
      className="package-installation"
      aria-label={"Certificate controller " + noun}
    >
      <h4>
        <Icon size={18} aria-hidden />
        {issue
          ? "Check " + noun
          : ready
            ? removing
              ? "Controller removed"
              : "Certificates ready"
            : running || sending
              ? progress + " cert-manager"
              : review
                ? "Confirm " + noun
                : "Controller needs attention"}
      </h4>
      <p role={issue || (!review && !running && !ready) ? "alert" : "status"}>
        {issue || (sending ? "Verifying the reviewed plan…" : job.message)}
      </p>
      {running && !issue && (
        <progress aria-label={progress + " cert-manager"} />
      )}
      {previous.length > 0 && (
        <details>
          <summary>Observed progress</summary>
          <ol>
            {previous.map((event, index) => (
              <li key={index}>{event}</li>
            ))}
          </ol>
        </details>
      )}
      {issue ? (
        <button type="button" onClick={refresh}>
          Refresh plan
        </button>
      ) : review ? (
        <>
          <p>
            Cluster ID: <code>{job.clusterUID}</code>
          </p>
          {removing ? (
            <p>
              Certificate issuance and renewal will stop. Helm retains the
              release history, resource definitions and issued Secrets. The
              installer checks for dependencies again before removal.
            </p>
          ) : action ? (
            <p>
              {action === "upgrade"
                ? "Upgrade from v1.21.2 to v1.21.3."
                : "Roll back from v1.21.3 to v1.21.2."}{" "}
              Helm changes the controller and its webhooks. This does not
              restore certificate data.
            </p>
          ) : (
            <p>
              The Helm installer creates the controller. Removing the viewer
              keeps the controller, its resource definitions and issued
              certificates.
            </p>
          )}
          <label className="package-consent">
            <input
              type="checkbox"
              checked={approved}
              disabled={sending}
              onChange={(e) => setApproved(e.target.checked)}
            />
            {removing
              ? "I approve cluster-wide controller removal and understand that renewals will stop."
              : action
                ? "I approve the cluster-wide change to the controller and its webhooks."
                : "I approve the cluster-wide roles, resource definitions and webhooks listed above."}
          </label>
          {!initialInstall && (
            <label>
              Type {confirm} to confirm
              <input
                autoComplete="off"
                spellCheck={false}
                value={name}
                disabled={sending}
                onChange={(e) => setName(e.target.value)}
              />
            </label>
          )}
          <button
            type="button"
            className={removing ? "danger" : "primary"}
            onClick={install}
            disabled={
              sending ||
              !approved ||
              (!initialInstall && name !== confirm) ||
              !job.review
            }
          >
            {verb} cert-manager
          </button>
        </>
      ) : running ? (
        <p>
          You can close this view. Review the package again to check progress.
        </p>
      ) : ready && removing ? (
        <button type="button" onClick={refresh}>
          Refresh lifecycle
        </button>
      ) : ready && open ? (
        <button type="button" className="primary" onClick={open}>
          Open Certificates
        </button>
      ) : ready ? (
        <p>
          Repeat the signed viewer review to verify access before publishing.
        </p>
      ) : (
        <button type="button" onClick={refresh}>
          Refresh plan
        </button>
      )}
    </section>
  );
}
