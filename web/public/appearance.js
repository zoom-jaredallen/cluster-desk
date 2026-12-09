// Paint the last colour scheme before the authenticated profile is available.
// This is a visual hint only, with no account or cluster identifiers.
(() => {
  let theme = "system";
  try {
    theme = localStorage.getItem("clusterdesk.paint") || theme;
  } catch {
    // Storage may be disabled.
  }
  const dark =
    theme === "dark" ||
    (theme === "system" && matchMedia("(prefers-color-scheme: dark)").matches);
  document.documentElement.classList.toggle("vm-dark", dark);
  document.documentElement.style.colorScheme = dark ? "dark" : "light";
})();
