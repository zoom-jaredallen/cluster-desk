import type { ExtensionInventory, ExtensionOffer } from "./api/generated";

export function canReviewOffer(
  inventory: ExtensionInventory,
  offer: ExtensionOffer,
) {
  return (
    inventory.canReview && trustsViewer(inventory, offer.name, offer.signer)
  );
}

// A signed v2 version may contain components larger than JS safe integers.
export function newer(candidate: string, current: string) {
  if (!current) return false;
  const left = candidate.split("."),
    right = current.split(".");
  for (let i = 0; i < 3; i++) {
    if (left[i] !== right[i])
      return left[i].length === right[i].length
        ? left[i] > right[i]
        : left[i].length > right[i].length;
  }
  return false;
}

export function trustsViewer(
  inventory: ExtensionInventory,
  name: string,
  signer: string,
) {
  const scoped =
    inventory.publishers?.filter((a) => a.viewers.includes(name)) ?? [];
  return scoped.length
    ? scoped.some((a) => !a.revoked && a.fingerprint === signer)
    : !!inventory.signer && inventory.signer === signer;
}
