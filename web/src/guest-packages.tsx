import { Suspense, lazy } from "react";
import { workspace } from "./workspace-host";
type vmModule = typeof import("./kubevirt-package");
const LazyVMWorkspace = import.meta.env.DEV
  ? lazy(() =>
      import("./kubevirt-package").then((m) => ({ default: m.VMWorkspace })),
    )
  : workspace<Parameters<vmModule["VMWorkspace"]>[0]>(
      "kubevirt",
      "Virtual machine",
      "VMWorkspace",
    );
export function VMWorkspace(props: Parameters<vmModule["VMWorkspace"]>[0]) {
  return (
    <Suspense fallback={<p role="status">Loading workspace…</p>}>
      <LazyVMWorkspace {...props} />
    </Suspense>
  );
}
const LazyVMCrumbs = import.meta.env.DEV
  ? lazy(() =>
      import("./kubevirt-package").then((m) => ({ default: m.VMCrumbs })),
    )
  : workspace<Record<string, never>>("kubevirt", "Virtual machine", "VMCrumbs");
export function VMCrumbs(props: Record<string, never>) {
  return (
    <Suspense fallback={null}>
      <LazyVMCrumbs {...props} />
    </Suspense>
  );
}
const LazyVMPanels = import.meta.env.DEV
  ? lazy(() =>
      import("./kubevirt-package").then((m) => ({ default: m.VMPanels })),
    )
  : workspace<Parameters<vmModule["VMPanels"]>[0]>(
      "kubevirt",
      "Virtual machine",
      "VMPanels",
    );
export function VMPanels(props: Parameters<vmModule["VMPanels"]>[0]) {
  return (
    <Suspense fallback={<p role="status">Loading workspace…</p>}>
      <LazyVMPanels {...props} />
    </Suspense>
  );
}
const LazyCreateVM = import.meta.env.DEV
  ? lazy(() =>
      import("./kubevirt-package").then((m) => ({ default: m.CreateVM })),
    )
  : workspace<Parameters<vmModule["CreateVM"]>[0]>(
      "kubevirt",
      "Virtual machine",
      "CreateVM",
    );
export function CreateVM(props: Parameters<vmModule["CreateVM"]>[0]) {
  return (
    <Suspense fallback={<p role="status">Loading workspace…</p>}>
      <LazyCreateVM {...props} />
    </Suspense>
  );
}
const LazyPoolsDrawer = import.meta.env.DEV
  ? lazy(() =>
      import("./kubevirt-package").then((m) => ({ default: m.PoolsDrawer })),
    )
  : workspace<Parameters<vmModule["PoolsDrawer"]>[0]>(
      "kubevirt",
      "Virtual machine",
      "PoolsDrawer",
    );
export function PoolsDrawer(props: Parameters<vmModule["PoolsDrawer"]>[0]) {
  return (
    <Suspense fallback={<p role="status">Loading workspace…</p>}>
      <LazyPoolsDrawer {...props} />
    </Suspense>
  );
}
type diskModule = typeof import("./cdi-package");
const LazyAttachDrawer = import.meta.env.DEV
  ? lazy(() =>
      import("./cdi-package").then((m) => ({ default: m.AttachDrawer })),
    )
  : workspace<Parameters<diskModule["AttachDrawer"]>[0]>(
      "cdi",
      "Disk",
      "AttachDrawer",
    );
export function AttachDrawer(props: Parameters<diskModule["AttachDrawer"]>[0]) {
  return (
    <Suspense fallback={<p role="status">Loading workspace…</p>}>
      <LazyAttachDrawer {...props} />
    </Suspense>
  );
}
const LazyUploadDrawer = import.meta.env.DEV
  ? lazy(() =>
      import("./cdi-package").then((m) => ({ default: m.UploadDrawer })),
    )
  : workspace<Parameters<diskModule["UploadDrawer"]>[0]>(
      "cdi",
      "Disk",
      "UploadDrawer",
    );
export function UploadDrawer(props: Parameters<diskModule["UploadDrawer"]>[0]) {
  return (
    <Suspense fallback={<p role="status">Loading workspace…</p>}>
      <LazyUploadDrawer {...props} />
    </Suspense>
  );
}
const LazyBlankDiskDrawer = import.meta.env.DEV
  ? lazy(() =>
      import("./cdi-package").then((m) => ({ default: m.BlankDiskDrawer })),
    )
  : workspace<Parameters<diskModule["BlankDiskDrawer"]>[0]>(
      "cdi",
      "Disk",
      "BlankDiskDrawer",
    );
export function BlankDiskDrawer(
  props: Parameters<diskModule["BlankDiskDrawer"]>[0],
) {
  return (
    <Suspense fallback={<p role="status">Loading workspace…</p>}>
      <LazyBlankDiskDrawer {...props} />
    </Suspense>
  );
}
const LazyImportDrawer = import.meta.env.DEV
  ? lazy(() =>
      import("./cdi-package").then((m) => ({ default: m.ImportDrawer })),
    )
  : workspace<Parameters<diskModule["ImportDrawer"]>[0]>(
      "cdi",
      "Disk",
      "ImportDrawer",
    );
export function ImportDrawer(props: Parameters<diskModule["ImportDrawer"]>[0]) {
  return (
    <Suspense fallback={<p role="status">Loading workspace…</p>}>
      <LazyImportDrawer {...props} />
    </Suspense>
  );
}
const LazyManageDisk = import.meta.env.DEV
  ? lazy(() => import("./cdi-package").then((m) => ({ default: m.ManageDisk })))
  : workspace<Parameters<diskModule["ManageDisk"]>[0]>(
      "cdi",
      "Disk",
      "ManageDisk",
    );
export function ManageDisk(props: Parameters<diskModule["ManageDisk"]>[0]) {
  return (
    <Suspense fallback={<p role="status">Loading workspace…</p>}>
      <LazyManageDisk {...props} />
    </Suspense>
  );
}
