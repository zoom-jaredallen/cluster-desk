import { connectedDomains } from "./dns-setup-policy";
import { providers, useDNSSetup } from "./use-dns-setup";
import { DNSVerify } from "./dns-verify";
declare const __ROUTE53_CREATE__: string;
import awsTemplate from "./route53-access.json?url";
import { useState } from "react";
import { Status } from "./components";
import { audience } from "./dns-model";
import { Cloud, Globe, Network, Server, ArrowRight } from "lucide-react";
import type { DNSSetupState, DNSDestination } from "./api/generated";
import { request } from "./dns-api";
import { dnsLink } from "./dns-navigation";
import { useData } from "./use-data";
import "./dns-setup.css";

const authLabels: Record<string, string> = {
  "unifi-local": "Local integration key",
  "unifi-cloud": "UniFi Site Manager",
  "aws-stack": "CloudFormation IAM key",
  "aws-keys": "IAM access keys",
  "cloudflare-account": "Account API token",
  "cloudflare-user": "User API token",
};
const tokenTemplate =
  "https://dash.cloudflare.com/?to=/:account/api-tokens&permissionGroupKeys=" +
  encodeURIComponent(
    JSON.stringify([
      { key: "zone", type: "read" },
      { key: "dns", type: "edit" },
    ]),
  ) +
  "&name=Cluster%20Desk%20ExternalDNS";

export function ExternalDNSListing({
  revision,
  onInstalled,
  installedOnly = false,
}: {
  revision: number;
  installedOnly?: boolean;
  onInstalled?: () => void;
}) {
  const [tick, refresh] = useState(0);
  const { data } = useData<DNSSetupState>("/api/v1/marketplace/external-dns", revision + tick);
  type Action = "install" | "uninstall" | "upgrade" | "rollbackPackage";
  const [plan, review] = useState<{
    action: Action;
    digest: string;
    result: DNSSetupState;
  }>();
  const [pending, wait] = useState(false);
  const [failure, fail] = useState("");
  const [confirm, type] = useState("");
  async function change(action: Action, digest?: string, apply = false) {
    if (pending || !digest) return;
    wait(true);
    fail("");
    try {
      const result = await request<DNSSetupState>("marketplace", {
        action,
        digest,
        zone: action === "install" ? "" : "ExternalDNS",
        ticket: apply ? plan?.result.ticket : undefined,
        confirm: apply ? confirm : "",
      });
      if (apply) {
        if (action === "install") onInstalled?.();
        review(undefined);
        refresh((n) => n + 1);
      } else if (result.ticket) review({ action, digest, result });
      else throw Error("Refresh Marketplace and review the package again.");
    } catch (e) {
      review(undefined);
      refresh((n) => n + 1);
      fail(e instanceof Error ? e.message : "Refresh Marketplace and try again.");
    } finally {
      type("");
      wait(false);
    }
  }
  if (!data?.digest || (installedOnly && !data.installed)) return null;
  const unknown = data.installed && !data.installedVersion;
  const restore = data.pendingVersion && data.pendingVersion !== data.installedVersion;
  const versionAction = (version?: string) => (version === data.version ? "upgrade" : "rollbackPackage");
  return (
    <section className="panel dns-offer">
      <Globe aria-hidden size={26} />
      <div>
        <h3>ExternalDNS</h3>
        <p>UniFi, Amazon Route 53 and Cloudflare · Development publisher</p>
        <p role="status">
          {unknown
            ? "Unrecognized installation. Check the registered digest before making changes."
            : data.installed
              ? "Installed " + data.installedVersion
              : "Signed package " + data.version}
          {data.pendingVersion && " · Change to " + data.pendingVersion + " pending"}
        </p>
        {unknown && <code>{data.installedDigest}</code>}
        {data.pendingVersion && (
          <p>
            Wait for the controllers, then review progress to finish or retry. Provider changes are paused.
          </p>
        )}
      </div>
      {plan ? (
        <div>
          <p>{plan.result.summary}</p>
          <p>{plan.result.warning}</p>
          <code>{plan.digest}</code>
          {plan.action !== "install" && (
            <label className="field">
              Type ExternalDNS to confirm
              <input value={confirm} onChange={(e) => type(e.target.value)} />
            </label>
          )}
          <div className="dns-setup-actions">
            <button
              disabled={pending}
              onClick={() => {
                review(undefined);
                type("");
              }}
            >
              Cancel
            </button>
            <button
              className="primary"
              disabled={pending || (plan.action !== "install" && confirm !== "ExternalDNS")}
              onClick={() => void change(plan.action, plan.digest, true)}
            >
              {plan.action === "install"
                ? "Install ExternalDNS"
                : plan.action === "uninstall"
                  ? "Uninstall ExternalDNS"
                  : "Confirm version " + plan.result.targetVersion}
            </button>
          </div>
        </div>
      ) : (
        !unknown && (
          <div className="dns-setup-actions">
            {data.installed && !data.pendingVersion && (
              <a className="primary" href="#/dns?tab=domains">
                Manage providers <ArrowRight size={15} aria-hidden />
              </a>
            )}
            {data.targetVersion && (
              <button
                disabled={pending}
                onClick={() => void change(versionAction(data.targetVersion), data.targetDigest)}
              >
                {data.pendingVersion
                  ? "Review progress"
                  : (data.rollbackVersion ? "Review rollback to " : "Review upgrade to ") +
                    data.targetVersion}
              </button>
            )}
            {restore && (
              <button
                disabled={pending}
                onClick={() => void change(versionAction(data.installedVersion), data.installedDigest)}
              >
                Restore {data.installedVersion}
              </button>
            )}
            {!data.pendingVersion && (!data.installed || !data.profiles?.length) && (
              <button
                disabled={pending}
                onClick={() =>
                  void (data.installed
                    ? change("uninstall", data.installedDigest)
                    : change("install", data.digest))
                }
              >
                {data.installed ? "Review uninstall" : "Review installation"}
              </button>
            )}
          </div>
        )
      )}
      {failure && (
        <p className="error" role="alert">
          {failure}
        </p>
      )}
    </section>
  );
}

function Progress({ current }: { current: number }) {
  return (
    <ol className="dns-progress" aria-label="Provider setup">
      {["Connect", "Discover", "Configure", "Review", "Verify"].map((label, i) => (
        <li key={label} aria-current={current === i ? "step" : undefined}>
          {label}
        </li>
      ))}
    </ol>
  );
}
export function DNSSetup({
  revision,
  items,
  details,
  done,
}: {
  revision: number;
  items: DNSDestination[];
  details: (d: DNSDestination) => React.ReactNode;
  done: (message: string) => void;
}) {
  const setup = useDNSSetup(revision, items, done);
  const {
    reload,
    data,
    verify,
    filter,
    search,
    hint,
    describe,
    customize,
    step,
    setStep,
    input,
    set,
    choices,
    review,
    confirm,
    type,
    working,
    failure,
    fail,
    title,
    provider,
    cloudflare,
    hosted,
    core,
    rotate,
    lifecycle,
    supports,
    manager,
    defaultMethod,
    reset,
    choose,
    submit,
  } = setup;
  function field(
    key:
      | "secretNamespace"
      | "secretName"
      | "stackZone"
      | "id"
      | "host"
      | "accessKey"
      | "secret"
      | "zone"
      | "resolver"
      | "flux",
    label: string,
    example = "",
  ) {
    return (
      <label className="field">
        {label}
        <input
          required
          type={key === "secret" ? "password" : "text"}
          autoCapitalize="none"
          autoCorrect="off"
          autoComplete={key === "secret" ? "new-password" : "off"}
          spellCheck={false}
          maxLength={key === "id" ? 40 : 512}
          value={input[key] ?? ""}
          placeholder={example}
          onChange={(e) => {
            if (key === "id") customize(true);
            set({ ...input, [key]: e.target.value });
          }}
        />
      </label>
    );
  }
  if (verify)
    return (
      <section className="panel dns-setup">
        <Progress current={4} />
        <DNSVerify
          {...verify}
          close={() => {
            reset();
            reload((n) => n + 1);
            done("");
          }}
        />
      </section>
    );
  if (step === "install")
    return (
      <section className="panel dns-setup">
        <h2>Install ExternalDNS to continue</h2>
        <p>
          One installation supports multiple providers. After installation, continue with {provider?.name}.
        </p>
        <ExternalDNSListing
          revision={revision}
          onInstalled={() => {
            reload((v) => v + 1);
            setStep(provider?.first ?? "select");
          }}
        />
        <button onClick={reset}>Back to providers</button>
      </section>
    );
  const heading = setupHeading(setup);
  return (
    <section className="panel dns-setup">
      {step === "select" ? (
        <DomainDirectory setup={setup} details={details} items={items} />
      ) : (
        <form
          autoComplete="off"
          onSubmit={(e) => {
            e.preventDefault();
            void submit();
          }}
        >
          {!core && !lifecycle && (
            <Progress
              current={step === "manager" ? 1 : step === "review" ? 3 : step === "zone" ? (hint ? 2 : 1) : 0}
            />
          )}
          <h2 tabIndex={-1} ref={title}>
            {heading}
          </h2>
          <fieldset disabled={working}>
            {step === "method" && (
              <>
                <p>
                  Use a dedicated AWS user for one public hosted zone. You’ll choose the zone in AWS, then
                  return here with an access key.
                </p>
                <AWSGuide />
                <button type="button" onClick={() => setStep("credentials")}>
                  I already have access keys
                </button>
              </>
            )}
            {step === "console" && (
              <>
                <p>
                  Use your local console hostname. Cluster Desk checks private IPv4 connectivity and HTTPS on
                  port 443 before requesting a key.
                </p>
                {field("host", "Console hostname", "console.home.example")}
                <p>Use UniFi OS 5.x and Network 10.3.58 or later with a trusted certificate.</p>
                {supports("unifi-cloud") && (
                  <button
                    type="button"
                    onClick={() => {
                      fail("");
                      set({
                        ...input,
                        authMethod: "unifi-cloud",
                        host: "api.ui.com",
                      });
                      setStep("credentials");
                    }}
                  >
                    Use UniFi Site Manager
                  </button>
                )}
              </>
            )}
            {step === "manager" && (
              <label className="field">
                UniFi console
                <select
                  required
                  value={input.consoleId ?? ""}
                  onChange={(e) => set({ ...input, consoleId: e.target.value })}
                >
                  <option value="">Choose a console</option>
                  {choices.map((c) => (
                    <option key={c.id} value={c.id}>
                      {c.name} · {c.id}
                    </option>
                  ))}
                </select>
              </label>
            )}
            {step === "credentials" && <ProviderCredentials setup={setup} field={field} />}
            {step === "zone" &&
              (core ? (
                <>
                  <p>Choose an unused suffix for pod lookups. Existing forwarding rules stay in place.</p>
                  {field("id", "Destination ID")}
                  {field("zone", "Pod zone")}
                </>
              ) : (
                <>
                  <p>
                    {choices.length} {hosted ? "public hosted zone" : "site"}
                    {choices.length === 1 ? "" : "s"} found. Select one to check read access.
                  </p>
                  {choices.length > 1 && (
                    <label className="field">
                      Search by name or ID
                      <input value={filter} onChange={(e) => search(e.target.value)} type="search" />
                    </label>
                  )}
                  <label className="field">
                    {hosted ? "Hosted zone" : "UniFi site"}
                    <select required value={input.target || ""} onChange={(e) => void choose(e.target.value)}>
                      <option value="">Select {hosted ? "a zone" : "a site"}</option>
                      {choices
                        .filter(
                          (v) =>
                            v.id === input.target ||
                            (v.name + " " + v.id + " " + (v.hint ?? "") + " " + (v.account ?? ""))
                              .toLowerCase()
                              .includes(filter.trim().toLowerCase()),
                        )
                        .map((v) => (
                          <option key={v.id} value={v.id}>
                            {v.name} · {cloudflare && (v.hint || v.account) + " · "}
                            {v.id}
                          </option>
                        ))}
                    </select>
                  </label>
                  {hint && (
                    <>
                      <p role="status">{hint}</p>
                      {!hosted && (
                        <>
                          {field("zone", "Private DNS suffix", "home.example.org")}
                          {field("resolver", "Private resolver IP", "192.168.1.1")}
                        </>
                      )}
                      <details>
                        <summary>Advanced profile settings</summary>
                        {field("id", "Profile ID")}
                      </details>
                    </>
                  )}
                  <p role="status">
                    {input.flux === undefined
                      ? "Deploy directly to this cluster. No Git repository is required."
                      : "Deploy through Flux to " + data?.gitRepository + "."}
                  </p>
                  {data?.gitRepository && (
                    <details>
                      <summary>Advanced GitOps settings</summary>
                      <p>Flux and Sealed Secrets must already be configured for this repository.</p>
                      <label className="dns-flux">
                        <input
                          type="checkbox"
                          checked={input.flux !== undefined}
                          onChange={(e) =>
                            set({
                              ...input,
                              flux: e.target.checked ? "" : undefined,
                            })
                          }
                        />{" "}
                        Deploy through Flux
                      </label>
                      {input.flux !== undefined && field("flux", "Flux Kustomization", "flux-system/dns")}
                    </details>
                  )}
                </>
              ))}
            {step === "review" && (
              <>
                <p>{review?.summary}</p>
                {review?.warning && <p className="notice">{review.warning}</p>}
                {
                  <label className="field">
                    Type {input.zone} to confirm
                    <input
                      required
                      spellCheck={false}
                      autoComplete="off"
                      value={confirm}
                      onChange={(e) => type(e.target.value)}
                    />
                  </label>
                }
              </>
            )}
            <div className="dns-setup-actions">
              <button type="button" onClick={reset}>
                Cancel
              </button>
              {(step === "manager" ||
                (step === "credentials" && !rotate && !cloudflare) ||
                (step === "review" && !lifecycle) ||
                (step === "zone" && !core)) && (
                <button
                  type="button"
                  onClick={() => {
                    fail("");
                    if (step === "credentials") {
                      set({
                        action: "connect",
                        provider: input.provider,
                        id: input.provider,
                        host: manager ? undefined : input.host,
                        authMethod: defaultMethod(input.provider!),
                      });
                      setStep(provider?.first ?? "select");
                    } else if (step === "zone" || step === "manager") {
                      set({
                        ...input,
                        target: "",
                        zone: "",
                        resolver: "",
                        secret: undefined,
                        accessKey: undefined,
                        consoleId: undefined,
                        account: undefined,
                      });
                      describe("");
                      search("");
                      setStep("credentials");
                    } else setStep("zone");
                  }}
                >
                  Back
                </button>
              )}
              <button
                className="primary"
                type="submit"
                disabled={
                  (step === "zone" && !core && !hint) || (step === "review" && confirm !== input.zone)
                }
              >
                {submitLabel(setup)}
              </button>
            </div>
          </fieldset>
        </form>
      )}
      {working && <p role="status">Checking configuration…</p>}
      {failure && (
        <p role="alert" className="error">
          {failure}
        </p>
      )}
    </section>
  );
}

function AWSGuide() {
  return (
    <div className="dns-guide">
      <h3>Set up access in AWS</h3>
      <ol>
        <li>
          {__ROUTE53_CREATE__ ? (
            <a href={__ROUTE53_CREATE__} target="_blank" rel="noreferrer">
              Launch CloudFormation in AWS
            </a>
          ) : (
            <>
              <a href={awsTemplate} download="cluster-desk-route53.json">
                Download the CloudFormation template
              </a>
              , then{" "}
              <a
                href="https://console.aws.amazon.com/cloudformation/home#/stacks/create/template"
                target="_blank"
                rel="noreferrer"
              >
                open CloudFormation
              </a>{" "}
              and upload it.
            </>
          )}
        </li>
        <li>
          Name the stack and select a public hosted zone. Review the IAM permissions, then create the stack.
        </li>
        <li>
          In Outputs, note the user and zone ID. Open{" "}
          <a href="https://console.aws.amazon.com/iam/home#/users" target="_blank" rel="noreferrer">
            IAM
          </a>{" "}
          → Security credentials and create an access key for use outside AWS.
        </li>
        <li>Return here with the key and select the same zone ID.</li>
      </ol>
      <p>
        The user can list zones, read records and tags in the chosen zone and create or update A and TXT
        records there. It cannot delete them.
      </p>
    </div>
  );
}

type Setup = ReturnType<typeof useDNSSetup>;

function setupHeading({ step, hint, hosted, lifecycle, operation, input, core, rotate, provider }: Setup) {
  if (step === "manager") return "Choose a UniFi console";
  if (step === "zone" && hint) return "Configure " + (hosted ? "public DNS" : "private DNS");
  if (step === "console") return "Check your UniFi console";
  if (step === "method") return "Connect Amazon Route 53";
  if (step === "review") {
    if (lifecycle) return operation + " · " + input.id;
    return core ? "Review pod zone" : "Review provider";
  }
  if (rotate) return "Rotate credentials · " + input.id;
  if (step === "credentials") return "Connect " + provider?.name;
  if (core) return "Set up CoreDNS";
  return hosted ? "Choose a public hosted zone" : "Choose a private DNS site";
}

function submitLabel({ step, rotate, lifecycle, operation, core }: Setup) {
  switch (step) {
    case "manager":
      return "Find sites";
    case "console":
      return "Check console";
    case "method":
      return "Enter new access key";
    case "credentials":
      return rotate ? "Review rotation" : "Check connection";
    case "review":
      if (lifecycle) return operation;
      return core ? "Create pod zone" : "Connect provider";
    default:
      return "Review setup";
  }
}

function domainLabel({ item, profile }: ReturnType<typeof connectedDomains>["domains"][number]) {
  const id = item?.id ?? profile!.id;
  const zone = item?.zone || profile?.zone || id;
  const service = providers.find((p) => p.id === (profile?.provider || item?.provider));
  const Icon = item?.kind === "core" ? Server : service ? icons[service.id] : Globe;
  return { id, zone, service, Icon };
}

const icons = { unifi: Network, route53: Globe, cloudflare: Cloud };

function DomainDirectory({
  setup,
  details,
  items,
}: {
  setup: Setup;
  details: (d: DNSDestination) => React.ReactNode;
  items: DNSDestination[];
}) {
  const {
    reload,
    data,
    error,
    busy,
    verifyProfile,
    setStep,
    set,
    working,
    fail,
    manage,
    start,
  } = setup;
  const { incomplete, domains } = connectedDomains(items, data);
  return (
    <>
      {domains.length > 0 ? (
        <h2>Connected domains</h2>
      ) : (
        <p>
          Set up names for pods with built-in CoreDNS, or connect a private or public domain with ExternalDNS.
        </p>
      )}
      {domains.map(({ item, profile }) => {
        const { id, zone, service, Icon } = domainLabel({ item, profile });
        return (
          <div className="dns-domain dns-setup-row" key={id + ":" + zone} data-profile={profile?.id}>
            <Icon aria-hidden />
            <div>
              <h3>
                {item ? (
                  <a
                    href={dnsLink({
                      destination: id,
                      tab: "",
                      page: "",
                      record: "",
                      source: "",
                    })}
                  >
                    {zone}
                  </a>
                ) : (
                  zone
                )}
              </h3>
              <p>
                {item?.kind === "core" ? "CoreDNS" : (service?.name ?? "ExternalDNS")} ·{" "}
                {item ? audience(item) : profile?.provider === "unifi" ? "Private" : "Public"}
              </p>
              {item?.message && item.status !== "ready" && <p>{item.message}</p>}
              {profile?.previous && <p>Rotation in progress</p>}
              {profile?.testName && <p>Test cleanup outstanding</p>}
            </div>
            <Status value={profile?.phase || item?.status || "unavailable"} />
            {profile && (profile.testName || (!profile.phase && !profile.previous)) && (
              <button
                disabled={working}
                onClick={() =>
                  verifyProfile({
                    id,
                    zone,
                    provider: profile.provider,
                    host: profile.host,
                    testName: profile.testName,
                  })
                }
              >
                {profile.testName ? "Resume DNS test" : "Verify DNS"}
              </button>
            )}
            <details open={item?.policy === "bootstrap"}>
              <summary>Settings</summary>
              {item && details(item)}
              {profile && (
                <>
                  <p>
                    Profile {profile.id} ·{" "}
                    {profile.flux ? "Flux · " + profile.flux + " · " + profile.commit?.slice(0, 8) : "Direct"}
                    {profile.authMethod && <> · {authLabels[profile.authMethod]}</>}
                    {profile.consoleId && <> · {profile.consoleId}</>}
                    {profile.secretName && (
                      <>
                        {" "}
                        · Copied from {profile.secretNamespace}/{profile.secretName}
                      </>
                    )}
                  </p>
                  <div className="dns-setup-actions">
                    {" "}
                    {profile.phase !== "removing" &&
                      (profile.previous ? (
                        <>
                          <button disabled={working} onClick={() => manage(profile, "retire")}>
                            Finish rotation
                          </button>
                          <button disabled={working} onClick={() => manage(profile, "rollback")}>
                            Roll back
                          </button>
                        </>
                      ) : (
                        <button disabled={working} onClick={() => manage(profile, "rotate")}>
                          Rotate credentials
                        </button>
                      ))}
                    <button
                      disabled={working || !!profile.testName}
                      onClick={() => manage(profile, "remove")}
                    >
                      {profile.phase === "removing" ? "Finish removal" : "Remove profile"}
                    </button>
                  </div>
                </>
              )}
            </details>
          </div>
        );
      })}
      {domains.length ? <h3 className="dns-add">Add a domain</h3> : <h2>Add a domain</h2>}
      {(!items.some((i) => i.kind === "core") || incomplete) && (
        <div className="dns-setup-row">
          <Server aria-hidden />
          <div>
            <h3>CoreDNS</h3>
            <p>Built in · Pods only</p>
          </div>
          {incomplete ? (
            <button
              onClick={() => {
                set({
                  action: "core",
                  id: incomplete.id,
                  zone: incomplete.zone,
                });
                setStep("zone");
              }}
            >
              Retry CoreDNS setup
            </button>
          ) : (
            <button
              disabled={working}
              onClick={() => {
                fail("");
                set({ id: "pods", zone: "pods.home.arpa", action: "core" });
                setStep("zone");
              }}
            >
              Set up CoreDNS
            </button>
          )}
        </div>
      )}
      <div className="dns-setup-row">
        <Globe aria-hidden />
        <div>
          <h3>ExternalDNS</h3>
          <p>
            {data?.digest
              ? "Signed package " +
                (data.installedVersion || data.version) +
                " · " +
                (data.pendingVersion
                  ? "Change pending in Marketplace"
                  : data.installed
                    ? data.installedVersion
                      ? "Installed"
                      : "Unknown installation"
                    : "Available in Marketplace")
              : busy
                ? "Checking package…"
                : "Package unavailable"}
          </p>
        </div>
        {data?.digest && (
          <a href="#/marketplace?view=infrastructure">
            {data.installed ? "View in Marketplace" : "Install from Marketplace"}
          </a>
        )}
      </div>
      {error && (
        <p role="alert" className="error">
          {error} <button onClick={() => reload((n) => n + 1)}>Retry</button>
        </p>
      )}
      {data?.digest && (!data.installed || data.installedVersion) && !data.pendingVersion && (
        <>
          <div className="dns-options">
            {providers
              .filter((p) => data.providers?.includes(p.id))
              .map((option) => (
                <button key={option.id} onClick={() => start(option)}>
                  {providerIcon(option.id)}
                  <span>
                    {option.name}
                    <small>{option.detail}</small>
                  </span>
                  <ArrowRight aria-hidden />
                </button>
              ))}
          </div>
        </>
      )}
      {data?.digest && (
        <details>
          <summary>Package verification</summary>
          <p>Bundled Ed25519 signature verified. Development publisher.</p>
          <code>{data.installedVersion ? data.installedDigest : data.digest}</code>
        </details>
      )}
    </>
  );
}

function providerIcon(id: keyof typeof icons) {
  const Icon = icons[id];
  return <Icon aria-hidden />;
}

function ProviderCredentials({
  setup,
  field,
}: {
  setup: Setup;
  field: (
    key: "secretName" | "secretNamespace" | "accessKey" | "secret" | "stackZone",
    label: string,
    example?: string,
  ) => React.ReactNode;
}) {
  const { input, set, fail, aws, cloudflare, rotate, supports, manager, imported } = setup;
  return (
    <>
      {cloudflare ? (
        <div className="dns-guide">
          {supports("cloudflare-user") && (
            <label className="field">
              Token owner
              <select
                value={input.authMethod}
                onChange={(e) => {
                  fail("");
                  set({
                    ...input,
                    authMethod: e.target.value,
                    secret: undefined,
                    secretName: undefined,
                    secretNamespace: undefined,
                  });
                }}
              >
                <option value="cloudflare-account">Account (recommended)</option>
                <option value="cloudflare-user">User</option>
              </select>
            </label>
          )}
          <ol>
            <li>
              <a
                href={
                  input.authMethod === "cloudflare-user"
                    ? "https://dash.cloudflare.com/profile/api-tokens"
                    : tokenTemplate
                }
                target="_blank"
                rel="noreferrer"
              >
                Create Cloudflare token
              </a>{" "}
              {input.authMethod === "cloudflare-user"
                ? "in your user profile."
                : "in the account that hosts your zone."}
            </li>
            <li>Give it Zone Read and DNS Edit for one zone only.</li>
            <li>Supply the token below to find active zones.</li>
          </ol>
          <p>
            DNS Edit allows replacement and deletion. Proxying is off, so your target address will be public.
          </p>
        </div>
      ) : aws ? (
        <>
          <p>
            Use the dedicated IAM user for your public zone.{" "}
            <a href="https://console.aws.amazon.com/iam/home#/users" target="_blank" rel="noreferrer">
              Open AWS IAM
            </a>
          </p>
          {!rotate && (
            <details>
              <summary>Set up a new AWS user</summary>
              <AWSGuide />
            </details>
          )}
          {input.authMethod === "aws-stack" && (
            <>
              <p>Copy PublicZoneId from the stack’s Outputs tab. Only that public zone will appear.</p>
              {field("stackZone", "PublicZoneId", "Z…")}
            </>
          )}
        </>
      ) : manager ? (
        <p>
          Open{" "}
          <a href="https://unifi.ui.com" target="_blank" rel="noreferrer">
            UniFi Site Manager
          </a>{" "}
          and create an account API key under account settings. Cluster Desk uses api.ui.com to find your
          consoles.
        </p>
      ) : (
        <>
          {!rotate && <p role="status">HTTPS reachable · {input.host}</p>}
          <p>
            <a href={"https://" + input.host + "/"} target="_blank" rel="noreferrer">
              Open UniFi Console
            </a>{" "}
            and go to Settings → Control Plane → Integrations → Create API Key. Use a local integration key
            for the selected site.
          </p>
        </>
      )}
      {rotate && <p>Keep the current key active until you verify the replacement.</p>}
      {supports("kubernetes-secret") && (
        <label className="dns-flux">
          <input
            type="checkbox"
            checked={imported}
            onChange={(e) => {
              fail("");
              set({
                ...input,
                secret: undefined,
                accessKey: undefined,
                secretName: e.target.checked ? "" : undefined,
                secretNamespace: e.target.checked ? "" : undefined,
              });
            }}
          />{" "}
          Use an existing Kubernetes Secret
        </label>
      )}
      {imported ? (
        <>
          <p>
            Cluster Desk copies{" "}
            {aws
              ? "AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY"
              : cloudflare
                ? "CF_API_TOKEN"
                : "UNIFI_API_KEY"}{" "}
            from an Opaque Secret. Rotate credentials to import future changes.
            {input.authMethod === "unifi-local" &&
              " Set its clusterdesk.local/unifi-host annotation to " + input.host + "."}
          </p>
          {field("secretNamespace", "Secret namespace")}
          {field("secretName", "Secret name")}
        </>
      ) : (
        <>
          {aws && field("accessKey", "Access key ID", "AKIA…")}
          {field(
            "secret",
            cloudflare
              ? "Cloudflare API token"
              : aws
                ? "Secret access key"
                : manager
                  ? "Site Manager API key"
                  : "Local API key",
          )}
        </>
      )}
      <p>Cluster Desk checks access now and stores the key in a Kubernetes Secret only after confirmation.</p>
    </>
  );
}
