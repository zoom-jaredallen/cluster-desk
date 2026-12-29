import { useState, useId } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import type { AppearanceConfig, DeskTheme, ThemeColors } from "./api/generated";
import {
  isHex,
  resolveColors,
  roles,
  setApproval,
  validName,
  type Seeds,
  type Mode,
} from "./appearance-draft";
import { Preview, modes, labels } from "./appearance-preview";
import * as colors from "./theme";

const names = {
  accent: "Link",
  nav: "Navigation",
  button: "Button",
  panel: "Panel",
};
function Color({
  label,
  value,
  reset,
  change,
  issue,
}: {
  label: string;
  value: string;
  reset?: () => void;
  change: (value: string) => void;
  issue?: { message: string; suggestion: string };
}) {
  const id = useId();
  return (
    <div className="aa-color">
      <label htmlFor={id}>{label}</label>
      <div className="aa-tools">
        <input
          type="color"
          aria-label={"Pick " + label}
          value={isHex(value) ? value : "#000000"}
          onChange={(e) => change(e.target.value)}
        />
        <input
          id={id}
          value={value}
          aria-invalid={!!issue}
          aria-describedby={issue ? id + "-error" : undefined}
          onChange={(e) => change(e.target.value.trim())}
          spellCheck={false}
        />
        <button aria-label={"Reset " + label} disabled={!reset} onClick={reset}>
          Reset
        </button>
      </div>
      {issue && (
        <div id={id + "-error"} role="alert">
          {issue.message}{" "}
          {issue.suggestion && (
            <button onClick={() => change(issue.suggestion)}>
              Use suggested color {issue.suggestion}
            </button>
          )}
        </div>
      )}
    </div>
  );
}

export function ThemeEditor({
  config,
  source,
  save,
  cancel,
}: {
  config: AppearanceConfig;
  source: DeskTheme;
  save: (config: AppearanceConfig) => void;
  cancel: () => void;
}) {
  const nameError = useId();
  const [name, rename] = useState(source.name);
  const [approved, approve] = useState(config.approved.includes(source.id));
  const [seeds, seed] = useState<Seeds>({});
  const [overrides, set] = useState<Record<Mode, Partial<ThemeColors>>>({
    light: {},
    dark: {},
  });
  const [expanded, expand] = useState(false);
  const resolved = {
    light: resolveColors("light", source.light, seeds, overrides.light, colors),
    dark: resolveColors("dark", source.dark, seeds, overrides.dark, colors),
  };
  const theme = {
    ...source,
    name: name.trim(),
    light: resolved.light.applied,
    dark: resolved.dark.applied,
  };
  const existing = config.themes.some((t) => t.id === source.id);
  const duplicate = [...colors.presets, ...config.themes].some(
    (t) =>
      t.id !== theme.id && t.name.toLowerCase() === theme.name.toLowerCase(),
  );
  const invalid = !validName(name) || duplicate;
  const unsafe = modes.some((mode) => resolved[mode].issues.length);
  const invalidOverride = modes.some((mode) =>
    resolved[mode].issues.some((i) => !i.seed),
  );
  function seedField(key: keyof Seeds, label: string, initial: string) {
    const reset = () => {
      const next = { ...seeds };
      delete next[key];
      seed(next);
    };
    return (
      <Color
        label={label}
        value={seeds[key] ?? initial}
        issue={resolved.light.issues.find((i) => i.seed && i.role === key)}
        change={(value) => seed({ ...seeds, [key]: value })}
        reset={seeds[key] === undefined ? undefined : reset}
      />
    );
  }
  function finish() {
    const themes = existing
      ? config.themes.map((t) => (t.id === theme.id ? theme : t))
      : [...config.themes, theme];
    save(setApproval({ ...config, themes }, theme.id, approved));
  }
  return (
    <>
      <h2>{existing ? "Edit theme" : "Create theme"}</h2>
      <div className="aa-editor">
        <div className="aa-form">
          <label>
            Theme name
            <input
              autoFocus
              value={name}
              aria-invalid={invalid}
              aria-describedby={invalid ? nameError : undefined}
              onChange={(e) => rename(e.target.value)}
            />
          </label>
          {invalid && (
            <div id={nameError} role="alert">
              {duplicate
                ? "Choose a unique theme name."
                : "Enter 1–40 plain text characters without markup or control characters."}
            </div>
          )}
          {seedField("primary", "Primary color", source.light.button)}
          <p>
            Changing the primary color sets both buttons and adjusts links for
            contrast.
          </p>
          {seedField("nav", "Navigation color", source.light.nav)}
          {seedField("tint", "Surface tint", source.light.panel)}
          <button
            className="aa-disclose"
            onClick={() => expand(!expanded)}
            aria-expanded={expanded}
          >
            {expanded ? <ChevronDown size={16} /> : <ChevronRight size={16} />}
            Fine-tune
          </button>
          {expanded &&
            modes.map((mode) => (
              <div key={mode} className="aa-form">
                <h3>{labels[mode]} overrides</h3>
                {roles.map((role) => {
                  function override(value?: string) {
                    set({
                      ...overrides,
                      [mode]: { ...overrides[mode], [role]: value },
                    });
                  }
                  return (
                    <Color
                      key={role}
                      label={labels[mode] + " " + names[role].toLowerCase()}
                      value={
                        overrides[mode][role] ?? resolved[mode].generated[role]
                      }
                      issue={resolved[mode].issues.find(
                        (i) => !i.seed && i.role === role,
                      )}
                      change={override}
                      reset={
                        overrides[mode][role] === undefined
                          ? undefined
                          : () => override()
                      }
                    />
                  );
                })}
              </div>
            ))}
          {!expanded && invalidOverride && (
            <div role="alert">
              Open Fine-tune to correct the mode overrides.
            </div>
          )}
          <label className="aa-check">
            <input
              type="checkbox"
              checked={approved}
              disabled={config.defaultId === theme.id}
              onChange={(e) => approve(e.target.checked)}
            />
            Approve for everyone
          </label>
          {config.defaultId === theme.id && (
            <p>Choose a different default before removing approval.</p>
          )}
        </div>
        <div className="aa-proof">
          {unsafe ? (
            <p>Correct the color fields to preview both modes.</p>
          ) : (
            <Preview theme={theme} config={config} />
          )}
        </div>
      </div>
      <div className="aa-tools">
        <button
          className="primary"
          onClick={finish}
          disabled={unsafe || invalid}
        >
          Save draft
        </button>
        <button onClick={cancel}>Cancel</button>
        <p>Changes stay in this tab until you publish.</p>
      </div>
    </>
  );
}
