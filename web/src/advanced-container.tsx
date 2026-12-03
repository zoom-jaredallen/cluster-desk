const examples = {
  "Environment references": {
    container: {
      env: [
        {
          name: "MODE",
          valueFrom: { configMapKeyRef: { name: "settings", key: "mode" } },
        },
        {
          name: "APP_KEY",
          valueFrom: { secretKeyRef: { name: "credentials", key: "key" } },
        },
      ],
    },
  },
  "HTTP readiness": {
    container: {
      readinessProbe: {
        httpGet: { path: "/ready", port: 8080 },
        periodSeconds: 10,
      },
    },
  },
  "Resource requests": {
    container: {
      resources: {
        requests: { cpu: "25m", memory: "32Mi" },
        limits: { memory: "128Mi" },
      },
    },
  },
  "Persistent volume": {
    volumes: [
      { name: "data", persistentVolumeClaim: { claimName: "existing-claim" } },
    ],
    container: { volumeMounts: [{ name: "data", mountPath: "/data" }] },
  },
  Sidecar: {
    sidecars: [
      { name: "helper", image: "busybox:1.36", command: ["sleep", "3600"] },
    ],
  },
};
export function AdvancedContainer({
  value,
  change,
  required = false,
}: {
  value: string;
  change: (v: string) => void;
  required?: boolean;
}) {
  return (
    <details open={required || undefined}>
      <summary>Advanced container settings</summary>
      <div className="work-form">
        <p>
          Insert a starting example or combine fields in JSON. Use references
          for sensitive values. Supplied container fields replace the
          corresponding fields in full. Volumes and sidecars are appended by new
          name.
        </p>
        <label>
          Example
          <select
            aria-label="Example"
            value=""
            disabled={!!value}
            onChange={(e) =>
              change(
                JSON.stringify(
                  examples[e.target.value as keyof typeof examples],
                  null,
                  2,
                ),
              )
            }
          >
            <option value="">Choose an example</option>
            {Object.keys(examples).map((k) => (
              <option key={k}>{k}</option>
            ))}
          </select>
        </label>
        <label>
          Container settings JSON
          <textarea
            spellCheck={false}
            autoComplete="off"
            required={required}
            rows={12}
            value={value}
            onChange={(e) => {
              const raw = e.target.value;
              try {
                if (raw) JSON.parse(raw);
                e.target.setCustomValidity("");
              } catch {
                e.target.setCustomValidity("Enter valid JSON.");
              }
              change(raw);
            }}
          />
        </label>
        <small>
          Also supports command, args, ports, envFrom, startup and liveness
          probes, ConfigMap and Secret volumes, emptyDir and imagePullSecrets.
          Clear the editor to choose another example.
        </small>
      </div>
    </details>
  );
}
