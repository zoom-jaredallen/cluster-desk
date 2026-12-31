import { useId } from "react";
import { Minus, Plus } from "lucide-react";
import type { VMCreate } from "./api/generated";
import type { useInstanceTypes } from "./create-vm-types";
import { typeKey, type TypeName, type evaluatePlacement } from "./vm-placement";

function Quantity({
  label,
  value,
  set,
  max,
}: {
  label: string;
  value: number;
  set: (n: number) => void;
  max: number;
}) {
  const id = useId();
  return (
    <div>
      <label htmlFor={id}>{label}</label>
      <div className="quantity">
        <button
          type="button"
          aria-label={"Decrease " + label}
          disabled={value <= 1}
          onClick={() => set(value - 1)}
        >
          <Minus />
        </button>
        <input
          id={id}
          required
          type="number"
          min={1}
          max={max}
          value={value || ""}
          onChange={(e) => set(Number(e.target.value))}
        />
        <button
          type="button"
          aria-label={"Increase " + label}
          disabled={value >= max}
          onClick={() => set(value + 1)}
        >
          <Plus />
        </button>
      </div>
    </div>
  );
}
type Sizing = ReturnType<typeof evaluatePlacement>;

export function ComputeSettings({
  sizing, ns, profile, list, refresh, hasNodes, override, dedicatedArm64, cpu, memoryGiB,
  setCPU, setRam, setProfile, chooseArchitecture,
}: ReturnType<typeof useInstanceTypes> & {
  sizing: Sizing;
  ns: string;
  profile?: TypeName;
  hasNodes: boolean;
  override?: VMCreate["architecture"];
  dedicatedArm64?: boolean;
  cpu: number;
  memoryGiB: number;
  setCPU: (value: number) => void;
  setRam: (value: number) => void;
  setProfile: (value?: TypeName) => void;
  chooseArchitecture: (value: VMCreate["architecture"]) => void;
}) {
  const { architecture, chosen, compatible, onlyArch, matches, sizes } = sizing;
  const types = list?.items ?? [];
  return (
    <section id="build-compute" tabIndex={-1}>
      <h3>Compute</h3>
      <strong>Guest architecture</strong>
      <div
        className="arch-choice"
        role="group"
        aria-label="Guest architecture"
      >
        {(["amd64", "arm64"] as const).map((arch) => (
          <button
            key={arch}
            type="button"
            aria-pressed={architecture === arch}
            onClick={() => chooseArchitecture(arch)}
          >
            {arch.toUpperCase()}
          </button>
        ))}
      </div>
      <p>
        {!override && onlyArch
          ? "Suggested from host placement. "
          : ""}
        Check the image supports {architecture.toUpperCase()}.{" "}
        {hasNodes
          ? matches +
            " matching " +
            (matches === 1 ? "node" : "nodes") +
            " in inventory."
          : "Node inventory unavailable."}
      </p>
      <label className="field">
        Compute profile
        <select
          value={profile ? typeKey(profile) : ""}
          onChange={(e) => {
            const type = types.find(
              (t) => typeKey(t) === e.target.value,
            );
            setProfile(
              type
                ? { scope: type.scope, name: type.name }
                : undefined,
            );
          }}
        >
          <option value="">Manual CPU and memory</option>
          {profile && !chosen && (
            <option value={typeKey(profile)} disabled>
              {typeKey(profile)} ·{" "}
              {list ? "unavailable" : "checking"}
            </option>
          )}
          {types.map((t) => (
            <option
              key={typeKey(t)}
              value={typeKey(t)}
              disabled={
                !!t.architecture && t.architecture !== architecture
              }
            >
              {t.scope === "namespace" ? "Namespace" : "Cluster"} ·{" "}
              {t.name} · {t.cpu} vCPU · {t.memory}
              {t.architecture
                ? " · " + t.architecture.toUpperCase()
                : ""}
            </option>
          ))}
        </select>
      </label>
      <div className="vm-discovery">
        <span role="status">
          {!list
            ? "Loading KubeVirt instance types…"
            : types.length
              ? types.length +
                " visible instance " +
                (types.length === 1 ? "type" : "types")
              : "No visible instance types"}
        </span>
        <button type="button" onClick={refresh} disabled={!list}>
          Refresh types
        </button>
      </div>
      {list?.warnings.map((w) => (
        <p key={w} className="notice">
          {w}
        </p>
      ))}
      {profile ? (
        compatible ? (
          <p className="notice">
            {profile.scope === "namespace"
              ? "Namespace " + ns
              : "Cluster"}{" "}
            · {profile.name} · {sizes}. KubeVirt applies the full
            instance type, including any placement or device
            requirements.
          </p>
        ) : (
          list && (
            <p role="alert" className="error">
              {typeKey(profile)} is unavailable for this
              architecture. Select another profile or use manual
              sizing.
            </p>
          )
        )
      ) : (
        <div className="builder-row">
          <Quantity
            label="Virtual CPUs"
            value={cpu}
            set={setCPU}
            max={128}
          />
          <Quantity
            label="Memory (GiB)"
            value={memoryGiB}
            set={setRam}
            max={1024}
          />
        </div>
      )}
      {dedicatedArm64 && architecture === "arm64" && (
        <p className="notice">
          This cluster reserves a whole host CPU for each ARM64
          vCPU. Choose a CPU Manager node with free cores. Instance
          types must request dedicated CPUs.
        </p>
      )}
    </section>
  );
}
