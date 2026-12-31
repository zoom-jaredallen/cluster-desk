import { useEffect, useRef, useState } from "react";
import type {
  DNSSetupInput,
  DNSSetupState,
  DNSDestination,
  DNSProviderChoice,
  DNSManagedProfile,
} from "./api/generated";
import { request } from "./dns-api";
import { dnsLink } from "./dns-navigation";
import { useData } from "./use-data";
import { destinationInput, setupPayload, type Step } from "./dns-setup-policy";

export const providers = [
  {
    id: "unifi",
    name: "UniFi",
    detail: "Private DNS for a local site",
    first: "console",
  },
  {
    id: "route53",
    name: "Amazon Route 53",
    detail: "Public DNS for a hosted zone",
    first: "method",
  },
  {
    id: "cloudflare",
    name: "Cloudflare",
    detail: "Public DNS for an active zone",
    first: "credentials",
  },
] as const;

export function useDNSSetup(revision: number, items: DNSDestination[], done: (message: string) => void) {
  const [tick, reload] = useState(0);
  const { data, error, busy } = useData<DNSSetupState>("/api/v1/dns/setup", revision + tick);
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
    lifecycle = ["rotate", "retire", "remove", "rollback"].includes(input.action);
  const supports = (method: string) => data?.authentication?.includes(method);
  const manager = input.authMethod === "unifi-cloud";
  const imported = input.secretName !== undefined;
  function defaultMethod(id: string) {
    const method = id === "unifi" ? "unifi-local" : id === "route53" ? "aws-keys" : "cloudflare-account";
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
      fail("Open Cluster Desk over HTTPS or on localhost before entering credentials.");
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
    const next = destinationInput(input, v, items, data, custom, hosted);
    set(next);
    wait(true);
    try {
      const r = await request<DNSSetupState>("setup", {
        ...next,
        action: "inspect",
      });
      const selected = r.choices.find((c) => c.id === id);
      if (!selected?.hint) throw Error("Select this destination again to check access.");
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
      const payload = setupPayload({ step, input, draft, hint, ticket: review?.ticket, confirm });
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
        if (!result.ticket) throw Error("Review unavailable. Refresh and try again.");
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
  return {
    reload,
    data,
    error,
    busy,
    verify,
    verifyProfile,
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
    aws,
    cloudflare,
    hosted,
    core,
    rotate,
    lifecycle,
    supports,
    manager,
    imported,
    defaultMethod,
    operation,
    manage,
    reset,
    start,
    choose,
    submit,
  };
}
