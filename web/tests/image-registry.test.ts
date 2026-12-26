import { test } from "node:test";
import assert from "node:assert/strict";
import { imageName, parseReference } from "../src/image-deployment.ts";
test("image-registry preserves ports and immutable references", () => {
  const hash = "sha256:" + "1".repeat(64);
  assert.deepEqual(parseReference("registry.example:5050/team/web:rc.4"), {
    host: "registry.example:5050",
    repository: "team/web",
    reference: "rc.4",
  });
  assert.equal(imageName("host.invalid/acme/Test_Name@" + hash), "test-name");
  assert.equal(
    parseReference("host.invalid/team/web@" + hash)?.reference,
    hash,
  );
  assert.equal(parseReference("https://user@host/path:1"), undefined);
});
