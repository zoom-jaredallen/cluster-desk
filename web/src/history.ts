export type Sample = { at: number; values: (number | null)[] };
export function record(
  old: Sample[],
  at: number,
  values: Sample["values"],
): Sample[] {
  if (!Number.isFinite(at)) return old;
  const last = old.at(-1);
  if (last && at <= last.at) return old;
  const next = old.filter(
    (p) =>
      p.at >= at - 3600000 &&
      Math.floor(p.at / 15000) !== Math.floor(at / 15000),
  );
  return [...next, { at, values }].slice(-241);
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
    if (value == null || !Number.isFinite(value)) {
      previous = -Infinity;
      continue;
    }
    if (at - previous > gap) lines.push([]);
    lines[lines.length - 1].push([at, value]);
    previous = at;
  }
  return lines;
}
