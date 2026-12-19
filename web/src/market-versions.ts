import type {
  ApplicationChartChoice,
  ApplicationVersion,
} from "./api/generated";

const stable = /^v?(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/;
function compareStable(a: string, b: string) {
  const l = a.replace(/^v/, "").split("."),
    r = b.replace(/^v/, "").split(".");
  for (let i = 0; i < 3; i++) {
    if (l[i] !== r[i])
      return l[i].length - r[i].length || (l[i] < r[i] ? -1 : 1);
  }
  return 0;
}
export function newerStable(upstream?: string, selected?: string) {
  return (
    !!upstream &&
    !!selected &&
    stable.test(upstream) &&
    stable.test(selected) &&
    compareStable(upstream, selected) > 0
  );
}

// Select only stable charts bound to an exact package in this signed history.
// Two different archives under the same version are ambiguous and excluded.
export function chartOptions(
  choices: ApplicationChartChoice[],
  versions: ApplicationVersion[],
) {
  const found = new Map<string, ApplicationChartChoice>(),
    ambiguous = new Set<string>();
  for (const pin of versions) {
    const choice = choices.find(
      (c) => c.version === pin.version && c.digest === pin.digest,
    );
    if (!choice || !choice.chartDigest || !stable.test(choice.chartVersion))
      continue;
    const version = choice.chartVersion.replace(/^v/, "");
    const prior = found.get(version);
    if (prior && prior.chartDigest !== choice.chartDigest)
      ambiguous.add(version);
    if (!prior) found.set(version, choice);
  }
  return [...found]
    .filter(([k]) => !ambiguous.has(k))
    .sort(([a], [b]) => compareStable(b, a))
    .map(([, c]) => c);
}
