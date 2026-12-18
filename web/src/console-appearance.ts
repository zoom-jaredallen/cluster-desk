import type { Identity, AppearancePublic, DeskProfile } from "./api/generated";
import {
  bootstrap,
  paint,
  applyIcon,
  selected,
  scopeOf,
  policyChanged,
} from "./appearance-runtime";
import { resolvePalette } from "./theme";
import { setPreferenceScope } from "./preference-key";

// Appearance changes must never request another console ticket or restart xterm.
export function followConsoleAppearance(title: string) {
  let stop = paint(resolvePalette(bootstrap), "system");
  let request: AbortController | undefined;
  async function refresh() {
    request?.abort();
    request = new AbortController();
    const signal = request.signal;
    async function get<T>(path: string): Promise<T> {
      const response = await fetch("/api/v1/" + path, {
        signal,
        cache: "no-store",
      });
      if (!response.ok) throw Error("Appearance unavailable");
      return response.json();
    }
    try {
      const identity = await get<Identity>("session");
      if (signal.aborted) return;
      if (!identity.authenticated || !identity.appearanceRevision) {
        stop();
        stop = paint(resolvePalette(bootstrap), "system");
        return;
      }
      const [policy, profile] = await Promise.all([
        get<AppearancePublic>("desk/appearance"),
        identity.preferences ? get<DeskProfile>("desk/profile") : undefined,
      ]);
      if (signal.aborted) return;
      setPreferenceScope(...scopeOf(identity));
      const { palette, theme } = selected(policy, profile);
      stop();
      stop = paint(palette, theme);
      applyIcon(policy.icon);
      document.title = title + " · " + policy.name;
    } catch {
      /* The viewer remains usable with its last working appearance. */
    }
  }
  const sync = (event: StorageEvent) => {
    if (
      event.key === policyChanged ||
      event.key === "clusterdesk-profile" ||
      event.key?.endsWith(".theme") ||
      event.key?.endsWith(".themeId")
    )
      void refresh();
  };
  window.addEventListener("storage", sync);
  window.addEventListener("focus", refresh);
  window.addEventListener(
    "pagehide",
    () => {
      request?.abort();
      stop();
      window.removeEventListener("storage", sync);
      window.removeEventListener("focus", refresh);
    },
    { once: true },
  );
  void refresh();
}
