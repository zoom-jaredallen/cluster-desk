import {
  createContext,
  useContext,
  useEffect,
  useLayoutEffect,
  useState,
  useSyncExternalStore,
  type ReactNode,
} from "react";
import { Monitor, Moon, Sun, Palette } from "lucide-react";
import { deskRequest, useProfile } from "./desk-profile";
import { preferenceKey } from "./preference-key";
import {
  bootstrap,
  applyIcon,
  changed,
  policyChanged,
  device,
  deviceMode,
  paint,
  persist,
  selected,
  temporary,
  type Mode,
} from "./appearance-runtime";
import { resolvePalette } from "./theme";
import { installBrand } from "./brand";
import type { AppearancePublic } from "./api/generated";
import "./appearance.css";

const choices = [
  { value: "system", label: "System", icon: Monitor },
  { value: "light", label: "Light", icon: Sun },
  { value: "dark", label: "Dark", icon: Moon },
] as const;

const Context = createContext({
  policy: bootstrap,
  ready: false,
  failed: false,
});
// Keep just the public default on sign-out, including updates published in this tab.
let publicDefault = bootstrap;
installBrand(bootstrap);
export function refreshAppearance() {
  window.dispatchEvent(new Event(policyChanged));
  try {
    localStorage.setItem(policyChanged, String(Date.now()));
  } catch {
    /* Refetch on focus. */
  }
}
function watch(refresh: () => void) {
  window.addEventListener(changed, refresh);
  window.addEventListener("storage", refresh);
  return () => {
    window.removeEventListener(changed, refresh);
    window.removeEventListener("storage", refresh);
  };
}
const localSnapshot = () =>
  JSON.stringify([deviceMode(), device(preferenceKey("themeId")), temporary()]);
function useAppearance() {
  const { policy, ready, failed } = useContext(Context);
  const { profile, change } = useProfile();
  useSyncExternalStore(watch, localSnapshot);
  const { theme, account, palette, id, retired } = selected(policy, profile);
  function choose(next: Mode) {
    if (account)
      change({
        theme: next,
        dark: next === "system" ? undefined : next === "dark",
      });
    else persist("theme", next);
  }
  function select(next: string) {
    if (!ready || (next !== "default" && !policy.approved.includes(next)))
      return;
    if (account) change({ themeId: next, themeRetired: undefined });
    else persist("themeId", next);
  }
  return {
    theme,
    choose,
    account,
    palette,
    id,
    retired,
    select,
    policy,
    ready,
    failed,
    temporary: temporary(),
  };
}

export function AppearanceProvider({
  enabled,
  revision,
  children,
}: {
  enabled: boolean;
  revision?: string;
  children: ReactNode;
}) {
  const [loaded, setPolicy] = useState<AppearancePublic>();
  const policy = loaded ?? publicDefault;
  const [failed, fail] = useState(false);
  const supported = enabled && !!revision;
  useEffect(() => {
    if (!supported) return;
    let controller: AbortController;
    let timer: number;
    function load() {
      controller?.abort();
      window.clearTimeout(timer);
      controller = new AbortController();
      timer = window.setTimeout(() => {
        controller.abort();
        fail(true);
      }, 8000);
      const signal = controller.signal;
      deskRequest<AppearancePublic>("appearance", "GET", undefined, {}, signal)
        .then((data) => {
          if (signal.aborted) return;
          if (
            !data.approved?.includes(data.defaultId) ||
            !Array.isArray(data.themes)
          )
            throw Error("Unavailable themes");
          publicDefault = {
            ...data,
            approved: [data.defaultId],
            themes: [resolvePalette(data)],
          };
          setPolicy(data);
          fail(false);
        })
        .catch(() => {
          if (!signal.aborted) fail(true);
        })
        .finally(() => {
          if (!signal.aborted) window.clearTimeout(timer);
        });
    }
    const sync = (event: StorageEvent) => {
      if (event.key === policyChanged) load();
    };
    load();
    window.addEventListener(policyChanged, load);
    window.addEventListener("storage", sync);
    return () => {
      controller.abort();
      window.clearTimeout(timer);
      window.removeEventListener(policyChanged, load);
      window.removeEventListener("storage", sync);
    };
  }, [supported, revision]);
  useLayoutEffect(() => {
    installBrand(policy);
    applyIcon(policy.icon);
  }, [policy]);
  // Only gate the initial authenticated paint. A later refresh never unmounts a workspace.
  if (supported && !loaded && !failed)
    return <p role="status">Opening your workspace…</p>;
  return (
    <Context.Provider
      value={{ policy, ready: supported && !!loaded && !failed, failed }}
    >
      <ApplyAppearance enabled={enabled} />
      {children}
    </Context.Provider>
  );
}
function ApplyAppearance({ enabled }: { enabled: boolean }) {
  const { theme, palette, policy, ready, retired, select, id } =
    useAppearance();
  const { profile } = useProfile();
  const [removed, notify] = useState(false);
  useLayoutEffect(() => {
    const mode = enabled ? theme : "system";
    if (enabled)
      try {
        localStorage.setItem("clusterdesk.paint", mode);
      } catch {}
    return paint(enabled ? palette : resolvePalette(policy), mode);
  }, [enabled, palette, theme, policy]);
  useEffect(() => {
    if (ready && retired) {
      notify(true);
      select("default");
    }
  }, [ready, retired]);
  return (removed || profile?.themeRetired) && id === "default" ? (
    <div className="desk-error" role="status">
      Your previous theme is unavailable. Using the installation default.
    </div>
  ) : null;
}
export function Appearance({
  showPicker = true,
  quickPalette = false,
}: {
  showPicker?: boolean;
  quickPalette?: boolean;
}) {
  const { theme, choose, temporary, policy, ready, select, id, retired } =
    useAppearance();
  if (!showPicker) return null;
  const { icon: Icon, label } =
    choices.find((c) => c.value === theme) ?? choices[0];
  const title =
    "Colour theme · " + label + (temporary ? " · This session only" : "");
  return (
    <>
      <label className="appearance-picker" title={title}>
        <Icon size={18} aria-hidden="true" />
        <select
          aria-label="Colour theme"
          title={title}
          value={theme}
          onChange={(e) => choose(e.target.value as Mode)}
        >
          {choices.map((c) => (
            <option key={c.value} value={c.value}>
              {c.label}
            </option>
          ))}
        </select>
      </label>
      {quickPalette && ready && (
        <label className="appearance-picker" title="Approved themes">
          <Palette size={18} aria-hidden="true" />
          <select
            aria-label="Approved themes"
            value={retired ? "default" : id}
            onChange={(e) => select(e.target.value)}
          >
            <option value="default">
              Follow default · {resolvePalette(policy).name}
            </option>
            {policy.approved.map((key) => (
              <option key={key} value={key}>
                {resolvePalette(policy, key).name}
              </option>
            ))}
          </select>
        </label>
      )}
    </>
  );
}
export function AppearanceSettings() {
  const {
    theme,
    choose,
    account,
    temporary,
    policy,
    ready,
    failed,
    id,
    retired,
    select,
  } = useAppearance();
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
      {failed && (
        <p role="alert">
          Could not load approved themes.{" "}
          <button onClick={refreshAppearance}>Retry</button>
        </p>
      )}
      {ready &&
        (policy.approved.length === 1 ? (
          <p>Theme · {resolvePalette(policy).name}</p>
        ) : (
          <fieldset className="approved-themes">
            <legend>Theme</legend>
            {["default", ...policy.approved].map((key) => {
              const item = resolvePalette(policy, key);
              return (
                <label key={key}>
                  <input
                    type="radio"
                    name="palette"
                    value={key}
                    checked={key === (retired ? "default" : id)}
                    onChange={() => select(key)}
                  />
                  <span
                    className="theme-swatch"
                    aria-hidden="true"
                    style={{
                      backgroundColor: item.light.panel,
                      borderLeftColor: item.light.nav,
                    }}
                  >
                    {[item.light, item.dark].map((p, i) => (
                      <span key={i} style={{ backgroundColor: p.panel }}>
                        <i style={{ backgroundColor: p.button }} />
                      </span>
                    ))}
                  </span>
                  <span>
                    {key === "default"
                      ? "Follow default · " + item.name
                      : item.name}
                  </span>
                </label>
              );
            })}
          </fieldset>
        ))}
    </div>
  );
}
