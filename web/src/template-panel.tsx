import { useState } from "react";
import {
  deleteTemplate,
  importTemplate,
  readTemplates,
  saveTemplate,
} from "./templates";
import type { TemplateSettings, VMTemplate } from "./templates";
import "./template-panel.css";

function load() {
  try {
    return { list: readTemplates(localStorage), error: "" };
  } catch (error) {
    return { list: [], error: message(error) };
  }
}

function message(error: unknown) {
  return error instanceof Error
    ? error.message
    : "Check browser storage and try again.";
}

function download(template: VMTemplate) {
  const url = URL.createObjectURL(
    new Blob([JSON.stringify(template, null, 2) + "\n"], {
      type: "application/json",
    }),
  );
  const link = document.createElement("a");
  link.href = url;
  link.download =
    "vm-" + template.name.replace(/[^a-zA-Z0-9_-]+/g, "-") + ".json";
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function TemplatePanel({
  settings,
  disabled,
  onApply,
}: {
  settings: TemplateSettings;
  disabled: boolean;
  onApply: (settings: VMTemplate) => void;
}) {
  const [{ list, error }, setLibrary] = useState(load);
  const [name, setName] = useState("");
  const [selected, setSelected] = useState("");
  const [deleting, setDeleting] = useState(false);
  const [status, setStatus] = useState("");
  const [reading, setReading] = useState(false);
  const template = list.find((item) => item.name === selected);

  function report(status: string, error = "") {
    setDeleting(false);
    setStatus(status);
    setLibrary({ list, error });
  }

  function save(item: VMTemplate, imported = false) {
    try {
      const next = saveTemplate(localStorage, item);
      setLibrary({ list: next, error: "" });
      setSelected(item.name.trim());
      setDeleting(false);
      setStatus(
        imported
          ? "Template imported. Review it before applying."
          : "Template saved in this browser.",
      );
      if (!imported) setName("");
    } catch (error) {
      report("", message(error));
    }
  }

  return (
    <details className="vm-templates">
      <summary>VM templates</summary>
      <fieldset disabled={disabled || reading}>
        {list.length > 0 && (
          <>
            <label className="field">
              Saved template
              <select
                value={selected}
                onChange={(event) => {
                  setSelected(event.target.value);
                  report("");
                }}
              >
                <option value="">Choose a template</option>
                {list.map((item) => (
                  <option key={item.name} value={item.name}>
                    {item.name}
                  </option>
                ))}
              </select>
            </label>
            {template && (
              <>
                <p>
                  {template.architecture.toUpperCase()} ·{" "}
                  {template.version === 1
                    ? template.cpu + " vCPU · " + template.memoryGiB + " GiB"
                    : template.instanceType.scope +
                      " type · " +
                      template.instanceType.name}{" "}
                  ·{" "}
                  {template.bootMethod === "install"
                    ? "Install from ISO"
                    : template.bootMethod === "live"
                      ? "Live ISO"
                      : "Existing disk"}
                </p>
                {deleting ? (
                  <>
                    <p>Delete “{template.name}” from this browser?</p>
                    <div>
                      <button type="button" onClick={() => setDeleting(false)}>
                        Keep template
                      </button>
                      <button
                        type="button"
                        onClick={() => {
                          try {
                            const next = deleteTemplate(localStorage, template);
                            setLibrary({ list: next, error: "" });
                            setSelected("");
                            setDeleting(false);
                            setStatus("Template deleted from this browser.");
                          } catch (error) {
                            report("", message(error));
                          }
                        }}
                      >
                        Confirm delete
                      </button>
                    </div>
                  </>
                ) : (
                  <>
                    <p>
                      Applying clears media, installer confirmation, node
                      placement and first-boot settings.
                    </p>
                    <div>
                      <button
                        type="button"
                        onClick={() => {
                          onApply(template);
                          report(
                            "Template applied. Review compute and choose media again.",
                          );
                        }}
                      >
                        Apply
                      </button>
                      <button type="button" onClick={() => download(template)}>
                        Export JSON
                      </button>
                      <button type="button" onClick={() => setDeleting(true)}>
                        Delete
                      </button>
                    </div>
                  </>
                )}
              </>
            )}
          </>
        )}
        <form
          onSubmit={(event) => {
            event.preventDefault();
            save({ ...settings, name });
          }}
        >
          <p>
            Save the architecture, boot method and{" "}
            {settings.version === 1
              ? "manual CPU and memory settings"
              : "instance type name and scope"}
            .
          </p>
          <label className="field">
            Template name
            <input
              value={name}
              required
              maxLength={64}
              autoComplete="off"
              placeholder="e.g. Small Linux guest"
              onChange={(event) => setName(event.target.value)}
            />
            <small>
              Anyone using this browser profile can read the name. Keep it free
              of sensitive details.
            </small>
          </label>
          <button disabled={!name.trim()}>Save template</button>
        </form>
        <label className="field">
          Import template (JSON)
          <input
            type="file"
            accept=".json,application/json"
            onChange={async (event) => {
              const file = event.target.files?.[0];
              event.target.value = "";
              if (!file) return;
              setReading(true);
              try {
                save(await importTemplate(file), true);
              } catch (error) {
                report("", message(error));
              } finally {
                setReading(false);
              }
            }}
          />
        </label>
        {error && (
          <p role="alert" className="error">
            {error}
          </p>
        )}
        {status && <p role="status">{status}</p>}
      </fieldset>
    </details>
  );
}
