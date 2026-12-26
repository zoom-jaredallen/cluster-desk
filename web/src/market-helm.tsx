import { useEffect, useId, useRef, useState } from "react";
import {
  AlignLeft,
  Columns2,
  Copy,
  LockKeyhole,
  Maximize2,
  Minimize2,
  RotateCcw,
  Search,
  X,
  type LucideIcon,
} from "lucide-react";
import type {
  ApplicationField,
  ApplicationIntent,
  StorageClaim,
} from "./api/generated";
import {
  editable,
  decodeValues,
  encodeValues,
  ValueError,
} from "./market-values";
import { cleanIntent } from "./market-intent";
import "./market-helm.css";

function Tool({
  label,
  icon: Icon,
  onClick,
  pressed,
  disabled,
}: {
  label: string;
  icon: LucideIcon;
  onClick: () => void;
  pressed?: boolean;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      className="helm-tool"
      title={label}
      aria-label={label}
      aria-pressed={pressed}
      disabled={disabled}
      onClick={onClick}
    >
      <Icon size={16} aria-hidden />
    </button>
  );
}
function highlight(line: string) {
  return line
    .split(
      /(#.*$|[\w.-]+(?=:)|\b(?:true|false|null|[0-9]+)\b|"(?:\\.|[^"])*")/g,
    )
    .map((part, i) =>
      i % 2 ? (
        <span
          key={i}
          className={
            part.startsWith("#")
              ? "yaml-comment"
              : /^(?:true|false|null|\d+)$/.test(part)
                ? "yaml-value"
                : part.startsWith('"')
                  ? "yaml-string"
                  : "yaml-key"
          }
        >
          {part}
        </span>
      ) : (
        part
      ),
    );
}
export function CodePane({
  text,
  label,
  change,
  invalid,
  help,
  surface,
  editLabel,
}: {
  text: string;
  label: string;
  change?: (s: string) => void;
  invalid?: number;
  help?: string;
  editLabel?: string;
  surface?: React.RefObject<HTMLDivElement | null>;
}) {
  const numbers = useRef<HTMLDivElement>(null),
    pre = useRef<HTMLPreElement>(null);
  function scroll(el: HTMLElement) {
    if (numbers.current) numbers.current.scrollTop = el.scrollTop;
    if (change && pre.current) {
      pre.current.scrollTop = el.scrollTop;
      pre.current.scrollLeft = el.scrollLeft;
    }
  }
  const lines = text.split("\n");
  return (
    <section className="helm-pane" aria-label={label}>
      <div className="helm-caption">
        <strong>{label}</strong>
        {!change && (
          <span>
            <LockKeyhole size={13} aria-hidden /> Read-only
          </span>
        )}
      </div>
      <div className="helm-surface" ref={surface}>
        <div className="helm-gutter" aria-hidden ref={numbers}>
          {lines.map((_, i) => (
            <div key={i} className={invalid === i + 1 ? "yaml-invalid" : ""}>
              {i + 1}
            </div>
          ))}
        </div>
        <pre
          ref={pre}
          aria-hidden={!!change}
          tabIndex={change ? undefined : 0}
          aria-label={change ? undefined : label}
          role={change ? undefined : "region"}
          onScroll={(e) => scroll(e.currentTarget)}
        >
          {lines.map((line, i) => (
            <span key={i} className={i + 1 === invalid ? "yaml-invalid" : ""}>
              {highlight(line)}
              {i < lines.length - 1 ? "\n" : ""}
            </span>
          ))}
        </pre>
        {change && (
          <textarea
            aria-label={editLabel ?? "Helm values (YAML)"}
            aria-invalid={!!invalid}
            aria-describedby={help}
            spellCheck={false}
            autoComplete="off"
            autoCapitalize="off"
            wrap="off"
            maxLength={editLabel ? 65536 : 16384}
            value={text}
            onScroll={(e) => scroll(e.currentTarget)}
            onChange={(e) => change(e.target.value)}
          />
        )}
      </div>
    </section>
  );
}
export function Manifest({ text }: { text: string }) {
  return <CodePane text={text} label="Rendered resources · Excerpt" />;
}
const tabs = ["Helm values", "Chart defaults", "Manifest preview"];
type Props = {
  fields: ApplicationField[];
  allFields: ApplicationField[];
  draft: ApplicationIntent;
  claims: StorageClaim[];
  original: string;
  baseline?: string;
  settings: (
    intent: ApplicationIntent,
    edit: (intent: ApplicationIntent) => void,
  ) => React.ReactNode;
  initialTab: number;
  preview?: string;
  apply: (intent: ApplicationIntent, text: string, tab: number) => void;
  close: () => void;
};
export function HelmEditor({
  fields,
  allFields,
  draft,
  claims,
  original,
  baseline,
  settings,
  initialTab,
  preview,
  apply,
  close,
}: Props) {
  const [text, update] = useState(original),
    [tab, select] = useState(initialTab),
    [split, compare] = useState(false),
    [full, expand] = useState(false),
    [feedback, report] = useState(""),
    [search, find] = useState(false);
  const root = useRef<HTMLDivElement>(null),
    modal = useRef<HTMLDialogElement>(null),
    surface = useRef<HTMLDivElement>(null),
    query = useRef<HTMLInputElement>(null),
    offset = useRef(0);
  const id = useId();
  const defaults = encodeValues(fields, {}, true);
  const writable = editable(fields).length > 0;
  const dirty = text !== original;
  let problem: ValueError | undefined,
    parsed: ReturnType<typeof decodeValues> | undefined;
  try {
    parsed = decodeValues(text, fields, draft.answers, claims, baseline);
    const clean = cleanIntent(allFields, { ...draft, answers: parsed.answers });
    if (
      Object.keys(parsed.answers).some((k) => !Object.hasOwn(clean.answers, k))
    )
      throw new ValueError(1, "Remove settings hidden by your choices.");
  } catch (e) {
    problem =
      e instanceof ValueError ? e : new ValueError(1, "Check YAML syntax.");
  }
  const unavailable = problem
    ? "Correct the highlighted setting to preview."
    : dirty
      ? "Apply the edited values to refresh the preview."
      : !preview
        ? "Complete setup and pass compatibility checks to preview."
        : "";
  const reference = defaults.trim() !== "{}";
  const current = tab === 0 ? text : tab === 1 ? defaults : (preview ?? "");
  const disabled = (i: number) =>
    i === 1 ? !reference : i === 2 ? !!unavailable : false;
  function toggleExpanded() {
    expand(!full);
    requestAnimationFrame(() =>
      root.current
        ?.querySelector<HTMLButtonElement>(
          full
            ? '[aria-label="Expand editor"]'
            : '[aria-label="Exit expanded editor"]',
        )
        ?.focus(),
    );
  }
  function cancel() {
    if (!dirty || window.confirm("Discard unapplied Helm edits?")) close();
  }
  function switchTo(i: number) {
    if (disabled(i)) return;
    select(i);
    report("");
    find(false);
    offset.current = 0;
    document.getElementById(id + "-tab-" + i)?.focus();
  }
  useEffect(() => {
    root.current
      ?.querySelector<HTMLButtonElement>('[aria-selected="true"]')
      ?.focus();
  }, []);
  useEffect(() => {
    const handler = (e: KeyboardEvent) => {
      if (!root.current?.contains(document.activeElement)) return;
      if (full && e.key === "Tab") {
        const focusable = Array.from(
          root.current.querySelectorAll<HTMLElement>(
            'button:not(:disabled),textarea,input:not(:disabled),select:not(:disabled),pre[tabindex="0"]',
          ),
        ).filter((el) => el.tabIndex >= 0 && el.getClientRects().length > 0);
        const first = focusable[0],
          last = focusable.at(-1);
        if (document.activeElement === (e.shiftKey ? first : last)) {
          e.preventDefault();
          (e.shiftKey ? last : first)?.focus();
        }
      }
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        if (search) {
          find(false);
          root.current
            ?.querySelector<HTMLButtonElement>('[aria-label="Find text"]')
            ?.focus();
        } else if (full) toggleExpanded();
        else if (problem) surface.current?.querySelector("textarea")?.focus();
        else cancel();
      }
      if (
        (e.ctrlKey || e.metaKey) &&
        e.key.toLowerCase() === "f" &&
        root.current?.contains(document.activeElement)
      ) {
        e.preventDefault();
        find(true);
        query.current?.focus();
      }
    };
    document.addEventListener("keydown", handler, true);
    return () => document.removeEventListener("keydown", handler, true);
  });
  useEffect(() => {
    if (search) query.current?.focus();
  }, [search]);
  useEffect(() => {
    if (disabled(tab)) select(0);
  }, [tab, reference, unavailable]);
  useEffect(() => {
    if (full) modal.current?.showModal();
    else modal.current?.close();
  }, [full]);
  function locate() {
    const q = query.current?.value.toLowerCase();
    if (!q) return;
    const src = current.toLowerCase();
    let pos = src.indexOf(q, offset.current);
    if (pos < 0) pos = src.indexOf(q);
    if (pos < 0) {
      report("No match");
      return;
    }
    offset.current = pos + q.length;
    const line = src.slice(0, pos).split("\n").length;
    report("Found on line " + line);
    const box = surface.current,
      area = box?.querySelector("textarea"),
      pre = box?.querySelector("pre");
    if (area) {
      area.focus();
      area.setSelectionRange(pos, pos + q.length);
      area.scrollTop = Math.max(0, (line - 3) * 22);
    } else if (pre) {
      const iter = document.createTreeWalker(pre, NodeFilter.SHOW_TEXT),
        r = new Range();
      let start = 0,
        started = false;
      for (let n = iter.nextNode(); n; n = iter.nextNode()) {
        const end = start + (n.textContent?.length ?? 0);
        if (!started && pos < end) {
          r.setStart(n, pos - start);
          started = true;
        }
        if (started && pos + q.length <= end) {
          r.setEnd(n, pos + q.length - start);
          break;
        }
        start = end;
      }
      const selection = window.getSelection();
      selection?.removeAllRanges();
      selection?.addRange(r);
      pre.scrollTop +=
        r.getBoundingClientRect().top - pre.getBoundingClientRect().top - 24;
      pre.scrollLeft +=
        r.getBoundingClientRect().left - pre.getBoundingClientRect().left - 20;
    }
  }
  function change(s: string) {
    update(s);
    report("");
    offset.current = 0;
  }
  const Wrapper = full ? "dialog" : "div";
  return (
    <div ref={root}>
      <Wrapper
        ref={(el: HTMLDialogElement | HTMLDivElement | null) => {
          modal.current = el instanceof HTMLDialogElement ? el : null;
        }}
        className={"helm-workspace" + (full ? " helm-expanded" : "")}
        aria-label={full ? "Helm editor" : undefined}
        onCancel={toggleExpanded}
      >
        <div className="helm-pair">
          <fieldset
            className="guide-section helm-live"
            disabled={!!problem || tab !== 0}
          >
            <strong>Settings</strong>
            {settings(
              parsed && !problem
                ? { ...draft, answers: parsed.answers }
                : draft,
              (next) => change(encodeValues(fields, next.answers, false, text)),
            )}
            <small>
              {baseline
                ? "The full install file includes locked chart settings."
                : "Only mapped settings are available until the plan is verified."}
            </small>
          </fieldset>
          <div className="helm-doc">
            <div role="tablist" aria-label="Helm documents">
              {tabs.map((name, i) => (
                <button
                  key={i}
                  role="tab"
                  type="button"
                  id={id + "-tab-" + i}
                  aria-selected={i === tab}
                  tabIndex={tab === i ? 0 : -1}
                  aria-controls={id + "-panel"}
                  aria-disabled={disabled(i)}
                  aria-describedby={
                    i === 2 && unavailable && !problem
                      ? id + "-why"
                      : id + "-help"
                  }
                  onClick={() => switchTo(i)}
                  onKeyDown={(e) => {
                    if (
                      !["Home", "End", "ArrowLeft", "ArrowRight"].includes(
                        e.key,
                      )
                    )
                      return;
                    e.preventDefault();
                    const opts = [0, 1, 2].filter((n) => !disabled(n));
                    const j = opts.indexOf(i);
                    switchTo(
                      e.key === "Home"
                        ? 0
                        : e.key === "End"
                          ? opts.at(-1)!
                          : opts[
                              (j +
                                (e.key === "ArrowLeft" ? -1 : 1) +
                                opts.length) %
                                opts.length
                            ],
                    );
                  }}
                >
                  {name}
                </button>
              ))}
            </div>
            <div
              role="tabpanel"
              id={id + "-panel"}
              aria-labelledby={id + "-tab-" + tab}
            >
              <div className="helm-tools">
                {tab === 0 && writable && (
                  <>
                    <Tool
                      label="Format YAML"
                      icon={AlignLeft}
                      disabled={!!problem}
                      onClick={() => {
                        if (parsed) change(parsed.formatted);
                      }}
                    />
                    <Tool
                      label="Reset edits"
                      icon={RotateCcw}
                      disabled={!dirty}
                      onClick={() => {
                        if (
                          window.confirm(
                            "Reset Helm values to the current form settings?",
                          )
                        )
                          change(original);
                      }}
                    />
                    {reference && (
                      <Tool
                        label="Compare with defaults"
                        icon={Columns2}
                        pressed={split}
                        onClick={() => compare(!split)}
                      />
                    )}
                  </>
                )}
                <span style={{ flex: 1 }} />
                <Tool
                  label="Find text"
                  icon={Search}
                  pressed={search}
                  onClick={() => find(!search)}
                />
                <Tool
                  label="Copy YAML"
                  icon={Copy}
                  onClick={async () => {
                    try {
                      await navigator.clipboard.writeText(current);
                      report("Copied");
                    } catch {
                      report(
                        "Clipboard unavailable. Select and copy the text.",
                      );
                    }
                  }}
                />
                <Tool
                  label={full ? "Exit expanded editor" : "Expand editor"}
                  icon={full ? Minimize2 : Maximize2}
                  onClick={toggleExpanded}
                />
              </div>
              {search && (
                <div className="helm-tools">
                  <input
                    aria-label="Find in document"
                    type="search"
                    ref={query}
                    onChange={() => (offset.current = 0)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter") {
                        e.preventDefault();
                        locate();
                      }
                    }}
                  />
                  <button onClick={locate}>Next</button>
                  <Tool
                    label="Close search"
                    icon={X}
                    onClick={() => find(false)}
                  />
                </div>
              )}
              {unavailable && !problem && (
                <small id={id + "-why"}>{unavailable}</small>
              )}
              <div className="helm-panes">
                <CodePane
                  key={tab}
                  text={current}
                  surface={surface}
                  label={
                    ["values.yaml", "Chart defaults", "Manifest · Excerpt"][tab]
                  }
                  change={writable && tab === 0 ? change : undefined}
                  invalid={tab === 0 ? problem?.line : undefined}
                  help={id + "-help"}
                />
                {tab === 0 && reference && split && (
                  <CodePane label="Chart defaults" text={defaults} />
                )}
              </div>
              <div id={id + "-help"}>
                {problem ? (
                  <p role="alert" className="helm-error">
                    {tab !== 0 && (
                      <button
                        type="button"
                        onClick={() => {
                          switchTo(0);
                          requestAnimationFrame(() => {
                            const input =
                              surface.current?.querySelector("textarea");
                            const start = text
                              .split("\n")
                              .slice(0, problem.line - 1)
                              .reduce(
                                (length, line) => length + line.length + 1,
                                0,
                              );
                            input?.focus();
                            input?.setSelectionRange(start, start);
                            if (input)
                              input.scrollTop = Math.max(
                                0,
                                (problem.line - 3) * 22,
                              );
                          });
                        }}
                      >
                        Edit values.yaml
                      </button>
                    )}{" "}
                    Line {problem.line} · {problem.message}
                  </p>
                ) : null}
                {!reference && (
                  <small>No public defaults supplied for these settings.</small>
                )}
                {tab === 1 && (
                  <small>Public settings from the selected chart.</small>
                )}
              </div>
              <span role="status">{feedback}</span>
            </div>
          </div>
        </div>
        <div className="guide-actions">
          {writable && (
            <button
              className="primary"
              disabled={!!problem}
              onClick={() => {
                if (parsed)
                  apply(
                    cleanIntent(allFields, {
                      ...draft,
                      answers: parsed.answers,
                    }),
                    text,
                    tab,
                  );
              }}
            >
              Apply values
            </button>
          )}
          <button onClick={cancel}>Back to settings</button>
        </div>
      </Wrapper>
    </div>
  );
}
