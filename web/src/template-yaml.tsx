import { useState } from "react";
import { FileCode2 } from "lucide-react";
import type { VM } from "./model";
import type { TemplateDocument, TemplatePreview } from "./api/generated";
import "./template-yaml.css";

export function TemplateYAML({
  vm,
  writable,
  notify,
}: {
  vm: VM;
  writable: boolean;
  notify: (message: string) => void;
}) {
  const [original, setOriginal] = useState<TemplateDocument>();
  const [text, setText] = useState("");
  const [preview, setPreview] = useState<TemplatePreview>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const editable = writable && vm.status === "Stopped";
  const dirty = !!original && text !== original.document;
  function close() {
    if (dirty && !confirm("Discard unsaved template changes?")) return;
    setOriginal(undefined);
    setPreview(undefined);
    setText("");
    setError("");
  }
  async function request(method: "GET" | "POST" | "PATCH") {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      const response = await fetch(
        "/api/v1/namespaces/" +
          encodeURIComponent(vm.namespace) +
          "/vms/" +
          encodeURIComponent(vm.name) +
          "/template-yaml",
        {
          method,
          headers: {
            "X-ClusterDesk-VM-UID": vm.uid,
            ...(method !== "GET" && {
              "X-ClusterDesk-Request": "1",
              "Content-Type": "application/json",
            }),
          },
          body:
            method === "GET"
              ? undefined
              : JSON.stringify({
                  resourceVersion: original?.resourceVersion,
                  document: text,
                  review: method === "PATCH" ? preview?.review : undefined,
                }),
        },
      );
      if (!response.ok) {
        const info = await response.json().catch(() => ({}));
        throw Error(
          info.message || "Template request failed (" + response.status + ")",
        );
      }
      if (method === "GET") {
        const data: TemplateDocument = await response.json();
        setOriginal(data);
        setText(data.document);
      } else if (method === "POST") {
        setPreview(await response.json());
      } else {
        setPreview(undefined);
        setOriginal(undefined);
        setText("");
        notify(
          "Template saved for " +
            vm.name +
            ". Changes take effect on the next start.",
        );
      }
    } catch (e) {
      setPreview(undefined);
      setError(e instanceof Error ? e.message : "Template request failed");
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="template-yaml">
      <h3>Advanced configuration</h3>
      {!original ? (
        <button disabled={busy || !vm.uid} onClick={() => void request("GET")}>
          <FileCode2 size={15} /> View template YAML
        </button>
      ) : (
        <>
          <p>
            Guest settings from <code>spec.template.spec</code> · Revision{" "}
            {original.resourceVersion}. Manage volume sources separately in
            Disks. Keep the architecture unchanged.
          </p>
          {!editable && <p>Editing requires write access and a stopped VM.</p>}
          <label>
            Guest template YAML
            <textarea
              value={text}
              readOnly={!editable || busy}
              spellCheck={false}
              autoCapitalize="off"
              autoCorrect="off"
              onChange={(e) => {
                setText(e.target.value);
                setPreview(undefined);
                setError("");
              }}
            />
          </label>
          {editable && (
            <p>
              Preview runs Kubernetes admission without saving. Review every
              change, including defaults. Closing the VM drawer discards this
              draft.
            </p>
          )}
          <div className="yaml-actions">
            <button disabled={busy} onClick={close}>
              {dirty ? "Discard draft" : "Close YAML"}
            </button>
            {editable && (
              <button
                disabled={!dirty || busy}
                onClick={() => void request("POST")}
              >
                Preview changes
              </button>
            )}
          </div>
          {editable && preview && (
            <div aria-live="polite">
              <h4>Changes for the next boot</h4>
              {preview.changes.map((c) => (
                <div className="yaml-change" key={c.path}>
                  <code>{c.path}</code>
                  <pre>
                    Before{"\n"}
                    {c.before}
                  </pre>
                  <pre>
                    After{"\n"}
                    {c.after}
                  </pre>
                </div>
              ))}
              <button
                className="primary"
                disabled={busy}
                onClick={() => void request("PATCH")}
              >
                Apply reviewed changes
              </button>
            </div>
          )}
        </>
      )}
      {busy && <p role="status">Checking template…</p>}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
    </section>
  );
}
