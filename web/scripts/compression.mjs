import { gzipAsync } from "@gfx/zopfli";
import { gunzipSync, gzipSync } from "node:zlib";

// Spend extra build time only on large scripts and styles. Compare with the existing
// encoder and verify the exact bytes before publishing a different stream.
export async function compressAsset(name, source) {
  const standard = gzipSync(source, { level: 9 });
  const eligible = (name.endsWith(".js") && source.length >= 128 * 1024) ||
    (name.endsWith(".css") && source.length >= 64 * 1024);
  if (!eligible) return standard;
  const smaller = await gzipAsync(source, { numiterations: 1 });
  if (smaller.length >= standard.length) return standard;
  if (!gunzipSync(smaller).equals(source))
    throw new Error("Compressed asset failed round trip: " + name);
  return smaller;
}
