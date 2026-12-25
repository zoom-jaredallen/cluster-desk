import { applicationName } from "./brand";
import type { Certificate } from "./api/generated";
import { CertificateTime } from "./certificate-investigation";
import { certificateLink, timestamp } from "./certificate-navigation";
import { useCertificateHealth } from "./certificate-health";
import { RowTable, useRows } from "./resource-table";
import { useActivityHistory } from "./activity-history";

type Event = {
  id: string;
  c: Certificate;
  when: string;
  source: string;
  description: string;
};
export function CertificateEvents({
  namespace,
  items,
  revision,
  now,
}: {
  namespace: string;
  items: Certificate[];
  revision: number;
  now: number;
}) {
  const { observed } = useCertificateHealth();
  const activity = useActivityHistory("certificates", revision, namespace);
  const rows: Event[] = [],
    visible = new Map(items.filter((c) => c.uid).map((c) => [c.uid, c]));
  for (const c of items) {
    const id = c.namespace + "/" + c.name;
    for (const condition of c.conditions || [])
      if (condition.lastTransitionTime)
        rows.push({
          id: id + "/" + condition.type,
          when: condition.lastTransitionTime,
          c,
          source: "Controller",
          description:
            condition.type +
            " · " +
            condition.status +
            (condition.reason ? " · " + condition.reason : "") +
            (condition.current ? "" : " · Earlier or unknown generation"),
        });
    if (c.lastFailureTime)
      rows.push({
        id: id + "/failure",
        when: c.lastFailureTime,
        c,
        source: "Controller",
        description: "Last reported issuance failure",
      });
    const check = observed(c, now);
    if (check)
      rows.push({
        id: id + "/delivery",
        when: new Date(check.at).toISOString(),
        c,
        source: "This tab",
        description: "Delivery · " + check.state,
      });
  }
  for (const entry of activity.items || []) {
    const c = visible.get(entry.certificateUID);
    if (!c || entry.namespace !== c.namespace || entry.resource !== c.name)
      continue;
    const action = entry.action
      .split("/pki/")
      .pop()!
      .replace("certificates/{name}/", "")
      .replaceAll("/", " · ");
    rows.push({
      id: "activity/" + entry.requestId,
      when: entry.time,
      c,
      source: "Cluster Desk",
      description: action + " · HTTP " + entry.status + " · " + entry.actor,
    });
  }
  const table = useRows<Event>({
    name: "Certificate history",
    rows,
    initialOrder: "time:desc",
    initialSize: 25,
    share: true,
    sharePage: true,
    queryPrefix: "history",
    facets: [
      {
        key: "source",
        label: "Event source",
        all: "All sources",
        value: (e) => e.source,
      },
    ],
    columns: [
      {
        key: "time",
        label: "Time",
        value: (e) => e.when,
        sort: (e) => timestamp(e.when),
        render: (e) => <CertificateTime value={e.when} />,
      },
      {
        key: "certificate",
        label: "Certificate",
        value: (e) => e.c.name,
        render: (e) => (
          <>
            <a href={certificateLink(e.c.namespace, e.c.name, "history")}>
              {e.c.name}
            </a>
            <small>{e.c.namespace}</small>
          </>
        ),
      },
      { key: "source", label: "Source", value: (e) => e.source },
      { key: "event", label: "Event", value: (e) => e.description },
    ],
    extra: (e) => [e.c.namespace],
  });
  return (
    <section className="panel certificates-directory">
      <div className="certificate-panel">
        <h2>Certificate history</h2>
        <p>
          Latest controller transitions, recent checks in this tab and retained
          {applicationName()} actions for visible certificates. Open a certificate for
          request and event details. Earlier transitions and deleted resources
          may be absent.
        </p>
        {activity.error && (
          <p role="status">
            {applicationName()} activity is unavailable. Showing the other sources.
          </p>
        )}
      </div>
      <RowTable
        view={table}
        rowKey={(e) => e.id}
        empty={
          activity.busy ? "Loading activity…" : "No dated events in this scope."
        }
      />
      {activity.more}
    </section>
  );
}
