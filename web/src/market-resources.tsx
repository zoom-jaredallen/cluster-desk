import { useEffect, useState } from "react";
import type {
  ApplicationVolumeOption as Volume,
  ApplicationResourceReview as Review,
} from "./api/generated";
import { request } from "./market-intent";

export function useResources(
  url: string,
  serialized: string,
  revision: number,
  enabled: boolean,
) {
  const scope = JSON.stringify([url, serialized]);
  const [choice, choose] = useState<{ scope: string; volumes: Volume[] }>();
  const options = JSON.stringify(choice?.scope === scope ? choice.volumes : []);
  const key = JSON.stringify([scope, options, revision]);
  const [state, set] = useState<{
    key: string;
    scope: string;
    review?: Review;
    error?: string;
  }>();
  const [ticket, show] = useState<string>();
  useEffect(() => {
    show(undefined);
    if (!enabled) {
      set(undefined);
      return;
    }
    const ctrl = new AbortController();
    const timer = setTimeout(() => {
      request<Review>(
        url + "/resources",
        { intent: JSON.parse(serialized), volumes: JSON.parse(options) },
        ctrl.signal,
      )
        .then((review) => {
          if (!ctrl.signal.aborted) set({ key, scope, review });
        })
        .catch((e) => {
          if (!ctrl.signal.aborted)
            set({
              key,
              scope,
              error:
                e instanceof Error
                  ? e.message
                  : "Cannot check storage and credentials.",
            });
        });
    }, 160);
    return () => {
      clearTimeout(timer);
      ctrl.abort();
    };
  }, [key, scope, url, serialized, options, enabled]);
  const fresh = enabled && state?.key === key;
  const ready = fresh ? state.review : undefined;
  const data = enabled && state?.scope === scope ? state.review : undefined;
  const reviewing = !!ticket && ticket === ready?.reviewToken;
  return {
    data,
    ready,
    reviewing,
    show,
    pending: enabled && !fresh,
    error: fresh ? state.error : undefined,
    needed: data?.resources.some((r) => !r.uid),
    select: (v: Volume) =>
      choose({
        scope,
        volumes: (data?.volumes ?? []).map((x) => (x.id === v.id ? v : x)),
      }),
    create: async () => {
      if (!reviewing || !ready) throw Error("Review resources again.");
      return request<Review>(url + "/resources", {
        intent: JSON.parse(serialized),
        volumes: ready.volumes,
        reviewToken: ticket,
      });
    },
  };
}
export function ResourceSettings({
  resources: r,
}: {
  resources: ReturnType<typeof useResources>;
}) {
  const [editing, edit] = useState("");
  if (!r.data) return null;
  return (
    <>
      {r.data.resources.map((item) => {
        const v = r.data!.volumes.find((o) => o.id === item.id);
        const classes = Array.from(
          new Set(item.options.map((o) => o.storageClass)),
        );
        const sizes = item.options.filter(
          (o) => o.storageClass === v?.storageClass,
        );
        return (
          <div key={item.id} className="resource-row">
            <div>
              <strong>{v ? "Storage" : "Credentials"}</strong>
              <p>
                {v
                  ? v.sizeGi + " GiB on " + v.storageClass
                  : item.uid
                    ? "Generated Secret"
                    : "Generate credentials"}{" "}
                · {item.name}
              </p>
            </div>
            {item.uid ? (
              <small>Created</small>
            ) : (
              v &&
              !r.reviewing &&
              item.options.length > 1 && (
                <button
                  aria-expanded={editing === v.id}
                  onClick={() => edit(editing === v.id ? "" : v.id)}
                >
                  {editing === v.id ? "Done" : "Edit storage"}
                </button>
              )
            )}
            {v && !item.uid && !r.reviewing && editing === v.id && (
              <div className="resource-options">
                <label>
                  Storage class
                  <select
                    disabled={r.pending}
                    value={v.storageClass}
                    onChange={(e) =>
                      r.select(
                        item.options.find(
                          (o) => o.storageClass === e.target.value,
                        )!,
                      )
                    }
                  >
                    {classes.map((c) => (
                      <option key={c}>{c}</option>
                    ))}
                  </select>
                </label>
                <label>
                  Size (GiB)
                  <select
                    disabled={r.pending}
                    value={v.sizeGi}
                    onChange={(e) =>
                      r.select(
                        sizes.find((o) => o.sizeGi === Number(e.target.value))!,
                      )
                    }
                  >
                    {sizes.map((o) => (
                      <option key={o.sizeGi}>{o.sizeGi}</option>
                    ))}
                  </select>
                </label>
              </div>
            )}
          </div>
        );
      })}
    </>
  );
}
