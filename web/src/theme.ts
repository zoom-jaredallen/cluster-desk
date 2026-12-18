import type { AppearancePublic, DeskTheme, ThemeColors } from "./api/generated";
import catalog from "../../internal/app/appearance-presets.json" with { type: "json" };

export const presets: DeskTheme[] = catalog;
const white = "#FFFFFF",
  black = "#000000";

function channels(hex: string) {
  if (!/^#[\da-f]{6}$/i.test(hex))
    throw Error("Expected a six-digit hex color.");
  return [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
}

export function luminance(hex: string) {
  return channels(hex).reduce((sum, byte, i) => {
    const v = byte / 255;
    return (
      sum +
      [0.2126, 0.7152, 0.0722][i] *
        (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)
    );
  }, 0);
}
export function contrast(a: string, b: string) {
  const x = luminance(a) + 0.05,
    y = luminance(b) + 0.05;
  return Math.max(x, y) / Math.min(x, y);
}

function mix(a: string, b: string, amount: number) {
  const other = channels(b);
  return (
    "#" +
    channels(a)
      .map((c, i) =>
        Math.round(c + (other[i] - c) * amount)
          .toString(16)
          .padStart(2, "0"),
      )
      .join("")
  );
}
function label(bg: string) {
  return contrast(white, bg) >= contrast(black, bg) ? white : black;
}
export function legible(foreground: string, background: string, min = 4.5) {
  if (contrast(foreground, background) >= min) return foreground;
  const end = label(background);
  // Search in sRGB and check rounded bytes, including borderline 4.5:1 pairs.
  let lo = 0,
    hi = 1;
  for (let i = 0; i < 10; i++) {
    const mid = (lo + hi) / 2;
    if (contrast(mix(foreground, end, mid), background) >= min) hi = mid;
    else lo = mid;
  }
  return mix(foreground, end, hi);
}

type Policy = Pick<AppearancePublic, "approved" | "themes" | "defaultId">;
export function resolvePalette(policy: Policy, selection?: string): DeskTheme {
  const find = (id?: string) =>
    id &&
    policy.approved.includes(id) &&
    (presets.find((p) => p.id === id) ||
      policy.themes.find((p) => p.id === id));
  return find(selection) || find(policy.defaultId) || presets[0];
}

export function tokens(
  colors: ThemeColors,
  dark: boolean,
): Record<string, string> {
  const { nav, panel, button } = colors;
  const original = dark ? presets[0].dark : presets[0].light;
  const classic = panel === original.panel && colors.accent === original.accent;
  const neutral = dark ? white : black;
  const canvas = classic
    ? dark
      ? "#101D27"
      : "#F3F6F8"
    : mix(panel, dark ? black : nav, dark ? 0.24 : 0.044);
  const wash = classic
    ? dark
      ? "#214357"
      : "#E6F4FC"
    : mix(panel, colors.accent, dark ? 0.115 : 0.08);
  const surfaces = [panel, canvas, wash];
  const hardest = surfaces.reduce((a, b) =>
    contrast(neutral, a) < contrast(neutral, b) ? a : b,
  );
  const ink = classic
    ? dark
      ? "#E5EFF5"
      : "#183246"
    : legible(mix(panel, neutral, 0.88), hardest);
  const accent = legible(colors.accent, hardest);
  const hover = mix(button, label(button) === white ? black : white, 0.15);
  const navActive =
    contrast(mix(nav, white, 0.1), white) >= 4.5
      ? mix(nav, white, 0.1)
      : mix(nav, black, 0.16);
  const navAccent = legible(
    dark ? colors.accent : button,
    luminance(navActive) > luminance(nav) ? navActive : nav,
  );
  return {
    "--nav": nav,
    "--on-nav": white,
    "--nav-muted": legible(mix(nav, white, 0.7), nav),
    "--nav-active": navActive,
    "--nav-selected": legible(white, navActive),
    "--nav-accent": navAccent,
    "--panel": panel,
    "--canvas": canvas,
    "--wash": wash,
    "--subtle": mix(panel, colors.accent, 0.04),
    "--ink": ink,
    "--muted": legible(mix(panel, ink, 0.68), hardest),
    "--line": mix(panel, ink, dark ? 0.21 : 0.16),
    "--control-line": legible(mix(panel, ink, 0.4), hardest, 3),
    "--accent": accent,
    "--focus": accent,
    "--info-line": mix(panel, accent, 0.44),
    "--primary-bg": button,
    "--primary-line": legible(button, hardest, 3),
    "--on-primary": label(button),
    "--primary-hover": hover,
    "--primary-hover-text": label(hover),
    "--chart-blue": legible(colors.accent, hardest, 3),
    "--terminal-bg": panel,
    "--terminal-fg": ink,
    "--warning-bg": dark ? "#443317" : "#FFF4DC",
    "--warning-text": dark ? "#FFDA93" : "#774704",
    "--chart-green": legible(dark ? "#61CCA0" : "#168468", hardest, 3),
    "--chart-amber": legible(dark ? "#F6BE64" : "#AD630A", hardest, 3),
    "--chart-red": legible(dark ? "#FE828C" : "#BD3942", hardest, 3),
  };
}
