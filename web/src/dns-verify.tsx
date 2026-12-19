import { useEffect, useState } from "react";
import type {
  DNSSetupState,
  DNSDestination,
  DNSDestinations,
  DNSAnswer,
  DNSReview,
  DNSIntent,
  DNSSetupInput,
} from "./api/generated";
import { request, useRecords, readInventory } from "./dns-api";
import { dnsLink } from "./dns-navigation";

const address = "192.0.2.45";

export function DNSVerify({
  id,
  zone,
  provider,
  host,
  testName,
  close,
}: {
  id: string;
  zone: string;
  provider?: string;
  host?: string;
  testName?: string;
  close: () => void;
}) {
  const [d, destination] = useState<DNSDestination>();
  const [name] = useState(
    () =>
      testName ||
      "cd-check-" +
        crypto.randomUUID().replaceAll("-", "").slice(0, 16) +
        "." +
        zone,
  );
  const [error, fail] = useState(""),
    [busy, wait] = useState(false);
  const [review, plan] = useState<DNSReview>(),
    [confirm, type] = useState("");
  const [phase, move] = useState<"initial" | "pending" | "matched" | "removed">(
    testName ? "pending" : "initial",
  );
  const [attempt, retry] = useState(0);
  const [result, report] = useState("");
  const ready =
    d?.status === "ready" &&
    d.canLookup &&
    d.canReview &&
    d.mode === "direct" &&
    d.namespaces.length === 1;
  const [cycle, rescan] = useState(0);
  const inventory = useRecords(
    phase !== "initial" && d?.namespaces.length === 1 ? id : "",
    d?.namespaces[0] || "",
    cycle,
  );
  const complete =
    inventory &&
    !inventory.busy &&
    !inventory.error &&
    !inventory.warnings.length;
  const source = inventory?.items.find(
    (x) =>
      x.name === name && x.type === "A" && x.namespace === d?.namespaces[0],
  );
  const absent = complete && !source;
  const [cleanup, setCleanup] = useState<DNSSetupState>();
  const [copied, copy] = useState(false);
  const txt = "k8s.a-" + name;
  async function acknowledge() {
    if (!absent || busy || !provider) return;
    wait(true);
    fail("");
    try {
      const payload: DNSSetupInput = {
        id,
        zone,
        host,
        provider,
        action: "finishTest",
        testName: name,
      };
      if (cleanup) {
        if (confirm !== zone || !cleanup.ticket) return;
        await request("setup", { ...payload, confirm, ticket: cleanup.ticket });
        close();
      } else {
        const review = await request<DNSSetupState>("setup", payload);
        if (!review.ticket)
          throw Error("Refresh this test before confirming cleanup.");
        setCleanup(review);
        type("");
      }
    } catch (e) {
      setCleanup(undefined);
      fail(e instanceof Error ? e.message : "Check the test source and retry.");
      rescan((n) => n + 1);
    } finally {
      wait(false);
    }
  }
  useEffect(() => {
    const c = new AbortController();
    let timer: number | undefined;
    async function load(n: number) {
      try {
        const r = await request<DNSDestinations>(
          "destinations",
          undefined,
          c.signal,
        );
        if (c.signal.aborted) return;
        const found = r.items.find(
          (v) => v.id === id && v.zone === zone && v.kind === "external",
        );
        destination(found);
        if (found?.status === "ready" && found.canReview && found.canLookup)
          return;
        if (n < 60) timer = window.setTimeout(() => void load(n + 1), 5000);
        else fail("The controller is still pending. Check Domains and retry.");
      } catch (e) {
        if (!c.signal.aborted) fail(String(e));
      }
    }
    void load(0);
    return () => {
      c.abort();
      window.clearTimeout(timer);
    };
  }, [id, zone, attempt]);
  const query = { destination: id, name, type: "A" };
  const records = dnsLink({
    tab: "records",
    destination: id,
    page: "",
    lookup: "",
    namespace: "",
  });
  async function run(op: "review" | "apply" | "lookup" | "remove") {
    if (!d || busy || !ready) return;
    wait(true);
    fail("");
    report("");
    try {
      if (op === "apply") {
        if (!review?.ticket || confirm !== name) return;
        const deleting = phase !== "initial";
        plan(undefined);
        type("");
        // A lost response must never replay a write.
        // Start reading the source only after the write settles. An earlier
        // inventory can incorrectly offer cleanup while publication is in flight.
        try {
          await request("apply", {
            ticket: review.ticket,
            confirm: review.confirm || "",
          });
        } finally {
          if (!deleting) move("pending");
          rescan((n) => n + 1);
        }
        if (deleting) move("removed");
        else
          report(
            "Source saved. Allow time for the controller and DNS caches, then check the answer.",
          );
        return;
      }
      if (op === "lookup" || op === "review") {
        const a = await request<DNSAnswer>("lookup", query);
        if (op === "lookup") {
          if (
            a.status === "answer" &&
            a.values.length === 1 &&
            a.values[0] === address
          ) {
            move("matched");
            report("Resolver " + a.resolver + " returned " + address + ".");
          } else {
            move("pending");
            report(
              "No matching answer yet. " +
                a.message +
                " Check the provider and retry after propagation.",
            );
          }
          return;
        }
        if (a.status !== "nxdomain")
          throw Error(
            "Cannot confirm that this name is unused. " +
              a.message +
              " Check the resolver and existing records.",
          );
      }
      let intent: DNSIntent = {
        ...query,
        action: "create",
        namespace: d.namespaces[0],
        ttl: 60,
        verification: true,
        values: [address],
      };
      if (op === "remove") {
        // The controller updates status after publication. Review the current
        // revision only if it still belongs to the same test source.
        if (!complete || !source) throw Error("Refresh the test source first.");
        const fresh = await readInventory(inventory.key);
        const row = fresh.items.find(
          (r) =>
            r.name === name &&
            r.type === "A" &&
            r.namespace === d.namespaces[0] &&
            r.uid === source.uid &&
            r.sourceName === source.sourceName,
        );
        if (
          fresh.error ||
          fresh.warnings.length ||
          !row ||
          !row.editable ||
          row.values.length !== 1 ||
          row.values[0] !== address ||
          row.ttl !== 60
        )
          throw Error("Test source unavailable or changed. Check Records.");
        intent = {
          ...intent,
          verification: undefined,
          action: "delete",
          uid: row.uid,
          revision: row.revision,
          sourceName: row.sourceName,
          ttl: row.ttl,
        };
      }
      const r = await request<DNSReview>("review", intent);
      if (r.mode !== "direct" || !r.ticket || (r.confirm && r.confirm !== name))
        throw Error("Review this DNS change under Records.");
      plan(r);
      type("");
    } catch (e) {
      if (op === "remove") rescan((n) => n + 1);
      fail(e instanceof Error ? e.message : "Check Records before retrying.");
    } finally {
      wait(false);
    }
  }
  return (
    <div className="dns-verification">
      <h2>Verify DNS</h2>
      <p>
        {id} · {zone}
      </p>
      <p role="status">
        {ready
          ? "Controller ready"
          : d?.message || "Waiting for the provider controller…"}
      </p>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {!ready && (
        <button
          onClick={() => {
            fail("");
            retry((x) => x + 1);
          }}
        >
          Refresh status
        </button>
      )}
      {phase !== "initial" && (
        <div className="dns-cleanup">
          <h3>Test records</h3>
          <p>
            A · <code>{name}</code>
          </p>
          <p>
            TXT · <code>{txt}</code>
          </p>
          <button
            type="button"
            onClick={async () => {
              try {
                await navigator.clipboard.writeText(name + "\n" + txt);
                copy(true);
              } catch {
                fail("Select the two names above to copy them.");
              }
            }}
          >
            {copied ? "Names copied" : "Copy names"}
          </button>
          {(phase === "removed" || !complete || !source) && (
            <button
              type="button"
              disabled={busy}
              onClick={() => rescan((n) => n + 1)}
            >
              Refresh source
            </button>
          )}
          {inventory?.error && <p role="alert">{inventory.error}</p>}
          {!!inventory?.warnings.length && (
            <p role="alert">
              Incomplete inventory. Check Records before clearing this reminder.
            </p>
          )}
        </div>
      )}
      {ready && phase !== "removed" && !absent && (
        <>
          <h3>
            {phase === "matched"
              ? "DNS answer verified"
              : phase === "pending"
                ? "Check DNS propagation"
                : "Optional DNS test"}
          </h3>
          <p>
            {d.audience === "public" ? "Public" : "Private"} A record ·{" "}
            <strong>{name}</strong> → {address} · 60 second TTL
          </p>
          <p>
            Publishing also creates a TXT ownership record. You can resume this
            test in Domains. Removing the test source leaves provider records
            behind. Remove both in the provider console after the test.
          </p>
          {provider === "cloudflare" && phase !== "initial" && !review && (
            <CloudflareCheck id={id} zone={zone} name={name} />
          )}
          {result && <p role="status">{result}</p>}
          {review ? (
            <>
              <p>{review.summary}</p>
              <p>{review.warning}</p>
              <label className="field">
                Type {name} to confirm
                <input
                  value={confirm}
                  autoComplete="off"
                  spellCheck={false}
                  onChange={(e) => type(e.target.value)}
                />
              </label>
              <div className="dns-setup-actions">
                <button disabled={busy} onClick={() => plan(undefined)}>
                  Cancel
                </button>
                <button
                  className="primary"
                  disabled={busy || confirm !== name}
                  onClick={() => void run("apply")}
                >
                  {phase === "initial"
                    ? "Publish test record"
                    : "Remove test source"}
                </button>
              </div>
            </>
          ) : phase === "initial" ? (
            <button disabled={busy} onClick={() => void run("review")}>
              Review DNS test
            </button>
          ) : (
            <div className="dns-setup-actions">
              <button
                disabled={busy || !complete || !source}
                onClick={() => void run("remove")}
              >
                Review source removal
              </button>
              <button
                disabled={busy}
                className="primary"
                onClick={() => void run("lookup")}
              >
                Check DNS answer
              </button>
            </div>
          )}
        </>
      )}
      {(absent || phase === "removed") && (
        <>
          <p role="status">
            {phase === "removed" ? "Source removed." : "No test source found."}{" "}
            Check the provider console for both records. Remove only records
            that belong to this test.
          </p>
          {cleanup && (
            <>
              <p>{cleanup.summary}</p>
              <p>{cleanup.warning}</p>
              <label className="field">
                Type {zone} to confirm
                <input
                  value={confirm}
                  autoComplete="off"
                  onChange={(e) => type(e.target.value)}
                />
              </label>
            </>
          )}
          <button
            className="primary"
            disabled={busy || !absent || (!!cleanup && confirm !== zone)}
            onClick={() => void acknowledge()}
          >
            {cleanup ? "Confirm cleanup" : "Review cleanup"}
          </button>
        </>
      )}
      <div className="dns-setup-actions">
        <button disabled={busy} onClick={close}>
          Back to domains
        </button>
        <a href={records}>Manage records</a>
      </div>
    </div>
  );
}

function CloudflareCheck({
  id,
  zone,
  name,
}: {
  id: string;
  zone: string;
  name: string;
}) {
  const [token, enter] = useState(""),
    [busy, wait] = useState(false),
    [message, report] = useState("");
  async function check() {
    if (busy || !token || !window.isSecureContext) return;
    wait(true);
    report("");
    enter("");
    try {
      const result = await request<DNSSetupState>("setup", {
        action: "verifyRecords",
        provider: "cloudflare",
        id,
        zone,
        testName: name,
        secret: token,
      });
      report(result.message || "Check both records in Cloudflare.");
    } catch (e) {
      report(
        e instanceof Error ? e.message : "Could not read Cloudflare records.",
      );
    } finally {
      wait(false);
    }
  }
  return (
    <details className="dns-guide">
      <summary>Check records in Cloudflare</summary>
      <p>
        Use a token with Zone Read and DNS Read for this zone. This check reads
        the A record and its ownership TXT directly. The token is not saved.
      </p>
      <label className="field">
        Cloudflare verification token
        <input
          type="password"
          autoComplete="new-password"
          maxLength={512}
          value={token}
          disabled={busy}
          onChange={(e) => enter(e.target.value)}
        />
      </label>
      <button
        type="button"
        disabled={busy || !token || !window.isSecureContext}
        onClick={() => void check()}
      >
        {busy ? "Checking…" : "Check Cloudflare records"}
      </button>
      {message && <p role="status">{message}</p>}
    </details>
  );
}
