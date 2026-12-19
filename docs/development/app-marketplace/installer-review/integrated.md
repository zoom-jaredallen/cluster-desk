# Guided Marketplace installer review

19 December 2026 · Cluster Desk `2dca2e3` · [Decision](decision.md) · [Browser results](qualification.md)

## What ships in the branch

The app suggests a release name and namespace. The operator reviews access and storage in the form. An approved resource policy can offer a choice of volume sizes and storage classes and generate credentials. Review resources shows the target, names and retention before any write. Create resources uses a single-use ticket. The installer rechecks the resulting identities before enabling installation. A failed second creation leaves the first resource visible for the next review.

Edit Helm values opens two synchronized views of the same draft. A successful plan supplies the complete override file, including protected settings. Before verification, the editor identifies the smaller set of mapped settings. Editing supported YAML paths updates the form and vice versa. Applying edits returns to planning. Changing protected data, inventing a new setting or referencing a replaced volume blocks submission. The server rebuilds the install input from validated answers. Comments and formatting stay in the editor. Manifest preview remains a read-only excerpt.

A profile can expose a bounded replica input when the exact values have a verified render. Storage-backed singletons keep one replica. A locked profile can display its values without an edit action. An administrator must issue a signed grant for each allowed variant or resource policy. Existing grants continue to use pre-existing resources.

## Impeccable and Keynote review

The first independent product assessment scored 30/40. The detector reported zero automated findings across four TSX files and one stylesheet. The reviewers caught a misleading dark capture, an unexplained disabled editor, and a Grafana example with Jellyfin content. The capture now switches the browser color scheme and checks the computed theme. The form explains how to unlock the editor. The Grafana example uses its own website and theme setting.

The main question at confirmation is simple. What will I keep if I stop here? The flow answers it before creating anything. The strongest part of the advanced view is that a YAML correction immediately changes the matching control. The weak point is that a signed profile may expose very little to edit. Make the allowed controls clear and keep locked values visible. Never offer an action that silently drops an edit.

[Storage on mobile](evidence/integrated-storage.png) · [Advanced on desktop](evidence/integrated-editor.png) · [Advanced on mobile](evidence/integrated-mobile.png)

The screenshots use synthetic browser fixtures. The tests exercise 12 widths from 320 to 5120 pixels, both color schemes at 390 and 1440 pixels, locked paths, invalid input, partial resource failure, an interrupted installation response, and the illustrated home screen. The replica exercise uses a stateless fixture with one to three replicas. This does not establish a multi-replica lab result.

## Local checks

OpenAPI generation check, Go suite, TypeScript build, 46 web unit tests and 27 focused browser tests passed. The browser run included 1,008 mounted palette checks. A separate axe run passed for the Jellyfin and Grafana captures in both themes. Keyboard checks and automated scans leave manual assistive technology evaluation open. The entire browser suite and release pipeline were outside this run.
