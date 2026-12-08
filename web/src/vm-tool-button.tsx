import {
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { createPortal } from "react-dom";

export function ToolButton({
  name,
  label = name,
  icon,
  description,
  blocked = "",
  run,
  pressed,
  styleName = "",
}: {
  name: string;
  label?: string;
  icon: ReactNode;
  description: string;
  blocked?: string;
  run: () => void;
  pressed?: boolean;
  styleName?: string;
}) {
  const id = useId(),
    button = useRef<HTMLButtonElement>(null),
    tip = useRef<HTMLDivElement>(null);
  const [open, show] = useState(false),
    timer = useRef<number>(0);
  const why = blocked || description;
  function hide() {
    window.clearTimeout(timer.current);
    show(false);
  }
  function delay(value: boolean) {
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => show(value), value ? 300 : 180);
  }
  useEffect(() => () => window.clearTimeout(timer.current), []);
  useLayoutEffect(() => {
    if (!open) return;
    function place() {
      if (!button.current || !tip.current) return;
      const b = button.current.getBoundingClientRect(),
        t = tip.current;
      t.style.left =
        Math.max(
          8,
          Math.min(
            window.innerWidth - t.offsetWidth - 8,
            b.left + (b.width - t.offsetWidth) / 2,
          ),
        ) + "px";
      t.style.top =
        (b.bottom + t.offsetHeight + 12 < window.innerHeight
          ? b.bottom + 7
          : Math.max(8, b.top - t.offsetHeight - 7)) + "px";
    }
    function escape(e: KeyboardEvent) {
      if (e.key === "Escape") {
        e.stopPropagation();
        hide();
      }
    }
    place();
    window.addEventListener("resize", place);
    window.addEventListener("scroll", hide, true);
    document.addEventListener("keydown", escape, true);
    return () => {
      window.removeEventListener("resize", place);
      window.removeEventListener("scroll", hide, true);
      document.removeEventListener("keydown", escape, true);
    };
  }, [open, why]);
  return (
    <>
      <button
        type="button"
        ref={button}
        className={"vm-tool " + styleName}
        aria-label={name}
        aria-describedby={id}
        aria-disabled={!!blocked}
        aria-pressed={pressed}
        onMouseEnter={() => delay(true)}
        onMouseLeave={() => delay(false)}
        onFocus={() => {
          window.clearTimeout(timer.current);
          show(true);
        }}
        onBlur={hide}
        onClick={(event) => {
          // WebKit does not focus clicked buttons. Give the drawer a return target.
          event.currentTarget.focus({ preventScroll: true });
          hide();
          if (blocked) show(true);
          else run();
        }}
      >
        {icon}
        <span>{label}</span>
      </button>
      {open ? (
        createPortal(
          <div
            ref={tip}
            id={id}
            role="tooltip"
            className="vm-tooltip"
            onMouseEnter={() => window.clearTimeout(timer.current)}
            onMouseLeave={() => delay(false)}
          >
            <strong>{label}</strong>
            <div>{why}</div>
          </div>,
          document.body,
        )
      ) : (
        <span hidden id={id}>
          {why}
        </span>
      )}
    </>
  );
}
