// Signed inventory authoring types. Use deskapp registry sign for authoritative
// validation and signing. No publisher key belongs in a web application.
export type PackageKind =
  | "vm-image"
  | "application"
  | "infrastructure"
  | "extension"
  | "viewer"
  | "collection";
export interface PackageDescriptor {
  id: string;
  title: string;
  kind: PackageKind;
  version: string;
  architectures: ("arm64" | "amd64")[];
  minHost: string;
  dependencies: string[];
  permissions: string[];
  memoryMiB?: number;
  cpuM?: number;
  artifact: string;
  digest: `sha256:${string}`;
}
export interface RepositoryIndex {
  apiVersion: "marketplace.clusterdesk.local/v1";
  publisher: string;
  repository: string;
  revision: number;
  packages: PackageDescriptor[];
}
