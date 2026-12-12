import { useEffect, useState } from "react";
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
  open,
  refresh,
}: {
  initial: PackageInstallation;
  open?: () => void;
  refresh: () => void;
}) {
  const [job, setJob] = useState(initial);
  const [name, setName] = useState("");
  const [approved, setApproved] = useState(false);
  const [sending, setSending] = useState(false);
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
        if (next.id !== job.id) throw new Error();
        if (controller.signal.aborted) return;
        setJob(next);
        if (next.state === "running") timer = window.setTimeout(check, 2000);
      } catch {
        if (!controller.signal.aborted)
          setProblem(
            "Progress unavailable. Check the live release before starting another installation.",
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
  }, [job.id, job.state, problem]);

  async function install() {
    if (
      !job.review ||
      sending ||
      expired ||
      !approved ||
      name !== "cert-manager"
    )
      return;
    setSending(true);
    const request: PackageInstallRequest = {
      review: job.review,
      confirmName: name,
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
              ? "Installation is not authorized for this session."
              : "Installation could not be confirmed. Check the live plan before retrying.",
        );
        return;
      }
      const result: PackageInstallation = await response.json();
      if (!result.id || result.state !== "running") throw new Error();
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
    (review && expired && !sending ? "The installation review expired." : "");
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
      aria-label="Certificate controller installation"
    >
      <h4>
        <Icon size={18} aria-hidden />
        {issue
          ? "Check installation"
          : ready
            ? "Certificates ready"
            : running || sending
              ? "Installing cert-manager"
              : review
                ? "Confirm installation"
                : "Installation needs attention"}
      </h4>
      <p role={issue || (!review && !running && !ready) ? "alert" : "status"}>
        {issue || (sending ? "Verifying the reviewed plan…" : job.message)}
      </p>
      {issue ? (
        <button type="button" onClick={refresh}>
          Refresh plan
        </button>
      ) : review ? (
        <>
          <p>
            Cluster ID: <code>{job.clusterUID}</code>
          </p>
          <p>
            Runs the separately authorized Helm installer. Removing the app
            keeps the controller, its resource definitions and issued
            certificates.
          </p>
          <label className="package-consent">
            <input
              type="checkbox"
              checked={approved}
              disabled={sending}
              onChange={(e) => setApproved(e.target.checked)}
            />
            I approve the cluster-wide roles, resource definitions and webhooks
            listed above.
          </label>
          <label>
            Type cert-manager to confirm
            <input
              autoComplete="off"
              spellCheck={false}
              value={name}
              disabled={sending}
              onChange={(e) => setName(e.target.value)}
            />
          </label>
          <button
            type="button"
            className="primary"
            onClick={install}
            disabled={
              sending || !approved || name !== "cert-manager" || !job.review
            }
          >
            Install cert-manager
          </button>
        </>
      ) : running ? (
        <p>
          You can close this view. Review the package again to check progress.
        </p>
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
