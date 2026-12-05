import { useState } from "react";
import { Plus, X } from "lucide-react";
import type { PKIIssuerConfig, PKIIssuerSolver } from "./api/generated";
import { Pair } from "./components";

type Provider = PKIIssuerConfig["provider"];
type Solver = PKIIssuerSolver["type"];
type Settings = Record<string, string>;

export const providerLabels: Record<Provider, string> = {
  selfSigned: "SelfSigned",
  ca: "CA",
  acme: "ACME",
  vault: "Vault",
  venafiCloud: "Venafi Cloud",
  venafiTPP: "Venafi Self-Hosted",
  unsupported: "Unsupported provider",
};

const solverLabels: Record<Solver, string> = {
  route53: "DNS-01 · Route 53",
  cloudflare: "DNS-01 · Cloudflare",
  httpIngress: "HTTP-01 · Ingress",
  httpGateway: "HTTP-01 · Gateway",
  unsupported: "Unsupported solver",
};

const staging = "https://acme-staging-v02.api.letsencrypt.org/directory";
const production = "https://acme-v02.api.letsencrypt.org/directory";

type Field = {
  key: string;
  label: string;
  required?: boolean;
  placeholder?: string;
  description?: string;
  options?: readonly string[];
  type?: string;
  privateReference?: boolean;
};
const reference = (
  key: string,
  label: string,
  required = false,
  description = "Enter secret-name/key.",
): Field => ({ key, label, required, description, privateReference: true });

const providerFields: Record<Provider, Field[]> = {
  selfSigned: [{ key: "crl", label: "CRL distribution point URLs" }],
  ca: [
    reference("signingSecret", "Signing CA Secret", true, "Use a Secret containing the signing certificate and key."),
    { key: "crl", label: "CRL distribution point URLs" },
    { key: "ocsp", label: "OCSP responder URLs" },
  ],
  acme: [
    { key: "server", label: "Directory URL", required: true, type: "url" },
    { key: "email", label: "Contact email", type: "email" },
    reference("accountKey", "Account key Secret", true, "Use a new Secret name, or secret-name/key to select a specific key."),
    { key: "reuseAccount", label: "Account key", options: ["Generate", "Reuse existing"] },
    { key: "eabKeyID", label: "External account key ID" },
    reference("eabSecret", "External account binding Secret"),
    { key: "profile", label: "Certificate profile" },
    { key: "preferredChain", label: "Preferred chain" },
    { key: "caBundle", label: "Public CA bundle (base64)" },
  ],
  vault: [
    { key: "server", label: "Vault server URL", required: true, type: "url" },
    { key: "path", label: "PKI sign path", required: true, placeholder: "pki/sign/role" },
    { key: "vaultNamespace", label: "Vault Enterprise namespace" },
    reference("tokenSecret", "Vault authentication Secret", true),
    reference("caSecret", "Vault server CA Secret"),
    { key: "serverName", label: "TLS server name" },
  ],
  venafiCloud: [
    { key: "zone", label: "Policy zone", required: true },
    reference("apiToken", "API token Secret", true),
    { key: "server", label: "Custom server URL", type: "url" },
  ],
  venafiTPP: [
    { key: "zone", label: "Policy zone", required: true },
    { key: "server", label: "Server URL", required: true, type: "url" },
    reference("loginSecret", "Credentials Secret", true, "Use a Secret with access-token, or username and password."),
    reference("caSecret", "Server CA Secret"),
  ],
  unsupported: [],
};

const dnsDelegation: Field = {
  key: "cnameStrategy", label: "CNAME delegation", options: ["None", "Follow"],
};

const serviceType: Field = {
  key: "serviceType", label: "Solver Service type", options: ["NodePort", "ClusterIP"],
};

const solverFields: Record<Solver, Field[]> = {
  route53: [
    { key: "zoneID", label: "Hosted zone ID" },
    { key: "region", label: "AWS region", placeholder: "ap-southeast-2" },
    { key: "role", label: "AWS role ARN", description: "Optional role assumed by the cert-manager controller." },
    { key: "accessKeyID", label: "AWS access key ID", privateReference: true },
    reference("accessKey", "Access key ID Secret"),
    reference("secretAccessKey", "Secret access key reference"),
    dnsDelegation,
  ],
  cloudflare: [
    reference("apiToken", "Cloudflare API token Secret"),
    reference("apiKey", "Cloudflare API key Secret"),
    { key: "email", label: "Cloudflare account email", type: "email" },
    dnsDelegation,
  ],
  httpIngress: [
    { key: "ingressClass", label: "Ingress class", required: true, placeholder: "traefik" },
    serviceType,
  ],
  httpGateway: [
    { key: "gatewayName", label: "Gateway name", required: true },
    { key: "gatewayNamespace", label: "Gateway namespace" },
    { key: "gatewaySection", label: "Listener name" },
    serviceType,
  ],
  unsupported: [],
};

const providerNames = Object.keys(providerLabels).filter((v) => v !== "unsupported") as Provider[];
const solverNames = Object.keys(solverLabels).filter((v) => v !== "unsupported") as Solver[];

export function initialIssuerConfig(provider: Provider): PKIIssuerConfig {
  return provider === "acme"
    ? { provider, settings: { server: staging }, solvers: [initialSolver("route53")] }
    : { provider, settings: {} };
}

function initialSolver(type: Solver): PKIIssuerSolver {
  return { type, settings: type === "httpIngress" ? { ingressClass: "traefik" } : {} };
}

export function duplicateIssuerConfig(config: PKIIssuerConfig): PKIIssuerConfig {
  function withoutReferences(settings: Settings, fields: Field[]) {
    const removed = new Set(fields.filter((f) => f.privateReference).map((f) => f.key));
    return Object.fromEntries(Object.entries(settings).filter(([key]) => !removed.has(key) && key !== "reuseAccount" && key !== "eabKeyID"));
  }
  return {
    provider: config.provider,
    settings: withoutReferences(config.settings, providerFields[config.provider]),
    ...(config.solvers && {
      solvers: config.solvers.map((solver) => ({
        ...solver,
        settings: withoutReferences(solver.settings, solverFields[solver.type]),
      })),
    }),
  };
}

export function IssuerProviderSelect({ value, disabled, onChange }: {
  value: Provider;
  disabled?: boolean;
  onChange: (value: Provider) => void;
}) {
  return (
    <label className="field">
      Provider
      <select aria-label="Provider" value={value} disabled={disabled} onChange={(e) => onChange(e.target.value as Provider)}>
        {value === "unsupported" && <option value={value}>{providerLabels[value]}</option>}
        {providerNames.map((key) => <option key={key} value={key}>{providerLabels[key]}</option>)}
      </select>
    </label>
  );
}

function IssuerInput({ field, settings, change, disabled }: {
  field: Field;
  settings: Settings;
  change: (key: string, value: string) => void;
  disabled?: boolean;
}) {
  const v = settings[field.key] || "";
  return (
    <label className="field">
      <span>{field.label}</span>
      {field.options ? (
        <select
          aria-label={field.label}
          disabled={disabled}
          value={field.key === "reuseAccount" ? v === "true" ? "Reuse existing" : "Generate" : v}
          onChange={(e) => change(field.key, field.key === "reuseAccount" ? e.target.value === "Reuse existing" ? "true" : "" : e.target.value)}
        >
          {field.key !== "reuseAccount" && <option value="">Controller default</option>}
          {field.options.map((option) => <option key={option}>{option}</option>)}
        </select>
      ) : (
        <input
          aria-label={field.label}
          autoComplete="off"
          spellCheck={false}
          type={field.type || "text"}
          value={v}
          maxLength={field.key === "caBundle" ? 22000 : 1024}
          required={field.required}
          placeholder={field.placeholder}
          disabled={disabled}
          onChange={(e) => change(field.key, e.target.value)}
        />
      )}
      {field.description && <small>{field.description}</small>}
    </label>
  );
}

const authorityFields = new Set([
  "signingSecret", "server", "accountKey", "reuseAccount", "eabKeyID", "eabSecret",
  "zone", "path", "vaultNamespace", "serverName",
]);

export function IssuerProviderFields({ config, setConfig, lockedSolvers, editing }: {
  config: PKIIssuerConfig;
  setConfig: (v: PKIIssuerConfig) => void;
  lockedSolvers: number;
  editing: boolean;
}) {
  const [customDirectory, setCustomDirectory] = useState(
    config.provider === "acme" && ![staging, production].includes(config.settings.server),
  );
  const provider = config.provider;
  const change = (key: string, value: string) =>
    setConfig({ ...config, settings: { ...config.settings, [key]: value } });
  const fields = providerFields[provider];
  const visible = provider === "acme" ? fields.slice(0, 4).filter((f) => f.key !== "server" || customDirectory) :
    provider === "selfSigned" ? [] : fields.filter((f) => !["crl", "ocsp", "caSecret", "serverName", "vaultNamespace"].includes(f.key));
  const advanced = fields.filter((f) => !visible.includes(f) && (provider !== "acme" || f.key !== "server"));
  const solvers = config.solvers || [];
  const setSolver = (index: number, solver: PKIIssuerSolver) =>
    setConfig({ ...config, solvers: solvers.map((s, i) => i === index ? solver : s) });
  return (
    <>
      {provider === "selfSigned" && <p>Use SelfSigned to bootstrap a root CA. Clients need that root in their trust store.</p>}
      {provider === "ca" && <p>Choose an existing CA key pair. The review verifies the key match, signing constraints and current validity.</p>}
      {(provider === "vault" || provider.startsWith("venafi")) && (
        <p>Allowlist the service URL and verify the integration with a disposable certificate. External provider qualification is required.</p>
      )}
      {provider === "acme" && (
        <>
          <h3>ACME account</h3>
          <label className="field">
            Directory
            <select
              value={customDirectory ? "custom" : config.settings.server}
              disabled={editing}
              onChange={(e) => {
                const value = e.target.value;
                setCustomDirectory(value === "custom");
                change("server", value === "custom" ? "" : value);
              }}
            >
              <option value={staging}>Let’s Encrypt staging</option>
              <option value={production}>Let’s Encrypt production</option>
              <option value="custom">Custom directory</option>
            </select>
          </label>
          {customDirectory && !editing && <p>Custom directories require an administrator allowlist entry.</p>}
        </>
      )}
      <div className="pki-issuer-fields">
        {visible.map((field) => (
          <IssuerInput key={field.key} field={field} settings={config.settings} change={change}
            disabled={editing && authorityFields.has(field.key)} />
        ))}
      </div>
      {advanced.length > 0 && (
        <details className="pki-issuer-advanced">
          <summary>Advanced provider settings</summary>
          <div className="pki-issuer-fields">
            {advanced.map((field) => (
              <IssuerInput key={field.key} field={field} settings={config.settings} change={change}
                disabled={editing && authorityFields.has(field.key)} />
            ))}
          </div>
        </details>
      )}
      {provider === "acme" && (
        <>
          <h3>Domain validation</h3>
          {solvers.map((solver, i) => (
            <SolverFields key={i} solver={solver} position={i} locked={i < lockedSolvers}
              change={(next) => setSolver(i, next)}
              remove={solvers.length > 1 && i >= lockedSolvers
                ? () => setConfig({ ...config, solvers: solvers.filter((_, index) => index !== i) }) : undefined} />
          ))}
          {solvers.length < 8 && (
            <button type="button" onClick={() => setConfig({ ...config, solvers: [...solvers, initialSolver("route53")] })}>
              <Plus size={15} aria-hidden /> Add solver
            </button>
          )}
        </>
      )}
    </>
  );
}

function parseList(value: string) {
  return value.split(/[\s,]+/).filter(Boolean);
}

function SolverFields({ solver, position, locked, change, remove }: {
  solver: PKIIssuerSolver;
  position: number;
  locked: boolean;
  change: (next: PKIIssuerSolver) => void;
  remove?: () => void;
}) {
  const [dnsNames, setNames] = useState(solver.dnsNames?.join(", ") || "");
  const [dnsZones, setZones] = useState(solver.dnsZones?.join(", ") || "");
  const [labels, setLabels] = useState(Object.entries(solver.matchLabels || {}).map(([k, v]) => k + "=" + v).join(", "));
  const [invalidLabels, setInvalidLabels] = useState(false);
  const fieldUpdate = (key: string, value: string) => change({ ...solver, settings: { ...solver.settings, [key]: value } });
  const authValues = ["ambient", "literal", "secret"] as const;
  const [awsAuth, setAWSAuth] = useState<(typeof authValues)[number]>(() =>
    solver.settings.accessKey ? "secret" : solver.settings.accessKeyID ? "literal" : "ambient");
  const fields = solverFields[solver.type].filter((f) => {
    if (solver.type !== "route53") return true;
    if (f.key === "accessKeyID") return awsAuth === "literal";
    if (f.key === "accessKey") return awsAuth === "secret";
    if (f.key === "secretAccessKey") return awsAuth !== "ambient";
    return true;
  });

  return (
    <fieldset className="pki-issuer-solver">
      <legend>{position === 0 ? "First solver" : "Additional solver " + position}</legend>
      <label className="field">
        Solver
        <select value={solver.type} disabled={locked} onChange={(e) => {
          setAWSAuth("ambient");
          change({ ...initialSolver(e.target.value as Solver), dnsNames: solver.dnsNames, dnsZones: solver.dnsZones, matchLabels: solver.matchLabels });
        }}>
          {solverNames.map((key) => <option key={key} value={key}>{solverLabels[key]}</option>)}
        </select>
      </label>
      {solver.type === "route53" && (
        <label className="field">
          AWS authentication
          <select value={awsAuth} onChange={(e) => {
            const next = e.target.value as (typeof authValues)[number];
            setAWSAuth(next);
            const settings = { ...solver.settings };
            delete settings.accessKey;
            delete settings.accessKeyID;
            if (next === "ambient") delete settings.secretAccessKey;
            change({ ...solver, settings });
          }}>
            <option value="ambient">Controller ambient identity</option>
            <option value="secret">Secret references</option>
            <option value="literal">Access key ID and Secret reference</option>
          </select>
        </label>
      )}
      <div className="pki-issuer-fields">
        {fields.map((field) => <IssuerInput key={field.key} field={field} settings={solver.settings} change={fieldUpdate} />)}
      </div>
      {solver.type.startsWith("http") && <p>HTTP-01 requires port 80 and cannot sign wildcard names.</p>}
      <details className="pki-issuer-advanced">
        <summary>Solver selectors</summary>
        <p>Exact names take precedence over zones. For equal matches, label count and solver order determine selection.</p>
        <div className="pki-issuer-fields">
          <label className="field">
            Exact DNS names
            <input value={dnsNames} onChange={(e) => {
              setNames(e.target.value);
              change({ ...solver, dnsNames: parseList(e.target.value) });
            }} />
          </label>
          <label className="field">
            DNS zones
            <input value={dnsZones} onChange={(e) => {
              setZones(e.target.value);
              change({ ...solver, dnsZones: parseList(e.target.value) });
            }} />
          </label>
          <label className="field">
            Match labels
            <input value={labels} placeholder="tenant=team-a" aria-invalid={invalidLabels}
              onChange={(e) => {
                const raw = e.target.value;
                const pairs = parseList(raw).map((part) => part.split("="));
                const invalid = pairs.some((part) => part.length !== 2 || !part[0]);
                e.target.setCustomValidity(invalid ? "Use key=value pairs separated by commas." : "");
                setInvalidLabels(invalid);
                setLabels(raw);
                if (!invalid) change({ ...solver, matchLabels: Object.fromEntries(pairs) });
              }} />
          </label>
        </div>
      </details>
      {remove && <button type="button" onClick={remove}><X size={15} aria-hidden /> Remove solver</button>}
    </fieldset>
  );
}

export function IssuerSettingsPreview({ config }: { config: PKIIssuerConfig }) {
  const selected = providerFields[config.provider].filter((field) => config.settings[field.key]);
  return (
    <>
      <Pair name="Provider">{providerLabels[config.provider]}</Pair>
      {selected.map(({ label, key }) => (
        <Pair key={key} name={label}>{config.settings[key]}</Pair>
      ))}
      {config.solvers?.map((solver, i) => (
        <section key={i} className="pki-issuer-solver-preview">
          <h4>{solverLabels[solver.type]}</h4>
          {solverFields[solver.type].filter((field) => solver.settings[field.key]).map(({ label, key }) => (
            <Pair key={key} name={label}>{solver.settings[key]}</Pair>
          ))}
          {!!solver.dnsNames?.length && <Pair name="Exact DNS names">{solver.dnsNames.join(", ")}</Pair>}
          {!!solver.dnsZones?.length && <Pair name="DNS zones">{solver.dnsZones.join(", ")}</Pair>}
          {!!Object.keys(solver.matchLabels || {}).length && (
            <Pair name="Match labels">{Object.entries(solver.matchLabels || {}).map(([k, v]) => k + "=" + v).join(", ")}</Pair>
          )}
        </section>
      ))}
    </>
  );
}
