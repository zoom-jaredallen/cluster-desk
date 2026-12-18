import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { test } from "node:test";

const src = new URL("../src/", import.meta.url);
const css = (name: string) => readFileSync(new URL(name, src), "utf8");

// Only illustrated Discover banners and project icons have fixed artwork.
const art = new Map([
  ["app-icon.css", /^\.app-emblem(?:\[data-icon="[^"]+"\])?$/],
  [
    "market-showcase.css",
    /^(?:\.market-(?:showcase|collections) a?\.market-feature(?::last-child)?|\.guide \.app-emblem\.market-mark)$/,
  ],
]);

test("shell, viewer and workspace styles inherit their colors", () => {
  const literal =
    /#[\da-f]{3,8}\b|\b(?:hsla?|rgba?|hwb|oklch|oklab|lab|lch|color)\(|(?<![\w-])(?:white|black|gray|grey|red|green|blue|yellow|orange|purple|navy)\b/i;
  const violations = [];
  for (const name of readdirSync(src)) {
    if (!name.endsWith(".css") || name === "theme.css") continue;
    const sheet = css(name).replace(/\/\*[\s\S]*?\*\//g, "");
    for (const [, selectors, body] of sheet.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
      if (art.get(name)?.test(selectors.trim())) continue;
      for (const declaration of body.split(";")) {
        let value = declaration.slice(declaration.indexOf(":") + 1);
        // ABI 2 workspace bundles can still load in older Classic hosts.
        if (/^(connect|disk-management|networks|recovery|service-access)\.css$/.test(name))
          value = value.replace(/var\(--(?:on-danger|on-primary|primary-hover-text), white\)/g, "");
        if (literal.test(value))
          violations.push(name + " " + selectors.trim() + " " + declaration.trim());
      }
    }
  }
  assert.deepEqual(violations, []);
});

function luminance(hex: string) {
  assert.match(hex, /^#(?:[\da-f]{3}|[\da-f]{6})$/i);
  const rgb = hex.length === 4 ? hex.slice(1).replace(/./g, "$&$&") : hex.slice(1);
  const [r, g, b] = rgb.match(/../g)!.map((pair) => {
    const n = parseInt(pair, 16) / 255;
    return n <= 0.04045 ? n / 12.92 : ((n + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

test("Classic fallback colors stay legible in both documents before scripts load", () => {
  for (const name of ["style.css", "viewer.css"])
    assert.match(css(name), /@import ["']\.\/theme\.css["']/);
  const theme = css("theme.css");
  const palette: Record<string, string> = {};
  for (const selector of [":root", ":root.vm-dark"]) {
    const block = theme.split(selector + " {")[1]?.split("}")[0];
    assert.ok(block, selector);
    for (const [, role, color] of block.matchAll(/--([\w-]+):\s*(#[\da-f]+);/gi))
      palette[role] = color;
    function contrast(fg: string, bg: string, minimum = 4.5) {
      const a = luminance(palette[fg]);
      const b = luminance(palette[bg]);
      const ratio = (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
      assert.ok(ratio >= minimum, selector + " " + fg + " on " + bg + " " + ratio);
    }
    contrast("ink", "panel");
    contrast("accent", "wash");
    contrast("on-nav", "nav");
    contrast("nav-muted", "nav");
    contrast("nav-selected", "nav-active");
    contrast("nav-accent", "nav-active", 3);
    contrast("nav-accent", "nav", 3);
    contrast("on-primary", "primary-bg");
    contrast("primary-hover-text", "primary-hover");
    contrast("primary-line", "panel", 3);
    contrast("on-danger", "danger-button");
    contrast("on-danger", "danger-hover");
    contrast("focus", "panel", 3);
    contrast("terminal-fg", "terminal-bg");
  }
});
