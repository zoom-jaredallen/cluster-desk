import { createHash } from "node:crypto";
import { readdir } from "node:fs/promises";

export async function discoverSuites(directory, seed) {
  const files = (await readdir(directory, { withFileTypes: true }))
    .filter(entry => entry.isFile() && /^[a-z0-9-]+\.suite\.mjs$/.test(entry.name))
    .map(entry => entry.name)
    .sort();
  if (!files.length) throw Error("No offline browser suites found");
  if (!seed) return files;
  // Rank filenames independently so adding a suite preserves the relative
  // order of existing suites for a given seed.
  const ranks = new Map(files.map(file => [
    file, createHash("sha256").update(JSON.stringify([seed, file])).digest(),
  ]));
  return files.sort((a, b) => Buffer.compare(ranks.get(a), ranks.get(b)));
}
