import { useRef, useState } from "react";
import { withTableDefaults } from "./table-presentation";

// Search and resource names stay in this tab. Scope even these temporary
// bookmarks to the shell's current cluster and session identity.
type View = { name: string; query: string };
const safe = (raw: string) => {
  const params = new URLSearchParams(raw);
  const query = new URLSearchParams({ section: "volumes" });
  for (const key of [
    "q",
    "sort",
    "size",
    "groupBy",
    "state",
    "robustness",
    "dataEngine",
    "group",
    "page",
  ]) {
    if (params.has(key)) query.set(key, params.get(key)!);
  }
  return query.toString();
};
export function SavedViews({ scope }: { scope: string }) {
  const storage = "clusterdesk.longhorn.views." + scope;
  const dialog = useRef<HTMLDialogElement>(null);
  const [views, update] = useState<View[]>(() => {
    try {
      const stored = JSON.parse(sessionStorage.getItem(storage) ?? "[]");
      return Array.isArray(stored)
        ? stored
            .filter(
              (x) => typeof x?.name === "string" && typeof x.query === "string",
            )
            .slice(0, 30)
        : [];
    } catch {
      return [];
    }
  });
  const [name, rename] = useState("");
  const [error, fail] = useState("");
  function save(next: View[]) {
    try {
      sessionStorage.setItem(storage, JSON.stringify(next));
      update(next);
      fail("");
      rename("");
    } catch {
      fail("This tab could not save the view. Check browser storage access.");
    }
  }
  return (
    <>
      <button onClick={() => dialog.current?.showModal()}>Saved views</button>
      <dialog
        ref={dialog}
        className="lh-dialog"
        aria-label="Saved volume views"
      >
        <form
          onSubmit={(e) => {
            e.preventDefault();
            const params = new URLSearchParams(location.hash.split("?")[1]);
            const query = safe(
              withTableDefaults("Longhorn Volumes", params).toString(),
            );
            save([...views, { name: name.trim(), query }]);
          }}
        >
          <header>
            <h2>Saved volume views</h2>Keep the current search, filters and sort
            order in this tab.
          </header>
          <section className="lh-scroll lh-stack">
            {views.map((v) => (
              <div className="lh-row" key={v.name}>
                <a
                  href={"#/longhorn?" + safe(v.query)}
                  onClick={() => dialog.current?.close()}
                >
                  {v.name}
                </a>
                <button
                  type="button"
                  onClick={() => save(views.filter((x) => x !== v))}
                >
                  Remove
                </button>
              </div>
            ))}
            <label>
              View name
              <input
                required
                maxLength={64}
                value={name}
                onChange={(e) => rename(e.target.value)}
              />
            </label>
            {error && <p role="alert">{error}</p>}
          </section>
          <footer>
            <button type="button" onClick={() => dialog.current?.close()}>
              Close
            </button>
            <button
              className="primary"
              disabled={
                !name.trim() ||
                views.length >= 30 ||
                views.some((v) => v.name === name.trim())
              }
            >
              Save view
            </button>
          </footer>
        </form>
      </dialog>
    </>
  );
}
