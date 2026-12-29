import { BootHardware } from "./boot";
import { VMAddresses } from "./vm-addresses";
import type { VM, Snapshot } from "./model";
import type { Selection } from "./catalog";
import { guestURL, query, type Pane } from "./vm-route";
import { Pair, Badge } from "./components";
import { ArrowUpRight } from "lucide-react";
import { VMGroups } from "./security-groups";
import { VMKeys } from "./ssh-keys";
import { DetachDisk } from "./disk-actions";
import { GuestConsole } from "./vm-console";
import { Recovery } from "./recovery";
import { ServiceAccess } from "./service-access";
import { VMNetworksPanel } from "./networks";
import { Diagnostics } from "./diagnostics";
import { TemplateYAML } from "./template-yaml";
import { GuestPanel } from "./guest";
import { RuntimePanel } from "./runtime";
import { VMActions } from "./vm-actions";

export function VMPanels({
  vm,
  revision,
  pane,
  s,
  pick,
  writable,
  admin,
  showGuestAdministration,
  disks,
  notify,
}: {
  vm: VM;
  revision: number;
  pane: Pane;
  s: Snapshot;
  pick: (x: Selection) => void;
  writable: boolean;
  admin: boolean;
  showGuestAdministration: boolean;
  disks: boolean;
  notify: (message: string) => void;
}) {
  switch (pane) {
    case "Overview":
      return (
        <div className="vm-grid">
          <section className="vm-card">
            <h2>Guest summary</h2>
            {!writable && <p>Read-only in {vm.namespace}.</p>}
            <Pair name="Namespace">{vm.namespace}</Pair>
            <Pair name="Application">{vm.application || "Ungrouped"}</Pair>
            <Pair name="Guest architecture">
              <Badge value={vm.guestArch} />
            </Pair>
            <Pair name="Host architecture">
              {vm.hostArch ? (
                <Badge value={vm.hostArch} />
              ) : vm.node ? (
                "Unknown"
              ) : (
                "Unassigned"
              )}
            </Pair>
            <Pair name="Host node">
              {s.nodes.some((n) => n.name === vm.node) ? (
                <button
                  className="text"
                  onClick={() =>
                    pick({
                      type: "nodes",
                      item: s.nodes.find((n) => n.name === vm.node)!,
                    })
                  }
                >
                  {vm.node}
                </button>
              ) : (
                vm.node || "Unassigned"
              )}
            </Pair>
            <Pair name="Configured CPU">
              {vm.vcpus ? vm.vcpus + " vCPU" : "Not specified"}
            </Pair>
            <Pair name="Guest memory">{vm.guestMemory || "Not specified"}</Pair>
            <Pair name="Reported addresses">
              <VMAddresses vm={vm} />
            </Pair>
            {vm.status === "Running" && (
              <GuestPanel key={"guest/" + vm.uid} vm={vm} />
            )}
          </section>
          <section className="vm-card">
            <Diagnostics vm={vm} revision={revision} summary />
          </section>
        </div>
      );
    case "Console":
      return writable ? (
        <GuestConsole key={vm.instanceUID || vm.uid} vm={vm} />
      ) : (
        <p>Console access requires an authorized operator in this namespace.</p>
      );
    case "Hardware":
      return (
        <>
          <section className="vm-card">
            <h2>Compute and placement</h2>
            <Pair name="Template">
              {vm.vcpus ? vm.vcpus + " vCPU" : "CPU not specified"} ·{" "}
              {vm.guestMemory || "Memory not specified"}
            </Pair>
            <p>
              Template changes can require a restart. Review live operations for
              runtime changes.
            </p>
            <a href={guestURL(vm, "Settings", query().get("inspect") === "1")}>
              Edit VM settings
            </a>
            {["Running", "Migrating"].includes(vm.status) && (
              <RuntimePanel
                key={"live/" + vm.uid}
                admin={admin}
                vm={vm}
                writable={writable}
                notify={notify}
              />
            )}
          </section>
          <BootHardware vm={vm} />
          <section className="vm-card">
            <h3>Attached storage</h3>
            {vm.diskNames?.length ? (
              vm.diskNames.map((n) => {
                const volume = s.disks.find(
                  (d) => d.name === n && d.namespace === vm.namespace,
                );
                return (
                  <Pair
                    key={n}
                    name={volume ? "DataVolume" : "Volume reference"}
                  >
                    {volume ? (
                      <button
                        className="text"
                        onClick={() => pick({ type: "disks", item: volume })}
                      >
                        {n} <ArrowUpRight size={13} />
                      </button>
                    ) : (
                      n
                    )}
                    {writable && disks && volume && (
                      <DetachDisk
                        vm={vm}
                        disk={volume}
                        onDone={() =>
                          notify("Disk detached. Storage retained.")
                        }
                      />
                    )}
                  </Pair>
                );
              })
            ) : (
              <p className="hint">No disk references reported.</p>
            )}
          </section>
        </>
      );
    case "Network":
      return (
        <section className="vm-card">
          <VMNetworksPanel
            admin={admin}
            key={vm.uid + "/" + vm.status}
            vm={vm}
            writable={writable}
          />
          <ServiceAccess
            key={
              "access/" +
              vm.uid +
              "/" +
              vm.status +
              "/" +
              admin +
              "/" +
              writable
            }
            vm={vm}
            writable={writable && admin}
          />
          {showGuestAdministration && (
            <VMGroups key={"groups/" + vm.uid} vm={vm} writable={writable} />
          )}
          {showGuestAdministration && (
            <VMKeys key={"ssh/" + vm.uid} vm={vm} writable={writable} />
          )}
        </section>
      );
    case "Recovery":
      return (
        <section className="vm-card">
          <h2>Snapshots, clones and restores</h2>
          <p>
            Check disk coverage and CSI support before taking a snapshot. Keep
            an independent backup.
          </p>
          <Recovery
            admin={admin}
            key={"recovery/" + vm.uid}
            vm={vm}
            writable={writable}
          />
        </section>
      );
    case "Events":
      return (
        <section className="vm-card">
          <Diagnostics vm={vm} revision={revision} />
        </section>
      );
    case "Settings":
      return (
        <section className="vm-card">
          <h2>Configuration and access</h2>
          {!writable && <p>Read-only in {vm.namespace}.</p>}
          {writable && (
            <VMActions
              key={vm.uid + "/" + vm.status + "/" + admin}
              admin={admin}
              vm={vm}
              notify={notify}
            />
          )}
          <TemplateYAML
            key={"yaml/" + vm.uid}
            vm={vm}
            writable={writable && admin}
            notify={notify}
          />
        </section>
      );
  }
}
