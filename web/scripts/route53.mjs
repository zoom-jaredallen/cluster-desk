import { readFile } from "node:fs/promises";

// Only embed immutable S3 URLs serving the same bytes as the reviewed download.
// Publication remains a separate operation. Never embed a presigned URL.
export async function quickCreate(raw, get = fetch) {
  if (!raw) return "";
  const url = new URL(raw);
  const match = /^s3\.([a-z]{2}-[a-z]+-\d+)\.amazonaws\.com$/.exec(url.host);
  if (
    url.protocol !== "https:" ||
    !match ||
    url.username ||
    url.password ||
    url.hash ||
    !/^\/[a-z0-9][a-z0-9.-]+\/[a-zA-Z0-9._/-]+\.json$/.test(url.pathname) ||
    !/^\?versionId=[a-zA-Z0-9._~-]+$/.test(url.search) ||
    url.searchParams.get("versionId") === "null"
  )
    throw Error(
      "Expected an HTTPS regional S3 path with one immutable versionId.",
    );
  const template = await readFile(
    new URL("../src/route53-access.json", import.meta.url),
  );
  const response = await get(url, {
    redirect: "error",
    signal: AbortSignal.timeout(10000),
  });
  if (
    !response.ok ||
    !template.equals(Buffer.from(await response.arrayBuffer()))
  )
    throw Error("Hosted Route 53 template differs from the reviewed copy.");
  const region = match[1];
  return `https://${region}.console.aws.amazon.com/cloudformation/home?region=${region}#/stacks/create/review?templateURL=${encodeURIComponent(url.href)}&stackName=ClusterDeskRoute53`;
}
