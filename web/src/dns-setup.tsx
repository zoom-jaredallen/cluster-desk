import { DNSVerify } from "./dns-verify";
declare const __ROUTE53_CREATE__: string;
import awsTemplate from "./route53-access.json?url";
import { useState, useRef, useEffect } from "react";
import { Status } from "./components";
import { audience } from "./dns-model";
import { Cloud, Globe, Network, Server, ArrowRight } from "lucide-react";
import type {
  DNSManagedProfile,
  DNSSetupInput,
  DNSSetupState,
  DNSDestination,
  DNSProviderChoice,
} from "./api/generated";
import { request } from "./dns-api";
import { dnsLink } from "./dns-navigation";
import { useData } from "./use-data";
import "./dns-setup.css";

const providers = [
  {
    id: "unifi",
    name: "UniFi",
    detail: "Private DNS for a local site",
    first: "console",
    icon: Network,
  },
  {
    id: "route53",
    name: "Amazon Route 53",
    detail: "Public DNS for a hosted zone",
    first: "method",
    icon: Globe,
  },
  {
    id: "cloudflare",
    name: "Cloudflare",
    detail: "Public DNS for an active zone",
    first: "credentials",
    icon: Cloud,
  },
] as const;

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
  const { data } = useData<DNSSetupState>(
    "/api/v1/marketplace/external-dns",
    revision + tick,
  );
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
      fail(
        e instanceof Error ? e.message : "Refresh Marketplace and try again.",
      );
    } finally {
      type("");
      wait(false);
    }
  }
  if (!data?.digest || (installedOnly && !data.installed)) return null;
  const unknown = data.installed && !data.installedVersion;
  const restore =
    data.pendingVersion && data.pendingVersion !== data.installedVersion;
  const versionAction = (version?: string) =>
    version === data.version ? "upgrade" : "rollbackPackage";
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
          {data.pendingVersion &&
            " · Change to " + data.pendingVersion + " pending"}
        </p>
        {unknown && <code>{data.installedDigest}</code>}
        {data.pendingVersion && (
          <p>
            Wait for the controllers, then review progress to finish or retry.
            Provider changes are paused.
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
              disabled={
                pending ||
                (plan.action !== "install" && confirm !== "ExternalDNS")
              }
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
                onClick={() =>
                  void change(
                    versionAction(data.targetVersion),
                    data.targetDigest,
                  )
                }
              >
                {data.pendingVersion
                  ? "Review progress"
                  : (data.rollbackVersion
                      ? "Review rollback to "
                      : "Review upgrade to ") + data.targetVersion}
              </button>
            )}
            {restore && (
              <button
                disabled={pending}
                onClick={() =>
                  void change(
                    versionAction(data.installedVersion),
                    data.installedDigest,
                  )
                }
              >
                Restore {data.installedVersion}
              </button>
            )}
            {!data.pendingVersion &&
              (!data.installed || !data.profiles?.length) && (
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

type Step =
  | "select"
  | "method"
  | "console"
  | "install"
  | "manager"
  | "credentials"
  | "zone"
  | "review";
function Progress({ current }: { current: number }) {
  return (
    <ol className="dns-progress" aria-label="Provider setup">
      {["Connect", "Discover", "Configure", "Review", "Verify"].map(
        (label, i) => (
          <li key={label} aria-current={current === i ? "step" : undefined}>
            {label}
          </li>
        ),
      )}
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
  const [tick, reload] = useState(0);
  const { data, error, busy } = useData<DNSSetupState>(
    "/api/v1/dns/setup",
    revision + tick,
  );
  const [verify, verifyProfile] = useState<{
    id: string;
    zone: string;
    provider?: string;
    host?: string;
    testName?: string;
  }>();
  const [filter, search] = useState(""),
    [hint, describe] = useState(""),
    [custom, customize] = useState(false);
  const [step, setStep] = useState<Step>("select");
  const [input, set] = useState<DNSSetupInput>({ action: "connect" });
  const [choices, list] = useState<DNSProviderChoice[]>([]);
  const [review, show] = useState<DNSSetupState>();
  const [confirm, type] = useState("");
  const [working, wait] = useState(false);
  const [failure, fail] = useState("");
  const title = useRef<HTMLHeadingElement>(null);
  const provider = providers.find((p) => p.id === input.provider),
    aws = input.provider === "route53",
    cloudflare = input.provider === "cloudflare",
    hosted = aws || cloudflare,
    core = input.action === "core",
    rotate = input.action === "rotate",
    lifecycle = ["rotate", "retire", "remove", "rollback"].includes(
      input.action,
    );
  const supports = (method: string) => data?.authentication?.includes(method);
  const manager = input.authMethod === "unifi-cloud";
  const imported = input.secretName !== undefined;
  function defaultMethod(id: string) {
    const method =
      id === "unifi"
        ? "unifi-local"
        : id === "route53"
          ? "aws-keys"
          : "cloudflare-account";
    return supports(method) ? method : undefined;
  }
  const operation = (
    {
      rotate: "Rotate credentials",
      retire: "Finish rotation",
      rollback: "Roll back",
      remove: "Remove profile",
    } as Record<string, string>
  )[input.action];
  function manage(profile: DNSManagedProfile, action: DNSSetupInput["action"]) {
    if (action === "rotate" && !window.isSecureContext) {
      fail("Use HTTPS or localhost to rotate credentials.");
      return;
    }
    const draft = {
      action,
      id: profile.id,
      provider: profile.provider,
      zone: profile.zone,
      host: profile.host,
      ...(action === "rotate"
        ? {
            authMethod:
              profile.authMethod && supports(profile.authMethod)
                ? profile.authMethod
                : defaultMethod(profile.provider),
            secretNamespace: profile.secretNamespace,
            secretName: profile.secretName,
            consoleId: profile.consoleId,
          }
        : {}),
    };
    set(draft);
    fail("");
    type("");
    if (action === "rotate") setStep("credentials");
    else void submit(draft);
  }
  const incomplete = items.find(
    (v) =>
      v.kind === "core" &&
      v.id === data?.podProfile &&
      v.policy === "bootstrap" &&
      v.canReview,
  );
  const profiles = data?.profiles ?? [];
  const domains: { item?: DNSDestination; profile?: DNSManagedProfile }[] =
    items.map((item) => ({
      item,
      profile: profiles.find(
        (p) =>
          p.id === item.id && p.zone === item.zone && item.kind === "external",
      ),
    }));
  for (const profile of profiles)
    if (!domains.some((row) => row.profile === profile))
      domains.push({ profile });
  function priority({ item, profile }: (typeof domains)[number]) {
    if (item?.status !== "ready" || profile?.phase) return 0;
    return profile?.previous || profile?.testName ? 1 : 2;
  }
  domains.sort((a, b) => priority(a) - priority(b));
  useEffect(() => {
    if (step !== "select") title.current?.focus();
  }, [step]);
  function reset() {
    set({ action: "connect" });
    show(undefined);
    type("");
    fail("");
    list([]);
    describe("");
    search("");
    customize(false);
    verifyProfile(undefined);
    setStep("select");
  }
  function start(option: (typeof providers)[number]) {
    if (!window.isSecureContext) {
      fail(
        "Open Cluster Desk over HTTPS or on localhost before entering credentials.",
      );
      return;
    }
    set({
      authMethod: defaultMethod(option.id),
      provider: option.id,
      action: "connect",
      id: option.id,
    });
    describe("");
    search("");
    customize(false);
    fail("");
    setStep(!data?.installed ? "install" : option.first);
  }
  async function choose(id: string) {
    const v = choices.find((c) => c.id === id);
    describe("");
    fail("");
    if (!v) {
      set({ ...input, target: "", zone: "" });
      return;
    }
    const stem = (input.provider + "-" + v.name.toLowerCase())
      .replace(/[^a-z0-9]+/g, "-")
      .slice(0, 35)
      .replace(/-+$/, "");
    let generated = stem;
    for (
      let n = 2;
      items.some((d) => d.id === generated) ||
      data?.profiles?.some((p) => p.id === generated);
      n++
    )
      generated = stem + "-" + n;
    const next = {
      ...input,
      id: custom ? input.id : generated,
      target: id,
      account: v.account,
      zone: hosted ? v.name : "",
      resolver: undefined,
    };
    set(next);
    wait(true);
    try {
      const r = await request<DNSSetupState>("setup", {
        ...next,
        action: "inspect",
      });
      const selected = r.choices.find((c) => c.id === id);
      if (!selected?.hint)
        throw Error("Select this destination again to check access.");
      describe(selected.hint);
      if (!hosted)
        set({
          ...next,
          zone: selected.suffix || "",
          resolver: selected.resolver || "",
        });
    } catch (e) {
      fail(e instanceof Error ? e.message : "Cannot read this destination.");
      set({ ...next, target: "", zone: "" });
    } finally {
      wait(false);
    }
  }
  async function submit(draft = input) {
    if (working) return;
    wait(true);
    fail("");
    try {
      if (step === "method") {
        if (supports("aws-stack")) set({ ...input, authMethod: "aws-stack" });
        setStep("credentials");
        return;
      }
      if (step === "console") {
        const host = input.host?.trim().toLowerCase();
        await request<DNSSetupState>("setup", {
          action: "probe",
          provider: "unifi",
          host,
        });
        set({ ...input, host });
        setStep("credentials");
        return;
      }
      if (step === "zone" && !core && (!hint || !input.target))
        throw Error("Select a destination and check access first.");
      const payload =
        (step === "manager" || step === "credentials") && !rotate
          ? {
              ...draft,
              action:
                manager && step === "credentials" ? "consoles" : "discover",
            }
          : step === "review"
            ? { ...input, ticket: review?.ticket, confirm }
            : draft;
      const result = await request<DNSSetupState>("setup", payload);
      if ((step === "manager" || step === "credentials") && !rotate) {
        list(result.choices);
        set({ ...input, target: "", zone: "" });
        setStep(payload.action === "consoles" ? "manager" : "zone");
      } else if (step === "review") {
        reset();
        reload((n) => n + 1);
        done(result.message || "Saved.");
        if (payload.action === "connect")
          verifyProfile({
            id: input.id!,
            zone: input.zone!,
            provider: input.provider,
            host: input.host,
          });
        if (payload.action === "core")
          location.hash = dnsLink({
            tab: "domains",
            destination: input.id ?? "",
            page: "",
          });
      } else {
        if (!result.ticket)
          throw Error("Review unavailable. Refresh and try again.");
        show(result);
        type("");
        setStep("review");
      }
    } catch (e) {
      fail(e instanceof Error ? e.message : "Check the connection and retry.");
      if (step === "review") {
        type("");
        show(undefined);
        setStep(rotate ? "credentials" : lifecycle ? "select" : "zone");
        reload((n) => n + 1);
      }
    } finally {
      wait(false);
    }
  }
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
          One installation supports multiple providers. After installation,
          continue with {provider?.name}.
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
  const heading =
    step === "manager"
      ? "Choose a UniFi console"
      : step === "zone" && hint
        ? "Configure " + (hosted ? "public DNS" : "private DNS")
        : step === "console"
          ? "Check your UniFi console"
          : step === "method"
            ? "Connect Amazon Route 53"
            : step === "review"
              ? lifecycle
                ? operation + " · " + input.id
                : core
                  ? "Review pod zone"
                  : "Review provider"
              : rotate
                ? "Rotate credentials · " + input.id
                : step === "credentials"
                  ? "Connect " + provider?.name
                  : core
                    ? "Set up CoreDNS"
                    : hosted
                      ? "Choose a public hosted zone"
                      : "Choose a private DNS site";
  return (
    <section className="panel dns-setup">
      {step === "select" ? (
        <>
          {domains.length > 0 ? (
            <h2>Connected domains</h2>
          ) : (
            <p>
              Set up names for pods with built-in CoreDNS, or connect a private
              or public domain with ExternalDNS.
            </p>
          )}
          {domains.map(({ item, profile }) => {
            const id = item?.id ?? profile!.id;
            const zone = item?.zone || profile?.zone || id;
            const service = providers.find(
              (p) => p.id === (profile?.provider || item?.provider),
            );
            const Icon =
              item?.kind === "core" ? Server : (service?.icon ?? Globe);
            return (
              <div
                className="dns-domain dns-setup-row"
                key={id + ":" + zone}
                data-profile={profile?.id}
              >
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
                    {item?.kind === "core"
                      ? "CoreDNS"
                      : (service?.name ?? "ExternalDNS")}{" "}
                    ·{" "}
                    {item
                      ? audience(item)
                      : profile?.provider === "unifi"
                        ? "Private"
                        : "Public"}
                  </p>
                  {item?.message && item.status !== "ready" && (
                    <p>{item.message}</p>
                  )}
                  {profile?.previous && <p>Rotation in progress</p>}
                  {profile?.testName && <p>Test cleanup outstanding</p>}
                </div>
                <Status
                  value={profile?.phase || item?.status || "unavailable"}
                />
                {profile &&
                  (profile.testName ||
                    (!profile.phase && !profile.previous)) && (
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
                        {profile.flux
                          ? "Flux · " +
                            profile.flux +
                            " · " +
                            profile.commit?.slice(0, 8)
                          : "Direct"}
                        {profile.authMethod && (
                          <> · {authLabels[profile.authMethod]}</>
                        )}
                        {profile.consoleId && <> · {profile.consoleId}</>}
                        {profile.secretName && (
                          <>
                            {" "}
                            · Copied from {profile.secretNamespace}/
                            {profile.secretName}
                          </>
                        )}
                      </p>
                      <div className="dns-setup-actions">
                        {" "}
                        {profile.phase !== "removing" &&
                          (profile.previous ? (
                            <>
                              <button
                                disabled={working}
                                onClick={() => manage(profile, "retire")}
                              >
                                Finish rotation
                              </button>
                              <button
                                disabled={working}
                                onClick={() => manage(profile, "rollback")}
                              >
                                Roll back
                              </button>
                            </>
                          ) : (
                            <button
                              disabled={working}
                              onClick={() => manage(profile, "rotate")}
                            >
                              Rotate credentials
                            </button>
                          ))}
                        <button
                          disabled={working || !!profile.testName}
                          onClick={() => manage(profile, "remove")}
                        >
                          {profile.phase === "removing"
                            ? "Finish removal"
                            : "Remove profile"}
                        </button>
                      </div>
                    </>
                  )}
                </details>
              </div>
            );
          })}
          {domains.length ? (
            <h3 className="dns-add">Add a domain</h3>
          ) : (
            <h2>Add a domain</h2>
          )}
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
                {data.installed
                  ? "View in Marketplace"
                  : "Install from Marketplace"}
              </a>
            )}
          </div>
          {error && (
            <p role="alert" className="error">
              {error}{" "}
              <button onClick={() => reload((n) => n + 1)}>Retry</button>
            </p>
          )}
          {data?.digest &&
            (!data.installed || data.installedVersion) &&
            !data.pendingVersion && (
              <>
                <div className="dns-options">
                  {providers
                    .filter((p) => data.providers?.includes(p.id))
                    .map((option) => (
                      <button key={option.id} onClick={() => start(option)}>
                        <option.icon aria-hidden />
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
              <code>
                {data.installedVersion ? data.installedDigest : data.digest}
              </code>
            </details>
          )}
        </>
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
              current={
                step === "manager"
                  ? 1
                  : step === "review"
                    ? 3
                    : step === "zone"
                      ? hint
                        ? 2
                        : 1
                      : 0
              }
            />
          )}
          <h2 tabIndex={-1} ref={title}>
            {heading}
          </h2>
          <fieldset disabled={working}>
            {step === "method" && (
              <>
                <p>
                  Use a dedicated AWS user for one public hosted zone. You’ll
                  choose the zone in AWS, then return here with an access key.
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
                  Use your local console hostname. Cluster Desk checks private
                  IPv4 connectivity and HTTPS on port 443 before requesting a
                  key.
                </p>
                {field("host", "Console hostname", "console.home.example")}
                <p>
                  Use UniFi OS 5.x and Network 10.3.58 or later with a trusted
                  certificate.
                </p>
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
            {step === "credentials" && (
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
                          <option value="cloudflare-account">
                            Account (recommended)
                          </option>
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
                      DNS Edit allows replacement and deletion. Proxying is off,
                      so your target address will be public.
                    </p>
                  </div>
                ) : aws ? (
                  <>
                    <p>
                      Use the dedicated IAM user for your public zone.{" "}
                      <a
                        href="https://console.aws.amazon.com/iam/home#/users"
                        target="_blank"
                        rel="noreferrer"
                      >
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
                        <p>
                          Copy PublicZoneId from the stack’s Outputs tab. Only
                          that public zone will appear.
                        </p>
                        {field("stackZone", "PublicZoneId", "Z…")}
                      </>
                    )}
                  </>
                ) : manager ? (
                  <p>
                    Open{" "}
                    <a
                      href="https://unifi.ui.com"
                      target="_blank"
                      rel="noreferrer"
                    >
                      UniFi Site Manager
                    </a>{" "}
                    and create an account API key under account settings.
                    Cluster Desk uses api.ui.com to find your consoles.
                  </p>
                ) : (
                  <>
                    {!rotate && (
                      <p role="status">HTTPS reachable · {input.host}</p>
                    )}
                    <p>
                      <a
                        href={"https://" + input.host + "/"}
                        target="_blank"
                        rel="noreferrer"
                      >
                        Open UniFi Console
                      </a>{" "}
                      and go to Settings → Control Plane → Integrations → Create
                      API Key. Use a local integration key for the selected
                      site.
                    </p>
                  </>
                )}
                {rotate && (
                  <p>
                    Keep the current key active until you verify the
                    replacement.
                  </p>
                )}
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
                      from an Opaque Secret. Rotate credentials to import future
                      changes.
                      {input.authMethod === "unifi-local" &&
                        " Set its clusterdesk.local/unifi-host annotation to " +
                          input.host +
                          "."}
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
                <p>
                  Cluster Desk checks access now and stores the key in a
                  Kubernetes Secret only after confirmation.
                </p>
              </>
            )}
            {step === "zone" &&
              (core ? (
                <>
                  <p>
                    Choose an unused suffix for pod lookups. Existing forwarding
                    rules stay in place.
                  </p>
                  {field("id", "Destination ID")}
                  {field("zone", "Pod zone")}
                </>
              ) : (
                <>
                  <p>
                    {choices.length} {hosted ? "public hosted zone" : "site"}
                    {choices.length === 1 ? "" : "s"} found. Select one to check
                    read access.
                  </p>
                  {choices.length > 1 && (
                    <label className="field">
                      Search by name or ID
                      <input
                        value={filter}
                        onChange={(e) => search(e.target.value)}
                        type="search"
                      />
                    </label>
                  )}
                  <label className="field">
                    {hosted ? "Hosted zone" : "UniFi site"}
                    <select
                      required
                      value={input.target || ""}
                      onChange={(e) => void choose(e.target.value)}
                    >
                      <option value="">
                        Select {hosted ? "a zone" : "a site"}
                      </option>
                      {choices
                        .filter(
                          (v) =>
                            v.id === input.target ||
                            (
                              v.name +
                              " " +
                              v.id +
                              " " +
                              (v.hint ?? "") +
                              " " +
                              (v.account ?? "")
                            )
                              .toLowerCase()
                              .includes(filter.trim().toLowerCase()),
                        )
                        .map((v) => (
                          <option key={v.id} value={v.id}>
                            {v.name} ·{" "}
                            {cloudflare && (v.hint || v.account) + " · "}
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
                          {field(
                            "zone",
                            "Private DNS suffix",
                            "home.example.org",
                          )}
                          {field(
                            "resolver",
                            "Private resolver IP",
                            "192.168.1.1",
                          )}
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
                      <p>
                        Flux and Sealed Secrets must already be configured for
                        this repository.
                      </p>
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
                      {input.flux !== undefined &&
                        field("flux", "Flux Kustomization", "flux-system/dns")}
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
                  (step === "zone" && !core && !hint) ||
                  (step === "review" && confirm !== input.zone)
                }
              >
                {step === "manager"
                  ? "Find sites"
                  : step === "console"
                    ? "Check console"
                    : step === "method"
                      ? "Enter new access key"
                      : step === "credentials"
                        ? rotate
                          ? "Review rotation"
                          : "Check connection"
                        : step === "review"
                          ? lifecycle
                            ? operation
                            : core
                              ? "Create pod zone"
                              : "Connect provider"
                          : "Review setup"}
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
          Name the stack and select a public hosted zone. Review the IAM
          permissions, then create the stack.
        </li>
        <li>
          In Outputs, note the user and zone ID. Open{" "}
          <a
            href="https://console.aws.amazon.com/iam/home#/users"
            target="_blank"
            rel="noreferrer"
          >
            IAM
          </a>{" "}
          → Security credentials and create an access key for use outside AWS.
        </li>
        <li>Return here with the key and select the same zone ID.</li>
      </ol>
      <p>
        The user can list zones, read records and tags in the chosen zone and
        create or update A and TXT records there. It cannot delete them.
      </p>
    </div>
  );
}
