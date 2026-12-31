import { gzipAsync } from "@gfx/zopfli";
import { gunzipSync, gzipSync } from "node:zlib";

// Spend extra build time only on large scripts. Compare with the existing
// encoder and verify the exact bytes before publishing a different stream.
export async function compressAsset(name, source) {
  const standard = gzipSync(source, { level: 9 });
  if (!name.endsWith(".js") || source.length < 256 * 1024) return standard;
  const smaller = await gzipAsync(source, { numiterations: 1 });
  if (smaller.length >= standard.length) return standard;
  if (!gunzipSync(smaller).equals(source))
    throw new Error("Compressed script failed round trip: " + name);
  return smaller;
}
