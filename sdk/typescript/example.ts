import { defineViewer } from "./index.ts";

export const widgets = defineViewer({
  name: "lab-widgets",
  version: "1.0.0",
  resources: [
    {
      group: "example.org",
      version: "v1",
      resource: "widgets",
      kind: "Widget",
      columns: { Phase: "status.phase" },
    },
  ],
});
