import type { AppearanceConfig, ThemeColors, DeskTheme } from "./api/generated";

export type Mode = "light" | "dark";
export type Seeds = Partial<Record<"primary" | "nav" | "tint", string>>;
export const roles = ["accent", "button", "nav", "panel"] as const;
export const isHex = (value: string) => /^#[\da-f]{6}$/i.test(value);
export function validName(name: string) {
  const length = [...name.trim()].length;
  return (
    length > 0 &&
    length <= 40 &&
    !/[\p{Cc}\p{Cf}<>\uFFFD\u2028\u2029]/u.test(name)
  );
}

export function customId() {
  // randomUUID requires a secure context. Labs can serve the console over HTTP.
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6] & 15) | 64;
  bytes[8] = (bytes[8] & 63) | 128;
  return (
    "custom-" +
    Array.from(
      bytes,
      (b, i) =>
        ([4, 6, 8, 10].includes(i) ? "-" : "") +
        b.toString(16).padStart(2, "0"),
    ).join("")
  );
}

export function setApproval(config: AppearanceConfig, id: string, on: boolean) {
  if (id === config.defaultId || config.approved.includes(id) === on)
    return config;
  return {
    ...config,
    approved: on
      ? [...config.approved, id]
      : config.approved.filter((key) => key !== id),
  };
}

export function sameTheme(a: DeskTheme, b: DeskTheme) {
  return (
    a.id === b.id &&
    a.name === b.name &&
    a.base === b.base &&
    roles.every(
      (role) =>
        a.light[role] === b.light[role] && a.dark[role] === b.dark[role],
    )
  );
}

// Compare the normalized review to a fresh read after an ambiguous write.
export function sameAppearance(a: AppearanceConfig, b: AppearanceConfig) {
  return (
    a.name === b.name &&
    a.defaultId === b.defaultId &&
    (a.logo || "") === (b.logo || "") &&
    (a.icon || "") === (b.icon || "") &&
    a.approved.length === b.approved.length &&
    a.approved.every((id) => b.approved.includes(id)) &&
    a.themes.length === b.themes.length &&
    a.themes.every((theme) => b.themes.some((other) => sameTheme(theme, other)))
  );
}

function tint(hex: string, mode: Mode) {
  const light = mode === "light";
  return (
    "#" +
    [1, 3, 5]
      .map((i) => {
        const channel = parseInt(hex.slice(i, i + 2), 16);
        return Math.round(light ? 255 * 0.9 + channel * 0.1 : channel * 0.24)
          .toString(16)
          .padStart(2, "0");
      })
      .join("")
  );
}

export function resolveColors(
  mode: Mode,
  initial: ThemeColors,
  seeds: Seeds,
  overrides: Partial<ThemeColors>,
  {
    legible,
    luminance,
    contrast,
  }: Pick<typeof import("./theme"), "legible" | "luminance" | "contrast">,
) {
  const issues: {
    role: keyof ThemeColors | keyof Seeds;
    message: string;
    suggestion: string;
    seed?: boolean;
  }[] = [];
  const source = { ...seeds };
  for (const key of Object.keys(source) as (keyof Seeds)[]) {
    if (!isHex(source[key]!)) {
      issues.push({
        role: key,
        seed: true,
        message: "Enter a color in #RRGGBB format.",
        suggestion: "",
      });
      delete source[key];
    }
  }
  const generated = {
    panel: source.tint ? tint(source.tint, mode) : initial.panel,
    button: source.primary ?? initial.button,
    nav: source.nav ? legible(source.nav, "#ffffff", 4.5) : initial.nav,
    accent: initial.accent,
  };
  const applied = { ...generated };
  for (const role of roles) {
    const value = overrides[role];
    if (value === undefined) continue;
    if (isHex(value)) applied[role] = value;
    else
      issues.push({
        role,
        message: "Enter a color in #RRGGBB format.",
        suggestion: "",
      });
  }
  const l = luminance(applied.panel);
  if (mode === "light" ? l < 0.7 : l > 0.08) {
    issues.push({
      role: "panel",
      message:
        mode === "light"
          ? "Use a lighter panel for light mode."
          : "Use a darker panel for dark mode.",
      suggestion: generated.panel,
    });
  } else {
    generated.accent = legible(
      source.primary ?? initial.accent,
      applied.panel,
      4.5,
    );
    if (!isHex(overrides.accent ?? "")) applied.accent = generated.accent;
    check("accent", applied.panel, "Link on panel");
  }
  function check(role: "accent" | "nav", background: string, label: string) {
    const ratio = contrast(applied[role], background);
    if (ratio < 4.5)
      issues.push({
        role,
        message:
          label + " measures " + ratio.toFixed(2) + ":1. It needs 4.5:1.",
        suggestion: legible(applied[role], background, 4.5),
      });
  }
  check("nav", "#ffffff", "White text on navigation");
  return { generated, applied, issues };
}

export type Asset = "logo" | "icon";
export const maxKiB = { logo: 256, icon: 64 };
// Read dimensions and reject APNG before passing a file to a browser decoder.
// The server independently validates, decodes and re-encodes every image.
export function pngSize(bytes: Uint8Array, kind: Asset) {
  const data = new DataView(bytes.buffer, bytes.byteOffset, bytes.length);
  const invalid = Error("Choose a complete static PNG image.");
  if (
    bytes.length < 33 ||
    data.getUint32(0) !== 0x89504e47 ||
    data.getUint32(4) !== 0x0d0a1a0a ||
    data.getUint32(8) !== 13 ||
    data.getUint32(12) !== 0x49484452
  )
    throw invalid;
  const width = data.getUint32(16),
    height = data.getUint32(20);
  if (!width || !height || width > 512 || height > 512)
    throw Error("Choose an image up to 512 × 512 pixels.");
  if (kind === "icon" && (width !== height || width < 32 || width > 256))
    throw Error("Choose a square favicon 32–256 pixels wide.");
  let pixels = false;
  for (let offset = 33; offset + 12 <= bytes.length;) {
    const length = data.getUint32(offset);
    const type = String.fromCharCode(...bytes.subarray(offset + 4, offset + 8));
    offset += 12 + length;
    if (type === "acTL" || type === "fcTL" || type === "fdAT")
      throw Error("Animated PNG images are unavailable. Choose a static PNG.");
    if (type === "IDAT") pixels = true;
    if (type === "IEND" && !length && pixels && offset === bytes.length)
      return [width, height];
  }
  throw invalid;
}
