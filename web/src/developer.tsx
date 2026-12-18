import { useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import {
  CircleAlert,
  FileCode2,
  Monitor,
  RefreshCw,
  ShieldCheck,
  Table2,
} from "lucide-react";
import type { ModuleItem, ModuleResult } from "./api/generated";
import { Drawer, Pair, Status, Warnings } from "./components";
import { DeskMark } from "./desk-mark";
import { ViewerTable } from "./viewer-table";
import "./style.css";
import "./resource-table.css";
import "./adaptive.css";
import "./developer.css";
import { paint, type Mode } from "./appearance-runtime";
import { presets } from "./theme";

type Manifest = {
  name: string;
  version: string;
  apiVersion: string;
  resources: {
    group: string;
    resource: string;
    version: string;
    kind: string;
    columns: Record<string, string>;
  }[];
};
type Snapshot =
  | {
      revision: string;
      manifest: Manifest;
      result: ModuleResult;
      error?: never;
    }
  | { revision?: string; error: string };
const situations = {
  samples: ["Sample data", ""],
  empty: ["Empty inventory", ""],
  denied: [
    "Access denied",
    "This sample identity cannot list the resource. Review the required access under Permissions.",
  ],
  missing: [
    "API unavailable",
    "The declared API version could not be discovered. Check controller availability.",
  ],
  partial: [
    "Partial results",
    "Only the first visible resource is shown. Other results may be unavailable.",
  ],
  stale: [
    "Outdated data",
    "Refresh failed. The rows below show the last successful read.",
  ],
  offline: [
    "Connection lost",
    "The cluster cannot be reached. Check the connection and try again.",
  ],
};
type Scenario = keyof typeof situations;

function useDraft() {
  const [draft, setDraft] = useState<Snapshot>();
  const [tick, refresh] = useState(0);
  useEffect(() => {
    let timer: number | undefined;
    let running = false;
    let etag = "";
    const controller = new AbortController();
    async function load() {
      if (document.hidden || running || controller.signal.aborted) return;
      running = true;
      try {
        const response = await fetch("/__deskapp/preview", {
          signal: AbortSignal.any([
            controller.signal,
            AbortSignal.timeout(5000),
          ]),
          cache: "no-store",
          redirect: "error",
          credentials: "omit",
          headers: etag ? { "If-None-Match": etag } : {},
        });
        if (response.status === 304) return;
        const next: Snapshot = await response.json();
        if (
          !("error" in next) &&
          (!response.ok || !next.manifest || !Array.isArray(next.result?.items))
        )
          throw Error();
        etag = response.headers.get("ETag") ?? "";
        if (!controller.signal.aborted)
          setDraft((old) =>
            old &&
            next.revision &&
            next.revision === old.revision &&
            next.error === old.error
              ? old
              : next,
          );
      } catch {
        etag = "";
        if (!controller.signal.aborted)
          setDraft({
            error:
              "Cannot reach deskapp. Restart the local preview and refresh this page.",
          });
      } finally {
        running = false;
        if (!controller.signal.aborted && !document.hidden)
          timer = window.setTimeout(load, 2000);
      }
    }
    function changed() {
      clearTimeout(timer);
      void load();
    }
    document.addEventListener("visibilitychange", changed);
    void load();
    return () => {
      controller.abort();
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", changed);
    };
  }, [tick]);
  return { draft, refresh: () => refresh((x) => x + 1) };
}

function Permissions({ manifest }: { manifest: Manifest }) {
  return (
    <section className="dev-permissions panel">
      <h2>Required access</h2>
      <p>
        Cluster Desk checks the signed-in identity in the selected namespace.
        The preview reads local samples and cannot verify access.
      </p>
      <ul>
        {manifest.resources.map((r) => (
          <li key={r.group + "/" + r.version + "/" + r.resource}>
            <div>
              <strong>{r.kind}</strong>
              <small>List · {r.version}</small>
            </div>
            <code>
              {r.resource}.{r.group}
            </code>
            <details>
              <summary>Projected fields</summary>
              {Object.entries(r.columns).map(([label, path]) => (
                <Pair key={label} name={label}>
                  {path}
                </Pair>
              ))}
            </details>
          </li>
        ))}
      </ul>
    </section>
  );
}

function SampleTable({
  result,
  scenario,
}: {
  result: ModuleResult;
  scenario: Scenario;
}) {
  const [selection, select] = useState<ModuleItem>();
  const [heading, explanation] = situations[scenario];
  const items =
    scenario === "empty"
      ? []
      : scenario === "partial"
        ? result.items.slice(0, 1)
        : result.items;
  const show = ["samples", "partial", "stale", "empty"].includes(scenario);
  return (
    <>
      {explanation && (
        <section className="dev-warning" role="status">
          <CircleAlert aria-hidden size={18} />
          <div>
            <strong>{heading}</strong> · Simulated<p>{explanation}</p>
          </div>
        </section>
      )}
      {show && (
        <>
          <Warnings items={result.warnings || []} />
          <ViewerTable items={items} local select={select} />
          {selection && items.includes(selection) && (
            <Drawer title={selection.name} onClose={() => select(undefined)}>
              <Pair name="Namespace">{selection.namespace}</Pair>
              <Pair name="Kind">{selection.kind}</Pair>
              <Pair name="Status">
                <Status value={selection.status} />
              </Pair>
              {Object.entries(selection.fields ?? {}).map(([label, value]) => (
                <Pair key={label} name={label}>
                  {value || "—"}
                </Pair>
              ))}
            </Drawer>
          )}
        </>
      )}
    </>
  );
}

function Developer() {
  const { draft, refresh } = useDraft();
  const [tab, setTab] = useState<"resources" | "permissions">("resources");
  const [scenario, simulate] = useState<Scenario>("samples");
  const [theme, chooseTheme] = useState<Mode>("system");
  const [preset, choosePreset] = useState(presets[0]);
  useEffect(() => paint(preset, theme), [preset, theme]);
  return (
    <>
      <header className="dev-bar">
        <div>
          <DeskMark />
          <strong>Cluster Desk</strong>
          <span>Developer preview</span>
          <select aria-label="Preview palette" value={preset.id} onChange={e=>choosePreset(presets.find(p=>p.id===e.target.value)!)}>
            {presets.map(p=><option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
          <label>
            <Monitor size={17} aria-hidden />
            <select
              aria-label="Theme"
              value={theme}
              onChange={(e) => chooseTheme(e.target.value as Mode)}
            >
              <option value="system">System</option>
              <option value="light">Light</option>
              <option value="dark">Dark</option>
            </select>
          </label>
        </div>
      </header>
      <main className="dev-workspace">
        <div className="dev-header">
          <div>
            <h1>
              {draft && !("error" in draft)
                ? draft.manifest.name
                : "Viewer preview"}
            </h1>
            <p>
              {draft && !("error" in draft) && (
                <>v{draft.manifest.version} · </>
              )}
              Local files only · No cluster access
            </p>
          </div>
          <div className="dev-tools">
            {tab === "resources" && (
              <label>
                Scenario
                <select
                  aria-label="Scenario"
                  value={scenario}
                  onChange={(e) => simulate(e.target.value as Scenario)}
                >
                  {Object.entries(situations).map(([key, [name]]) => (
                    <option value={key} key={key}>
                      {name}
                    </option>
                  ))}
                </select>
              </label>
            )}
            <button onClick={refresh}>
              <RefreshCw size={16} aria-hidden />
              Refresh
            </button>
          </div>
        </div>
        {!draft ? (
          <p role="status">Loading local files…</p>
        ) : "error" in draft ? (
          <section className="dev-warning" role="alert">
            <CircleAlert size={18} aria-hidden />
            <div>
              <strong>Preview unavailable</strong>
              <p>{draft.error}</p>
            </div>
          </section>
        ) : (
          <>
            <div className="dev-tabs" role="group" aria-label="Preview views">
              <button
                aria-pressed={tab === "resources"}
                onClick={() => setTab("resources")}
              >
                <Table2 size={16} aria-hidden />
                Resources
              </button>
              <button
                aria-pressed={tab === "permissions"}
                onClick={() => setTab("permissions")}
              >
                <ShieldCheck size={16} aria-hidden />
                Permissions
              </button>
            </div>
            {tab === "resources" ? (
              <SampleTable
                key={draft.manifest.name + "/" + scenario}
                result={draft.result}
                scenario={scenario}
              />
            ) : (
              <Permissions manifest={draft.manifest} />
            )}
            <footer className="dev-source">
              <FileCode2 size={16} aria-hidden />
              <span>
                Watching <code>package/app.json</code> and{" "}
                <code>samples.json</code>
              </span>
            </footer>
          </>
        )}
      </main>
    </>
  );
}
createRoot(document.getElementById("root")!).render(<Developer />);
