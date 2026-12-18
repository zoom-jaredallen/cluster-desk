import { useSyncExternalStore } from "react";
import type { AppearancePublic } from "./api/generated";

type Brand = Pick<AppearancePublic, "name" | "logo" | "icon">;
let brand: Brand = { name: "Cluster Desk" };
const listeners = new Set<() => void>();
function subscribe(callback: () => void) {
  listeners.add(callback);
  return () => {
    listeners.delete(callback);
  };
}
export function useBrand() {
  return useSyncExternalStore(subscribe, () => brand);
}
export function installBrand({ name, logo, icon }: Brand) {
  if (brand.name === name && brand.logo === logo && brand.icon === icon) return;
  brand = { name, logo, icon };
  document.documentElement.dataset.applicationName = name;
  for (const refresh of listeners) refresh();
}

// Signed workspaces are separate bundles. Read the display name from their
// host document and keep internal ownership values and resource IDs stable.
export function applicationName() {
  return document.documentElement.dataset.applicationName || "Cluster Desk";
}
