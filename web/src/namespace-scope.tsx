import { useMemo, useRef, useState } from "react";
import {
  Boxes,
  Check,
  ChevronLeft,
  ChevronRight,
  Search,
  ShieldCheck,
} from "lucide-react";
import type { ManagedList } from "./api/generated";
import { Drawer } from "./components";
import { validNamespace } from "./model";
import { useData } from "./use-data";
import "./namespace-scope.css";

import { scopeURL } from "./access";
const pageSize = 8;

export function NamespaceScope({
  current,
  allowed,
  observed,
  discover,
  clusterAdmin,
  choose,
  close,
}: {
  current: string;
  allowed?: string[];
  observed: string[];
  discover: boolean;
  clusterAdmin: boolean;
  choose: (ns: string) => void;
  close: () => void;
}) {
  const directory = useData<ManagedList>(discover ? scopeURL : "", 0);
  const [query, search] = useState(""),
    [managed, filter] = useState(false),
    [page, setPage] = useState(0);
  const results = useRef<HTMLDivElement>(null);
  const grants = useMemo(() => new Set(allowed), [allowed]);
  const complete = Array.isArray(directory.data?.items);
  const names = useMemo(
    () =>
      Array.from(
        new Set([
          current,
          ...observed,
          ...grants,
          ...(directory.data?.items ?? []).map((n) => n.name),
        ]),
      )
        .filter(Boolean)
        // Keep the full current name on the first page even in large clusters.
        .sort((a, b) => a === current ? -1 : b === current ? 1 : a.localeCompare(b)),
    [current, observed, grants, directory.data],
  );
  const term = query.trim().toLowerCase();
  const matches = names.filter(
    (n) => (!managed || grants.has(n)) && n.includes(term),
  );
  // Callers without namespace-list permission may still read a known namespace.
  const manual =
    !complete &&
    !managed &&
    term &&
    validNamespace(term) &&
    !names.includes(term);
  const pages = Math.max(1, Math.ceil(matches.length / pageSize)),
    index = Math.min(page, pages - 1);
  const start = index * pageSize;
  const exact = manual || matches.includes(term)
    ? term
    : matches.length === 1 ? matches[0] : undefined;
  function option(name: string, detail?: string) {
    return (
      <button
        type="button"
        key={name}
        className="ns-option"
        aria-label={name || "All namespaces"}
        aria-description={detail}
        aria-current={current === name ? "true" : undefined}
        onClick={() => choose(name)}
      >
        {name ? (
          <span className="ns-name">{name}</span>
        ) : (
          <span className="ns-name">
            <Boxes size={17} />
            All namespaces
          </span>
        )}
        {detail && <small>{detail}</small>}
        {current === name && <Check size={18} aria-hidden="true" />}
      </button>
    );
  }
  return (
    <Drawer title="Namespace scope" onClose={close}>
      <div
        className="ns-picker"
        onKeyDown={(e) => {
          const buttons = Array.from(
            results.current?.querySelectorAll("button") ?? [],
          );
          const i = buttons.indexOf(e.target as HTMLButtonElement);
          if (e.key === "ArrowDown" || e.key === "ArrowUp") {
            if (i < 0 && (e.target as HTMLElement).tagName !== "INPUT") return;
            e.preventDefault();
            if (e.key === "ArrowUp" && i <= 0) {
              e.currentTarget.querySelector("input")?.focus();
              return;
            }
            buttons[
              Math.min(buttons.length - 1, i + (e.key === "ArrowDown" ? 1 : -1))
            ]?.focus();
          }
        }}
      >
        <label className="ns-search">
          <Search size={18} />
          <input
            autoFocus
            type="search"
            aria-label="Search namespaces"
            placeholder="Search namespaces"
            autoComplete="off"
            spellCheck={false}
            value={query}
            onChange={(e) => {
              search(e.target.value);
              setPage(0);
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter" && exact !== undefined) choose(exact);
            }}
          />
        </label>
        <div className="ns-picker-tools">
          {allowed?.length ? (
            <div
              role="group"
              aria-label="Namespace access"
              className="ns-filter"
            >
              {["All", "Managed only"].map((label, i) => (
                <button
                  key={label}
                  aria-pressed={managed === !!i}
                  onClick={() => {
                    filter(!!i);
                    setPage(0);
                  }}
                >
                  {label}
                </button>
              ))}
            </div>
          ) : clusterAdmin ? (
            <span className="ns-grant">
              <ShieldCheck size={16} />
              Cluster-wide administration
            </span>
          ) : (
            <span>View scope</span>
          )}
          <small role="status">
            {matches.length.toLocaleString()}{" "}
            {matches.length === 1 ? "namespace" : "namespaces"}
          </small>
        </div>
        <div className="ns-options" ref={results}>
          {!term && !managed && option("")}
          {matches
            .slice(start, start + pageSize)
            .map((n) =>
              option(
                n,
                allowed ? (grants.has(n) ? "Managed" : "Read only") : undefined,
              ),
            )}
          {manual && option(term, "Open by name")}
          {!matches.length && !manual && (
            <p className="ns-empty">
              {discover && directory.busy
                ? "Loading namespaces…"
                : "No matching namespaces"}
            </p>
          )}
        </div>
        {pages > 1 && (
          <div className="ns-paging">
            <span>
              {start + 1}–{Math.min(start + pageSize, matches.length)} of{" "}
              {matches.length.toLocaleString()}
            </span>
            <button
              aria-label="Previous namespaces"
              disabled={!index}
              onClick={() => setPage(index - 1)}
            >
              <ChevronLeft size={17} />
            </button>
            <button
              aria-label="Next namespaces"
              disabled={index + 1 >= pages}
              onClick={() => setPage(index + 1)}
            >
              <ChevronRight size={17} />
            </button>
          </div>
        )}
        {!complete && !managed && (!discover || !directory.busy) && (
          <small>
            Only known namespaces are shown. Enter an exact name to open another
            namespace you can access.
          </small>
        )}
      </div>
    </Drawer>
  );
}
