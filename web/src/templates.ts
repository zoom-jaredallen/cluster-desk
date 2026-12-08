import type { VMCreate } from "./api/generated";

type Common = Pick<VMCreate, "architecture"> & {
  bootMethod: "boot" | "install" | "live";
};
export type TemplateSettings = Common &
  (
    | { version: 1; cpu: number; memoryGiB: number }
    | {
        version: 2;
        instanceType: Pick<
          NonNullable<VMCreate["instanceType"]>,
          "scope" | "name"
        >;
      }
  );
export type VMTemplate = TemplateSettings & { name: string };

const storageKey = "clusterdesk.vm-templates.v1";
type Store = Pick<Storage, "getItem" | "setItem">;

export function validateTemplate(value: unknown): VMTemplate {
  if (!value || typeof value !== "object" || Array.isArray(value))
    throw Error("Expected one VM template.");
  const { version, name, architecture, cpu, memoryGiB, bootMethod } =
    value as Record<string, unknown>;
  if (version !== 1 && version !== 2)
    throw Error("Only version 1 and 2 VM templates are supported.");
  if (Object.keys(value).length !== (version === 1 ? 6 : 5))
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
  if (
    bootMethod !== "boot" &&
    bootMethod !== "install" &&
    bootMethod !== "live"
  )
    throw Error("Choose a supported boot method.");
  if (version === 2) {
    const type = (value as Record<string, unknown>).instanceType;
    if (
      !type ||
      typeof type !== "object" ||
      Array.isArray(type) ||
      Object.keys(type).length !== 2
    )
      throw Error("A template needs only the instance type name and scope.");
    const { name: typeName, scope } = type as Record<string, unknown>;
    if (
      (scope !== "namespace" && scope !== "cluster") ||
      typeof typeName !== "string" ||
      typeName.length > 253 ||
      !typeName
        .split(".")
        .every(
          (part) =>
            part.length <= 63 && /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/.test(part),
        )
    )
      throw Error("Choose a valid instance type name and scope.");
    return {
      version,
      name: name.trim(),
      architecture,
      bootMethod,
      instanceType: { scope, name: typeName },
    };
  }
  if (typeof cpu !== "number" || !Number.isInteger(cpu) || cpu < 1 || cpu > 128)
    throw Error("Choose 1–128 whole virtual CPUs.");
  if (
    typeof memoryGiB !== "number" ||
    !Number.isInteger(memoryGiB) ||
    memoryGiB < 1 ||
    memoryGiB > 1024
  )
    throw Error("Choose 1–1024 whole GiB of memory.");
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
