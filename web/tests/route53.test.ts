import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { quickCreate } from "../scripts/route53.mjs";
test("AWS quick-create binds the reviewed version without embedding credentials", async () => {
  const url =
    "https://s3.us-east-1.amazonaws.com/desk-test/route53.json?versionId=aB123";
  const raw = await readFile(
    new URL("../src/route53-access.json", import.meta.url),
  );
  assert.equal(await quickCreate(""), "");
  assert.equal(
    (await quickCreate(url, async () => new Response(raw)))
      .split("templateURL=")[1]
      .split("&")[0],
    encodeURIComponent(url),
  );
  await assert.rejects(
    quickCreate(url, async () => new Response("altered")),
    /differs/,
  );
  for (const bad of [
    url.split("?")[0],
    url + "&secret=x",
    url.replace("amazonaws.com", "amazonaws.com.example.org"),
    url.replace("aB123", "null"),
  ])
    await assert.rejects(
      quickCreate(bad, async () => new Response(raw)),
      /immutable/,
    );
});
