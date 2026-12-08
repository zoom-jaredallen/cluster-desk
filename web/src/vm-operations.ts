import type { VM } from "./model";
import type {
  VMActionRequest,
  VMAdministration,
  VMAdministrationChange,
  VMDeleteRequest,
} from "./api/generated";

export const impact = {
  start: "Boot the guest with its configured disks.",
  stop: "Shut down the guest. Unsaved work may be lost.",
  restart:
    "Shut down and boot the guest. Connections will close and unsaved work may be lost.",
  pause:
    "Suspend guest execution. The VM keeps its memory and connections may time out.",
  resume: "Continue execution of the paused guest.",
};
export type Power = keyof typeof impact;
export const title = (action: Power | "delete") =>
  action[0].toUpperCase() + action.slice(1);
export const sameVM = (a: VM, b: VM) =>
  !!a.uid &&
  a.uid === b.uid &&
  a.namespace === b.namespace &&
  a.name === b.name;
export function available(vm: VM, action: Power, report?: VMAdministration) {
  if (action === "start") return vm.status === "Stopped";
  if (action === "stop")
    return ["Running", "Starting", "CrashLoopBackOff", "Paused"].includes(
      vm.status,
    );
  return (
    !!report?.actions.includes(action) &&
    !!report.instanceUID &&
    !!report.instanceVersion &&
    !!report.resourceVersion
  );
}

async function request(
  vm: VM,
  path: string,
  method: string,
  body?: unknown,
  signal?: AbortSignal,
) {
  if (!vm.uid) throw Error("Refresh inventory to verify the VM identity.");
  const url =
    "/api/v1/namespaces/" +
    encodeURIComponent(vm.namespace) +
    "/vms/" +
    encodeURIComponent(vm.name) +
    "/" +
    path;
  const timeout = AbortSignal.timeout(30000);
  const response = await fetch(url, {
    method,
    signal: signal ? AbortSignal.any([signal, timeout]) : timeout,
    cache: "no-store",
    credentials: "same-origin",
    headers: {
      "X-ClusterDesk-VM-UID": vm.uid,
      ...(body
        ? { "X-ClusterDesk-Request": "1", "Content-Type": "application/json" }
        : {}),
    },
    body: JSON.stringify(body),
  }).catch((error) => {
    if (signal?.aborted) throw error;
    throw Error(
      method === "GET"
        ? "Could not check this VM. Try again."
        : "Request outcome unknown. Check activity and VM status before retrying.",
    );
  });
  if (!response.ok) {
    if (response.status === 401)
      window.dispatchEvent(new Event("clusterdesk-session-expired"));
    if (
      method === "DELETE" &&
      (response.status >= 500 || response.status === 408)
    )
      throw Error(
        "Deletion outcome unknown (HTTP " +
          response.status +
          "). Use Check removal in Recent tasks and check Activity before retrying.",
      );
    const error = await response.json().catch(() => ({}));
    throw Error(
      error?.message ||
        error?.error?.message ||
        "VM request failed (HTTP " + response.status + ")",
    );
  }
  return response;
}
export async function administration(
  vm: VM,
  signal?: AbortSignal,
): Promise<VMAdministration> {
  return (await request(vm, "administration", "GET", undefined, signal)).json();
}
export const changeVM = (vm: VM, body: VMAdministrationChange) =>
  request(vm, "administration", "PATCH", body);
export const deleteVM = (vm: VM, body: VMDeleteRequest) =>
  request(vm, "administration", "DELETE", body);
export function powerVM(vm: VM, action: Power, report?: VMAdministration) {
  if (!available(vm, action, report))
    throw Error("This action is unavailable. Review the latest VM status.");
  if (action === "start" || action === "stop")
    return request(vm, action, "POST", {});
  const { resourceVersion, instanceUID, instanceVersion } = report!;
  return request(vm, action, "POST", {
    resourceVersion,
    instanceUID,
    instanceVersion,
  } satisfies VMActionRequest);
}
