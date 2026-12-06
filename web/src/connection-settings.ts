export const defaults = { quality: 6, compression: 2, scale: true };
export type Settings = typeof defaults;
const key = "clusterdesk.console.v1";
function level(x: unknown, fallback: number) {
  return typeof x === "number" && Number.isInteger(x) && x >= 0 && x <= 9
    ? x
    : fallback;
}
export function settings(): Settings {
  try {
    return displaySettings(localStorage.getItem(key));
  } catch {
    return { ...defaults };
  }
}
export function displaySettings(raw: string | null): Settings {
  try {
    const s = JSON.parse(raw || "{}");
    return {
      quality: level(s.quality, 6),
      compression: level(s.compression, 2),
      scale: typeof s.scale === "boolean" ? s.scale : true,
    };
  } catch {
    return { ...defaults };
  }
}
export function save(s: Settings) {
  try {
    localStorage.setItem(key, JSON.stringify(s));
    return true;
  } catch {
    return false;
  }
}
export function gateway(raw?: string) {
  if (!raw) return;
  try {
    const u = new URL(raw);
    if (
      u.protocol === "https:" &&
      !u.username &&
      !u.password &&
      !u.search &&
      !u.hash.includes("?")
    )
      return u;
  } catch {
    return;
  }
}
