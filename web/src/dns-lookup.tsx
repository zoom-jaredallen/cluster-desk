import { ScanSearch, RefreshCw } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type {
  DNSAnswer,
  DNSDestination,
  DNSQuery,
  DNSIntent,
  DNSRecord,
} from "./api/generated";
import { Status } from "./components";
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
            <button
              type="button"
              className="primary"
              disabled={busy || !fqdn}
              onClick={() => void check()}
            >
              {answer ? (
                <RefreshCw size={16} aria-hidden />
              ) : (
                <ScanSearch size={16} aria-hidden />
              )}
              {action}
            </button>
          )}
        </div>
      ) : (
        <h3>Look up a name</h3>
      )}
      {!d.canLookup ? (
        <p>
          Lookup is unavailable. Check the resolver and destination settings in
          Domains.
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
          <div role="status" className="dns-outcome">
            {lastChange && !answer && (
              <>
                <strong>
                  {lastChange.action === "delete"
                    ? "Check for a remaining answer."
                    : "Waiting for a resolver check."}
                </strong>
                {!!expected.length && (
                  <span>Saved target · {expected.join(", ")}</span>
                )}
              </>
            )}
            {answer && (
              <AnswerComparison
                answer={answer}
                expected={expected}
                removed={lastChange?.action === "delete"}
                now={now}
                failed={!!error}
              />
            )}
          </div>
        </>
      )}
    </section>
  );
}

function AnswerComparison({
  answer,
  expected,
  removed,
  now,
  failed,
}: {
  answer: DNSAnswer;
  expected: string[];
  removed: boolean;
  now: number;
  failed: boolean;
}) {
  const state = observation(expected, answer, now);
  const resolved = answer.status === "answer";
  const absent = answer.status === "nxdomain" || answer.status === "nodata";
  const differing =
    state === "Mismatch" || (removed && resolved && state !== "Stale");
  const verdict =
    state === "Stale"
      ? "This answer has expired"
      : removed && absent
        ? "This resolver no longer returns the record"
        : removed && resolved
          ? "This resolver still returns an answer"
          : state === "Observed"
            ? "The DNS answer matches"
            : differing
              ? "The DNS answer differs"
              : absent && expected.length
                ? "No matching answer yet"
                : state;
  return (
    <>
      <h3>{failed ? "Previous check" : verdict}</h3>
      <div className="dns-values">
        {(removed || !!expected.length) && (
          <div>
            Expected
            <strong>{removed ? "No answer" : expected.join(", ")}</strong>
          </div>
        )}
        <div>
          {answer.resolver || "Resolver"} returned
          <strong>
            {resolved ? answer.values?.join(", ") || "No values" : state}
          </strong>
        </div>
      </div>
      <small>
        {(state === "Observed" || differing) && (
          <>
            <Status value={state} /> ·{" "}
          </>
        )}
        Checked {new Date(answer.observedAt).toLocaleString()}
        {resolved && " · " + answer.ttl + " s TTL at lookup"}
      </small>
      {answer.message && <p>{answer.message}</p>}
      {state === "Stale" ? (
        <p>Check again for a current answer.</p>
      ) : differing ? (
        <p>
          Check again after the controller updates and cached answers expire. If
          the difference persists, check the source in Records.
        </p>
      ) : (
        !resolved &&
        !(removed && absent) && (
          <p>Check the source and resolver access, then try again.</p>
        )
      )}
    </>
  );
}
