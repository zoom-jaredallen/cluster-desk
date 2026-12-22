import { createPortal } from "react-dom";
import {
  createContext,
  useContext,
  useId,
  useLayoutEffect,
  useRef,
} from "react";
import type { ReactNode } from "react";
import { X, AlertTriangle, ChevronRight, Cpu } from "lucide-react";
import { arch } from "./model";
// Feature actions stay owned by their screen, with a consistent position and tab order.
export const HeaderTarget = createContext<HTMLElement | null>(null);
export function PageActions({ children }: { children: ReactNode }) {
  const target = useContext(HeaderTarget);
  return target ? createPortal(children, target) : null;
}
export function ResourceContext({
  icon,
  kind,
  namespace,
  status,
  children,
}: {
  icon: ReactNode;
  kind: string;
  namespace?: string;
  status?: string;
  children?: ReactNode;
}) {
  return (
    <div className="resource-subtitle">
      <span className="workspace-kind">
        {icon}
        {kind}
      </span>
      {namespace && (
        <span className="workspace-namespace">
          Namespace <strong>{namespace}</strong>
        </span>
      )}
      {status && <Status value={status} />}
      {children}
    </div>
  );
}

export function Drawer({
  title,
  onClose,
  dismissible = true,
  children,
  footer,
}: {
  title: string;
  onClose: () => void;
  dismissible?: boolean;
  children: ReactNode;
  footer?: ReactNode;
}) {
  const titleID = useId();
  const ref = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => {
    const previous = document.activeElement;
    const d = ref.current;
    if (d && !d.open) d.showModal();
    return () => {
      d?.close();
      if (previous instanceof HTMLElement && previous.isConnected)
        previous.focus({ preventScroll: true });
    };
  }, []);
  return (
    <dialog
      ref={ref}
      className="drawer"
      aria-labelledby={titleID}
      onCancel={(e) => {
        e.stopPropagation();
        e.preventDefault();
        if (dismissible) onClose();
      }}
      onClick={(e) => {
        if (
          dismissible &&
          e.target === ref.current &&
          e.clientX < ref.current.getBoundingClientRect().left
        )
          onClose();
      }}
    >
      <header>
        <h2 id={titleID}>{title}</h2>
        <button
          className="icon-button"
          aria-label="Close drawer"
          disabled={!dismissible}
          onClick={onClose}
        >
          <X />
        </button>
      </header>
      <section className="drawer-body">{children}</section>
      {footer && <footer>{footer}</footer>}
    </dialog>
  );
}
export function Badge({ value }: { value: string }) {
  return (
    <span
      className={
        "badge " +
        (value?.toLowerCase() === "amd64"
          ? "violet"
          : value?.toLowerCase() === "arm64"
            ? "teal"
            : "")
      }
    >
      <Cpu size={13} />
      {arch(value)}
    </span>
  );
}
export function Status({ value }: { value: string }) {
  const status = value || "Unknown";
  const color = /^(running|succeeded|ready|available|active|true|bound)$/i.test(
    status,
  )
    ? "green"
    : /fail|crash|error|degrad|invalid|unhealthy|mismatch|expired/i.test(status)
      ? "red"
      : /pending|progress|starting|provision|waiting|upload|processing/i.test(
            status,
          )
        ? "amber"
        : "neutral";
  return (
    <span className={"status " + color}>
      <i />
      {status}
    </span>
  );
}
export function NameList({ items, label }: { items: string[]; label: string }) {
  if (items.length <= 3) return <>{items.join(", ") || "—"}</>;
  return (
    <details className="name-list">
      <summary>
        {items.length.toLocaleString()} {label}
      </summary>
      <ul tabIndex={0} aria-label={label}>
        {items.map((name, i) => (
          <li key={name + i}>{name}</li>
        ))}
      </ul>
    </details>
  );
}
export function Pair({
  name,
  children,
}: {
  name: string;
  children: ReactNode;
}) {
  return (
    <div className="pair">
      <span>{name}</span>
      <strong>{children}</strong>
    </div>
  );
}
export function Warnings({
  items,
  summary = "Some cluster data is unavailable",
}: {
  items: string[];
  summary?: string;
}) {
  if (!items.length) return null;
  return (
    <details className="warnings">
      <summary>
        <AlertTriangle size={16} />
        {summary} <span>{items.length}</span>
      </summary>
      <ul>
        {items.map((w, i) => (
          <li key={i}>{w}</li>
        ))}
      </ul>
    </details>
  );
}
export function Jump({
  label,
  desc,
  onClick,
}: {
  label: string;
  desc: string;
  onClick: () => void;
}) {
  return (
    <button className="jump" onClick={onClick}>
      <span>
        <b>{label}</b>
        <small>{desc}</small>
      </span>
      <ChevronRight size={15} />
    </button>
  );
}
export function Meter({
  used,
  total,
}: {
  used: number | null | undefined;
  total: number | null | undefined;
}) {
  return (
    <div aria-hidden className="meter">
      <i
        style={{
          width:
            typeof used === "number" && typeof total === "number" && total > 0
              ? Math.min(100, Math.max(0, (100 * used) / total)) + "%"
              : "0",
        }}
      />
    </div>
  );
}
