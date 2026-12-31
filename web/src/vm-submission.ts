import type { Disk, InstanceTypeRef, VMCreate } from "./api/generated";

type Volume = Pick<Disk, "name" | "uid">;
type Draft = Pick<VMCreate, "name" | "cpu" | "memoryGiB" | "architecture" | "networkPlan"> & {
  boot?: Volume;
  target?: Volume;
  install: boolean;
  confirmed: boolean;
  firstBoot: boolean;
  hostname: string;
  key: string;
  validHostname: boolean;
  validIdentity: boolean;
  chosen?: InstanceTypeRef;
  startup: Pick<VMCreate, "firmware" | "persistentEFI" | "bootOrder">;
  placement: VMCreate["placement"] | null;
  blocked: boolean;
  changed: boolean;
  reviewed: boolean;
};

type Submission =
  | { kind: "blocked"; error?: string }
  | { kind: "review" }
  | { kind: "create"; body: VMCreate };

export function vmSubmission(draft: Draft): Submission {
  const { name, boot, target, install, firstBoot, hostname, key, placement, chosen } = draft;
  if (!draft.validIdentity)
    return { kind: "blocked", error: "Use valid Kubernetes names for the VM and namespace." };
  if (!boot?.uid) return { kind: "blocked", error: "Choose a current boot volume." };
  if (install && (!target?.uid || !draft.confirmed)) return { kind: "blocked" };
  if (firstBoot && !draft.validHostname)
    return { kind: "blocked", error: "Use a lowercase guest hostname with letters, numbers and internal hyphens." };

  // Leave comments on the client. The server parses the key itself.
  const publicKey = key.trim().match(
    /^((?:ssh-|ecdsa-|sk-)[a-zA-Z0-9@.\-]+[ \t]+[a-zA-Z0-9+/]+=*)(?:[ \t]+[^\r\n]*)?$/,
  )?.[1];
  if (firstBoot && key.trim() && !publicKey)
    return { kind: "blocked", error: "Enter one OpenSSH public key without options. Never paste a private key." };
  if (draft.blocked || draft.changed || placement === null) return { kind: "blocked" };
  if (!draft.reviewed) return { kind: "review" };

  return {
    kind: "create",
    body: {
      name, architecture: draft.architecture,
      cpu: chosen ? 0 : draft.cpu,
      memoryGiB: chosen ? 0 : draft.memoryGiB,
      instanceType: chosen && {
        scope: chosen.scope, name: chosen.name, uid: chosen.uid, resourceVersion: chosen.resourceVersion,
      },
      disk: boot.name, expectedDiskUID: boot.uid, networkPlan: draft.networkPlan,
      ...draft.startup, placement,
      installTarget: install ? target?.name : undefined,
      expectedTargetUID: install ? target?.uid : undefined,
      hostname: firstBoot && hostname ? hostname : undefined,
      sshPublicKey: firstBoot ? publicKey : undefined,
    },
  };
}
