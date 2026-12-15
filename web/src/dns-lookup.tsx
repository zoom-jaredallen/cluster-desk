import { ScanSearch, RefreshCw } from "lucide-react";
import { IconButton } from "./vm-tool-button";
import { useEffect, useRef, useState } from "react";
import type {
  DNSAnswer,
  DNSDestination,
  DNSQuery,
  DNSIntent,
  DNSRecord,
} from "./api/generated";
import { Pair, Status } from "./components";
import { request } from "./dns-api";
import { fullName, observation, queryKey } from "./dns-model";

export type Samples = Record<string, DNSAnswer>;

export function Lookup({
  destination: d,
  record,
  samples,
  observe,
  now,
  saved,
  initialName = "",
  initialType = "A",
}: {
  destination: DNSDestination;
  record?: DNSRecord;
  samples: Samples;
  observe: (key: string, answer: DNSAnswer) => void;
  now: number;
  saved?: DNSIntent;
  initialName?: string;
  initialType?: string;
}) {
  const [name, setName] = useState(record?.name ?? initialName),
    [type, setType] = useState(record?.type ?? initialType);
  const [busy, wait] = useState(false),
    [error, fail] = useState("");
  const current = useRef<AbortController | null>(null);
  useEffect(() => () => current.current?.abort(), []);
  const fqdn = fullName(name, d.zone),
    key = queryKey(d.id, fqdn, type),
    answer = samples[key];
  const lastChange =
    saved && queryKey(saved.destination, saved.name, saved.type) === key
      ? saved
      : undefined;
  const expected =
    record?.values ??
    (lastChange?.action === "delete" ? [] : lastChange?.values) ??
    [];
  async function check() {
    if (busy || !fqdn || !d.canLookup) return;
    const controller = new AbortController();
    current.current = controller;
    wait(true);
    fail("");
    try {
      const query: DNSQuery = { destination: d.id, name: fqdn, type };
      const result = await request<DNSAnswer>(
        "lookup",
        query,
        controller.signal,
      );
      if (!controller.signal.aborted) observe(key, result);
    } catch (e) {
      if (!controller.signal.aborted)
        fail(
          e instanceof Error ? e.message : "Resolver unavailable. Try again.",
        );
    } finally {
      wait(false);
    }
  }
  const action = busy ? "Checking…" : answer ? "Check again" : "Check answer";
  return (
    <section className="panel dns-section">
      {record ? (
        <div className="network-check">
          <h2>Resolver check</h2>
          {d.canLookup && (
            <IconButton
              name={action}
              icon={answer ? <RefreshCw /> : <ScanSearch />}
              className="primary"
              disabled={busy || !fqdn}
              onClick={() => void check()}
            />
          )}
        </div>
      ) : (
        <h3>Look up a name</h3>
      )}
      {!d.canLookup ? (
        <p>
          Lookup is unavailable. Check the resolver and destination settings in
          Destinations.
        </p>
      ) : (
        <>
          {!record && (
            <form
              className="dns-query"
              onSubmit={(e) => {
                e.preventDefault();
                void check();
              }}
            >
              <label className="field">
                Name
                <input
                  required
                  value={name}
                  disabled={busy}
                  onChange={(e) => {
                    setName(e.target.value);
                    fail("");
                  }}
                  placeholder={d.zone ? "Name in " + d.zone : "Full DNS name"}
                />
              </label>
              <label className="field">
                Type
                <select
                  value={type}
                  disabled={busy}
                  onChange={(e) => {
                    setType(e.target.value);
                    fail("");
                  }}
                >
                  {["A", "AAAA", "CNAME"].map((t) => (
                    <option key={t}>{t}</option>
                  ))}
                </select>
              </label>
              <button className="primary" disabled={busy || !fqdn}>
                {action}
              </button>
            </form>
          )}
          <p>
            {!record && fqdn && (
              <>
                <strong>
                  {fqdn} · {type}
                </strong>
                <br />
              </>
            )}
            Checks one resolver. Other clients may have cached answers.
          </p>
          {error && (
            <p className="error" role="alert">
              {error} Retry the check. Any previous result is shown below.
            </p>
          )}
          {lastChange && (
            <p>
              {lastChange.action === "delete"
                ? "The source was removed. Check whether the resolver still returns an answer."
                : "Saved targets · " + lastChange.values.join(", ")}
            </p>
          )}
          <div role="status">
            {lastChange && !answer && <p>Waiting for a resolver check.</p>}
            {answer && (
              <>
                <Pair name="Last result">
                  <Status value={observation(expected, answer, now)} />
                </Pair>
                <Pair name="Answer">
                  {answer.values?.join(", ") || "No values returned"}
                </Pair>
                <Pair name="Resolver">{answer.resolver || "Unavailable"}</Pair>
                <Pair name="Checked">
                  {new Date(answer.observedAt).toLocaleString()}
                </Pair>
                {answer.status === "answer" && (
                  <Pair name="Remaining TTL at lookup">{answer.ttl} s</Pair>
                )}
                {answer.message && <p>{answer.message}</p>}
                {answer.status !== "answer" && (
                  <p>
                    Check the source and resolver access, then retry after
                    reconciliation and cache expiry.
                  </p>
                )}
              </>
            )}
          </div>
        </>
      )}
    </section>
  );
}
