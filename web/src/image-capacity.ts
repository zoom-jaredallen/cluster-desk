// The qcow2 header stores the virtual byte count as an unsigned big-endian integer.
export async function imageCapacityGiB(file: File): Promise<number> {
  let bytes = BigInt(file.size);
  if (file.name.toLowerCase().endsWith(".qcow2")) {
    const header = new DataView(await file.slice(0, 32).arrayBuffer());
    if (
      header.byteLength < 32 ||
      header.getUint32(0) !== 0x514649fb ||
      ![2, 3].includes(header.getUint32(4))
    ) {
      throw new Error("Choose a valid QCOW2 v2 or v3 image.");
    }
    if (header.getBigUint64(8) !== 0n)
      throw new Error("Flatten the image's backing chain before uploading.");
    bytes = header.getBigUint64(24);
  }
  const gib = 1n << 30n;
  if (bytes === 0n || bytes > 65536n * gib)
    throw new Error("The image must contain data and fit within 65536 GiB.");
  return Number((bytes + gib - 1n) / gib);
}
