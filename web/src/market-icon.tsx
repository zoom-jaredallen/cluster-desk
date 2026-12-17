import { useState } from "react";
import { AppIcon } from "./app-icon";

// A short application ID cannot identify a publisher's brand.
export function CatalogIcon({ digest }: { digest?: string }) {
  const [failed, fail] = useState<string>();
  if (!digest || failed === digest || !/^sha256:[a-f0-9]{64}$/.test(digest))
    return <AppIcon id="application" />;
  return (
    <span aria-hidden className="app-emblem market-mark">
      <img
        alt=""
        loading="lazy"
        src={"/api/v1/marketplace/icons/" + digest}
        onError={() => fail(digest)}
      />
    </span>
  );
}
