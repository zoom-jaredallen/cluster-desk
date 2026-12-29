import type {
  CapacityDraft,
  CapacityReport,
  CapacityTarget,
  CapacityToleration,
} from "./api/generated";

export type DraftFields = Partial<Record<
  "architecture" | "replicas" | "surge" | "cpu" | "memory" | "selectors" | "claims" | "tolerations",
  string
>>;

function parts(value?: string) {
  return (value ?? "").split(",").map((s) => s.trim()).filter(Boolean);
}

function toleration(input: string): CapacityToleration {
  const [selector, effect, extra] = input.split(":");
  if (extra !== undefined || (effect !== undefined && effect !== "NoExecute" &&
      effect !== "NoSchedule" && effect !== "PreferNoSchedule"))
    throw new Error("Use NoSchedule, NoExecute or PreferNoSchedule for a toleration effect.");
  const [key, value, rest] = selector.split("=");
  if (!key || rest !== undefined)
    throw new Error("Enter a toleration key or key=value with an optional effect.");
  const result: CapacityToleration = value === undefined
    ? { key, operator: "Exists" }
    : { key, operator: "Equal", value };
  if (effect) result.effect = effect;
  return result;
}

export function capacityDraft(fields: DraftFields, target?: CapacityTarget): CapacityDraft {
  const result: CapacityDraft = target ? { target } : {};
  for (const key of ["replicas", "surge"] as const) {
    const input = fields[key]?.trim();
    if (!input) continue;
    if (!/^\d+$/.test(input) || Number(input) > 1000)
      throw new Error("Enter whole numbers from 0 to 1000 for replicas and surge.");
    result[key] = Number(input);
  }
  if (fields.architecture) result.architecture = fields.architecture;
  for (const key of ["cpu", "memory"] as const) {
    const input = fields[key]?.trim();
    if (input) (result.requests ??= {})[key] = input;
  }
  const entries = new Map<string, string>();
  for (const pair of parts(fields.selectors)) {
    const [key, value, extra] = pair.split("=");
    if (!key || value === undefined || extra !== undefined || entries.has(key))
      throw new Error("Use key=value for each required selector and enter each key once.");
    entries.set(key, value);
  }
  if (entries.size) result.selectors = Object.fromEntries(entries);
  if (fields.tolerations?.trim()) result.tolerations = parts(fields.tolerations).map(toleration);
  if (fields.claims?.trim()) result.claims = parts(fields.claims);
  if (!target && (!result.requests?.cpu || !result.requests.memory))
    throw new Error("Enter both a CPU request and a memory request.");
  return result;
}

export function capacitySummary(report: Pick<CapacityReport, "placed" | "additional" | "outcome">) {
  switch (report.outcome) {
    case "snapshot": return "Capacity by architecture";
    case "unknown": return "Placement checks are incomplete";
    case "no-change": return "No additional pods required";
    case "estimated": return `Estimated fit for ${report.placed} of ${report.additional} additional pods`;
    case "blocked": return `Placement blocked · ${report.placed} of ${report.additional} additional pods fit`;
  }
}
