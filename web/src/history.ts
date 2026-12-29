export type Sample = { at: number; values: (number | null | undefined)[] };
export function record(
  old: Sample[],
  at: number,
  values: Sample["values"],
): Sample[] {
  if (!Number.isFinite(at)) return old;
  const last = old.at(-1);
  if (last && at <= last.at) return old;
  // Keep the latest observation per metric and bucket at its actual time.
  // undefined means this request did not sample the metric. null records
  // an explicitly unavailable reading and therefore breaks the line.
  const bucket = Math.floor(at / 15000);
  const next: Sample[] = [];
  for (const sample of old) {
    if (sample.at < at - 3600000) continue;
    if (Math.floor(sample.at / 15000) !== bucket) {
      next.push(sample);
      continue;
    }
    const kept = sample.values.map((value, i) => values[i] === undefined ? value : undefined);
    if (kept.some(value => value !== undefined)) next.push({ at: sample.at, values: kept });
  }
  next.push({ at, values });
  return next;
}
export function windowed(samples: Sample[], minutes: number) {
  const end = samples.at(-1)?.at ?? 0;
  return samples.filter((p) => p.at >= end - minutes * 60000);
}
export function series(samples: Sample[], index: number, gap: number) {
  const lines: [number, number][][] = [];
  let previous = -Infinity;
  for (const { at, values } of samples) {
    const value = values[index];
    if (value === undefined) continue;
    if (value === null || !Number.isFinite(value)) {
      previous = -Infinity;
      continue;
    }
    if (at - previous > gap) lines.push([]);
    lines[lines.length - 1].push([at, value]);
    previous = at;
  }
  return lines;
}
