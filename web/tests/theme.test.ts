import test from "node:test";
import assert from "node:assert/strict";
import {
  presets,
  contrast,
  legible,
  tokens,
  resolvePalette,
} from "../src/theme.ts";

test("all 11 themes have readable pairs and interactive states in both modes", () => {
  assert.equal(new Set(presets.map((p) => p.id)).size, 11);
  assert.ok(presets.some((p) => p.id === "neon-circuit"));
  for (const preset of presets)
    for (const dark of [false, true]) {
      const palette = tokens(dark ? preset.dark : preset.light, dark);
      for (const [fg, bg] of [
        ["ink", "panel"],
        ["muted", "canvas"],
        ["muted", "panel"],
        ["accent", "panel"],
        ["accent", "wash"],
        ["on-primary", "primary-bg"],
        ["primary-hover-text", "primary-hover"],
        ["nav-selected", "nav-active"],
        ["nav-muted", "nav"],
        ["nav-accent", "nav-active"],
        ["terminal-fg", "terminal-bg"],
        ["on-nav", "nav"],
      ]) {
        assert.ok(
          contrast(palette["--" + fg], palette["--" + bg]) >= 4.5,
          preset.name + " " + dark + " " + fg + "/" + bg,
        );
      }
      for (const bg of ["panel", "canvas", "wash"])
        for (const fg of ["focus", "control-line", "primary-line"]) {
          assert.ok(
            contrast(palette["--" + fg], palette["--" + bg]) >= 3,
            preset.name + " " + dark + " " + fg + "/" + bg,
          );
        }
    }
});

test("unsafe choices follow the approved default, unknown data fails safely", () => {
  const policy = {
    approved: ["forest", "iris"],
    defaultId: "forest",
    themes: [],
  };
  assert.equal(resolvePalette(policy, "classic").id, "forest");
  assert.equal(resolvePalette(policy, "iris").id, "iris");
  assert.equal(resolvePalette({ ...policy, approved: [] }).id, "classic");
  for (const bg of ["#808080", "#FF00AA", "#000000", "#FFFFFF"])
    assert.ok(contrast(legible(bg, bg), bg) >= 4.5);
});
