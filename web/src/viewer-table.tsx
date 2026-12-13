import { Status } from "./components";
import type { ModuleItem } from "./model";
import { RowTable, useRows, type Column, type Facet } from "./resource-table";

// Both hosts supply projected, read-only rows. Only the live host navigates
// to resource workspaces and copies filters into its routing state.
export function ViewerTable({
  items,
  select,
  local = false,
}: {
  items: ModuleItem[];
  select: (item: ModuleItem) => void;
  local?: boolean;
}) {
  const fields = Array.from(
    new Set(items.flatMap((item) => Object.keys(item.fields ?? {}))),
  ).sort();
  const columns: Column<ModuleItem>[] = [
    {
      key: "name",
      label: "Resource",
      value: (row) => row.name,
      render: (row) => (
        <div className="name-cell">
          <div>
            <button
              className="resource-name"
              data-resource-id={JSON.stringify([
                "module",
                row.namespace,
                row.kind,
                row.name,
                row.uid || "",
              ])}
              onClick={() => select(row)}
            >
              {row.name}
            </button>
            <small>{row.namespace}</small>
          </div>
        </div>
      ),
    },
    {
      key: "kind",
      label: "Kind",
      value: (row) => row.kind,
      render: (row) => <span className="resource-kind">{row.kind}</span>,
    },
    {
      key: "status",
      label: "Status",
      value: (row) => row.status,
      render: (row) => <Status value={row.status} />,
    },
  ];
  // Wide mixed-kind views retain the compact detail summary. All projected
  // fields remain searchable and are available in resource details.
  if (
    fields.length &&
    fields.length <= 5 &&
    !fields.some((label) => /^(resource|kind|status|namespace)$/i.test(label))
  ) {
    for (const label of fields)
      columns.push({
        key: "field-" + label,
        label,
        value: (row) =>
          row.fields && Object.hasOwn(row.fields, label)
            ? row.fields[label]
            : undefined,
      });
  } else {
    columns.push({
      key: "detail",
      label: "Detail",
      value: (row) => row.detail,
    });
  }
  const facets: Facet<ModuleItem>[] = [
    {
      key: "kind",
      label: "Filter kind",
      all: "All kinds",
      value: (row) => row.kind,
    },
    {
      key: "status",
      label: "Filter status",
      all: "All statuses",
      value: (row) => row.status,
    },
  ];
  const view = useRows({
    name: "resources",
    columns,
    rows: items,
    facets,
    groups: [
      {
        key: "namespace",
        label: "Namespace",
        all: "All namespaces",
        value: (row) => row.namespace,
      },
      ...facets,
    ],
    extra: (row) => [
      row.namespace,
      row.detail,
      ...Object.values(row.fields || {}),
    ],
    share: !local,
    sharePage: !local,
    searchLabel: "Search resources",
    placeholder: "Search resources…",
  });
  return (
    <section className="panel">
      <RowTable
        view={view}
        rowKey={(row) =>
          JSON.stringify([row.namespace, row.kind, row.name, row.uid])
        }
        empty="No resources visible in this scope."
      />
    </section>
  );
}
