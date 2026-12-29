import { useEffect, useRef, useState, type CSSProperties } from "react";
import { Copy, Pencil, Trash2 } from "lucide-react";
import type {
  AppearanceConfig,
  AppearanceReview,
  DeskTheme,
} from "./api/generated";
import { deskRequest } from "./desk-profile";
import { refreshAppearance } from "./appearance";
import { presets, tokens } from "./theme";
import {
  customId,
  setApproval,
  validName,
  sameAppearance,
  sameTheme,
} from "./appearance-draft";
import { Preview, Swatch } from "./appearance-preview";
import { Branding, stockBrand } from "./appearance-branding";
import { ThemeEditor } from "./appearance-theme-editor";
import "./appearance-admin.css";

const tabs = ["Themes", "Branding"];
const findTheme = (config: AppearanceConfig, id = config.defaultId) =>
  presets.find((t) => t.id === id) ??
  config.themes.find((t) => t.id === id) ??
  presets[0];

type DraftProps = {
  config: AppearanceConfig;
  change: (config: AppearanceConfig) => void;
};
function Themes({
  config,
  change,
  edit,
}: { edit: (theme: DeskTheme) => void } & DraftProps) {
  const full = config.themes.length >= 20;
  function copy(theme: DeskTheme) {
    edit({
      ...theme,
      id: customId(),
      name: [...theme.name].slice(0, 35).join("") + " copy",
    });
  }
  return (
    <>
      <div className="ds-heading">
        <h2>Shared themes</h2>
        <button
          aria-label="Create theme"
          disabled={full}
          onClick={() => copy(findTheme(config))}
        >
          Create theme
        </button>
      </div>
      <p>
        Users can choose any approved theme. The default also appears at
        sign-in. Choose another default before removing its approval.
      </p>
      {full && (
        <p>
          Delete a custom theme to add another. This installation holds up to
          20.
        </p>
      )}
      <div className="aa-themes ds-sheet">
        {[...config.themes, ...presets].map((theme) => {
          const { id, name } = theme;
          const builtin = theme.id === theme.base;
          const current = id === config.defaultId;
          const approved = config.approved.includes(id);
          return (
            <div key={id} className="aa-theme">
              <div className="aa-name">
                <Swatch theme={theme} />
                <strong>{name}</strong>
              </div>
              <label className="aa-check">
                <input
                  type="checkbox"
                  aria-label={"Approve " + name}
                  checked={approved}
                  disabled={current}
                  onChange={(e) =>
                    change(setApproval(config, id, e.target.checked))
                  }
                />
                {approved ? "Approved" : "Unapproved"}
              </label>
              <label className="aa-check">
                <input
                  type="radio"
                  name="installation-default"
                  aria-label={"Make " + name + " the default"}
                  checked={current}
                  disabled={!approved}
                  onChange={() => change({ ...config, defaultId: id })}
                />
                Default
              </label>
              <div className="aa-tools">
                {!builtin && (
                  <button
                    data-edit-theme={id}
                    aria-label={"Edit " + name}
                    title="Edit"
                    onClick={() => edit(theme)}
                  >
                    <Pencil size={16} />
                  </button>
                )}
                <button
                  aria-label={"Duplicate " + name}
                  disabled={full}
                  onClick={() => copy(theme)}
                >
                  <Copy size={16} />
                  Duplicate
                </button>
                {!builtin && (
                  <button
                    aria-label={"Delete " + name}
                    title="Delete"
                    disabled={current}
                    onClick={() =>
                      change({
                        ...setApproval(config, id, false),
                        themes: config.themes.filter((t) => t.id !== id),
                      })
                    }
                  >
                    <Trash2 size={16} />
                  </button>
                )}
              </div>
            </div>
          );
        })}
      </div>
    </>
  );
}

function Changes({
  before,
  config,
}: {
  before: AppearanceConfig;
  config: AppearanceConfig;
}) {
  const fallback = findTheme(config);
  const added = config.approved.filter((id) => !before.approved.includes(id));
  const removed = before.approved.filter((id) => !config.approved.includes(id));
  const retired = before.themes.filter(
    (t) => !config.themes.some((item) => item.id === t.id),
  );
  const edits = config.themes.filter(
    (t) => !before.themes.some((item) => sameTheme(t, item)),
  );
  const [preview, select] = useState(edits[0]?.id ?? fallback.id);
  const names = (ids: string[], from: AppearanceConfig) =>
    ids.map((id) => findTheme(from, id).name).join(", ");
  return (
    <>
      <h2>Review appearance changes</h2>
      <ul>
        {before.defaultId !== config.defaultId && (
          <li>
            Default theme changes from {findTheme(before).name} to{" "}
            {fallback.name}.
          </li>
        )}
        {!!added.length && <li>Approve {names(added, config)}.</li>}
        {!!removed.length && (
          <li>Remove approval for {names(removed, before)}.</li>
        )}
        {edits.map((theme) => {
          const previous = before.themes.find((item) => item.id === theme.id);
          return (
            <li key={theme.id}>
              {previous
                ? "Update " +
                  previous.name +
                  (previous.name === theme.name ? "" : " as " + theme.name)
                : "Create " + theme.name}
              .{" "}
              {config.approved.includes(theme.id)
                ? "Visible to everyone."
                : "Only administrators can see this theme."}
            </li>
          );
        })}
        {retired.map((theme) => (
          <li key={theme.id}>Permanently delete {theme.name}.</li>
        ))}
        {before.name !== config.name && (
          <li>
            Rename {before.name} to {config.name}.
          </li>
        )}
        {before.logo !== config.logo && (
          <li>{config.logo ? "Replace" : "Reset"} the logo.</li>
        )}
        {before.icon !== config.icon && (
          <li>{config.icon ? "Replace" : "Reset"} the favicon.</li>
        )}
      </ul>
      {!!removed.length && (
        <div className="aa-warning">
          Users who chose {names(removed, before)} will follow the default,{" "}
          {fallback.name}. They keep their display mode.
        </div>
      )}
      <p>
        Anyone can see the name, logo, favicon and {fallback.name} theme before
        signing in.
      </p>
      <Preview config={config} theme={fallback} branding />
      {!!edits.length && (
        <>
          <label>
            Theme preview
            <select value={preview} onChange={(e) => select(e.target.value)}>
              {[fallback, ...edits.filter((t) => t.id !== fallback.id)].map(
                (t) => (
                  <option value={t.id} key={t.id}>
                    {t.name}
                  </option>
                ),
              )}
            </select>
          </label>
          <Preview theme={findTheme(config, preview)} config={config} />
        </>
      )}
    </>
  );
}

export default function AppearanceAdmin() {
  const [published, setPublished] = useState<AppearanceConfig>();
  const [draft, setDraft] = useState<AppearanceConfig>();
  const [tab, select] = useState(0);
  const [source, edit] = useState<DeskTheme>();
  const [brandingReset, resetBranding] = useState(0);
  const [review, setReview] = useState<AppearanceReview>();
  const [error, fail] = useState("");
  const [status, announce] = useState("");
  const [busy, wait] = useState(false);
  const [recovery, recover] = useState(false);
  const [reload, load] = useState(0);
  const [check, recheck] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const session = useRef<AbortController>(null);
  const origin = useRef("");
  const dirty = !!(published && draft && !sameAppearance(published, draft));
  function change(config: AppearanceConfig) {
    setDraft(config);
    setReview(undefined);
    announce("");
    fail("");
  }
  function replace(config: AppearanceConfig) {
    setPublished(config);
    change(config);
    edit(undefined);
    recheck(false);
  }
  function focusHeading() {
    requestAnimationFrame(() => {
      root.current?.focus();
      root.current?.scrollIntoView({ block: "start" });
    });
  }
  useEffect(() => {
    const controller = new AbortController();
    session.current = controller;
    wait(true);
    fail("");
    deskRequest<AppearanceConfig>(
      "appearance/admin",
      "GET",
      undefined,
      {},
      controller.signal,
    )
      .then((config) => {
        if (!controller.signal.aborted) replace(config);
      })
      .catch((err) => {
        if (!controller.signal.aborted) fail(err.message);
      })
      .finally(() => {
        if (!controller.signal.aborted) wait(false);
      });
    return () => controller.abort();
  }, [reload]);

  async function preview() {
    const signal = session.current?.signal;
    wait(true);
    fail("");
    try {
      const result = await deskRequest<AppearanceReview>(
        "appearance/review",
        "POST",
        draft,
        {},
        signal,
      );
      if (signal?.aborted) return;
      if (published && sameAppearance(published, result.config)) {
        change(published);
        announce("These settings already match the published appearance.");
      } else setReview(result);
      focusHeading();
    } catch (error) {
      if (!signal?.aborted) {
        fail((error as Error).message);
        focusHeading();
      }
    } finally {
      if (!signal?.aborted) wait(false);
    }
  }

  function applied(config: AppearanceConfig) {
    replace(config);
    refreshAppearance();
    announce("Appearance published.");
    focusHeading();
  }
  async function publish() {
    if (!review || !published) return;
    const signal = session.current?.signal;
    wait(true);
    fail("");
    try {
      if (!check) {
        const saved = await deskRequest<AppearanceConfig>(
          "appearance",
          "PUT",
          review,
          {},
          signal,
        );
        if (!signal?.aborted) applied(saved);
        return;
      }
    } catch (error) {
      if (!signal?.aborted) fail((error as Error).message);
    }
    if (signal?.aborted) return;
    try {
      const current = await deskRequest<AppearanceConfig>(
        "appearance/admin",
        "GET",
        undefined,
        {},
        signal,
      );
      if (signal?.aborted) return;
      if (
        current.revision !== published.revision &&
        sameAppearance(current, review.config)
      )
        applied(current);
      else {
        setReview(undefined);
        focusHeading();
        recheck(false);
        fail(
          (old) =>
            old +
            " " +
            (current.revision === published.revision
              ? "Your changes were not published. Review them again."
              : "Appearance changed elsewhere. Reload before reviewing again."),
        );
      }
    } catch {
      if (signal?.aborted) return;
      recheck(true);
      fail(
        "Could not confirm publication. Check the installation before retrying.",
      );
    }
  }

  function closeEditor() {
    edit(undefined);
    requestAnimationFrame(() => {
      // A rename changes the accessible label, but not the theme identity.
      // A cancelled new theme has no row, so return to Create or Duplicate.
      const row = source && root.current?.querySelector<HTMLButtonElement>(
        '[data-edit-theme="' + CSS.escape(source.id) + '"]',
      );
      const button = row ?? (origin.current && root.current?.querySelector<HTMLButtonElement>(
        '[aria-label="' + CSS.escape(origin.current) + '"]',
      ));
      if (button && !button.disabled) button.focus();
      else root.current?.focus();
    });
  }
  const alert = error && (
    <div role="alert">
      {error}{" "}
      {!check && (
        <button disabled={busy} onClick={() => load(reload + 1)}>
          {dirty ? "Discard draft and reload" : "Reload"}
        </button>
      )}
    </div>
  );
  if (!published || !draft)
    return alert || <p role="status">Loading appearance…</p>;
  return (
    <div
      ref={root}
      tabIndex={-1}
      className="aa-admin"
      style={
        recovery
          ? ({
              ...tokens(presets[0].light, false),
              colorScheme: "light",
              color: "var(--ink)",
              background: "var(--canvas)",
            } as CSSProperties)
          : undefined
      }
    >
      <fieldset disabled={busy} aria-busy={busy}>
        {status && <div role="status">{status}</div>}
        {!review && !source && (
          <>
            <div className="aa-head">
              <div className="ds-source" role="tablist" aria-label="Appearance">
                {tabs.map((title, index) => (
                  <button
                    key={title}
                    role="tab"
                    id={"aa-tab-" + index}
                    aria-controls="aa-content"
                    aria-selected={tab === index}
                    tabIndex={tab === index ? 0 : -1}
                    onClick={() => select(index)}
                    onKeyDown={(e) => {
                      const next =
                        e.key === "Home"
                          ? 0
                          : e.key === "End"
                            ? 1
                            : ["ArrowLeft", "ArrowRight"].includes(e.key)
                              ? 1 - index
                              : null;
                      if (next === null) return;
                      e.preventDefault();
                      select(next);
                      e.currentTarget.parentElement
                        ?.querySelectorAll("button")
                        [next].focus();
                    }}
                  >
                    {title}
                  </button>
                ))}
              </div>
              <label className="aa-check">
                <input
                  type="checkbox"
                  checked={recovery}
                  onChange={(e) => recover(e.target.checked)}
                />
                Use Classic in this editor
              </label>
            </div>
            {dirty && (
              <div className="aa-tools aa-review">
                <button
                  className="primary"
                  disabled={!validName(draft.name)}
                  onClick={preview}
                >
                  Review changes
                </button>
                <button onClick={() => {
                  change(published);
                  resetBranding(n => n + 1);
                }}>
                  Discard changes
                </button>
                {!validName(draft.name) && (
                  <p>Correct the display name in Branding.</p>
                )}
              </div>
            )}
            {alert}
            <div
              role="tabpanel"
              id="aa-content"
              aria-labelledby={"aa-tab-" + tab}
            >
              {tab === 0 ? (
                <Themes
                  config={draft}
                  change={change}
                  edit={(theme) => {
                    origin.current = document.activeElement?.ariaLabel ?? "";
                    edit(theme);
                  }}
                />
              ) : (
                <Branding
                  key={brandingReset}
                  config={draft}
                  theme={findTheme(draft)}
                  change={change}
                  reading={wait}
                />
              )}
            </div>
            {tab === 0 && (
              <div className="aa-tools">
                <button
                  onClick={() =>
                    change({
                      ...stockBrand,
                      revision: published.revision,
                      themes: [],
                      approved: presets.map((t) => t.id),
                      defaultId: presets[0].id,
                    })
                  }
                >
                  Restore factory appearance
                </button>
                <p>
                  Publishing this reset deletes all custom themes, approves all
                  presets and restores Classic and Cluster Desk branding.
                </p>
              </div>
            )}
          </>
        )}
        {source && (
          <ThemeEditor
            config={draft}
            source={source}
            cancel={closeEditor}
            save={(next) => {
              change(next);
              closeEditor();
            }}
          />
        )}
        {review && (
          <>
            <Changes before={published} config={review.config} />
            {alert}
            <div className="aa-tools">
              <button
                className="primary"
                onClick={() => void publish().finally(() => wait(false))}
              >
                {check ? "Check publication" : "Publish changes"}
              </button>
              <button
                disabled={check}
                onClick={() => {
                  setReview(undefined);
                  focusHeading();
                }}
              >
                Back to editing
              </button>
              <p>Publish within five minutes of review.</p>
            </div>
          </>
        )}
      </fieldset>
    </div>
  );
}
