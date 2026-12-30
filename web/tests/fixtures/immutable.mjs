// Only shared JSON templates use this helper. Build mutable responses inside
// a test or clone the template before updating it, including nested fields.
export function immutable(value) {
  if (value && typeof value === "object" && !Object.isFrozen(value)) {
    Object.freeze(value);
    for (const child of Object.values(value)) immutable(child);
  }
  return value;
}
