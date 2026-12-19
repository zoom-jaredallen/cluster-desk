import {
  isMap,
  isSeq,
  isScalar,
  LineCounter,
  parseDocument,
  stringify,
} from "yaml";
import type {
  ApplicationField,
  ApplicationAnswer,
  ApplicationChartChoice,
  ApplicationVersion,
  StorageClaim,
} from "./api/generated";

type Answers = Record<string, ApplicationAnswer>;
export class ValueError extends Error {
  line: number;
  constructor(line: number, message: string) {
    super(message);
    this.line = line;
  }
}
export function editable(fields: ApplicationField[]) {
  return fields.filter(
    (f) =>
      f.helmPath?.length &&
      [
        "boolean",
        "text",
        "enum",
        "integer",
        "quantity",
        "existingFilesystemClaim",
      ].includes(f.type) &&
      f.helmPath.every(
        (k) =>
          /^[a-zA-Z_-][\w-]*$/.test(k) &&
          !["__proto__", "prototype", "constructor"].includes(k),
      ),
  );
}
function scalar(f: ApplicationField, a?: ApplicationAnswer) {
  if (f.type === "existingFilesystemClaim") return a?.name;
  if (a?.value === undefined || a.value === "") return undefined;
  return f.type === "boolean"
    ? a.value === "true"
    : f.type === "integer"
      ? Number(a.value)
      : a.value;
}
export function encodeValues(
  fields: ApplicationField[],
  answers: Answers,
  defaults = false,
  source = "{}",
) {
  const out = parseDocument(source);
  // Controller valuesContent is JSON. Convert the whole tree to block YAML
  // without discarding comments in subsequent hand-edited drafts.
  if (source.startsWith("{")) {
    function block(node: unknown) {
      if (isMap(node) || isSeq(node)) {
        node.flow = false;
        if (isSeq(node)) for (const child of node.items) block(child);
        else for (const item of node.items) block(item.value);
      }
    }
    block(out.contents);
  }
  if (!isMap(out.contents)) throw Error("Expected mapping");
  out.contents.flow = false;
  for (const f of editable(fields)) {
    const v = defaults
      ? f.chartDefaultJson === undefined
        ? undefined
        : JSON.parse(f.chartDefaultJson)
      : scalar(f, answers[f.id]);
    const path = f.helmPath!;
    if (v !== undefined) {
      if (out.getIn(path) !== v) out.setIn(path, v);
    } else if (out.hasIn(path)) {
      out.deleteIn(path);
      for (let i = path.length - 1; i > 0; i--) {
        const parent = path.slice(0, i),
          node = out.getIn(parent);
        if (!isMap(node) || node.items.length) break;
        out.deleteIn(parent);
      }
    }
  }
  return out.toString({ lineWidth: 0 });
}
export function decodeValues(
  text: string,
  fields: ApplicationField[],
  original: Answers,
  claims: StorageClaim[],
  approvedValuesJson?: string,
) {
  const counter = new LineCounter();
  if (
    new TextEncoder().encode(text).length > 16384 ||
    text.split("\n").length > 500
  )
    throw new ValueError(1, "Use at most 16 KiB and 500 lines.");
  const doc = parseDocument(text, {
    lineCounter: counter,
    prettyErrors: false,
    strict: true,
    uniqueKeys: true,
  });
  const error = doc.errors[0] ?? doc.warnings[0];
  if (error)
    throw new ValueError(
      counter.linePos(error.pos[0]).line,
      error.code === "DUPLICATE_KEY"
        ? "Remove the duplicate key."
        : "Check YAML syntax and indentation.",
    );
  const approved = editable(fields),
    answers = { ...original };
  for (const f of approved) delete answers[f.id];
  function fail(node: unknown, message: string): never {
    const pos = (node as { range?: number[] } | null)?.range?.[0] ?? 0;
    throw new ValueError(counter.linePos(pos).line, message);
  }
  const baseline = approvedValuesJson ? JSON.parse(approvedValuesJson) : {};
  const locked = "Keep the approved setting. This path is locked.";
  // Never send an arbitrary values tree. Validate locked subtrees against
  // the plan and return only typed answers for the server to plan again.
  function unchanged(node: unknown, expected: unknown, depth: number): void {
    if (
      depth > 32 ||
      !(isMap(node) || isSeq(node) || isScalar(node)) ||
      node.anchor ||
      node.tag
    )
      fail(node, locked);
    if (isScalar(node)) {
      if (!Object.is(node.value, expected)) fail(node, locked);
      return;
    }
    if (isSeq(node)) {
      if (!Array.isArray(expected) || expected.length !== node.items.length)
        fail(node, locked);
      node.items.forEach((child, index) =>
        unchanged(child, expected[index], depth + 1),
      );
      return;
    }
    if (
      !expected ||
      typeof expected !== "object" ||
      Array.isArray(expected) ||
      Object.keys(expected).length !== node.items.length
    )
      fail(node, locked);
    for (const { key, value } of node.items) {
      if (
        !isScalar(key) ||
        key.anchor ||
        key.tag ||
        typeof key.value !== "string" ||
        !Object.hasOwn(expected, key.value)
      )
        fail(key, locked);
      unchanged(
        value,
        (expected as Record<string, unknown>)[key.value],
        depth + 1,
      );
    }
  }
  function walk(node: unknown, path: string[], fixed: Record<string, unknown>) {
    if (
      path.length > 16 ||
      !isMap(node) ||
      node.anchor ||
      node.tag ||
      (!node.items.length && path.length)
    )
      fail(node, "Use a mapping of approved settings.");
    for (const name of Object.keys(fixed)) {
      if (node.has(name)) continue;
      const next = [...path, name];
      if (
        !approved.some(
          (f) =>
            f.helmPath!.length === next.length &&
            next.every((k, i) => f.helmPath![i] === k),
        )
      )
        fail(node, locked);
    }
    for (const { key, value } of node.items) {
      if (
        !isScalar(key) ||
        key.anchor ||
        key.tag ||
        typeof key.value !== "string"
      )
        fail(key, "Use a plain setting name.");
      const next = [...path, key.value];
      const matches = approved.filter((f) =>
        next.every((k, i) => f.helmPath![i] === k),
      );
      if (!matches.length && Object.hasOwn(fixed, key.value)) {
        unchanged(value, fixed[key.value], next.length);
        continue;
      }
      if (!matches.length)
        fail(
          key,
          "This path is locked or unknown. Use a setting from this profile.",
        );
      const f = matches.find((f) => f.helmPath!.length === next.length);
      if (!f) {
        walk(value, next, (fixed[key.value] ?? {}) as Record<string, unknown>);
        continue;
      }
      if (!isScalar(value) || value.anchor || value.tag)
        fail(key, "Use a single value without aliases or tags.");
      const v = value.value;
      if (f.type === "existingFilesystemClaim") {
        const claim = claims.find((c) => c.name === v && c.uid);
        if (!claim) fail(value, "Choose an existing volume in this namespace.");
        const old = original[f.id];
        if (old?.name === v && old.uid !== claim.uid)
          fail(value, "This volume was replaced. Select it again in Settings.");
        answers[f.id] = { name: claim.name, uid: claim.uid };
        continue;
      }
      if (f.type === "boolean") {
        if (typeof v !== "boolean") fail(value, "Use true or false.");
      } else if (f.type === "integer") {
        if (
          typeof v !== "number" ||
          !Number.isSafeInteger(v) ||
          v < f.minimum! ||
          v > f.maximum!
        )
          fail(
            value,
            "Enter a whole number from " + f.minimum + " to " + f.maximum + ".",
          );
      } else if (
        typeof v !== "string" ||
        !v ||
        v.length > 256 ||
        /[{}\r\n]/.test(v)
      )
        fail(value, "Use a short text value. Quote numeric strings.");
      else if (f.type === "enum" && !f.choices?.includes(v))
        fail(value, "Choose " + f.choices?.join(" or ") + ".");
      answers[f.id] = { value: String(v) };
    }
  }
  walk(doc.contents, [], baseline);
  for (const f of approved)
    if (f.required && !answers[f.id])
      fail(doc.contents, "Provide " + f.helmPath!.join(".") + ".");
  return { answers, formatted: doc.toString({ lineWidth: 0 }) };
}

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
