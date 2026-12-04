// Reject private material before a request and discard comments on device.
// The API independently parses the complete wire format with x/crypto/ssh.
export async function inspectPublic(raw: string) {
  const line = raw.trim();
  if (/PRIVATE KEY/i.test(raw))
    throw Error(
      "Private files stay on your device. Choose the public .pub file.",
    );
  const match =
    /^((?:ssh-|ecdsa-|sk-)[a-zA-Z0-9@.\-]+)[ \t]+([a-zA-Z0-9+/]+=*)(?:[ \t]+[^\r\n]*)?$/.exec(
      line,
    );
  const invalid = Error(
    "Choose one OpenSSH public key without options or certificates.",
  );
  if (!match || line.length > 8192 || match[1].includes("-cert-"))
    throw invalid;
  let bytes: Uint8Array<ArrayBuffer>;
  try {
    bytes = Uint8Array.from(atob(match[2]), (c) => c.charCodeAt(0));
  } catch {
    throw invalid;
  }
  if (bytes.length < 5) throw invalid;
  const size = new DataView(bytes.buffer).getUint32(0);
  if (
    size + 4 >= bytes.length ||
    new TextDecoder().decode(bytes.slice(4, 4 + size)) !== match[1]
  )
    throw invalid;
  const hash = await crypto.subtle.digest("SHA-256", bytes);
  return {
    publicKey: match[1] + " " + match[2],
    fingerprint:
      "SHA256:" +
      btoa(String.fromCharCode(...new Uint8Array(hash))).replace(/=+$/, ""),
  };
}
