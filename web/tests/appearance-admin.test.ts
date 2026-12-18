import test from "node:test";
import assert from "node:assert/strict";
import {
  customId,
  pngSize,
  resolveColors,
  sameAppearance,
  validName,
  setApproval,
} from "../src/appearance-draft.ts";
import * as colors from "../src/theme.ts";

test("primary changes produce legible pairs across every starting palette", () => {
  for (const theme of colors.presets) {
    for (const mode of ["light", "dark"] as const) {
      const original = theme[mode];
      assert.deepEqual(
        resolveColors(mode, original, {}, {}, colors).applied,
        original,
      );
      for (const seed of [
        "#000000",
        "#FFFFFF",
        "#808080",
        "#FF00FF",
        "#00FF00",
        "#FFFF00",
      ]) {
        const { applied, issues } = resolveColors(
          mode,
          original,
          { primary: seed, nav: seed, tint: seed },
          {},
          colors,
        );
        assert.deepEqual(issues, []);
        assert.equal(applied.button, seed);
        assert.ok(colors.contrast(applied.accent, applied.panel) >= 4.5);
        assert.ok(colors.contrast(applied.nav, "#ffffff") >= 4.5);
        const value = colors.luminance(applied.panel);
        assert.ok(mode === "light" ? value >= 0.7 : value <= 0.08);
      }
    }
  }
});

test("overrides keep their literal values and offer corrections for unsafe pairs", () => {
  const { light } = colors.presets[0];
  const overrides = { nav: "#ffffff", accent: "#ffffff", panel: "#ffffff" };
  const { issues, applied } = resolveColors(
    "light",
    light,
    {},
    overrides,
    colors,
  );
  assert.deepEqual(applied, { ...light, ...overrides });
  assert.deepEqual(issues.map((i) => i.role).sort(), ["accent", "nav"]);
  for (const issue of issues) {
    assert.ok(colors.contrast(issue.suggestion, "#ffffff") >= 4.5);
    assert.match(issue.message, /1\.00:1/);
  }
  const { issues: malformed } = resolveColors(
    "light",
    light,
    { primary: "#abcd" },
    { panel: "#000000", nav: "url(a)" },
    colors,
  );
  assert.deepEqual(malformed.map((i) => i.role).sort(), [
    "nav",
    "panel",
    "primary",
  ]);
});

test("default cannot lose approval and a duplicated theme has a fresh ID", () => {
  const draft = {
    revision: "1",
    defaultId: "classic",
    approved: ["classic", "iris"],
    name: "Cluster Desk",
    themes: [],
  };
  assert.deepEqual(setApproval(draft, "classic", false), draft);
  const reduced = setApproval(draft, "iris", false);
  assert.deepEqual(reduced.approved, ["classic"]);
  assert.ok(!sameAppearance(reduced, draft));
  assert.ok(
    sameAppearance(
      { ...draft, revision: "2", icon: "", approved: ["iris", "classic"] },
      draft,
    ),
  );
  assert.match(
    customId(),
    /^custom-[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$/,
  );
  assert.notEqual(customId(), customId());
});

test("display name length counts Unicode characters and rejects deceptive controls", () => {
  assert.ok(validName("  " + "語".repeat(40) + " "));
  for (const value of ["", "   ", "Lab\u202eax", "Lab\u0000", "x".repeat(41)])
    assert.ok(!validName(value));
});

test("PNG metadata rejects spoofed, animated, truncated and out-of-range uploads", () => {
  const bytes = Uint8Array.from(
    Buffer.from(
      "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=",
      "base64",
    ),
  );
  assert.deepEqual(pngSize(bytes, "logo"), [1, 1]);
  assert.throws(() => pngSize(bytes, "icon"), /square/);
  assert.throws(() => pngSize(bytes.slice(0, 25), "logo"));
  assert.throws(() => pngSize(new TextEncoder().encode("<svg />"), "logo"));
  const altered = bytes.slice();
  altered.set(new TextEncoder().encode("acTL"), 37);
  assert.throws(() => pngSize(altered, "logo"), /animated/i);
  bytes[18] = 3;
  assert.throws(() => pngSize(bytes, "logo"), /512/);
});
