import { lazy, Suspense, useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import type {
  ApplicationOperation,
  ApplicationPolicyChange,
  ApplicationPolicyReview,
  ApplicationWebBackend,
} from "./api/generated";
import { Drawer } from "./components";
import { installPath, request } from "./market-intent";

const CodePane = lazy(() =>
  import("./market-helm").then((m) => ({ default: m.CodePane })),
);
const label = (source: string) =>
  source === "traefik" ? "K3s Traefik · kube-system" : source;

export function PolicyEditor({
  app,
  backend,
  close,
  done,
}: {
  app: ApplicationOperation;
  backend: ApplicationWebBackend;
  close: () => void;
  done: (message: string) => void;
}) {
  const [ip, setIP] = useState("");
  const [controller, setController] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, fail] = useState("");
  const [showYaml, expand] = useState(false);
  const [review, setReview] = useState<{
    body: ApplicationPolicyChange;
    result: ApplicationPolicyReview;
  }>();
  const remove = review?.body.action === "delete";
  const source = controller ? "traefik" : ip.trim();
  const existing = backend.policySources ?? [];
  const controllerHelp =
    "Allow Traefik pods in kube-system. Other routes using this controller share access.";
  const ipHelp =
    "Use the address the pods see. A forwarding node may represent several clients.";
  function edit() {
    fail("");
    setReview(undefined);
    expand(false);
  }
  async function submit(withdraw?: string) {
    if (busy || !backend.uid || !backend.version) return;
    setBusy(true);
    fail("");
    const body: ApplicationPolicyChange = review
      ? {
          ...review.body,
          token: review.result.token,
          expires: review.result.expires,
          confirmName: review.result.name,
        }
      : {
          source: withdraw ?? source,
          action: withdraw ? "delete" : "create",
          uid: backend.uid,
          version: backend.version,
          serviceUID: backend.serviceUID,
        };
    try {
      const result = await request<ApplicationPolicyReview>(
        installPath(app.namespace) +
          "/operations/" +
          encodeURIComponent(app.id) +
          "/network-policy",
        body,
      );
      if (review && result.applied) {
        done(
          remove
            ? "Rule removed. Other policies may still allow access."
            : "Rule added. Test the route from the intended client.",
        );
      } else if (!review && !result.applied && result.token) {
        setReview({ body, result });
      } else throw Error("Reopen access setup to check the current rules.");
    } catch (e) {
      edit();
      fail(
        e instanceof Error
          ? e.message
          : "Check the current rules and try again.",
      );
    } finally {
      setBusy(false);
    }
  }
  return (
    <Drawer
      title={
        review
          ? remove
            ? "Review removal"
            : "Review access rule"
          : "Configure NetworkPolicy"
      }
      dismissible={!busy}
      onClose={close}
      footer={
        <>
          <button disabled={busy} onClick={review ? edit : close}>
            {review ? "Back" : "Cancel"}
          </button>
          <button
            className={remove ? "danger" : "primary"}
            disabled={
              busy ||
              (!review &&
                (!source ||
                  existing.includes(source) ||
                  (!controller && source === "traefik")))
            }
            onClick={() => submit()}
          >
            {busy
              ? review
                ? "Applying…"
                : "Checking…"
              : review
                ? remove
                  ? "Remove rule"
                  : "Apply rule"
                : "Review rule"}
          </button>
        </>
      }
    >
      <div className="policy-editor">
        <div>
          <h3>{app.title || app.name}</h3>
          <p>
            {app.namespace} / {backend.kind} {backend.name} · TCP{" "}
            {backend.targetPort}
          </p>
        </div>
        {review ? (
          <>
            <div>
              <strong>
                {remove ? "Remove access rule for " : "Allow traffic from "}
                {label(review.result.source)}
              </strong>
              <p>
                {remove
                  ? "Other rules may still allow this traffic."
                  : "This adds a separate ingress rule. Existing policies and published routes stay unchanged."}
              </p>
              {!remove && <p>{controller ? controllerHelp : ipHelp}</p>}
            </div>
            <button
              className="policy-preview"
              aria-expanded={showYaml}
              onClick={() => expand(!showYaml)}
            >
              {showYaml ? (
                <ChevronDown size={16} />
              ) : (
                <ChevronRight size={16} />
              )}
              NetworkPolicy YAML
            </button>
            {showYaml && (
              <Suspense fallback={<p role="status">Loading preview…</p>}>
                <section className="guide">
                  <CodePane
                    label={review.result.name}
                    text={review.result.yaml}
                  />
                </section>
              </Suspense>
            )}
          </>
        ) : (
          <>
            <div>
              <label>
                Allow traffic from
                <select
                  disabled={busy}
                  value={controller ? "traefik" : "ip"}
                  onChange={(e) => {
                    edit();
                    setController(e.target.value === "traefik");
                  }}
                >
                  <option value="ip">Client or forwarding IP</option>
                  <option value="traefik">K3s Traefik</option>
                </select>
              </label>
              {!controller && (
                <label>
                  IP address
                  <input
                    autoComplete="off"
                    spellCheck={false}
                    disabled={busy}
                    placeholder="192.0.2.25"
                    value={ip}
                    maxLength={80}
                    onChange={(e) => {
                      fail("");
                      setIP(e.target.value);
                    }}
                  />
                </label>
              )}
              <p>{controller ? controllerHelp : ipHelp}</p>
            </div>
            {existing.length > 0 && (
              <div>
                <h3>Rules added by Cluster Desk</h3>
                {existing.map((item) => (
                  <div key={item} className="policy-source">
                    <span>{label(item)}</span>
                    <button
                      disabled={busy}
                      onClick={() => submit(item)}
                      aria-label={"Review removal of " + label(item)}
                    >
                      Remove…
                    </button>
                  </div>
                ))}
              </div>
            )}
          </>
        )}
        {error && <p className="error" role="alert">{error}</p>}
      </div>
    </Drawer>
  );
}
