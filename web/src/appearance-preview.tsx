import { useState, type CSSProperties } from "react";
import { Store, TriangleAlert } from "lucide-react";
import type { AppearanceConfig, DeskTheme } from "./api/generated";
import { BuiltinMark } from "./desk-mark";
import { tokens } from "./theme";
import type { Mode } from "./appearance-draft";

export const modes = ["light", "dark"] as const;
export const labels = { light: "Light", dark: "Dark" };
export const imageURL = (data: string) => "data:image/png;base64," + data;

export function Swatch({ theme }: { theme: DeskTheme }) {
  return (
    <span className="aa-pair" aria-hidden="true">
      {modes.map((mode) => {
        const c = theme[mode];
        return (
          <span
            key={mode}
            style={{
              background: c.panel,
              borderLeftColor: c.nav,
              color: c.accent,
            }}
          >
            Aa
            <i style={{ background: c.button }} />
          </span>
        );
      })}
    </span>
  );
}

function Mark({ data }: { data?: string }) {
  return data ? <img src={imageURL(data)} alt="" /> : <BuiltinMark />;
}

function Sample({
  config,
  branding,
}: {
  config: AppearanceConfig;
  branding: boolean;
}) {
  const name = config.name.trim() || "Cluster Desk";
  const title = <strong title={name}>{name}</strong>;
  return (
    <>
      {branding && (
        <div className="aa-tab">
          <Mark data={config.icon} />
          {title}
        </div>
      )}
      <div className="aa-nav">
        <span>
          <Mark data={config.logo} />
          {title}
        </span>
        {branding && (
          <span aria-label="Collapsed navigation" role="img">
            <Mark data={config.logo} />
          </span>
        )}
      </div>
      {branding ? (
        <div className="aa-sample aa-login">
          <span>
            <Mark data={config.logo} />
            {title}
          </span>
          <b>Sign in</b>
          <span className="aa-field">Username</span>
          <span className="primary">Continue</span>
        </div>
      ) : (
        <>
          <div className="aa-nav">
            <span>
              <Store size={16} />
              Marketplace
            </span>
          </div>
          <div className="aa-sample">
            <span className="aa-field">Search apps</span>
            <div className="aa-row">
              <b>Metrics Server</b>
              <span className="primary">Install</span>
            </div>
            <div className="aa-chart">
              CPU
              <svg
                viewBox="0 0 120 28"
                role="img"
                aria-label="Sample CPU usage"
              >
                <polyline
                  points="0,25 20,14 40,19 60,5 80,9 100,3 120,8"
                  fill="none"
                  stroke="var(--chart-blue)"
                  strokeWidth="2"
                />
                <polyline
                  points="0,20 20,25 40,12 60,22 80,14 100,18 120,15"
                  fill="none"
                  stroke="var(--chart-green)"
                  strokeWidth="2"
                />
              </svg>
            </div>
            <span className="aa-warning">
              <TriangleAlert size={16} />
              Update available
            </span>
          </div>
        </>
      )}
    </>
  );
}

export function Preview({
  config,
  theme,
  branding = false,
}: {
  config: AppearanceConfig;
  theme: DeskTheme;
  branding?: boolean;
}) {
  const [active, select] = useState<Mode>("light");
  return (
    <div
      className="aa-preview"
      aria-label={theme.name + " preview"}
      role="group"
    >
      <div className="aa-modes ds-source">
        {modes.map((mode) => (
          <button
            key={mode}
            aria-pressed={active === mode}
            onClick={() => select(mode)}
          >
            {labels[mode]}
          </button>
        ))}
      </div>
      <div className="aa-both">
        {modes.map((mode) => (
          <div key={mode} data-active={mode === active}>
            <div className="aa-mode">{labels[mode]}</div>
            <div
              className="aa-screen"
              style={
                {
                  ...tokens(theme[mode], mode === "dark"),
                  colorScheme: mode,
                } as CSSProperties
              }
            >
              <Sample config={config} branding={branding} />
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}
