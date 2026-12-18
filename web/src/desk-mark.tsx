import { useState } from "react";
import { useBrand } from "./brand";
export function BuiltinMark({ className }: { className?: string } = {}) {
  return (
    <svg
      className={className}
      width="28"
      height="32"
      viewBox="0 0 28 32"
      aria-hidden="true"
    >
      <path fill="#5ad6ef" d="M14 0 27 7.5 14 15 1 7.5z" />
      <path fill="#26abc7" d="M1 11l11.5 6.5V31L1 24.5z" />
      <path fill="#0e819d" d="m15.5 17.5 11.5-6.5v13.5L15.5 31z" />
    </svg>
  );
}

export function DeskMark({ className }: { className?: string }) {
  const { logo } = useBrand();
  const [broken, fail] = useState("");
  return logo && broken !== logo ? (
    <img
      className={"desk-logo " + (className ?? "")}
      src={logo}
      onError={() => fail(logo)}
      alt=""
    />
  ) : (
    <BuiltinMark className={className} />
  );
}
