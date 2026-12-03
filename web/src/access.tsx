import type { Identity } from "./api/generated";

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
        <input
          required
          maxLength={63}
          value={value}
          disabled={disabled}
          onChange={(e) => onChange(e.target.value)}
        />
      )}
    </label>
  );
}
