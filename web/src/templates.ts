import type { VMCreate } from "./api/generated";

export type TemplateSettings = Pick<
  VMCreate,
  "architecture" | "cpu" | "memoryGiB"
> & {
  bootMethod: "boot" | "install";
};
export type VMTemplate = TemplateSettings & { version: 1; name: string };

const storageKey = "clusterdesk.vm-templates.v1";
type Store = Pick<Storage, "getItem" | "setItem">;

export function validateTemplate(value: unknown): VMTemplate {
  if (!value || typeof value !== "object" || Array.isArray(value))
    throw Error("Expected one VM template.");
  const { version, name, architecture, cpu, memoryGiB, bootMethod } =
    value as Record<string, unknown>;
  if (version !== 1) throw Error("Only version 1 VM templates are supported.");
  if (Object.keys(value).length !== 6)
    throw Error("The template contains missing or unexpected fields.");
  if (
    typeof name !== "string" ||
    !name.trim() ||
    name.trim().length > 64 ||
    /[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/u.test(name)
  )
    throw Error("Use a template name of 1–64 visible characters.");
  if (architecture !== "amd64" && architecture !== "arm64")
    throw Error("Choose AMD64 or ARM64.");
  if (typeof cpu !== "number" || !Number.isInteger(cpu) || cpu < 1 || cpu > 128)
    throw Error("Choose 1–128 whole virtual CPUs.");
  if (
    typeof memoryGiB !== "number" ||
    !Number.isInteger(memoryGiB) ||
    memoryGiB < 1 ||
    memoryGiB > 1024
  )
    throw Error("Choose 1–1024 whole GiB of memory.");
  if (bootMethod !== "boot" && bootMethod !== "install")
    throw Error("Choose a supported boot method.");
  return {
    version,
    name: name.trim(),
    architecture,
    cpu,
    memoryGiB,
    bootMethod,
  };
}

export async function importTemplate(file: File) {
  if (file.size > 16384)
    throw Error("Choose a template file of 16 KiB or less.");
  const text = await file.text();
  let data: unknown;
  try {
    data = JSON.parse(text);
  } catch {
    throw Error("Choose a valid JSON file.");
  }
  return validateTemplate(data);
}

export function readTemplates(store: Store): VMTemplate[] {
  const raw = store.getItem(storageKey);
  if (raw === null) return [];
  try {
    const list: unknown = JSON.parse(raw);
    if (!Array.isArray(list)) throw Error();
    return list.map(validateTemplate);
  } catch {
    throw Error(
      "Saved templates are unreadable. Check this site's browser storage.",
    );
  }
}

export function saveTemplate(store: Store, value: VMTemplate) {
  const template = validateTemplate(value);
  const list = readTemplates(store);
  if (
    list.some((item) => item.name.toLowerCase() === template.name.toLowerCase())
  )
    throw Error(
      "A template with this name already exists. Use a different name.",
    );
  list.push(template);
  store.setItem(storageKey, JSON.stringify(list));
  return list;
}

export function deleteTemplate(store: Store, template: VMTemplate) {
  const current = readTemplates(store);
  // Another tab may have replaced a template with the same name.
  const index = current.findIndex(
    (item) => JSON.stringify(item) === JSON.stringify(template),
  );
  if (index < 0)
    throw Error("Templates changed. Reopen Create VM and try again.");
  const list = current.filter((_, i) => i !== index);
  store.setItem(storageKey, JSON.stringify(list));
  return list;
}
