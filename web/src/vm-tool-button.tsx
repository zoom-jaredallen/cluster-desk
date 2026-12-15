import {
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
  type ButtonHTMLAttributes,
} from "react";
import { createPortal } from "react-dom";

type ButtonProps = Pick<
  ButtonHTMLAttributes<HTMLButtonElement>,
  "aria-haspopup" | "aria-expanded" | "aria-controls" | "disabled"
>;

export function IconButton({
  name,
  icon,
  onClick,
  className = "",
  description,
  ...props
}: ButtonProps & {
  name: string;
  icon: ReactNode;
  onClick: () => void;
  className?: string;
  description?: string;
}) {
  return (
    <ToolButton
      name={name}
      icon={icon}
      run={onClick}
      description={description || ""}
      iconOnly
      styleName={"action-icon " + className}
      {...props}
      disabled={props.disabled && !description}
      blocked={props.disabled ? description : undefined}
    />
  );
}

export function ToolButton({
  name,
  label = name,
  icon,
  description,
  blocked = "",
  run,
  pressed,
  styleName = "",
  iconOnly = false,
  ...props
}: ButtonProps & {
  name: string;
  label?: string;
  icon: ReactNode;
  description: string;
  blocked?: string;
  run: () => void;
  pressed?: boolean;
  styleName?: string;
  iconOnly?: boolean;
}) {
  const id = useId(),
    button = useRef<HTMLButtonElement>(null),
    tip = useRef<HTMLDivElement>(null);
  const [open, show] = useState(false),
    timer = useRef<number>(0);
  const why = blocked || description;
  const held = useRef(false);
  const hold = useRef<number>(0);
  function clearHold() {
    window.clearTimeout(hold.current);
  }
  useEffect(() => clearHold, []);
  function startHold(e: React.PointerEvent<HTMLButtonElement>) {
    clearHold();
    held.current = false;
    if (e.pointerType !== "touch") return;
    const target = e.currentTarget;
    hold.current = window.setTimeout(() => {
      held.current = true;
      target.focus({ preventScroll: true });
      show(true);
    }, 450);
  }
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
    function onScroll() {
      // Tab can scroll the focused command into view after the hint opens.
      const target = button.current;
      if (!target || document.activeElement !== target) return hide();
      const rect = target.getBoundingClientRect();
      if (rect.bottom <= 0 || rect.top >= innerHeight || rect.right <= 0 || rect.left >= innerWidth)
        return hide();
      place();
    }
    function escape(e: KeyboardEvent) {
      if (e.key === "Escape") {
        e.stopPropagation();
        hide();
      }
    }
    place();
    window.addEventListener("resize", place);
    window.addEventListener("scroll", onScroll, true);
    document.addEventListener("keydown", escape, true);
    return () => {
      window.removeEventListener("resize", place);
      window.removeEventListener("scroll", onScroll, true);
      document.removeEventListener("keydown", escape, true);
    };
  }, [open, why]);
  return (
    <>
      <button
        {...props}
        type="button"
        onPointerDown={startHold}
        onPointerCancel={clearHold}
        onPointerUp={clearHold}
        onContextMenu={(e) => {
          if (held.current) e.preventDefault();
        }}
        ref={button}
        className={"vm-tool " + styleName}
        aria-label={name}
        aria-describedby={!iconOnly && why ? id : undefined}
        aria-description={iconOnly && why ? why : undefined}
        aria-disabled={!!blocked || props.disabled}
        aria-pressed={pressed}
        onMouseEnter={() => {
          if (!held.current) delay(true);
        }}
        onMouseLeave={() => delay(false)}
        onFocus={() => {
          window.clearTimeout(timer.current);
          show(true);
        }}
        onBlur={hide}
        onClick={(event) => {
          if (held.current && event.detail !== 0) {
            event.preventDefault();
            held.current = false;
            return;
          }
          // WebKit does not focus clicked buttons. Give the drawer a return target.
          event.currentTarget.focus({ preventScroll: true });
          hide();
          if (blocked) show(true);
          else run();
        }}
      >
        {icon}
        {iconOnly ? null : <span>{label}</span>}
      </button>
      {open && (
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
            {why && <div>{why}</div>}
          </div>,
          button.current?.closest("dialog") ?? document.body,
        )
      )}
      {!iconOnly && !open && why && <span hidden id={id}>{why}</span>}
    </>
  );
}
