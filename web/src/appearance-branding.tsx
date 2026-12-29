import { useState } from "react";
import type { AppearanceConfig, DeskTheme } from "./api/generated";
import { imageURL, Preview } from "./appearance-preview";
import { type Asset, maxKiB, pngSize, validName } from "./appearance-draft";

export const stockBrand = {
  name: "Cluster Desk",
  logo: undefined,
  icon: undefined,
};
const fields = { logo: "Logo", icon: "Favicon" };

async function readPNG(file: File, kind: Asset) {
  if (file.size > maxKiB[kind] * 1024)
    throw Error("Choose a PNG up to " + maxKiB[kind] + " KiB.");
  const bytes = new Uint8Array(await file.arrayBuffer());
  pngSize(bytes, kind);
  let raw = "";
  for (let i = 0; i < bytes.length; i += 8192)
    raw += String.fromCharCode(...bytes.subarray(i, i + 8192));
  const data = btoa(raw);
  const image = new Image();
  image.src = imageURL(data);
  await image.decode().catch(() => {
    throw Error("This PNG could not be decoded. Choose another file.");
  });
  return data;
}

function dimensions(data: string) {
  const header = Uint8Array.from(atob(data.slice(0, 32)), (ch) =>
    ch.charCodeAt(0),
  );
  const view = new DataView(header.buffer);
  return view.getUint32(16) + " × " + view.getUint32(20) + " px";
}

export function Branding({
  config,
  theme,
  change,
  reading,
}: {
  config: AppearanceConfig;
  theme: DeskTheme;
  change: (config: AppearanceConfig) => void;
  reading: (on: boolean) => void;
}) {
  const invalidName = !validName(config.name);
  const [errors, fail] = useState<Partial<Record<Asset, string>>>({});
  async function pick(kind: Asset, file: File) {
    reading(true);
    try {
      const data = await readPNG(file, kind);
      update(kind, data);
    } catch (error) {
      fail({
        ...errors,
        [kind]: (error as Error).message + " The current image is unchanged.",
      });
    } finally {
      reading(false);
    }
  }
  function update(kind: Asset, data?: string) {
    fail({ ...errors, [kind]: undefined });
    change({ ...config, [kind]: data });
  }
  return (
    <>
      <h2>Installation branding</h2>
      <p>
        Anyone who opens the sign-in page can see this name, logo, favicon and
        default theme.
      </p>
      <div className="aa-editor">
        <div className="aa-form">
          <div>
            <label htmlFor="aa-name">Display name</label>
            <div className="aa-tools">
              <input
                id="aa-name"
                value={config.name}
                aria-invalid={invalidName}
                aria-describedby={invalidName ? "aa-name-error" : undefined}
                onChange={(e) => change({ ...config, name: e.target.value })}
              />
              <button
                disabled={config.name === stockBrand.name}
                aria-label="Reset display name"
                onClick={() => change({ ...config, name: stockBrand.name })}
              >
                Reset
              </button>
            </div>
            {invalidName && (
              <div id="aa-name-error" role="alert">
                Enter 1–40 plain text characters without markup or control
                characters.
              </div>
            )}
          </div>
          {(["logo", "icon"] as const).map((kind) => (
            <div key={kind}>
              <label htmlFor={"aa-" + kind}>{fields[kind]}</label>
              <p id={"aa-" + kind + "-limits"}>
                Static PNG ·{" "}
                {kind === "logo" ? "up to 512 × 512 px" : "square, 32–256 px"} ·
                up to {maxKiB[kind]} KiB
              </p>
              <div className="aa-tools">
                <span className="aa-upload">
                  {config[kind] ? "Replace PNG" : "Choose PNG"}
                  <input
                    id={"aa-" + kind}
                    type="file"
                    accept="image/png,.png"
                    aria-describedby={"aa-" + kind + "-limits"}
                    onChange={(e) => {
                      const file = e.target.files?.[0];
                      e.target.value = "";
                      if (file) void pick(kind, file);
                    }}
                  />
                </span>
                <button
                  aria-label={"Reset " + fields[kind].toLowerCase()}
                  disabled={!config[kind] && !errors[kind]}
                  onClick={() => update(kind)}
                >
                  Reset
                </button>
              </div>
              {config[kind] && (
                <p role="status">
                  {fields[kind]} · {dimensions(config[kind])}
                </p>
              )}
              {errors[kind] && <div role="alert">{errors[kind]}</div>}
            </div>
          ))}
          <button
            onClick={() => {
              fail({});
              change({ ...config, ...stockBrand });
            }}
          >
            Restore Cluster Desk branding
          </button>
        </div>
        <div className="aa-proof">
          <Preview config={config} theme={theme} branding />
        </div>
      </div>
    </>
  );
}
