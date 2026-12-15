import { useLayoutEffect, useSyncExternalStore } from "react";
import { Monitor, Moon, Sun } from "lucide-react";
import { useProfile } from "./desk-profile";
import { isSharedLogin, preferenceKey } from "./preference-key";
import "./appearance.css";

const choices = [
  { value: "system", label: "System", icon: Monitor },
  { value: "light", label: "Light", icon: Sun },
  { value: "dark", label: "Dark", icon: Moon },
] as const;
type Theme = (typeof choices)[number]["value"];

// The header and settings both subscribe, even when server profiles or
// browser storage are unavailable. Only the current identity's key is read.
const memory = new Map<string, Theme>();
const changed = "clusterdesk-appearance";
function watch(refresh: () => void) {
  window.addEventListener(changed, refresh);
  window.addEventListener("storage", refresh);
  return () => {
    window.removeEventListener(changed, refresh);
    window.removeEventListener("storage", refresh);
  };
}
function deviceTheme(): Theme | undefined {
  const key = preferenceKey("theme");
  if (memory.has(key)) return memory.get(key);
  try {
    const value = localStorage.getItem(key);
    if (value === "light" || value === "dark" || value === "system")
      return value;
    const legacy = localStorage.getItem("clusterdesk.vm.dark");
    if (legacy === "true" || legacy === "false")
      return legacy === "true" ? "dark" : "light";
  } catch {
    // The device may only support in-memory preferences.
  }
}
function useAppearance() {
  const { profile, change } = useProfile();
  const local = useSyncExternalStore(watch, deviceTheme);
  const previous =
    profile?.theme ??
    (profile?.dark == null ? undefined : profile.dark ? "dark" : "light");
  const account = !!profile && !isSharedLogin();
  const theme = account
    ? (previous ?? "system")
    : (local ?? previous ?? "system");
  function choose(next: Theme) {
    if (account) {
      change({
        theme: next,
        dark: next === "system" ? undefined : next === "dark",
      });
      return;
    }
    const key = preferenceKey("theme");
    try {
      localStorage.setItem(key, next);
      memory.delete(key);
    } catch {
      memory.set(key, next);
    }
    window.dispatchEvent(new Event(changed));
  }
  return {
    theme,
    choose,
    account,
    temporary: memory.has(preferenceKey("theme")),
  };
}

export function Appearance({ showPicker = true }: { showPicker?: boolean }) {
  const { theme, choose, temporary } = useAppearance();
  useLayoutEffect(() => {
    const media = window.matchMedia("(prefers-color-scheme: dark)");
    function paint() {
      const dark = theme === "dark" || (theme === "system" && media.matches);
      const root = document.documentElement;
      root.classList.toggle("vm-dark", dark);
      root.style.colorScheme = dark ? "dark" : "light";
      document
        .querySelector('meta[name="theme-color"]')
        ?.setAttribute("content", dark ? "#101d27" : "#102c40");
    }
    paint();
    try {
      localStorage.setItem("clusterdesk.paint", theme);
    } catch {
      /* Optional first-paint hint. */
    }
    if (theme !== "system") return;
    media.addEventListener("change", paint);
    return () => media.removeEventListener("change", paint);
  }, [theme]);
  if (!showPicker) return null;
  const { icon: Icon, label } =
    choices.find((c) => c.value === theme) ?? choices[0];
  const help =
    "Colour theme · " + label + (temporary ? " · This session only" : "");
  return (
    <label className="appearance-picker" title={help}>
      <Icon size={18} aria-hidden="true" />
      <select
        aria-label="Colour theme"
        title={help}
        value={theme}
        onChange={(e) => choose(e.target.value as Theme)}
      >
        {choices.map((c) => (
          <option key={c.value} value={c.value}>
            {c.label}
          </option>
        ))}
      </select>
    </label>
  );
}
export function AppearanceSettings() {
  const { theme, choose, account, temporary } = useAppearance();
  return (
    <div>
      <div
        className="appearance-choices"
        role="radiogroup"
        aria-label="Colour theme"
      >
        {choices.map(({ value, label, icon: Icon }) => (
          <label key={value}>
            <input
              type="radio"
              name="colour-theme"
              value={value}
              checked={value === theme}
              onChange={() => choose(value)}
            />
            <Icon size={16} aria-hidden="true" />
            {label}
          </label>
        ))}
      </div>
      <p className="hint">
        {temporary
          ? "Browser storage is unavailable. This choice lasts until reload."
          : account
            ? "System follows the appearance of each device."
            : "Saved in this browser for this login. System follows the device."}
      </p>
    </div>
  );
}
