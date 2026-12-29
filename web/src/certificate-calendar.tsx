import { shiftDay, zoneFor } from "./certificate-health-model";
import {
  CalendarDays,
  ChevronLeft,
  ChevronRight,
  Clock3,
  Download,
  SlidersHorizontal,
  RefreshCw,
} from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { Certificate } from "./api/generated";
import {
  certificateLink,
  certificateParams,
  certificateURL,
  downloadCertificateFile,
  ownerLabel,
  renewalStatus,
  timestamp,
} from "./certificate-navigation";
import { Status } from "./components";

const eventCount = (count: number) =>
  count + (count === 1 ? " event" : " events");

type Entry = {
  certificate: Certificate;
  kind: "Renewal" | "Expiry";
  instant: string;
  day: string;
};
const weekday = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];
const dayLabel = new Intl.DateTimeFormat(undefined, {
  dateStyle: "full",
  timeZone: "UTC",
});
const monthLabel = new Intl.DateTimeFormat(undefined, {
  month: "long",
  year: "numeric",
  timeZone: "UTC",
});
const dayDate = (key: string) => new Date(key + "T00:00:00Z");
const asDay = (value: Date) => value.toISOString().slice(0, 10);
const monthStart = (key: string) => key.slice(0, 7) + "-01";
const shiftMonth = (key: string, offset: number) => {
  const date = dayDate(monthStart(key));
  date.setUTCMonth(date.getUTCMonth() + offset);
  return asDay(date);
};
const validDay = (key: string) =>
  /^\d{4}-\d{2}-\d{2}$/.test(key) &&
  Number.isFinite(dayDate(key).getTime()) &&
  asDay(dayDate(key)) === key;
const clock = (value: string, zone: string) =>
  new Intl.DateTimeFormat(undefined, {
    hour: "2-digit",
    minute: "2-digit",
    timeZone: zone,
  }).format(new Date(value));

const dayFormatter = (zone: string) =>
  new Intl.DateTimeFormat("en-CA", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    timeZone: zone,
  });

function calendarDay(value: string | Date, format: Intl.DateTimeFormat) {
  const parts = format.formatToParts(new Date(value));
  return ["year", "month", "day"]
    .map((part) => parts.find((p) => p.type === part)?.value)
    .join("-");
}

function calendarEntries(
  rows: Certificate[],
  format: Intl.DateTimeFormat,
  kind: string,
): Entry[] {
  return rows
    .flatMap((certificate) => {
      const entries: Entry[] = [];
      if (
        certificate.renewalTime &&
        Number.isFinite(timestamp(certificate.renewalTime)) &&
        kind !== "Expiry"
      )
        entries.push({
          certificate,
          kind: "Renewal",
          instant: certificate.renewalTime,
          day: calendarDay(certificate.renewalTime, format),
        });
      if (
        certificate.notAfter &&
        Number.isFinite(timestamp(certificate.notAfter)) &&
        kind !== "Renewal"
      )
        entries.push({
          certificate,
          kind: "Expiry",
          instant: certificate.notAfter,
          day: calendarDay(certificate.notAfter, format),
        });
      return entries;
    })
    .sort(
      (a, b) =>
        timestamp(a.instant) - timestamp(b.instant) ||
        a.certificate.namespace.localeCompare(b.certificate.namespace) ||
        a.certificate.name.localeCompare(b.certificate.name) ||
        a.kind.localeCompare(b.kind),
    );
}

const icsText = (value: string) =>
  value
    .replaceAll("\\", "\\\\")
    .replace(/\r\n|[\r\n]/g, "\\n")
    .replaceAll(",", "\\,")
    .replaceAll(";", "\\;");
const icsDate = (value: string | Date) =>
  new Date(value)
    .toISOString()
    .replace(/[-:]/g, "")
    .replace(/\.\d{3}/, "");
function foldLine(value: string) {
  let line = "";
  let size = 0;
  const encoder = new TextEncoder();
  for (const character of value) {
    const length = encoder.encode(character).length;
    if (size + length > 75) {
      line += "\r\n ";
      size = 1;
    }
    line += character;
    size += length;
  }
  return line;
}

function exportCalendar(entries: Entry[]) {
  const stamp = icsDate(new Date());
  const lines = [
    "BEGIN:VCALENDAR",
    "VERSION:2.0",
    "PRODID:-//Cluster Desk//Certificate renewals//EN",
    "CALSCALE:GREGORIAN",
    ...entries.flatMap(({ certificate: c, kind, instant }) => [
      "BEGIN:VEVENT",
      "UID:" +
        icsText(
          (c.uid || c.namespace + "/" + c.name) +
            "-" +
            kind.toLowerCase() +
            "@cluster-desk",
        ),
      "SEQUENCE:" + (c.revision || 0),
      "DTSTAMP:" + stamp,
      "DTSTART:" + icsDate(instant),
      "SUMMARY:" +
        icsText(kind + (kind === "Renewal" ? " target" : "") + ": " + c.name),
      "DESCRIPTION:" +
        icsText(
          "Namespace: " + c.namespace + ". Snapshot of cert-manager status.",
        ),
      "END:VEVENT",
    ]),
    "END:VCALENDAR",
  ];
  downloadCertificateFile(
    "certificate-renewals.ics",
    "text/calendar;charset=utf-8",
    lines.map(foldLine).join("\r\n") + "\r\n",
  );
}

function EntryList({
  entries,
  zone,
  grouped = false,
}: {
  entries: Entry[];
  zone: string;
  grouped?: boolean;
}) {
  if (!entries.length)
    return <p className="certificate-muted">No events in this view.</p>;
  return (
    <ul className="certificate-agenda">
      {entries.map(({ certificate: c, kind, instant, day }, index) => {
        const Icon = kind === "Renewal" ? RefreshCw : Clock3;
        return (
          <li key={[c.namespace, c.name, kind].join("/")}>
            {grouped && day !== entries[index - 1]?.day && (
              <h4>{dayLabel.format(dayDate(day))}</h4>
            )}
            <div className="certificate-agenda-entry">
              <Icon
                size={16}
                aria-hidden
                className={kind === "Expiry" ? "certificate-expiry-icon" : ""}
              />
              <div>
                <a
                  href={certificateLink(
                    c.namespace,
                    c.name,
                    kind === "Renewal" ? "issuance" : "",
                  )}
                >
                  {c.name}
                </a>
                <small>
                  {c.namespace} · {kind === "Renewal" ? "Renewal target" : kind}{" "}
                  ·{" "}
                  <time
                    title={new Date(instant).toISOString()}
                    dateTime={instant}
                  >
                    {clock(instant, zone)}
                  </time>
                </small>
                {kind === "Renewal" && c.renewal !== "scheduled" && (
                  <Status value={renewalStatus[c.renewal]} />
                )}
              </div>
            </div>
          </li>
        );
      })}
    </ul>
  );
}

export function CertificateCalendar({
  rows,
  partial,
}: {
  rows: Certificate[];
  partial: boolean;
}) {
  const p = certificateParams();
  const zone = zoneFor(p);
  const formatDay = dayFormatter(zone);
  const today = calendarDay(new Date(), formatDay);
  const initial = p.get("day") || "";
  const selected = validDay(initial) ? initial : today;
  const start = monthStart(selected);
  const stop = shiftMonth(start, 1);
  const agenda =
    p.get("calendar") === "agenda" ||
    (!p.has("calendar") &&
      !p.has("day") &&
      window.matchMedia("(max-width: 620px)").matches);
  const autoRange = agenda && !p.has("day") && !p.has("from") && !p.has("to");
  const rangeStart = p.get("from") || (autoRange ? today : "");
  const rangeEnd = p.get("to") || (autoRange ? shiftDay(today, 29) : "");
  const [showFilters, setShowFilters] = useState(false);
  const [expanded, expand] = useState(false);
  const focusDay = useRef<string | undefined>(undefined);
  const dayNodes = useRef(new Map<string, HTMLButtonElement>());
  useEffect(() => {
    if (focusDay.current) dayNodes.current.get(focusDay.current)?.focus();
    focusDay.current = undefined;
  }, [selected]);
  useEffect(() => expand(false), [selected, rangeStart, rangeEnd, agenda]);

  function change(values: Record<string, string>) {
    const next = certificateParams();
    for (const [name, value] of Object.entries(values)) {
      if (value) next.set(name, value);
      else next.delete(name);
    }
    location.hash = certificateURL(next);
  }

  const issuer = (c: Certificate) =>
    c.issuer.name &&
    (c.issuer.kind === "ClusterIssuer"
      ? c.issuer.name + " · ClusterIssuer"
      : c.issuer.name + " · " + c.namespace);
  const filters = [
    {
      name: "event",
      label: "Event type",
      all: "All events",
      options: ["Renewal", "Expiry"],
    },
    {
      name: "calendarIssuer",
      label: "Issuer",
      all: "All issuers",
      options: [...new Set(rows.map(issuer).filter(Boolean))].sort(),
    },
    {
      name: "calendarOwner",
      label: "Management source",
      all: "All sources",
      options: [...new Set(rows.map(ownerLabel))].sort(),
    },
    {
      name: "calendarStatus",
      label: "Renewal status",
      all: "All renewal statuses",
      options: Object.values(renewalStatus),
    },
  ];
  const filterCount = filters.filter(({ name }) => p.has(name)).length;
  const filtered = rows.filter(
    (c) =>
      (!p.get("calendarIssuer") || p.get("calendarIssuer") === issuer(c)) &&
      (!p.get("calendarOwner") || p.get("calendarOwner") === ownerLabel(c)) &&
      (!p.get("calendarStatus") ||
        p.get("calendarStatus") === renewalStatus[c.renewal]),
  );
  const events = calendarEntries(filtered, formatDay, p.get("event") || "");
  const visible = events.filter(
    (entry) =>
      entry.day >= (agenda && validDay(rangeStart) ? rangeStart : start) &&
      (agenda && validDay(rangeEnd) ? entry.day <= rangeEnd : entry.day < stop),
  );
  const upcoming =
    events.find(
      (e) =>
        timestamp(e.instant) >= Date.now() &&
        e.day >= (agenda && validDay(rangeStart) ? rangeStart : selected),
    ) || events.find((e) => timestamp(e.instant) >= Date.now());
  const reversed =
    agenda &&
    validDay(rangeStart) &&
    validDay(rangeEnd) &&
    rangeStart > rangeEnd;
  const selectedEntries = visible.filter((entry) => entry.day === selected);
  const laterEntries = visible
    .filter((entry) => entry.day > selected)
    .slice(0, 4);
  const shown = agenda ? visible : selectedEntries;
  const byDay = new Map<string, Entry[]>();
  for (const entry of visible) {
    const day = byDay.get(entry.day);
    if (day) day.push(entry);
    else byDay.set(entry.day, [entry]);
  }
  const offset = (dayDate(start).getUTCDay() + 6) % 7;
  const count = Number(shiftDay(stop, -1).slice(8));
  const grid = Array.from(
    { length: Math.ceil((offset + count) / 7) * 7 },
    (_, i) => shiftDay(start, i - offset),
  );

  return (
    <>
      <section
        className="panel certificate-calendar-tools"
        aria-label="Renewal calendar controls"
      >
        {upcoming && (
          <a
            className="cert-phone-next"
            href={certificateLink(
              upcoming.certificate.namespace,
              upcoming.certificate.name,
            )}
          >
            {upcoming.kind} · {upcoming.certificate.name} · {upcoming.day}{" "}
            {clock(upcoming.instant, zone)} {zone}
          </a>
        )}
        <div className="toolbar">
          <div
            className="certificate-calendar-mode"
            aria-label="Calendar view"
            role="group"
          >
            <button
              type="button"
              aria-pressed={!agenda}
              onClick={() => change({ calendar: "month", day: selected })}
            >
              <CalendarDays size={15} aria-hidden /> Month
            </button>
            <button
              type="button"
              aria-pressed={agenda}
              onClick={() => change({ calendar: "agenda" })}
            >
              Agenda
            </button>
          </div>
          <button
            type="button"
            className="certificate-filter-toggle"
            aria-expanded={showFilters}
            aria-controls="calendar-options"
            onClick={() => setShowFilters((v) => !v)}
          >
            <SlidersHorizontal size={15} aria-hidden /> Filters
            {filterCount ? " (" + filterCount + ")" : ""}
          </button>
          <div
            id="calendar-options"
            className={
              "certificate-calendar-options" + (showFilters ? " is-open" : "")
            }
          >
            <label className="certificate-control">
              <span>Time zone</span>
              <select
                aria-label="Time zone"
                value={p.get("zone") === "local" ? "local" : "utc"}
                onChange={(e) =>
                  change({ zone: e.target.value === "local" ? "local" : "" })
                }
              >
                <option value="utc">UTC</option>
                <option value="local">
                  Local ({Intl.DateTimeFormat().resolvedOptions().timeZone})
                </option>
              </select>
            </label>
            {filters.map(({ name, label, all, options }) => {
              const value = p.get(name) || "";
              const choices =
                value && !options.includes(value)
                  ? [...options, value]
                  : options;
              return (
                <label key={name} className="certificate-control">
                  <span>{label}</span>
                  <select
                    aria-label={label}
                    value={value}
                    onChange={(e) => change({ [name]: e.target.value })}
                  >
                    <option value="">{all}</option>
                    {choices.map((option) => (
                      <option key={option}>{option}</option>
                    ))}
                  </select>
                </label>
              );
            })}
          </div>
          <button
            type="button"
            disabled={!upcoming}
            onClick={() => {
              if (!upcoming) return;
              focusDay.current = upcoming.day;
              change({
                day: upcoming.day,
                calendar: agenda ? "agenda" : "month",
                from: agenda ? upcoming.day : "",
                to: agenda ? shiftDay(upcoming.day, 29) : "",
              });
            }}
          >
            Next event
          </button>
          <button
            type="button"
            disabled={!visible.length}
            aria-describedby={!visible.length ? "calendar-empty" : undefined}
            onClick={() => exportCalendar(visible)}
          >
            <Download size={15} aria-hidden /> Download calendar snapshot
          </button>
        </div>
        <p className="certificate-muted">
          {!visible.length && (
            <span id="calendar-empty">
              Download unavailable.{" "}
              {reversed
                ? "Correct the date range."
                : "No dated events match this range and its filters."}{" "}
            </span>
          )}
          {!upcoming && "No upcoming dated event matches these filters. "}
          Dates in {zone}. Renewal times are cert-manager targets. The download
          is a snapshot of this view.
          {partial && " Inventory coverage is incomplete."}
        </p>
      </section>
      <div
        className={agenda ? "certificate-stack" : "certificate-calendar-layout"}
      >
        {!agenda && (
          <section
            className="panel certificate-month"
            aria-label={monthLabel.format(dayDate(start))}
          >
            <header>
              <h2>{monthLabel.format(dayDate(start))}</h2>
              <div className="certificate-calendar-mode">
                <button
                  type="button"
                  aria-label="Previous month"
                  onClick={() => change({ day: shiftMonth(start, -1) })}
                >
                  <ChevronLeft size={16} aria-hidden />
                </button>
                <button type="button" onClick={() => change({ day: today })}>
                  Today
                </button>
                <button
                  type="button"
                  aria-label="Next month"
                  onClick={() => change({ day: stop })}
                >
                  <ChevronRight size={16} aria-hidden />
                </button>
                <input
                  type="date"
                  aria-label="Calendar date"
                  value={selected}
                  onChange={(e) => {
                    if (validDay(e.target.value))
                      change({ day: e.target.value });
                  }}
                />
              </div>
            </header>
            <div className="certificate-month-grid">
              {weekday.map((day) => (
                <span key={day} className="certificate-weekday">
                  {day}
                </span>
              ))}
              {grid.map((key) => {
                const entries = byDay.get(key) ?? [];
                if (key < start || key >= stop)
                  return (
                    <div
                      key={key}
                      className="certificate-day outside"
                      aria-hidden
                    >
                      {Number(key.slice(8))}
                    </div>
                  );
                return (
                  <button
                    key={key}
                    type="button"
                    className="certificate-day"
                    ref={(node) => {
                      if (node) dayNodes.current.set(key, node);
                      else dayNodes.current.delete(key);
                    }}
                    aria-pressed={key === selected}
                    aria-current={key === today ? "date" : undefined}
                    aria-label={
                      dayLabel.format(dayDate(key)) +
                      ", " +
                      eventCount(entries.length)
                    }
                    onClick={() => change({ day: key })}
                    onKeyDown={(e) => {
                      const offsets: Record<string, number> = {
                        ArrowLeft: -1,
                        ArrowRight: 1,
                        ArrowUp: -7,
                        ArrowDown: 7,
                      };
                      if (!(e.key in offsets)) return;
                      e.preventDefault();
                      focusDay.current = shiftDay(key, offsets[e.key]);
                      change({ day: focusDay.current });
                    }}
                  >
                    <strong>{Number(key.slice(8))}</strong>
                    {entries.slice(0, 2).map(({ certificate: c, kind }) => (
                      <span
                        key={c.namespace + "/" + c.name + "/" + kind}
                        className={"certificate-mark " + kind.toLowerCase()}
                      >
                        {c.name}
                      </span>
                    ))}
                    {entries.length > 2 && <small>+{entries.length - 2}</small>}
                  </button>
                );
              })}
            </div>
            <footer>
              <span className="certificate-mark renewal">Renewal</span>
              <span className="certificate-mark expiry">Expiry</span>
              <span>{eventCount(visible.length)} this month</span>
            </footer>
          </section>
        )}
        <div className="certificate-stack">
          <section
            className="panel certificate-panel"
            aria-label={agenda ? "Renewal agenda" : "Selected day"}
          >
            <h2>
              {agenda ? "Renewal agenda" : dayLabel.format(dayDate(selected))}
            </h2>
            {agenda && (
              <div className="certificate-calendar-mode">
                <label className="certificate-control">
                  <span>From</span>
                  <input
                    type="date"
                    value={rangeStart || start}
                    onChange={(e) =>
                      change({
                        calendar: "agenda",
                        from: e.target.value,
                        to: rangeEnd || shiftDay(stop, -1),
                      })
                    }
                  />
                </label>
                <label className="certificate-control">
                  <span>Through</span>
                  <input
                    type="date"
                    value={rangeEnd || shiftDay(stop, -1)}
                    onChange={(e) =>
                      change({
                        calendar: "agenda",
                        to: e.target.value,
                        from: rangeStart || start,
                      })
                    }
                  />
                </label>
              </div>
            )}
            {agenda && (
              <div
                className="cert-range"
                role="group"
                aria-label="Agenda window"
              >
                {[7, 30, 90].map((n) => {
                  const from = validDay(rangeStart)
                      ? rangeStart
                      : selected === today
                        ? today
                        : start,
                    to = shiftDay(from, n - 1);
                  return (
                    <button
                      key={n}
                      type="button"
                      aria-pressed={rangeStart === from && rangeEnd === to}
                      onClick={() =>
                        change({ calendar: "agenda", day: from, from, to })
                      }
                    >
                      {n} days
                    </button>
                  );
                })}
              </div>
            )}
            {reversed ? (
              <p role="alert">Choose an end date on or after the start date.</p>
            ) : (
              <>
                <p role="status" className="certificate-muted">
                  {eventCount(shown.length)} · {zone}
                </p>
                <EntryList
                  entries={expanded ? shown : shown.slice(0, 20)}
                  zone={zone}
                  grouped={agenda}
                />
                {shown.length > 20 && (
                  <button
                    type="button"
                    aria-expanded={expanded}
                    onClick={() => expand(!expanded)}
                  >
                    {expanded
                      ? "Show first 20 events"
                      : "Show all " + shown.length + " events"}
                  </button>
                )}
              </>
            )}
          </section>
          {!agenda && laterEntries.length > 0 && (
            <section className="panel certificate-panel">
              <h2>Later this month</h2>
              <EntryList entries={laterEntries} zone={zone} grouped />
            </section>
          )}
          <section className="panel certificate-panel">
            <h2>Renewal status</h2>
            <ul className="certificate-plain-list">
              {(["due", "renewing", "retrying", "unknown"] as const).map(
                (state) => (
                  <li key={state}>
                    {renewalStatus[state]}{" "}
                    <strong>
                      {filtered.filter((c) => c.renewal === state).length}
                    </strong>
                  </li>
                ),
              )}
              <li>
                Expired{" "}
                <strong>
                  {
                    filtered.filter((c) => timestamp(c.notAfter) <= Date.now())
                      .length
                  }
                </strong>
              </li>
              <li>
                Pending first issuance{" "}
                <strong>
                  {
                    filtered.filter(
                      (c) => c.status === "pending" && !c.notAfter,
                    ).length
                  }
                </strong>
              </li>
            </ul>
          </section>
        </div>
      </div>
    </>
  );
}
