import { useState } from "react";
import { ArrowUpRight, GitFork, Package, ShieldCheck } from "lucide-react";
import { Drawer, Pair } from "./components";
export type PackageInfo = {
  id: string;
  name: string;
  moduleId: string;
  version: string;
  description: string;
  sourceUrl: string;
  gitopsUrl: string;
  standaloneUrl: string;
  state: string;
  ownerGuidance: string;
  checks: { resource: string; state: string }[];
};
export type PackageCatalog = { entries: PackageInfo[] };
const states: Record<string, string> = {
  detected: "APIs detected",
  partial: "Partially detected",
  "not-detected": "APIs absent",
  unknown: "Detection unavailable",
};
function External({ href, label }: { href: string; label: string }) {
  if (!href?.startsWith("https://")) return null;
  return (
    <a href={href} target="_blank" rel="noopener noreferrer">
      {label}
      <ArrowUpRight size={14} />
    </a>
  );
}
export function Marketplace({
  entries,
  openModule,
  installed,
}: {
  entries: PackageInfo[];
  openModule: (id: string) => void;
  installed: Set<string>;
}) {
  const [selection, setSelection] = useState("");
  const chosen = entries.find((p) => p.id === selection);
  return (
    <>
      <div className="package-grid">
        {entries.map((pkg) => {
          const Symbol =
            pkg.id === "cert-manager"
              ? ShieldCheck
              : pkg.id === "flux"
                ? GitFork
                : Package;
          return (
            <section className="panel package" key={pkg.id}>
              <div className="package-mark">
                <Symbol size={25} />
              </div>
              <div className="package-name">
                <h2>{pkg.name}</h2>
                <small>Catalog release {pkg.version}</small>
              </div>
              <p>{pkg.description}</p>
              <div className="package-foot">
                <span className="package-state">
                  {states[pkg.state] || pkg.state}
                </span>
                <button onClick={() => setSelection(pkg.id)}>
                  View package
                </button>
              </div>
            </section>
          );
        })}
      </div>
      {!entries.length && (
        <p className="empty">The catalog has no package entries.</p>
      )}
      {chosen && (
        <Drawer
          title={chosen.name}
          onClose={() => setSelection("")}
          footer={
            installed.has(chosen.moduleId) ? (
              <button
                className="primary"
                onClick={() => openModule(chosen.moduleId)}
              >
                Open resource module
              </button>
            ) : undefined
          }
        >
          <p>{chosen.description}</p>
          <Pair name="Catalog version">{chosen.version}</Pair>
          <Pair name="Cluster API detection">
            {states[chosen.state] || chosen.state}
          </Pair>
          <h3>API resources</h3>
          {chosen.checks.map((c) => (
            <Pair key={c.resource} name={c.resource}>
              {c.state}
            </Pair>
          ))}
          <p className="hint">{chosen.ownerGuidance}</p>
          <h3>Upstream documentation</h3>
          <div className="console-links">
            <External href={chosen.sourceUrl} label="Project" />
            <External href={chosen.gitopsUrl} label="GitOps" />
            <External href={chosen.standaloneUrl} label="Standalone" />
          </div>
        </Drawer>
      )}
    </>
  );
}
