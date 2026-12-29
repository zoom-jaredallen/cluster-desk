import { useState } from "react";

// The detail view is keyed by the full selection, including the linked UID.
// Legacy name-only links bind to the first successful read, even across refresh.
export function useSelectedUID(linked: string, observed?: string) {
  const [selected, setSelected] = useState(linked);
  if (!selected && observed) setSelected(observed);
  return selected || observed;
}
