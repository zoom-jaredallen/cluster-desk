import { useState } from "react";
import { Check, Copy } from "lucide-react";
import { Drawer } from "./components";
import type { VM } from "./model";

function split(value?: string) {
  return (value ?? "").split(/[,\s]+/).filter(Boolean);
}
function rank(ip: string) {
  if (
    /^(127\.|::1(?:%|$)|0\.0\.0\.0$|::$|169\.254\.|fe[89ab][\da-f]:)/i.test(ip)
  )
    return 2;
  return ip.includes(":") ? 1 : 0;
}
function addresses(vm: VM) {
  return Array.from(
    new Set((vm.interfaces ?? []).flatMap((n) => split(n.address))),
  ).sort((a, b) => rank(a) - rank(b));
}
export const addressText = (vm: VM) => addresses(vm).join(", ");

function Address({ ip }: { ip: string }) {
  const [status, setStatus] = useState("");
  async function copy() {
    try {
      await navigator.clipboard.writeText(ip);
      setStatus("Copied");
    } catch {
      setStatus("Select the address to copy manually");
    }
  }
  return (
    <span className="address-value">
      <span className="address-text" title={ip}>
        {ip}
      </span>
      <button
        type="button"
        className="address-copy"
        title={"Copy " + ip}
        aria-label={"Copy " + ip}
        onClick={copy}
        onBlur={() => setStatus("")}
      >
        {status === "Copied" ? <Check size={14} /> : <Copy size={14} />}
      </button>
      <span role="status" className="address-feedback">
        {status}
      </span>
    </span>
  );
}
export function VMAddresses({ vm }: { vm: VM }) {
  const [open, show] = useState(false);
  const ips = addresses(vm);
  if (!ips.length) return <>—</>;
  return (
    <>
      <span className="vm-ip">
        <Address key={ips[0]} ip={ips[0]} />
        {(ips.length > 1 || ips[0].length > 15) && (
          <button
            aria-label={
              ips.length > 1
                ? "View all " + ips.length + " addresses for " + vm.name
                : "View full address for " + vm.name
            }
            onClick={(e) => {
              e.currentTarget.focus({ preventScroll: true });
              show(true);
            }}
          >
            {ips.length > 1 ? "+" + (ips.length - 1) : "Full"}
          </button>
        )}
      </span>
      {open && (
        <Drawer title="Interface addresses" onClose={() => show(false)}>
          <p>
            {vm.namespace}/{vm.name}
          </p>
          <dl className="vm-addresses">
            {vm.interfaces?.map(
              (n, i) =>
                n.address && (
                  <div key={i}>
                    <dt>
                      {[n.name, n.device].filter(Boolean).join(" · ") ||
                        "Unknown interface"}
                      {n.source && <small>{n.source}</small>}
                    </dt>
                    <dd>
                      {Array.from(new Set(split(n.address))).map((ip) => (
                        <Address key={ip} ip={ip} />
                      ))}
                    </dd>
                  </div>
                ),
            )}
          </dl>
        </Drawer>
      )}
    </>
  );
}
