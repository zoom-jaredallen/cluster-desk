import test from "node:test";
import assert from "node:assert/strict";
import { imageCapacityGiB } from "../src/image-capacity.ts";

test("size an expanded QCOW2 from its header, rounding upward without loading its payload", async () => {
  const header = new ArrayBuffer(32);
  const data = new DataView(header);
  data.setUint32(0, 0x514649fb);
  data.setUint32(4, 3);
  data.setBigUint64(24, (70n << 30n) + 1n);
  assert.equal(await imageCapacityGiB(new File([header], "test.QCOW2")), 71);
  data.setBigUint64(8, 128n);
  await assert.rejects(
    imageCapacityGiB(new File([header], "overlay.qcow2")),
    /backing chain/,
  );
  await assert.rejects(
    imageCapacityGiB(new File(["bad"], "bad.qcow2")),
    /valid QCOW2/,
  );
  assert.equal(await imageCapacityGiB(new File(["iso"], "test.iso")), 1);
});
