export function snapshotDirectoryLink(clearClaim = false) {
  const query = new URLSearchParams(location.hash.split("?")[1]);
  query.delete("snapshot");
  query.delete("uid");
  query.delete("create");
  if (clearClaim || !query.get("claim")) {
    query.delete("scope");
    query.delete("claim");
  }
  return "#/snapshots" + (query.size ? "?" + query : "");
}
