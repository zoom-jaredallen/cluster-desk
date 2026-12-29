import { useEffect, useRef, useState } from "react";
import type {
  PrivateTemplateV1 as Version,
  PrivateTemplateList,
  PrivateTemplateResult,
  PrivateTemplateInput,
  TemplateDefaults,
} from "./api/generated";
import { requestJSON } from "./json-request";
import { useData } from "./use-data";
import { exportDefaults, readDefaults } from "./private-templates";
const base = "/api/v1/private-templates";
function file(t: TemplateDefaults) {
  const url = URL.createObjectURL(
    new Blob([exportDefaults(t)], { type: "application/json" }),
  );
  const a = document.createElement("a");
  a.href = url;
  a.download = "workload-template.json";
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
export function Templates({
  defaults,
  use,
  back,
}: {
  defaults?: TemplateDefaults;
  use: (t: TemplateDefaults, v?: Version) => void;
  back: () => void;
}) {
  const [revision, reload] = useState(0);
  const [cursor, page] = useState("");
  const [selected, select] = useState<Version>();
  const [version, setVersion] = useState(1);
  const [id, setId] = useState("");
  const [description, describe] = useState("");
  const [grant, share] = useState("");
  const selection = useRef<AbortController | null>(null);
  useEffect(() => () => selection.current?.abort(), []);
  const [busy, setBusy] = useState(false);
  const [error, fail] = useState("");
  const [message, say] = useState("");
  const [review, setReview] = useState<{
    input: PrivateTemplateInput;
    result: PrivateTemplateResult;
  }>();
  const list = useData<PrivateTemplateList>(
    base + "?limit=50&continue=" + encodeURIComponent(cursor),
    revision,
  );
  const detailURL = selected
    ? base + "/" + selected.id + "/versions/" + version
    : "";
  const detail = useData<Version>(detailURL, revision);
  const v = detail.data;
  const changed =
    v &&
    selected &&
    [...new Set([...Object.keys(selected.defaults), ...Object.keys(v.defaults)])].filter(
      (k) =>
        JSON.stringify(Reflect.get(selected.defaults, k)) !==
        JSON.stringify(Reflect.get(v.defaults, k)),
    );
  async function guarded(fn: () => Promise<void>) {
    setBusy(true);
    fail("");
    say("");
    try {
      await fn();
    } catch (e) {
      fail(e instanceof Error ? e.message : "Unable to process template.");
    } finally {
      setBusy(false);
    }
  }
  function choose(read: (signal: AbortSignal) => Promise<TemplateDefaults>, source?: Version) {
    selection.current?.abort();
    const controller = new AbortController();
    selection.current = controller;
    void guarded(async () => {
      const settings = await read(controller.signal);
      if (!controller.signal.aborted) use(settings, source);
    });
  }
  function change(action: string) {
    const apply = action === "apply";
    const input: PrivateTemplateInput = apply
      ? {
          ...review!.input,
          reviewId: review!.result.reviewId,
          confirm: review!.input.id,
        }
      : {
          id: action === "create" ? id : selected!.id,
          action,
          schemaVersion: 1,
          expectedRevision: action === "create" ? 0 : selected!.revision,
          requestId: crypto.randomUUID(),
          ...(action === "share"
            ? { readGroup: grant }
            : action === "archive"
              ? {}
              : { defaults, description }),
        };
    void guarded(async () => {
      const result = await requestJSON<PrivateTemplateResult>(
        base + (apply ? "/apply" : "/review"),
        { method: "POST", body: input, failure: (_, m) => Error(m) },
      );
      if (apply) {
        setReview(undefined);
        select(undefined);
        page("");
        reload((x) => x + 1);
        say(result.message);
      } else setReview({ input, result });
    });
  }
  return (
    <div className="deploy-columns">
      <section className="deploy-panel">
        <h2>Private templates</h2>
        <p>
          Save the digest and runtime defaults. Reconnect storage, configuration
          and credentials in the destination namespace.
        </p>
        {list.error && <p role="alert">{list.error}</p>}
        {list.data && !list.data.persistent && (
          <p>
            File mode · Saving versions requires a managed identity and
            persistent workspace.
          </p>
        )}
        {defaults && (
          <>
            <h3>Save current settings</h3>
            <code>{defaults.image}</code>
            <div className="deploy-actions">
              <button onClick={() => file(defaults)}>Export template</button>
            </div>
            {list.data?.persistent && (
              <>
                <label>
                  Template name
                  <input
                    value={id}
                    maxLength={63}
                    onChange={(e) => setId(e.target.value)}
                  />
                </label>
                <label>
                  Description
                  <input
                    maxLength={300}
                    value={description}
                    onChange={(e) => describe(e.target.value)}
                  />
                </label>
                <button
                  disabled={!id || busy || !!review}
                  onClick={() => change("create")}
                >
                  Review new template
                </button>
              </>
            )}
          </>
        )}
        <label>
          Import template file
          <input
            type="file"
            disabled={busy || !!review}
            accept=".json"
            onChange={(e) => {
              const f = e.target.files?.[0];
              e.target.value = "";
              if (f)
                choose(async () => {
                  if (f.size > 16384)
                    throw Error("Choose a file below 16 KiB.");
                  return readDefaults(await f.text());
                });
            }}
          />
        </label>
        <div className="deploy-list">
          {list.data?.items.map((t) => (
            <button
              key={t.id}
              disabled={busy || !!review}
              onClick={() => {
                select(t);
                setVersion(t.revision);
                share(t.readGroup || "");
                describe(t.description);
                fail("");
              }}
            >
              {t.id} · {t.owner}
              <span>Revision {t.revision}</span>
            </button>
          ))}
        </div>
        {cursor && <button onClick={() => page("")}>First page</button>}
        {list.data?.continue && (
          <button onClick={() => page(list.data!.continue!)}>Next page</button>
        )}
        <button onClick={back}>Back to draft</button>
      </section>
      <section className="deploy-panel">
        {error && <p role="alert">{error}</p>}
        {message && <p role="status">{message}</p>}
        {review ? (
          <>
            <h2>
              Confirm {review.input.action} · {review.input.id}
            </h2>
            <p>{review.result.message}</p>
            {review.input.action === "archive" && (
              <p>
                Archiving removes access to all revisions and reserves this
                name. Export any settings you need before confirming.
              </p>
            )}
            <p>{review.result.item.description}</p>
            <code>{review.result.item.defaults.image}</code>
            <p>Read group · {review.result.item.readGroup || "Only me"}</p>
            <p>No Kubernetes permissions are shared.</p>
            <div className="deploy-actions">
              <button onClick={() => setReview(undefined)}>Cancel</button>
              <button
                className="primary"
                disabled={busy}
                onClick={() => change("apply")}
              >
                Confirm {review.input.action}
              </button>
            </div>
          </>
        ) : selected ? (
          <>
            <h2>{selected.id}</h2>
            <label>
              Revision
              <select
                disabled={busy}
                value={version}
                onChange={(e) => setVersion(+e.target.value)}
              >
                {Array.from({ length: selected.revision }, (_, i) => (
                  <option key={i} value={i + 1}>
                    {i + 1}
                  </option>
                ))}
              </select>
            </label>
            {detail.error && <p role="alert">{detail.error}</p>}
            {v && (
              <>
                <code>{v.defaults.image}</code>
                <p>{v.description}</p>
                <p>
                  {v.defaults.replicas} replicas ·{" "}
                  {v.defaults.architecture || "Automatic"} ·{" "}
                  {v.defaults.volumes.length} mounts
                </p>
                {version !== selected.revision && (
                  <p>
                    Changed since revision {version} ·{" "}
                    {changed?.join(", ") || "No runtime changes"}
                  </p>
                )}
                <div className="deploy-actions">
                  <button
                    className="primary"
                    disabled={busy}
                    onClick={() =>
                      choose(async (signal) => {
                        const current = await requestJSON<Version>(detailURL, {
                          method: "GET",
                          signal,
                          failure: (_, m) => Error(m),
                        });
                        if (current.id !== v.id || current.revision !== v.revision || current.digest !== v.digest)
                          throw Error("Template changed. Reopen the revision to review it.");
                        return current.defaults;
                      }, v)
                    }
                  >
                    Use template
                  </button>
                  <button onClick={() => file(v.defaults)}>
                    Export revision
                  </button>
                </div>
                {selected.owned && (
                  <>
                    <label>
                      Read group
                      <select
                        value={grant}
                        onChange={(e) => share(e.target.value)}
                      >
                        <option value="">Only me</option>
                        {["administrator", "operator", "viewer"].map((g) => (
                          <option key={g}>{g}</option>
                        ))}
                      </select>
                    </label>
                    <div className="deploy-actions">
                      <button disabled={busy} onClick={() => change("share")}>
                        Review sharing
                      </button>
                      {defaults && (
                        <button
                          disabled={busy}
                          onClick={() => change("revise")}
                        >
                          Review new revision
                        </button>
                      )}
                      <button disabled={busy} onClick={() => change("archive")}>
                        Review archive
                      </button>
                    </div>
                  </>
                )}
              </>
            )}
          </>
        ) : (
          <>
            <h2>Reusable settings</h2>
            <p>
              Saved templates omit namespace, claim names, environment values,
              commands, pull credentials, routes and approval history. Using a
              template always starts a new deployment review.
            </p>
          </>
        )}
      </section>
    </div>
  );
}
