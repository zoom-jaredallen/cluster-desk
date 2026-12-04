import { useState } from "react";
import type { SGHistory } from "./api/generated";
import { Drawer } from "./components";
import { RowTable, useRows } from "./resource-table";

export function GroupHistory({ entries }: { entries: SGHistory[] }) {
  const [selected, show] = useState<SGHistory>();
  const time = (e: SGHistory) => new Date(e.at * 1000).toLocaleString();
  const action = (e: SGHistory) =>
    ({ save: "Saved", rollback: "Restored", rollout: "Rollout" })[
      e.operation
    ] || e.operation;
  const view = useRows({
    name: "Security group history",
    rows: entries,
    initialOrder: "time:desc",
    placeholder: "Search groups, people or changes",
    extra: (e) => [e.detail],
    facets: [
      {
        key: "action",
        label: "Filter action",
        all: "All actions",
        value: action,
      },
      {
        key: "actor",
        label: "Filter actor",
        all: "All people",
        value: (e) => e.actor,
      },
    ],
    columns: [
      { key: "time", label: "When", value: time, sort: (e) => e.at },
      { key: "action", label: "Action", value: action },
      {
        key: "subject",
        label: "Group or rollout",
        value: (e) => e.subject,
        render: (e) => (
          <button className="text" onClick={() => show(e)}>
            {e.subject}
          </button>
        ),
      },
      { key: "actor", label: "Changed by", value: (e) => e.actor },
    ],
  });
  return (
    <>
      <p>
        Recent library edits and rollout results across namespaces. Select an
        entry to inspect the change.
      </p>
      <div className="panel">
        <RowTable
          view={view}
          rowKey={(e) => String(entries.indexOf(e))}
          empty="No recorded security group changes."
        />
      </div>
      {selected && (
        <Drawer title={selected.subject} onClose={() => show(undefined)}>
          <div className="sg-stack">
            <p>
              {action(selected)} · {selected.actor} · {time(selected)}
            </p>
            <h3>Change details</h3>
            <div className="sg-history-lines">
              {selected.detail.split("\n").map((line, i) => (
                <p key={i}>{line}</p>
              ))}
            </div>
          </div>
        </Drawer>
      )}
    </>
  );
}
