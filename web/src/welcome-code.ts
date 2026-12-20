// The welcome link carries the one-time code in the fragment, which the
// browser never sends. Read it once at load and clear the address so the code
// stays out of history, bookmarks and the hash router.
function takeWelcomeCode() {
  if (typeof location === "undefined") return "";
  const m = /^#code=(cd-setup-[A-Za-z0-9-]+)$/.exec(location.hash);
  if (location.pathname === "/welcome" || m) history.replaceState(null, "", "/");
  return m ? m[1] : "";
}
export let welcomeCode = takeWelcomeCode();
export function clearWelcomeCode() { welcomeCode = ""; }
