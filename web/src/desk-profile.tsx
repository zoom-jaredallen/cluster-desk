import {
  createContext,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { useTab } from "./tab-memory";
import { isSharedLogin } from "./preference-key";
import type { DeskProfile } from "./api/generated";

export class DeskResponseError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

export async function deskRequest<T>(
  path: string,
  method = "GET",
  body?: unknown,
  extra: Record<string, string> = {},
  signal?: AbortSignal,
): Promise<T> {
  const response = await fetch("/api/v1/desk/" + path, {
    method,
    signal,
    cache: "no-store",
    credentials: "same-origin",
    headers: {
      "X-ClusterDesk-Request": "1",
      "Content-Type":
        body instanceof File ? "application/octet-stream" : "application/json",
      ...extra,
    },
    body:
      body === undefined
        ? undefined
        : body instanceof File
          ? body
          : JSON.stringify(body),
  });
  if (response.status === 401)
    window.dispatchEvent(new Event("clusterdesk-session-expired"));
  if (!response.ok) {
    const detail = await response.json().catch(() => ({}));
    throw new DeskResponseError(
      response.status,
      detail?.message || "Request failed (HTTP " + response.status + ")",
    );
  }
  return response.json();
}
type ProfileContext = {
  profile?: DeskProfile;
  change: (patch: Partial<DeskProfile>) => void;
  pending: boolean;
  blocked?: boolean;
  privateFavourites?: DeskProfile["favourites"];
  accountLinks?: boolean;
  shareLinks?: (on: boolean) => void;
};
const Context = createContext<ProfileContext>({
  change: () => {},
  pending: false,
});
export const useProfile = () => useContext(Context);
export function ProfileProvider({
  enabled,
  children,
}: {
  enabled: boolean;
  children: ReactNode;
}) {
  const [profile, set] = useState<DeskProfile>(),
    [error, fail] = useState(""),
    [pending, busy] = useState(false);
  const last = useRef<DeskProfile | undefined>(undefined),
    chain = useRef(Promise.resolve()),
    count = useRef(0);
  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    function read() {
      const before = last.current;
      if (count.current) return;
      deskRequest<DeskProfile>(
        "profile",
        "GET",
        undefined,
        {},
        controller.signal,
      )
        .then((p) => {
          if (
            !controller.signal.aborted &&
            last.current === before &&
            !count.current
          ) {
            last.current = p;
            set(p);
            fail("");
          }
        })
        .catch((e) => {
          if (!controller.signal.aborted && !before)
            fail("Could not load preferences. " + e.message);
        });
    }
    function sync(event: StorageEvent) {
      if (event.key === "clusterdesk-profile" && !isSharedLogin()) read();
    }
    read();
    window.addEventListener("storage", sync);
    return () => {
      controller.abort();
      window.removeEventListener("storage", sync);
    };
  }, [enabled]);
  const [share, shareLinks] = useTab("account-links", false);
  const [links, saveLinks] = useTab<Pick<DeskProfile, "views" | "favourites">>(
    "private-links",
    { views: [], favourites: [] },
  );
  const accountLinks = !isSharedLogin() || (!!profile && share);
  function change(patch: Partial<DeskProfile>) {
    if (!accountLinks && (patch.views || patch.favourites)) {
      const {
        views = links.views,
        favourites = links.favourites,
        ...rest
      } = patch;
      saveLinks({ views, favourites });
      patch = rest;
      if (!Object.keys(patch).length) return;
    }
    if (!enabled || !last.current) return;
    set((old) => old && { ...old, ...patch });
    busy(true);
    count.current++;
    chain.current = chain.current
      .then(async () => {
        if (!last.current) return;
        const next = await deskRequest<DeskProfile>("profile", "PUT", {
          ...last.current,
          ...patch,
        });
        last.current = next;
        if ("theme" in patch || "themeId" in patch) {
          try {
            localStorage.setItem("clusterdesk-profile", String(Date.now()));
          } catch {
            /* Optional window sync. */
          }
        }
        if (count.current === 1) set(next);
        else set((old) => old && { ...old, revision: next.revision });
      })
      .catch((e) => {
        if (last.current) set(last.current);
        last.current = undefined;
        fail("Preferences were not saved. " + e.message);
      })
      .finally(() => {
        if (!--count.current) busy(false);
      });
  }
  if (enabled && !profile && !error)
    return <p role="status">Opening your workspace…</p>;
  return (
    <Context.Provider
      value={{
        profile: profile && !accountLinks ? { ...profile, ...links } : profile,
        change,
        pending,
        blocked: !!error,
        privateFavourites: accountLinks ? undefined : links.favourites,
        accountLinks,
        shareLinks,
      }}
    >
      {error && (
        <div className="desk-error" role="alert">
          {error} <button onClick={() => location.reload()}>Reload</button>
        </div>
      )}
      {children}
    </Context.Provider>
  );
}
