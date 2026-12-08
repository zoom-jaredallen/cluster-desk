import { useState } from "react";
import { Drawer } from "./components";
import type { VM } from "./model";

function addresses(vm: VM) {
  const result = [
    ...new Set(
      (vm.interfaces ?? [])
        .map((n) => n.address?.trim())
        .filter((a): a is string => !!a),
    ),
  ];
  function rank(ip: string) {
    if (
      /^(127\.|::1(?:%|$)|0\.0\.0\.0$|::$|169\.254\.|fe[89ab][\da-f]:)/i.test(
        ip,
      )
    )
      return 2;
    return ip.includes(":") ? 1 : 0;
  }
  return result.sort((a, b) => rank(a) - rank(b));
}
export const addressText = (vm: VM) => addresses(vm).join(", ");
export function VMAddresses({ vm }: { vm: VM }) {
  const [open, show] = useState(false);
  const ips = addresses(vm);
  if (!ips.length) return <>—</>;
  return (
    <>
      <span className="vm-ip">
        {ips[0]}
        {ips.length > 1 && (
          <button
            aria-label={"View all " + ips.length + " addresses for " + vm.name}
            onClick={(event) => {
              event.currentTarget.focus({ preventScroll: true });
              show(true);
            }}
          >
            +{ips.length - 1}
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
                    <dd>{n.address}</dd>
                  </div>
                ),
            )}
          </dl>
        </Drawer>
      )}
    </>
  );
}
