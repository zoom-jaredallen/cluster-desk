import type { Page } from "./model";

type InventoryPolicy = {
  enabled: boolean;
  observePage: boolean;
  storagePage: boolean;
  operations?: boolean;
  networking?: boolean;
  platform: boolean;
  optional: boolean;
};

// Dedicated screens read their own data. Skip both the broad snapshot and
// its event subscription while any of them owns the page.
export function shouldReadInventory(
  page: Page,
  { enabled, observePage, storagePage, operations, networking, platform, optional }: InventoryPolicy,
) {
  return (
    enabled &&
    !observePage &&
    (operations ?? true) &&
    !storagePage &&
    (networking ?? true) &&
    page !== "security-groups" &&
    page !== "namespaces" &&
    !platform &&
    !optional &&
    page !== "marketplace" &&
    page !== "apps" &&
    page !== "favourites" &&
    page !== "recent" &&
    page !== "settings" &&
    page !== "activity"
  );
}
