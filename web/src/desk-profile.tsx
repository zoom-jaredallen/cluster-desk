import {
  createContext,
  useContext,
  useEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { Star } from "lucide-react";
import type { DeskProfile } from "./api/generated";

export async function deskRequest<T>(
  path: string,
  method = "GET",
  body?: unknown,
  extra: Record<string, string> = {},
): Promise<T> {
  const response = await fetch("/api/v1/desk/" + path, {
    method,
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
    throw Error(
      detail.message || "Request failed (HTTP " + response.status + ")",
    );
  }
  return response.json();
}
type ProfileContext = {
  profile?: DeskProfile;
  change: (patch: Partial<DeskProfile>) => void;
  pending: boolean;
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
    let live = true;
    deskRequest<DeskProfile>("profile")
      .then((p) => {
        if (live) {
          last.current = p;
          set(p);
        }
      })
      .catch((e) => {
        if (live) fail("Could not load preferences. " + e.message);
      });
    return () => {
      live = false;
    };
  }, [enabled]);
  function change(patch: Partial<DeskProfile>) {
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
        set((old) => old && { ...old, revision: next.revision });
      })
      .catch((e) => {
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
    <Context.Provider value={{ profile, change, pending }}>
      {error && (
        <div className="desk-error" role="alert">
          {error} <button onClick={() => location.reload()}>Reload</button>
        </div>
      )}
      {children}
    </Context.Provider>
  );
}

export function PinPage({ label, url }: { label: string; url: string }) {
  const { profile, change } = useProfile();
  if (!profile) return null;
  const pinned = profile.favourites.some((f) => f.url === url);
  const title = pinned ? "Remove from favourites" : "Add to favourites";
  return (
    <button
      title={title}
      aria-label={title}
      aria-pressed={pinned}
      onClick={() =>
        change({
          favourites: pinned
            ? profile.favourites.filter((f) => f.url !== url)
            : [...profile.favourites, { name: label.slice(0, 160), url }],
        })
      }
    >
      <Star size={17} fill={pinned ? "currentColor" : "none"} />
    </button>
  );
}

export function FavouriteLinks({ close }: { close: () => void }) {
  const { profile } = useProfile();
  if (!profile?.favourites.length) return null;
  return (
    <div role="group" aria-label="Pinned pages">
      <p className="nav-group">Favourites</p>
      {profile.favourites.slice(0, 6).map((f) => (
        <a
          key={f.url}
          href={f.url}
          title={f.name}
          aria-label={"Favourite · " + f.name}
          onClick={close}
        >
          <Star />
          <span
            style={{
              overflow: "hidden",
              textOverflow: "ellipsis",
              whiteSpace: "nowrap",
            }}
          >
            {f.name}
          </span>
        </a>
      ))}
      {profile.favourites.length > 6 && (
        <a href="#/settings" onClick={close}>
          All favourites
        </a>
      )}
    </div>
  );
}
