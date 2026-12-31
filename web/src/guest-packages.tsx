import { Suspense, lazy, type ComponentType } from "react";
import { workspace } from "./workspace-host";

type VM = typeof import("./kubevirt-package");
type Disk = typeof import("./cdi-package");

// Development uses Vite modules. Packaged builds must use the verified
// workspace host. Keep the component name tied to its actual prop type.
function guestView<Props extends object>(
  id: "kubevirt" | "cdi",
  name: string,
  development: (() => Promise<ComponentType<Props>>) | undefined,
) {
  const Screen = development
    ? lazy(async () => ({ default: await development() }))
    : workspace<Props>(id, id === "kubevirt" ? "Virtual machine" : "Disk", name);
  return function GuestView(props: Props) {
    return (
      <Suspense fallback={name === "VMCrumbs" ? null : <p role="status">Loading workspace…</p>}>
        <Screen {...props} />
      </Suspense>
    );
  };
}

function guest<K extends keyof VM>(name: K) {
  type Props = K extends "VMCrumbs" ? Record<string, never> : Parameters<VM[K]>[0];
  return guestView<Props>("kubevirt", name, import.meta.env.DEV
    ? async () => (await import("./kubevirt-package"))[name] as ComponentType<Props>
    : undefined);
}

function disk<K extends keyof Disk>(name: K) {
  type Props = Parameters<Disk[K]>[0];
  return guestView<Props>("cdi", name, import.meta.env.DEV
    ? async () => (await import("./cdi-package"))[name] as ComponentType<Props>
    : undefined);
}

export const VMWorkspace = guest("VMWorkspace");
export const VMCrumbs = guest("VMCrumbs");
export const VMPanels = guest("VMPanels");
export const CreateVM = guest("CreateVM");
export const PoolsDrawer = guest("PoolsDrawer");
export const AttachDrawer = disk("AttachDrawer");
export const UploadDrawer = disk("UploadDrawer");
export const BlankDiskDrawer = disk("BlankDiskDrawer");
export const ImportDrawer = disk("ImportDrawer");
export const ManageDisk = disk("ManageDisk");
