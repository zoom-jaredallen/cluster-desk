export function dnsLink(changes: Record<string, string> = {}) {
  const query = new URLSearchParams(location.hash.split("?")[1]);
  for (const [key, value] of Object.entries({
    record: "",
    source: "",
    ...changes,
  })) {
    if (value) query.set(key, value);
    else query.delete(key);
  }
  return "#/dns" + (query.size ? "?" + query : "");
}
