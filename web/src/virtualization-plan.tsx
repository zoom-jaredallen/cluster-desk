import { useState } from "react";
import type {
  InfrastructurePackage,
  InfrastructureReview,
} from "./api/generated";
const pins = {
  kubevirt: {
    repo: "kubevirt",
    version: "v1.9.1",
    operator:
      "9ac45a436c49d32e6fc21d542bcb7600b970705297b9e6752f3ef9b0a1d292da",
    cr: "43106136dbce3312bdbfdeae612aacafc6c12da518d233f90645b4685d84a2af",
  },
  cdi: {
    repo: "containerized-data-importer",
    version: "v1.66.1",
    operator:
      "c7d92bd1b2ee1a3952a5990000437c08d58109f31c0bd48ab6188ec27a13e224",
    cr: "a497f90de608c1df26f9ee4095289373f17132d74a2042ca03e00c17c964f8a7",
  },
};
export function VirtualizationPlan({
  pkg,
  review,
}: {
  pkg: InfrastructurePackage;
  review: InfrastructureReview;
}) {
  const [approved, agree] = useState(false);
  const id = pkg.id === "kubevirt" ? "kubevirt" : "cdi";
  const pin = pins[id];
  const names =
    id === "kubevirt"
      ? [
          "virt-handler",
          "kubevirts",
          "virtualmachines",
          "virtualmachineinstances",
        ]
      : ["cdis", "datavolumes", "dataimportcrons", "CDI upload proxy"];
  const blocked = review.checks.some((c) =>
    ["Unknown", "Access denied", "Incomplete"].includes(c.state),
  );
  const ready =
    id === "cdi" ||
    review.checks.some(
      (c) =>
        ["ARM64", "AMD64"].includes(c.name) && c.state !== "No ready nodes",
    );
  const missing = names.every(
    (n) => review.checks.find((c) => c.name === n)?.state === "Not found",
  );
  const fresh = !blocked && ready && missing && pkg.state === "Not found";
  const commands = (["operator", "cr"] as const)
    .map((type) => {
      const file = id + "-" + type + ".yaml";
      return `curl --fail --location --proto '=https' --proto-redir '=https' -o ${file} https://github.com/kubevirt/${pin.repo}/releases/download/${pin.version}/${file}
echo "${pin[type]}  ${file}" | sha256sum -c -`;
    })
    .join("\n");
  return (
    <>
      <h3>{id === "kubevirt" ? "Host placement" : "Disk import readiness"}</h3>
      {id === "kubevirt" ? (
        <p>
          KVM advertisement is a scheduling signal. Check CPU availability,
          taints, guest image architecture and firmware before starting a VM.
          Validate host virtualization separately on new nodes. CDI supplies
          disk imports.
        </p>
      ) : (
        <p>
          Check StorageProfile defaults and storage class placement before
          importing a disk. Verify upload proxy access for browser uploads.
        </p>
      )}
      {fresh ? (
        <>
          <label>
            <input
              type="checkbox"
              checked={approved}
              onChange={(e) => agree(e.target.checked)}
            />{" "}
            I checked for existing controllers, cluster-wide RBAC, privileged
            workloads and node prerequisites.
          </label>
          {approved && (
            <>
              <h3>Prepare {pin.version} for review</h3>
              <p>
                Run in a new directory. Review the verified local manifests. For
                Flux, commit the operator first, wait for CRDs, then add the
                custom resource in a dependent reconciliation. For standalone
                installations, apply the same files separately in that order.
              </p>
              <pre>{"set -eu\n" + commands}</pre>
            </>
          )}
        </>
      ) : (
        <p>
          {pkg.uid
            ? "Keep the current controller owner. Review upgrades in the existing source and preserve custom resource settings."
            : "Installation paused. Check node readiness, permissions and existing resources."}{" "}
          Removal needs a separate inventory of guests, disks and backups.
        </p>
      )}
      <a
        href={
          "https://github.com/kubevirt/" +
          pin.repo +
          "/releases/tag/" +
          pin.version
        }
        target="_blank"
        rel="noreferrer"
      >
        Review upstream {pin.version}
      </a>
    </>
  );
}
