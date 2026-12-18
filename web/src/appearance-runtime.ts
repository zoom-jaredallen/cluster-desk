import type {
  AppearancePublic,
  DeskProfile,
  DeskTheme,
  Identity,
} from "./api/generated";
import type { Terminal } from "@xterm/xterm";
import { resolvePalette, tokens } from "./theme";
import { preferenceKey, isSharedLogin } from "./preference-key";

export type Mode = "system" | "light" | "dark";
const fallback: AppearancePublic = {
  revision: "",
  defaultId: "classic",
  name: "Cluster Desk",
  themes: [],
  approved: ["classic"],
};

function initial(): AppearancePublic {
  const content = document.querySelector<HTMLMetaElement>(
    'meta[name="desk-appearance"]',
  )?.content;
  if (content)
    try {
      const data = JSON.parse(
        new TextDecoder().decode(
          Uint8Array.from(atob(content), (c) => c.charCodeAt(0)),
        ),
      );
      if (data?.name && data.defaultId && Array.isArray(data.themes))
        return { ...data, approved: [data.defaultId] };
    } catch {
      /* Static assets and pre-upgrade installations use Classic. */
    }
  return fallback;
}
export const bootstrap = initial();
export function applyIcon(url?: string) {
  const icon = document.querySelector<HTMLLinkElement>('link[rel="icon"]');
  if (icon && icon.getAttribute("href") !== (url || "data:,"))
    icon.setAttribute("href", url || "data:,");
}

export function paint(palette: DeskTheme, mode: Mode) {
  const media = matchMedia("(prefers-color-scheme: dark)");
  const root = document.documentElement;
  function apply() {
    const dark = mode === "dark" || (mode === "system" && media.matches);
    const values = tokens(dark ? palette.dark : palette.light, dark);
    root.classList.toggle("vm-dark", dark);
    root.style.colorScheme = dark ? "dark" : "light";
    for (const [key, value] of Object.entries(values))
      root.style.setProperty(key, value);
    document
      .querySelector('meta[name="theme-color"]')
      ?.setAttribute("content", dark ? values["--canvas"] : values["--nav"]);
    root.dataset.theme = palette.id;
    root.dataset.appearance = String(Number(root.dataset.appearance || 0) + 1);
  }
  apply();
  if (mode === "system") media.addEventListener("change", apply);
  return () => media.removeEventListener("change", apply);
}

export function terminalAppearance(term: Terminal) {
  const root = document.documentElement;
  const update = () => {
    const style = getComputedStyle(root);
    term.options.theme = {
      background: style.getPropertyValue("--terminal-bg").trim(),
      foreground: style.getPropertyValue("--terminal-fg").trim(),
      cursor: style.getPropertyValue("--accent").trim(),
      selectionBackground: style.getPropertyValue("--wash").trim(),
    };
  };
  update();
  const observer = new MutationObserver(update);
  observer.observe(root, {
    attributes: true,
    attributeFilter: ["data-appearance"],
  });
  return () => observer.disconnect();
}

export function scopeOf(identity: Identity) {
  return [
    identity.clusterName || location.hostname,
    JSON.stringify([identity.mode, identity.profileID, identity.username]),
    identity.mode !== "local" && identity.authMethod !== "password",
  ] as const;
}
export const changed = "clusterdesk-appearance";
export const policyChanged = "clusterdesk-policy";
const memory = new Map<string, string>();
export function temporary() {
  return (
    memory.has(preferenceKey("theme")) || memory.has(preferenceKey("themeId"))
  );
}
export function device(key: string) {
  if (memory.has(key)) return memory.get(key);
  try {
    return localStorage.getItem(key) ?? undefined;
  } catch {
    return;
  }
}
export function deviceMode(): Mode | undefined {
  const value = device(preferenceKey("theme"));
  if (value === "system" || value === "light" || value === "dark") return value;
  const old = device("clusterdesk.vm.dark");
  return old === "true" ? "dark" : old === "false" ? "light" : undefined;
}
export function persist(key: "theme" | "themeId", value: string) {
  const scoped = preferenceKey(key);
  try {
    localStorage.setItem(scoped, value);
    memory.delete(scoped);
  } catch {
    memory.set(scoped, value);
  }
  window.dispatchEvent(new Event(changed));
}
export function selected(policy: AppearancePublic, profile?: DeskProfile) {
  const account = !!profile && !isSharedLogin();
  const mode =
    profile?.theme ??
    (profile?.dark == null ? undefined : profile.dark ? "dark" : "light");
  const theme = (account ? mode : (deviceMode() ?? mode)) ?? "system";
  const id =
    (account ? profile.themeId : device(preferenceKey("themeId"))) || "default";
  const palette = resolvePalette(policy, id);
  const retired = id !== "default" && palette.id !== id;
  return { theme, account, palette, id, retired };
}
