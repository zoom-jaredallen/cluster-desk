// Set before mounting preference consumers. Only non-sensitive display settings
// belong in local storage. Resource history stays in the current tab.
let scope = "anonymous";
export function setPreferenceScope(
  cluster: string,
  actor: string,
  sharedLogin = false,
) {
  shared = sharedLogin;
  scope = JSON.stringify([cluster, actor]);
}
export function preferenceKey(key: string) {
  return "clusterdesk.ui." + scope + "." + key;
}

let shared = false;
export const isSharedLogin = () => shared;
