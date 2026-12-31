import type { Disk } from "./api/generated";
import type { evaluatePlacement } from "./vm-placement";
import { BootReview } from "./ssh-keys";
import { Pair } from "./components";

export function VMReview({
  sizing, ns, name, source, dedicatedArm64, boot, target, install, firstBoot, hostname,
  publicKey, network, startup, consequence, changed, jump,
}: {
  sizing: ReturnType<typeof evaluatePlacement>;
  ns: string;
  name: string;
  source: string;
  dedicatedArm64?: boolean;
  boot?: Disk;
  target?: Disk;
  install: boolean;
  firstBoot: boolean;
  hostname: string;
  publicKey: string;
  network: React.ReactNode;
  startup: React.ReactNode;
  consequence: string;
  changed: boolean;
  jump: (id: string) => React.ReactNode;
}) {
  const { architecture, chosen, sizes, placement, locality } = sizing;
  return (
    <div className="vm-review" id="build-review" tabIndex={-1}>
      <h3>Review virtual machine</h3>
      <h4>Identity {jump("identity")}</h4>
      <Pair name="Virtual machine">
        {ns}/{name}
      </Pair>
      {source && <Pair name="Started from template">{source}</Pair>}
      <h4>Compute {jump("compute")}</h4>
      <Pair name="Guest">{architecture.toUpperCase()}</Pair>
      <Pair name="Compute profile">
        {chosen
          ? (chosen.scope === "namespace"
              ? "Namespace"
              : "Cluster") +
            " · " +
            chosen.name
          : "Manual"}
      </Pair>
      <Pair name="CPU and memory">{sizes}</Pair>
      {dedicatedArm64 && architecture === "arm64" && (
        <Pair name="CPU placement">
          Dedicated cores on a CPU Manager node
        </Pair>
      )}
      <h4>Placement {jump("placement")}</h4>
      <Pair name="Placement">{placement?.node || "Automatic"}</Pair>
      <p>{locality}</p>
      {placement?.tolerations.map((t) => (
        <Pair key={t.key} name="Toleration">
          {t.key}={t.value} · {t.effect}
        </Pair>
      ))}
      <h4>Boot media {jump("media")}</h4>
      <Pair name={install ? "Installer ISO" : "Boot volume"}>
        {boot?.name || "Unavailable"}
        {boot?.format === "ISO" ? " · read-only" : ""}
      </Pair>
      {install && (
        <Pair name="Overwrite target">
          {target?.name || "Unavailable"}
        </Pair>
      )}
      <h4>Access {jump("access")}</h4>
      {firstBoot && hostname && (
        <Pair name="Guest hostname">{hostname}</Pair>
      )}
      {firstBoot && publicKey.trim() && <BootReview value={publicKey} />}
      <h4>Networking {jump("network")}</h4>
      {network}
      <h4>Firmware and boot order {jump("firmware")}</h4>
      {startup}
      {(!boot || (install && !target)) && (
        <p role="alert">Go back and select current media.</p>
      )}
      <p className="notice">
        The VM is created in the stopped state. {consequence}
        {install &&
          " Start it and open the console to install. After installation, stop the VM and put the target disk first in the boot order or detach the ISO."}
      </p>
      {changed && (
        <p role="alert">
          The configuration changed. Go back and review the current
          settings.
        </p>
      )}
    </div>
  );
}
