// Canvas pixels do not follow CSS tokens after a theme change. Repaint only
// mounted charts and disconnect both observers when a chart leaves the page.
export function observeChart(canvas: HTMLCanvasElement, redraw: () => void) {
  const size = new ResizeObserver(redraw);
  const theme = new MutationObserver(redraw);
  size.observe(canvas);
  theme.observe(document.documentElement, {
    attributes: true,
    attributeFilter: ["class", "data-appearance"],
  });
  return () => {
    size.disconnect();
    theme.disconnect();
  };
}
