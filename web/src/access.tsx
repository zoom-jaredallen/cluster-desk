import { createContext, useContext, useId, useState } from "react";
import { useData } from "./use-data";
import type { ManagedList } from "./api/generated";
import type { Identity } from "./api/generated";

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

export function NamespaceField({
  value,
  onChange,
  allowed,
  disabled,
}: {
  value: string;
  onChange: (value: string) => void;
  allowed?: string[];
  disabled?: boolean;
}) {
  const discover = useContext(NamespaceDiscovery),
    id = useId();
  const [focused, focus] = useState(false);
  const directory = useData<ManagedList>(
    discover && focused && !allowed ? scopeURL : "",
    0,
  );
  const suggestions = (directory.data?.items ?? [])
    .map((n) => n.name)
    .filter((n) => n.includes(value.toLowerCase()))
    .slice(0, 30);
  return (
    <label className="field">
      Namespace
      {allowed ? (
        <select
          aria-label="Namespace"
          required
          value={value}
          disabled={disabled}
          onChange={(e) => onChange(e.target.value)}
        >
          {allowed.map((ns) => (
            <option key={ns}>{ns}</option>
          ))}
        </select>
      ) : (
        <>
          <input
            list={discover ? id : undefined}
            onFocus={() => focus(true)}
            autoComplete="off"
            required
            maxLength={63}
            value={value}
            disabled={disabled}
            onChange={(e) => onChange(e.target.value)}
          />
          {discover && (
            <datalist id={id}>
              {suggestions.map((name) => (
                <option key={name} value={name} />
              ))}
            </datalist>
          )}
        </>
      )}
    </label>
  );
}
