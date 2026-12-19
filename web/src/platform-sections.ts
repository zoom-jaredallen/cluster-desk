export const sections = {
  helmreleases: "Helm releases",
  configmaps: "ConfigMaps",
  secrets: "Secrets",
};
export type Kind = keyof typeof sections;
export const guidance: Record<Kind, string> = {
  helmreleases: "Install pinned charts and follow Flux reconciliation.",
  configmaps: "Manage text configuration for workloads in one namespace.",
  secrets: "Manage Opaque Secrets. Stored values stay hidden.",
};
