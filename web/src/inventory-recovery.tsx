import type { useModuleInventory } from "./use-console-inventory";
import type { useConsoleNavigation } from "./use-console-navigation";

type Inventory = ReturnType<typeof useModuleInventory>;

export function InventoryError({
  inventory,
  pageName,
  sessionError,
  error,
  refresh,
}: {
  inventory: Inventory;
  pageName: string;
  sessionError: boolean;
  error: string;
  refresh: () => void;
}) {
  const { pagedViewer, mod, tokens, moveBatch, retryBatch } = inventory;
  return (
    <div className="error" role="alert">
      <b>Unable to load {sessionError ? "session" : pageName.toLowerCase()}</b>
      <p>{error}</p>
      {pagedViewer && tokens.length > 0 && !sessionError && (
        <button onClick={() => moveBatch([])}>First batch</button>
      )}
      <button onClick={pagedViewer && mod.error && !sessionError ? retryBatch : refresh}>Retry</button>
    </div>
  );
}

export function MissingResource({
  inventory,
  pageName,
  state,
}: {
  inventory: Inventory;
  pageName: string;
  state: Pick<ReturnType<typeof useConsoleNavigation>, "networkQuery" | "parentURL">;
}) {
  const { networkQuery, parentURL } = state;
  const { pagedViewer, mod, tokens, moveBatch } = inventory;
  // A name match with a different UID means replacement. Following another
  // cursor could hide that evidence and invite a decision about the wrong object.
  return pagedViewer &&
    mod.data?.next &&
    !mod.data.items.some(
      (row) =>
        row.name === networkQuery.get("item") &&
        row.namespace === (networkQuery.get("target") || "") &&
        row.kind === networkQuery.get("itemKind"),
    ) ? (
    <section className="panel empty">
      <h1>Resource outside this batch</h1>
      <p role="status">
        Batch {tokens.length + 1} does not contain this resource. More results are available.
      </p>
      <button
        disabled={mod.busy}
        onClick={() => {
          if (mod.data?.next) moveBatch([...tokens, mod.data.next]);
        }}
      >
        Check next batch
      </button>
      <a href={parentURL}>Return to {pageName}</a>
    </section>
  ) : (
    <section className="panel empty">
      <h1>Resource unavailable</h1>
      <p>
        This resource was replaced, removed or is outside your access. Return to the inventory to select a
        current resource.
      </p>
      <a href={parentURL}>Return to {pageName}</a>
    </section>
  );
}
