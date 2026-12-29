import { useVisibleRefresh } from "./use-visible-refresh";
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type FormEvent,
} from "react";
import { AlertTriangle, Pause, Play, RefreshCw } from "lucide-react";
import type {
  LogbookResult,
  LogbookSearchRequest,
  LogbookStream,
  LogbookTarget,
  LogbookTargets,
} from "./api/generated";
import { RowTable, useRows, type Column } from "./resource-table";
import { useData } from "./use-data";
import "./logbook.css";

const endpoint = "/api/v1/logbook/";
const streamLimit = 8;
const refreshInterval = 10_000;
const utc = (stamp: string) => stamp.replace("T", " ").replace("Z", "");
const streamKey = (row: LogbookTarget) =>
  [row.namespace, row.pod, row.uid, row.container].join("/");
const streamLabel = (
  row: Pick<LogbookTarget, "namespace" | "pod" | "container">,
) => [row.namespace, row.pod, row.container].join("/");
const columns: Column<LogbookTarget>[] = [
  { key: "pod", label: "Pod", value: (row) => row.pod },
  { key: "container", label: "Container", value: (row) => row.container },
  { key: "namespace", label: "Namespace", value: (row) => row.namespace },
];

function requestError(status: number | undefined) {
  switch (status) {
    case 400:
      return "Check the scope, selected streams and search text.";
    case 401:
      return "Sign in again to read logs.";
    case 403:
      return "Log access is denied for this session or namespace.";
    case 404:
      return "The log API is unavailable.";
    case 429:
      return "Log request capacity reached. Try again shortly.";
    default:
      return "The log request failed. Try again.";
  }
}

function useLogSearch(available: (query: LogbookSearchRequest) => boolean) {
  const [applied, setApplied] = useState<LogbookSearchRequest>();
  const [result, setResult] = useState<LogbookResult>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [auto, setAuto] = useState(false);
  const request = useRef<AbortController | null>(null);

  const read = useCallback(
    async (body: LogbookSearchRequest, refresh = false) => {
      request.current?.abort();
      const controller = new AbortController();
      request.current = controller;
      if (!refresh) setResult(undefined);
      setError("");
      setBusy(true);
      try {
        const response = await fetch(endpoint + "search", {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "X-ClusterDesk-Request": "1",
          },
          body: JSON.stringify(body),
          cache: "no-store",
          signal: controller.signal,
        });
        if (controller.signal.aborted) return;
        if (!response.ok) {
          if (response.status === 401) {
            window.dispatchEvent(new Event("clusterdesk-session-expired"));
          }
          setResult(undefined);
          setError(requestError(response.status));
          setAuto(false);
          return;
        }
        const result: LogbookResult = await response.json();
        if (!controller.signal.aborted) {
          setResult(result);
          if (
            result.state === "denied" ||
            result.streams.some(
              (stream) => stream.state === "stale" || stream.state === "denied",
            )
          ) {
            setAuto(false);
          }
        }
      } catch {
        if (!controller.signal.aborted) {
          setResult(undefined);
          setError(requestError(undefined));
          setAuto(false);
        }
      } finally {
        if (!controller.signal.aborted) {
          request.current = null;
          setBusy(false);
        }
      }
    },
    [],
  );

  const cancel = useCallback(() => {
    request.current?.abort();
    request.current = null;
    setBusy(false);
  }, []);
  const clear = useCallback(() => {
    cancel();
    setApplied(undefined);
    setResult(undefined);
    setError("");
    setAuto(false);
  }, [cancel]);
  // Inventory refresh can invalidate a submitted query without changing the form.
  const valid = !applied || available(applied);
  useEffect(() => {
    if (!valid) clear();
  }, [valid, clear]);

  function search(body: LogbookSearchRequest) {
    setApplied(body);
    void read(body);
  }
  function refresh() {
    if (valid && applied) void read(applied, true);
  }
  function toggleAuto() {
    if (auto) cancel();
    setAuto(!auto);
  }

  useEffect(() => () => request.current?.abort(), []);
  useVisibleRefresh(valid && applied && auto ? refreshInterval : 0, () => {
    if (valid && applied && !request.current) void read(applied, true);
  });

  return {
    result,
    error,
    busy,
    auto,
    applied: valid ? applied : undefined,
    clear,
    search,
    refresh,
    toggleAuto,
  };
}

type Search = ReturnType<typeof useLogSearch>;

function TextFilter({
  value,
  change,
}: {
  value: string;
  change: (value: string) => void;
}) {
  return (
    <label className="logbook-text">
      Text contains
      <input
        autoComplete="off"
        spellCheck={false}
        maxLength={256}
        placeholder="Case-sensitive text"
        value={value}
        onChange={(event) => change(event.target.value)}
      />
    </label>
  );
}

const inventoryStatus: Record<LogbookTargets["state"], string> = {
  available: "",
  empty: "",
  partial: "Pod inventory is incomplete. Select from the available streams.",
  denied: "Pod inventory access is denied.",
  missing: "The Pod API could not be found.",
  stale: "The linked Pod was replaced or removed.",
  unavailable: "Pod inventory could not be read.",
};

const streamStatus: Record<LogbookStream["state"], string> = {
  available: "Available",
  empty: "Stream empty",
  partial: "Stream incomplete",
  missing: "Stream missing",
  denied: "Access denied",
  stale: "Pod replaced or removed",
  unavailable: "Stream unavailable",
};

const resultStatus: Record<LogbookResult["state"], string> = {
  available: "",
  empty: "No log lines matched this search.",
  partial: "Some log data is incomplete.",
  denied: "The log source denied access.",
  disabled: "The Loki archive is disabled.",
  missing: "The requested logs could not be found.",
  stale: "A selected Pod was replaced or removed. Select its current identity.",
  unavailable: "The log source is unavailable. Try refreshing.",
};

function Results({
  title,
  search,
  refreshable = false,
}: {
  title: string;
  search: Search;
  refreshable?: boolean;
}) {
  const { result, error, busy, applied, auto } = search;
  if (!applied) return null;
  const issues =
    result?.streams.filter((stream) => stream.state !== "available") ?? [];
  return (
    <section className="panel logbook-results" aria-label={title}>
      <div className="panel-head">
        <h2>{title}</h2>
        <div className="logbook-actions">
          <button type="button" disabled={busy} onClick={search.refresh}>
            <RefreshCw size={15} aria-hidden /> Refresh results
          </button>
          {refreshable && (
            <button type="button" onClick={search.toggleAuto}>
              {auto ? (
                <Pause size={15} aria-hidden />
              ) : (
                <Play size={15} aria-hidden />
              )}
              {auto ? "Pause auto-refresh" : "Start auto-refresh"}
            </button>
          )}
        </div>
      </div>
      {error && (
        <p className="logbook-notice" role="alert">
          {error}
        </p>
      )}
      <p className="logbook-notice hint" role="status">
        {busy
          ? "Reading logs…"
          : result && (
              <>
                {result.lines.length}{" "}
                {result.lines.length === 1 ? "line" : "lines"}
                {" · Read at "}
                <time dateTime={result.observedAt}>
                  {utc(result.observedAt)} UTC
                </time>
                {auto && " · Auto-refresh every 10 seconds"}
              </>
            )}
      </p>
      {result && resultStatus[result.state] && (
        <p className="logbook-notice" role="status">
          {resultStatus[result.state]}
        </p>
      )}
      {result?.truncated && (
        <p className="logbook-notice hint">
          The log response reached a size or line limit.
        </p>
      )}
      {issues.length > 0 && (
        <ul
          className="logbook-stream-status"
          aria-label="Incomplete or empty streams"
        >
          {issues.map((stream) => (
            <li key={streamLabel(stream)}>
              <span>{streamLabel(stream)}</span>
              <strong>{streamStatus[stream.state]}</strong>
            </li>
          ))}
        </ul>
      )}
      {!!result?.lines.length && (
        <div
          className="logbook-lines"
          role="region"
          aria-label="Log lines"
          tabIndex={0}
        >
          <table aria-label="Log lines in chronological order">
            <thead>
              <tr>
                <th scope="col">Timestamp (UTC)</th>
                <th scope="col">Stream</th>
                <th scope="col">Message</th>
              </tr>
            </thead>
            <tbody>
              {result.lines.map((line, i) => (
                <tr key={[line.timestamp, streamLabel(line), i].join("/")}>
                  <td>
                    <time dateTime={line.timestamp}>{utc(line.timestamp)}</time>
                  </td>
                  <td className="logbook-origin">
                    {line.pod || "Pod unknown"}
                    <small>
                      {line.namespace} / {line.container || "Container unknown"}
                    </small>
                  </td>
                  <td>
                    <code>{line.text}</code>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

function PodSearch({
  scope,
  pod,
  container,
  directory,
}: {
  scope: string;
  pod: string;
  container: string;
  directory: ReturnType<typeof useData<LogbookTargets>>;
}) {
  const [picked, setPicked] = useState<LogbookTarget[]>();
  const [previous, setPrevious] = useState(false);
  const [text, setText] = useState("");
  const rows = useMemo(
    () =>
      directory.data?.pods.flatMap((item) =>
        item.containers.map((container) => ({
          namespace: item.namespace,
          pod: item.pod,
          uid: item.uid,
          container,
        })),
      ) ?? [],
    [directory.data],
  );
  const initial = pod
    ? rows.find((r) => !container || r.container === container)
    : undefined;
  const targets = picked ?? (initial ? [initial] : []);
  const selected = new Set(targets.map(streamKey));
  const currentKeys = new Set(rows.map(streamKey));
  const search = useLogSearch((query) =>
    !!query.targets?.every((target) => currentKeys.has(streamKey(target))),
  );
  const changedSelection = targets.some(
    (target) => !currentKeys.has(streamKey(target)),
  );
  const view = useRows({
    name: "Pod streams",
    rows,
    columns,
    initialSize: 10,
    searchLabel: "Search Pods and containers",
  });

  function choose(target: LogbookTarget, include: boolean) {
    setPicked(
      include
        ? [...targets, target]
        : targets.filter((r) => streamKey(r) !== streamKey(target)),
    );
    search.clear();
  }
  function submit(event: FormEvent) {
    event.preventDefault();
    if (targets.length && !changedSelection) {
      search.search({
        source: "pods",
        namespace: scope,
        targets,
        previous,
        text,
      });
    }
  }

  return (
    <>
      <section className="panel" aria-label="Pod log search">
        <div className="panel-head">
          <h2>{pod || "Pod streams"}</h2>
          <span className="hint">{scope || "All accessible namespaces"}</span>
        </div>
        {directory.busy && !directory.data && (
          <p className="logbook-notice hint" role="status">
            Reading Pod inventory…
          </p>
        )}
        {directory.error && (
          <p className="logbook-notice" role="alert">
            {requestError(directory.status)}
          </p>
        )}
        {directory.data && inventoryStatus[directory.data.state] && (
          <p className="logbook-notice" role="status">
            {inventoryStatus[directory.data.state]}
          </p>
        )}
        {pod && container && rows.length > 0 && !initial && (
          <p className="logbook-notice" role="status">
            The linked container is missing. Select an available stream.
          </p>
        )}
        {changedSelection && (
          <p className="logbook-notice" role="status">
            A selected stream is no longer in the inventory. Clear the selection
            to choose again.
          </p>
        )}
        {directory.data &&
          (rows.length > 0 || directory.data.state === "empty") && (
            <details className="logbook-picker" open={!pod || !initial}>
              <summary>
                Select streams{" "}
                <span className="hint">
                  {targets.length} of {streamLimit} selected
                </span>
              </summary>
              <RowTable
                view={view}
                rowKey={streamKey}
                empty="No Pods with container log streams were found."
                selection={{
                  head: (
                    <span className="logbook-pick-heading">Select stream</span>
                  ),
                  cell: (row) => (
                    <input
                      type="checkbox"
                      aria-label={"Select " + streamLabel(row)}
                      checked={selected.has(streamKey(row))}
                      disabled={
                        targets.length >= streamLimit &&
                        !selected.has(streamKey(row))
                      }
                      onChange={(event) => choose(row, event.target.checked)}
                    />
                  ),
                }}
              />
            </details>
          )}
        <form className="logbook-form" onSubmit={submit}>
          <label>
            Container instance
            <select
              value={previous ? "previous" : "current"}
              onChange={(event) => {
                setPrevious(event.target.value === "previous");
                search.clear();
              }}
            >
              <option value="current">Current</option>
              <option value="previous">Previous</option>
            </select>
          </label>
          <TextFilter
            value={text}
            change={(value) => {
              setText(value);
              search.clear();
            }}
          />
          <button
            type="submit"
            className="primary"
            disabled={!targets.length || search.busy || changedSelection}
          >
            Search Pod logs
          </button>
          {targets.length > 0 && (
            <button
              type="button"
              onClick={() => {
                setPicked([]);
                search.clear();
              }}
            >
              Clear selection
            </button>
          )}
        </form>
      </section>
      <Results
        title={previous ? "Previous container logs" : "Current container logs"}
        search={search}
        refreshable
      />
    </>
  );
}

const archiveStatus = {
  available: "",
  denied: "This session cannot search the Loki archive.",
  disabled: "The Loki archive is disabled.",
  unavailable: "The Loki archive could not be configured.",
};

function ArchiveSearch({
  scope,
  initialPod,
  initialContainer,
  directory,
}: {
  scope: string;
  initialPod: string;
  initialContainer: string;
  directory: ReturnType<typeof useData<LogbookTargets>>;
}) {
  const [namespace, setNamespace] = useState(scope);
  const [pod, setPod] = useState(initialPod);
  const [container, setContainer] = useState(initialContainer);
  const [range, setRange] =
    useState<NonNullable<LogbookSearchRequest["range"]>>("1h");
  const [text, setText] = useState("");
  const state = directory.data?.archive;
  const available = state === "available";
  const search = useLogSearch(() => available);
  return (
    <>
      <section className="panel" aria-label="Archive log search">
        <div className="panel-head">
          <h2>Archive search</h2>
        </div>
        <p className="logbook-notice hint">
          Archived records use Pod and container names. Pod UIDs are
          unavailable.
        </p>
        {state && !available && (
          <p className="logbook-notice" role="status">
            {archiveStatus[state]}
          </p>
        )}
        {!state && (
          <p className="logbook-notice" role="status">
            {directory.busy
              ? "Checking archive availability…"
              : "Archive availability could not be checked for this scope."}
          </p>
        )}
        {available && (
          <form
            className="logbook-form"
            onSubmit={(event) => {
              event.preventDefault();
              search.search({
                source: "archive",
                namespace,
                range,
                pod,
                container,
                text,
              });
            }}
          >
            <label>
              Archive namespace
              <input
                required
                readOnly={!!scope}
                value={namespace}
                maxLength={63}
                onChange={(event) => {
                  setNamespace(event.target.value);
                  search.clear();
                }}
              />
            </label>
            <label>
              Pod name
              <input
                value={pod}
                maxLength={253}
                placeholder="Any Pod"
                onChange={(event) => {
                  setPod(event.target.value);
                  search.clear();
                }}
              />
            </label>
            <label>
              Container name
              <input
                value={container}
                maxLength={63}
                placeholder="Any container"
                onChange={(event) => {
                  setContainer(event.target.value);
                  search.clear();
                }}
              />
            </label>
            <label>
              Time range
              <select
                value={range}
                onChange={(event) => {
                  setRange(event.target.value as typeof range);
                  search.clear();
                }}
              >
                <option value="15m">Last 15 minutes</option>
                <option value="1h">Last hour</option>
                <option value="6h">Last 6 hours</option>
                <option value="24h">Last 24 hours</option>
              </select>
            </label>
            <TextFilter
              value={text}
              change={(value) => {
                setText(value);
                search.clear();
              }}
            />
            <button
              type="submit"
              className="primary"
              disabled={search.busy || !namespace}
            >
              Search archive
            </button>
          </form>
        )}
      </section>
      <Results title="Archived logs" search={search} />
    </>
  );
}

function LogbookWorkspace({
  namespace,
  scope,
  pod,
  uid,
  container,
  revision,
}: {
  namespace: string;
  scope: string;
  pod: string;
  uid: string;
  container: string;
  revision: number;
}) {
  const [source, setSource] = useState<LogbookSearchRequest["source"]>("pods");
  const params = new URLSearchParams();
  if (scope) params.set("namespace", scope);
  if (pod) {
    params.set("pod", pod);
    params.set("uid", uid);
  }
  const directory = useData<LogbookTargets>(
    endpoint + "targets" + (params.size ? "?" + params : ""),
    revision,
  );
  return (
    <div className="logbook-workspace">
      <div className="logbook-navigation">
        <div role="group" aria-label="Log source" className="logbook-sources">
          <button
            type="button"
            aria-pressed={source === "pods"}
            onClick={() => setSource("pods")}
          >
            Pod logs
          </button>
          <button
            type="button"
            aria-pressed={source === "archive"}
            onClick={() => setSource("archive")}
          >
            Loki archive
          </button>
        </div>
        {pod && (
          <a
            href={
              "#/logs" +
              (namespace ? "?" + new URLSearchParams({ namespace }) : "")
            }
          >
            Browse all Pod streams
          </a>
        )}
      </div>
      <p className="logbook-sensitive">
        <AlertTriangle aria-hidden size={16} />
        Logs may contain sensitive data even after redaction.
      </p>
      {source === "pods" ? (
        <PodSearch
          scope={scope}
          pod={pod}
          container={container}
          directory={directory}
        />
      ) : (
        <ArchiveSearch
          scope={scope}
          initialPod={pod}
          initialContainer={container}
          directory={directory}
        />
      )}
    </div>
  );
}

export function Logbook({
  namespace,
  revision,
}: {
  namespace: string;
  revision: number;
  writable: boolean;
}) {
  const params = new URLSearchParams(location.hash.split("?")[1]);
  const scope = params.get("scope") || namespace;
  const pod = params.get("pod") || "";
  const uid = params.get("uid") || "";
  const container = params.get("container") || "";
  return (
    <LogbookWorkspace
      key={JSON.stringify([namespace, scope, pod, uid, container])}
      namespace={namespace}
      scope={scope}
      pod={pod}
      uid={uid}
      container={container}
      revision={revision}
    />
  );
}
