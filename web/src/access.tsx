import { ChevronDown, Check } from "lucide-react";
import "./namespace-field.css";
import {
  createContext,
  useContext,
  useId,
  useState,
  useMemo,
  useEffect,
  useRef,
} from "react";
import { useData } from "./use-data";
import type { ManagedList, Identity } from "./api/generated";

export const NamespaceDiscovery = createContext(false);
export const scopeURL = "/api/v1/managed-namespaces?view=scope";
export function canWrite(user: Identity | undefined, namespace: string) {
  return (
    !!user?.writable &&
    user.role !== "viewer" &&
    (!user.writeNamespaces ||
      (namespace
        ? user.writeNamespaces.includes(namespace)
        : user.writeNamespaces.length > 0))
  );
}

export function canAdminister(user: Identity | undefined) {
  return user?.role === undefined || user.role === "administrator";
}

// A journal survives a catalog outage. The API checks the actor and
// live namespace identity independently of permission to make changes.
export function canReadInstallations(user?: Identity) {
  return !!(
    (user?.applicationCatalog || (user?.persistentState && user.clusterName)) &&
    (user.mode === "local" ||
      (user.mode === "managed" && user.role === "administrator"))
  );
}

export function NamespaceField({
  value,
  onChange,
  allowed,
  disabled,
  scopeLocked,
  scopeHint,
}: {
  value: string;
  onChange: (value: string) => void;
  allowed?: string[];
  disabled?: boolean;
  scopeLocked?: boolean;
  scopeHint?: string;
}) {
  const discover = useContext(NamespaceDiscovery);
  const hint = useId();
  if (scopeLocked || disabled)
    return (
      <div className="field">
        <label>
          Namespace
          <input
            disabled
            value={value}
            aria-describedby={scopeLocked ? hint : undefined}
          />
        </label>
        {scopeLocked && (
          <small id={hint}>
            {scopeHint ??
              "This form uses the current namespace. Close it and change the namespace in the top bar to use another."}
          </small>
        )}
      </div>
    );
  if (allowed)
    return (
      <label className="field">
        Namespace
        <select
          aria-label="Namespace"
          required
          value={value}
          onChange={(e) => onChange(e.target.value)}
        >
          {allowed.map((ns) => (
            <option key={ns}>{ns}</option>
          ))}
        </select>
      </label>
    );
  if (!discover)
    return (
      <label className="field">
        Namespace
        <input
          autoComplete="off"
          required
          maxLength={63}
          value={value}
          onChange={(e) => onChange(e.target.value)}
        />
      </label>
    );
  return <NamespacePicker value={value} onChange={onChange} />;
}

function NamespacePicker({
  value,
  onChange,
}: {
  value: string;
  onChange: (value: string) => void;
}) {
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  // Opening the list browses every namespace, even when the form has
  // prefilled "default". Only edits made while browsing filter the choices.
  const [query, search] = useState<string | null>(null);
  const [index, highlight] = useState(-1);
  const open = query !== null;
  const directory = useData<ManagedList>(open ? scopeURL : "", 0);
  const names = useMemo(
    () => (directory.data?.items ?? []).map((n) => n.name).sort(),
    [directory.data],
  );
  const matches = useMemo(
    () =>
      names.filter((name) => name.includes(query?.trim().toLowerCase() ?? "")),
    [names, query],
  );
  const popup = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (open && !directory.busy)
      popup.current?.scrollIntoView({ block: "nearest" });
  }, [open, directory.busy]);
  const active = open && matches[index] ? id + "-" + index : undefined;
  useEffect(() => {
    if (active)
      document.getElementById(active)?.scrollIntoView({ block: "nearest" });
  }, [active]);
  function browse(term: string | null) {
    search(term);
    highlight(-1);
  }
  function choose(name: string) {
    onChange(name);
    input.current?.focus({ preventScroll: true });
    browse(null);
  }
  return (
    <div className="field namespace-field">
      <label htmlFor={id}>Namespace</label>
      <div className="namespace-input">
        <input
          id={id}
          ref={input}
          autoComplete="off"
          required
          maxLength={63}
          value={value}
          role="combobox"
          aria-autocomplete="list"
          aria-expanded={open}
          aria-controls={open ? id + "-list" : undefined}
          aria-activedescendant={active}
          onFocus={(e) => {
            browse("");
            e.currentTarget.select();
          }}
          onClick={() => {
            if (!open) browse("");
          }}
          onBlur={() => browse(null)}
          onChange={(e) => {
            onChange(e.target.value);
            browse(e.target.value);
          }}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing) return;
            if (e.key === "Escape" && open) {
              e.preventDefault();
              e.stopPropagation();
              browse(null);
            } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
              e.preventDefault();
              if (!open) {
                browse("");
                if (e.key === "ArrowDown") highlight(0);
                return;
              }
              if (matches.length)
                highlight(
                  e.key === "ArrowDown"
                    ? Math.min(matches.length - 1, index + 1)
                    : index < 0
                      ? matches.length - 1
                      : Math.max(0, index - 1),
                );
            } else if (e.key === "Enter" && open) {
              e.preventDefault();
              if (active) choose(matches[index]);
              else browse(null);
            }
          }}
        />
        <button
          type="button"
          tabIndex={-1}
          aria-label="Browse namespaces"
          aria-expanded={open}
          aria-controls={open ? id + "-list" : undefined}
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => {
            input.current?.focus();
            browse(open ? null : "");
          }}
        >
          <ChevronDown size={17} aria-hidden="true" />
        </button>
      </div>
      {open && (
        <div className="namespace-popup" ref={popup}>
          <div
            id={id + "-list"}
            role="listbox"
            aria-label="Namespaces"
            className="namespace-options"
            onMouseDown={(e) => e.preventDefault()}
          >
            {matches.map((name, i) => (
              <div
                key={name}
                id={id + "-" + i}
                role="option"
                aria-selected={name === value}
                data-active={index === i}
                onClick={() => choose(name)}
              >
                {name}
                {name === value && <Check size={16} aria-hidden="true" />}
              </div>
            ))}
          </div>
          <small role="status">
            {directory.busy
              ? "Loading namespaces…"
              : directory.error
                ? "Namespace list unavailable. Enter a namespace by name."
                : matches.length
                  ? matches.length + " available. Type to filter."
                  : "No matches. You can enter a namespace by name."}
          </small>
        </div>
      )}
    </div>
  );
}
