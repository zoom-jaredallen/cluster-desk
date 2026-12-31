import type {
  DNSSetupInput,
  DNSDestination,
  DNSManagedProfile,
  DNSSetupState,
  DNSProviderChoice,
} from "./api/generated";

export type Step =
  | "select"
  | "method"
  | "console"
  | "install"
  | "manager"
  | "credentials"
  | "zone"
  | "review";

export function connectedDomains(items: DNSDestination[], data?: DNSSetupState) {
  const incomplete = items.find(
    (v) => v.kind === "core" && v.id === data?.podProfile && v.policy === "bootstrap" && v.canReview,
  );
  const profiles = data?.profiles ?? [];
  // Retain the first exact match and surface unpaired profiles for recovery.
  const byDestination = new Map<string, DNSManagedProfile>();
  const unpaired = new Set(profiles);
  for (const profile of profiles) {
    const key = JSON.stringify([profile.id, profile.zone]);
    if (!byDestination.has(key)) byDestination.set(key, profile);
  }
  const domains: { item?: DNSDestination; profile?: DNSManagedProfile }[] = items.map((item) => {
    const key = JSON.stringify([item.id, item.zone]);
    const profile = item.kind === "external" ? byDestination.get(key) : undefined;
    if (profile) unpaired.delete(profile);
    return { item, profile };
  });
  for (const profile of unpaired) domains.push({ profile });
  function priority({ item, profile }: (typeof domains)[number]) {
    if (item?.status !== "ready" || profile?.phase) return 0;
    return profile?.previous || profile?.testName ? 1 : 2;
  }
  domains.sort((a, b) => priority(a) - priority(b));
  return { incomplete, domains };
}

export function destinationInput(
  input: DNSSetupInput,
  v: DNSProviderChoice,
  items: DNSDestination[],
  data: DNSSetupState | undefined,
  custom: boolean,
  hosted: boolean,
): DNSSetupInput {
  const stem = (input.provider + "-" + v.name.toLowerCase())
    .replace(/[^a-z0-9]+/g, "-")
    .slice(0, 35)
    .replace(/-+$/, "");
  const reserved = new Set(items.map(item => item.id));
  for (const profile of data?.profiles ?? []) reserved.add(profile.id);
  let generated = stem;
  for (let n = 2; reserved.has(generated); n++) generated = stem + "-" + n;
  return {
    ...input,
    id: custom ? input.id : generated,
    target: v.id,
    account: v.account,
    zone: hosted ? v.name : "",
    resolver: undefined,
  };
}

export function setupPayload({
  step,
  input,
  draft,
  hint,
  ticket,
  confirm,
}: {
  step: Step;
  input: DNSSetupInput;
  draft: DNSSetupInput;
  hint: string;
  ticket?: string;
  confirm: string;
}): DNSSetupInput {
  if (step === "zone" && input.action !== "core" && (!hint || !input.target))
    throw Error("Select a destination and check access first.");
  if ((step === "manager" || step === "credentials") && input.action !== "rotate") {
    const consoles = step === "credentials" && input.authMethod === "unifi-cloud";
    return { ...draft, action: consoles ? "consoles" : "discover" };
  }
  if (step === "review") return { ...input, ticket, confirm };
  return draft;
}
