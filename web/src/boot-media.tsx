import { useState } from "react";
import { HardDrive, Search } from "lucide-react";
import type { BootPlacement, Disk } from "./api/generated";
import { displayCapacity } from "./model";
import { useData } from "./use-data";
import diskArt from "./vm-disk.svg";
import installArt from "./vm-install.svg";
import liveArt from "./vm-live.svg";

export const modes = [
  ["disk", "Existing disk", diskArt],
  ["install", "Install ISO", installArt],
  ["live", "Live ISO", liveArt],
] as const;
export type Mode = (typeof modes)[number][0];
export function useTopology(d?: Disk) {
  const result = useData<BootPlacement>(
    d
      ? "/api/v1/namespaces/" +
          encodeURIComponent(d.namespace) +
          "/disks/" +
          encodeURIComponent(d.name) +
          "/boot-placement"
      : "",
    0,
  );
  if (!d) return;
  const p = result.data;
  if (!p)
    return {
      state: result.busy
        ? "checking"
        : result.status === 404 || result.status === 409
          ? "changed"
          : "unknown",
      nodes: [],
    };
  return p.uid === d.uid ? p : { state: "changed", nodes: [] };
}
export function candidates(...volumes: ReturnType<typeof useTopology>[]) {
  let hosts: BootPlacement["nodes"] | undefined;
  for (const p of volumes) {
    if (p?.state !== "restricted") continue;
    const names = new Set(p.nodes.map((n) => n.name));
    hosts = hosts ? hosts.filter((n) => names.has(n.name)) : p.nodes;
  }
  return hosts;
}
export function unavailable(d: Disk, role: Mode | "target", used: Set<string>) {
  if (!d.uid) return "Missing disk identity";
  if (role === "target" && !d.blank) return "Choose a disk created blank";
  if (
    d.phase !== "Succeeded" &&
    !(role === "target" && d.phase === "WaitForFirstConsumer")
  )
    return d.phase || "Not ready";
  if (
    (role === "disk" || role === "target") &&
    used.has(d.namespace + "/" + d.name)
  )
    return "Referenced by another VM";
  return "";
}
function Description({ d, reason }: { d: Disk; reason: string }) {
  return (
    <>
      <HardDrive aria-hidden="true" />
      <span className="media-meta">
        <strong>{d.name}</strong>
        <small>
          {[
            d.format,
            d.capacity && displayCapacity(d.capacity) + " requested",
            d.claimRequest && displayCapacity(d.claimRequest) + " PVC",
            d.storageClass || "Class unspecified",
            d.provisioningNode && "Provisioned on " + d.provisioningNode,
          ]
            .filter(Boolean)
            .join(" · ")}
        </small>
      </span>
      <span className={reason ? "media-wait" : "media-ready"}>
        {reason ||
          (d.phase === "WaitForFirstConsumer" ? "Binds on first use" : "Ready")}
      </span>
    </>
  );
}
export function MediaPicker({
  items,
  role,
  used,
  selected,
  choose,
  locked = false,
}: {
  items: Disk[];
  role: Mode | "target";
  used: Set<string>;
  selected?: Disk;
  choose: (uid: string) => void;
  locked?: boolean;
}) {
  const [query, search] = useState(""),
    [page, move] = useState(0);
  const label =
    role === "target"
      ? "Installation target"
      : role === "disk"
        ? "Boot disk"
        : role === "install"
          ? "Installer ISO"
          : "Live media";
  const iso = role === "install" || role === "live";
  const matches = items.filter(
    (d) =>
      (d.format === "ISO") === iso &&
      [d.name, d.storageClass, d.provisioningNode]
        .join(" ")
        .toLowerCase()
        .includes(query.trim().toLowerCase()),
  );
  const size = 6,
    index = Math.min(page, Math.max(0, Math.ceil(matches.length / size) - 1)),
    start = index * size;
  return (
    <div className="media-picker" role="group" aria-label={label}>
      <strong>{label}</strong>
      {selected ? (
        <div className="media-item chosen">
          <Description
            d={selected}
            reason={unavailable(selected, role, used)}
          />
          {!locked && (
            <button
              type="button"
              aria-label={"Change " + label.toLowerCase()}
              onClick={() => choose("")}
            >
              Change
            </button>
          )}
        </div>
      ) : locked ? (
        <p role="alert">The selected disk is unavailable.</p>
      ) : (
        <>
          <label className="media-search">
            <Search aria-hidden="true" />
            <input
              type="search"
              aria-label={"Find " + label.toLowerCase()}
              placeholder="Search by name, class or node"
              value={query}
              onChange={(e) => {
                search(e.target.value);
                move(0);
              }}
            />
          </label>
          {matches.slice(start, start + size).map((d) => {
            const reason = unavailable(d, role, used);
            return (
              <button
                type="button"
                className="media-item"
                key={d.uid || d.name}
                disabled={!!reason}
                aria-label={"Select " + d.name}
                aria-describedby={"media-" + role + "-" + d.name}
                onClick={() => choose(d.uid)}
              >
                <span
                  id={"media-" + role + "-" + d.name}
                  className="media-description"
                >
                  <Description d={d} reason={reason} />
                </span>
              </button>
            );
          })}
          {!matches.length && (
            <p role="status">
              {query
                ? "No matches. Try a different name, class or node."
                : role === "target"
                  ? "Create a blank disk under Disks, then return here."
                  : iso
                    ? "Upload an ISO under Disks in this namespace."
                    : "Import or upload a disk under Disks in this namespace."}
            </p>
          )}
          {matches.length > size && (
            <div className="media-pages">
              <span role="status">
                {start + 1}–{Math.min(start + size, matches.length)} of{" "}
                {matches.length}
              </span>
              <button
                type="button"
                disabled={!index}
                onClick={() => move(index - 1)}
              >
                Previous
              </button>
              <button
                type="button"
                disabled={start + size >= matches.length}
                onClick={() => move(index + 1)}
              >
                Next
              </button>
            </div>
          )}
        </>
      )}
    </div>
  );
}
