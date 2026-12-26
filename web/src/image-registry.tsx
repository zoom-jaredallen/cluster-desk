import { useState } from "react";
import {
  ChevronRight,
  ChevronLeft,
  Search,
  Check,
  TriangleAlert,
} from "lucide-react";
import type {
  ImageProfile,
  ImageProfiles,
  ImageResolution,
  ImageTags,
} from "./api/generated";
import { useData } from "./use-data";
import { parseReference, higherRelease } from "./image-deployment";
export function ImageEvidence({ evidence: e }: { evidence?: ImageResolution }) {
  if (!e)
    return (
      <p className="deploy-hint">
        Inspect a tag from an approved registry, or paste an image pinned with
        @sha256. A manual digest has no verified platform information.
      </p>
    );
  return (
    <div className="deploy-evidence" aria-live="polite">
      <b>
        {e.platforms.length ? (
          <>
            <Check size={16} />
            Linux · {e.platforms.map((a) => a.toUpperCase()).join(" + ")}
          </>
        ) : e.state === "incompatible" ? (
          "No compatible Linux image"
        ) : (
          "Architecture unknown"
        )}
      </b>
      {e.compatibleNodes !== undefined && (
        <p>
          {e.compatibleNodes} nodes match the architecture. Capacity is checked
          separately.
        </p>
      )}
      <details>
        <summary>Digest · {e.digest.slice(7, 19)}…</summary>
        <code>{e.digest}</code>
        <p>Observed {new Date(e.observedAt).toLocaleString()}</p>
      </details>
      <p>
        {e.consumers.length
          ? "Pinned by " + e.consumers.join(", ")
          : "No exact Deployment matches observed."}
      </p>
      <p>
        Cache hints · {e.cachedOn.join(", ") || "None observed"}. A successful
        pull still needs verification.
      </p>
      {e.warnings.map((w) => (
        <p key={w}>
          <TriangleAlert size={14} /> {w}
        </p>
      ))}
    </div>
  );
}
export function ImageRegistry({
  base,
  profiles,
  choose,
  selected,
  inspect,
  busy,
  evidence,
  move,
}: {
  base: string;
  profiles: ImageProfiles;
  choose: (p: ImageProfile, ref: string) => void;
  selected: string;
  inspect: () => void;
  busy: boolean;
  evidence?: ImageResolution;
  move: (c: string) => void;
}) {
  const [index, setIndex] = useState(0);
  const [stack, setStack] = useState([""]);
  const [query, setQuery] = useState("");
  const profile = profiles.items[index] || profiles.items[0];
  const [path, setPath] = useState("");
  const repo = path || profile?.repository;
  const cursor = stack.at(-1) || "";
  const valid =
    profile &&
    (repo === profile.repository ||
      repo.startsWith(profile.repository + "/")) &&
    /^[a-z0-9][a-z0-9./_-]*$/.test(repo);
  const tags = useData<ImageTags>(
    valid
      ? base +
          "/image-registries/" +
          encodeURIComponent(profile.id) +
          "/tags?" +
          new URLSearchParams({
            repository: repo,
            limit: "50",
            continue: cursor,
          })
      : "",
    0,
  );
  const current = parseReference(selected);
  const filtered = tags.data?.tags.filter((t) =>
    t.toLowerCase().includes(query.toLowerCase()),
  );
  return (
    <div className="deploy-columns">
      <section className="deploy-panel">
        <h2>Image registry</h2>
        {!profile ? (
          <p>
            No approved registries in this namespace. Use a pinned digest in
            Guided mode.
          </p>
        ) : (
          <>
            <div className="deploy-fields">
              <label>
                Registry and repository
                <select
                  value={index}
                  onChange={(e) => {
                    setPath("");
                    setIndex(Number(e.target.value));
                    setStack([""]);
                  }}
                >
                  {profiles.items.map((v, i) => (
                    <option key={i} value={i}>
                      {v.id} · {v.host}/{v.repository}
                    </option>
                  ))}
                </select>
              </label>
              <label>
                Repository
                <input
                  value={repo}
                  onChange={(e) => {
                    setPath(e.target.value);
                    setStack([""]);
                  }}
                />
              </label>
            </div>
            <p>
              Read access · {profile.credentials}. Workload pull credentials are
              separate.
            </p>
            {profiles.continue && (
              <button
                onClick={() => {
                  setIndex(0);
                  setPath("");
                  setStack([""]);
                  move(profiles.continue!);
                }}
              >
                Next repositories
              </button>
            )}
            <label>
              Filter tags on this page
              <input
                type="search"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              />
            </label>
            {tags.error && <p role="alert">{tags.error}</p>}
            {tags.busy && <p role="status">Reading tags…</p>}
            {!valid && (
              <p role="alert">
                Use the configured repository or a path below it.
              </p>
            )}
            <div className="deploy-list">
              {filtered?.map((t) => (
                <button
                  key={t}
                  onClick={() => choose({ ...profile, repository: repo }, t)}
                  aria-pressed={
                    selected === profile.host + "/" + repo + ":" + t
                  }
                >
                  {t}
                  {current?.host === profile.host &&
                    current.repository === repo &&
                    higherRelease(current.reference, t) && (
                      <small>Higher version</small>
                    )}
                  <ChevronRight size={16} />
                </button>
              ))}
            </div>
            {filtered?.length === 0 && <p>No matching tags.</p>}
            <div className="deploy-actions">
              <button
                disabled={stack.length < 2}
                onClick={() => setStack(stack.slice(0, -1))}
              >
                <ChevronLeft size={16} />
                Previous
              </button>
              <button
                disabled={!tags.data?.continue}
                onClick={() => setStack([...stack, tags.data!.continue!])}
              >
                Next
                <ChevronRight size={16} />
              </button>
            </div>
            <small>
              Only matching numeric versions are compared on this page. Inspect
              a tag to verify the digest. Updates are manual.
            </small>
          </>
        )}
      </section>
      <section className="deploy-panel">
        <h2>{current ? selected : "Choose a tag"}</h2>
        <ImageEvidence evidence={evidence} />
        {current && (
          <button className="primary" disabled={busy} onClick={inspect}>
            <Search size={15} />
            Inspect image
          </button>
        )}
      </section>
    </div>
  );
}
