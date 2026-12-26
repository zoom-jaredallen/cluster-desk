import { test } from "node:test";
import assert from "node:assert/strict";
import {
  formatManifest,
  initialDraft,
  manifest,
  parseManifest,
} from "../src/image-deployment.ts";
const draft = {
  ...initialDraft("garden"),
  image: "lab.invalid/tools/notes@sha256:" + "1".repeat(64),
  name: "notes",
  replicas: 2,
  ports: [8080],
  servicePort: 80,
  targetPort: 8080,
  workersOnly: true,
  tolerations: [
    {
      key: "example.com/pool",
      operator: "Equal",
      value: "fast",
      effect: "NoSchedule",
    },
  ],
  environment: [
    { name: "SETTINGS", kind: "ConfigMap", source: "settings", key: "config" },
  ],
  mounts: [{ claim: "data", mountPath: "/data", readOnly: false }],
  readiness: {
    path: "/health",
    port: 8080,
    initialDelaySeconds: 1,
    periodSeconds: 5,
  },
};
test("image-deployment YAML round trip, stable formatting and typed editing", () => {
  const text = manifest(draft);
  assert.match(text, /kind: Service/);
  const commented = formatManifest("# keep this note\n" + text, draft);
  assert.match(commented, /# keep this note/);
  assert.equal(manifest(parseManifest(commented, draft)), text);
  assert.equal(manifest(parseManifest(text, draft)), text);
  assert.equal(
    parseManifest(text.replace("replicas: 2", "replicas: 4"), draft).replicas,
    4,
  );
  for (const changed of [
    text.replace("operator: Equal", "operator: Exists"),
    text.replace("cpu: 100m", "cpu: {}"),
    text.replace("replicas: 2", "replicas: 2\n  replicas: 3"),
    text.replace(
      "automountServiceAccountToken: false",
      "automountServiceAccountToken: true",
    ),
    text.replace("ClusterIP", "LoadBalancer"),
    text.replace("namespace: garden", "namespace: other"),
    text.replace("name: main", "name: main\n          privileged: true"),
    text + "---\nkind: Secret\n",
    text.replace("replicas: 2", 'replicas: "2"'),
  ])
    assert.throws(() => parseManifest(changed, draft));
});
