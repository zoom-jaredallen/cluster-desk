// Only the public installation default and a non-identifying mode hint are
// available before sign-in. Apply personal choices after session discovery.
(() => {
  let mode = "system";
  try {
    mode = localStorage.getItem("clusterdesk.paint") || mode;
  } catch {
    /* Browser storage may be disabled. */
  }
  const dark =
    mode === "dark" ||
    (mode === "system" && matchMedia("(prefers-color-scheme: dark)").matches);
  const root = document.documentElement;
  root.classList.toggle("vm-dark", dark);
  root.style.colorScheme = dark ? "dark" : "light";
  const meta = document.querySelector('meta[name="desk-appearance"]');
  if (!meta) return;
  try {
    const data = JSON.parse(
      new TextDecoder().decode(
        Uint8Array.from(atob(meta.content), (c) => c.charCodeAt(0)),
      ),
    );
    document.title = document.title.replace(/Cluster Desk$/, () => data.name);
    if (data.icon) document.querySelector('link[rel="icon"]').href = data.icon;
    const theme = data.themes.find((t) => t.id === data.defaultId);
    if (!theme) return;
    const colors = dark ? theme.dark : theme.light;
    for (const role of ["nav", "panel", "accent"])
      root.style.setProperty("--" + role, colors[role]);
    root.style.setProperty("--canvas", colors.panel);
  } catch {
    /* Keep the bundled appearance if the bootstrap is invalid. */
  }
})();
