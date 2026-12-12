import { useEffect, useRef, useState } from "react";
import type { FormEvent, KeyboardEvent, ReactNode, Ref } from "react";
import {
  Check,
  Circle,
  CircleAlert,
  Copy,
  CornerDownRight,
  Eye,
  EyeOff,
  Info,
  LockKeyhole,
  RefreshCw,
  X,
} from "lucide-react";
import type {
  Identity,
  SetupResult,
  TemporaryPassword,
} from "./api/generated";
import "./sign-in.css";

export type SignInNotice = "expired" | "signedout" | null;

const setupCommand =
  "kubectl -n cluster-desk exec deploy/cluster-desk -- /clusterdesk setup-code";
const restartCommand = "kubectl -n cluster-desk rollout restart deploy/cluster-desk";
type SetupAccess = Identity["setupAccess"];

/** Accepts a bare code or a whole welcome link. */
function codeFrom(value: string) {
  const v = value.trim();
  const m = /#code=([A-Za-z0-9-]+)\s*$/.exec(v);
  return m ? m[1] : v;
}

// The welcome link carries the one-time code in the fragment, which the
// browser never sends. Read it once at load and clear the address so the code
// stays out of history, bookmarks and the hash router.
function takeWelcomeCode() {
  if (typeof location === "undefined") return "";
  const m = /^#code=(cd-setup-[A-Za-z0-9-]+)$/.exec(location.hash);
  if (location.pathname === "/welcome" || m) history.replaceState(null, "", "/");
  return m ? m[1] : "";
}
let welcomeCode = takeWelcomeCode();

type Failure = { status: number; message: string; retry: number };
type Alert =
  | { kind: "error"; title: string; detail?: string; retry?: boolean }
  | { kind: "notice"; title: string; detail?: string }
  | null;

// Mirrors the server policy so people see the rules before submitting.
const common = [
  "password",
  "passw0rd",
  "clusterdesk",
  "cluster-desk",
  "kubernetes",
  "changeme",
  "letmein",
  "qwerty",
  "123456",
  "administrator",
];

async function post<T>(url: string, body?: unknown): Promise<T | undefined> {
  let response: Response;
  try {
    response = await fetch(url, {
      method: "POST",
      credentials: "same-origin",
      cache: "no-store",
      headers: {
        "Content-Type": "application/json",
        "X-ClusterDesk-Request": "1",
      },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw { status: 0, message: "", retry: 0 } satisfies Failure;
  }
  if (!response.ok) {
    const detail = await response.json().catch(() => ({}));
    throw {
      status: response.status,
      message: typeof detail.message === "string" ? detail.message : "",
      retry: Number(response.headers.get("Retry-After")) || 30,
    } satisfies Failure;
  }
  return response.status === 204 ? undefined : ((await response.json()) as T);
}

function failure(e: unknown): Failure {
  return typeof e === "object" && e && "status" in e
    ? (e as Failure)
    : { status: 0, message: "", retry: 0 };
}

function unavailable(): Alert {
  return {
    kind: "error",
    title: "Cluster Desk can't check sign-in right now.",
    detail: "The application did not respond.",
    retry: true,
  };
}

function AlertBox({ alert, onRetry }: { alert: Alert; onRetry?: () => void }) {
  if (!alert) return null;
  const Icon = alert.kind === "error" ? CircleAlert : Info;
  return (
    <div
      className={"sign-in-alert " + alert.kind}
      role={alert.kind === "error" ? "alert" : "status"}
    >
      <Icon size={16} aria-hidden="true" />
      <p>
        <strong>{alert.title}</strong>
        {alert.detail}
        {alert.kind === "error" && alert.retry && onRetry && (
          <button type="button" className="retry" onClick={onRetry}>
            <RefreshCw size={14} aria-hidden="true" /> Retry
          </button>
        )}
      </p>
    </div>
  );
}

function Secret({
  id,
  label,
  autoComplete,
  value,
  onChange,
  invalid,
  describedBy,
  inputRef,
}: {
  id: string;
  label: string;
  autoComplete: string;
  value: string;
  onChange: (v: string) => void;
  invalid?: boolean;
  describedBy?: string;
  inputRef?: Ref<HTMLInputElement>;
}) {
  const [shown, show] = useState(false);
  const [caps, setCaps] = useState(false);
  const capsCheck = (e: KeyboardEvent<HTMLInputElement>) =>
    setCaps(e.getModifierState?.("CapsLock") ?? false);
  return (
    <label className="field" htmlFor={id}>
      {label}
      <span className="secret">
        <input
          ref={inputRef}
          id={id}
          name={id}
          type={shown ? "text" : "password"}
          autoComplete={autoComplete}
          autoCapitalize="none"
          spellCheck={false}
          required
          value={value}
          aria-invalid={invalid || undefined}
          aria-describedby={describedBy}
          onChange={(e) => onChange(e.target.value)}
          onKeyDown={capsCheck}
          onKeyUp={capsCheck}
          onBlur={() => setCaps(false)}
        />
        <button
          type="button"
          className="reveal"
          aria-label={shown ? "Hide password" : "Show password"}
          aria-pressed={shown}
          onClick={() => show(!shown)}
        >
          {shown ? <EyeOff size={16} /> : <Eye size={16} />}
        </button>
      </span>
      {caps && (
        <span className="caps">
          <CircleAlert size={14} aria-hidden="true" />
          Caps Lock is on
        </span>
      )}
    </label>
  );
}

function SetupCommand({ command = setupCommand }: { command?: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <span className="command">
      <code>{command}</code>
      <button
        type="button"
        onClick={() => {
          navigator.clipboard?.writeText(command).then(
            () => setCopied(true),
            () => setCopied(false),
          );
        }}
      >
        <Copy size={14} aria-hidden="true" />
        {copied ? "Copied" : "Copy"}
      </button>
    </span>
  );
}

type Rule = { met: boolean; failed: boolean; label: string; fix: string };

/**
 * Password rules as the person types. A rule they are still working towards
 * stays neutral; it turns into a failure only once it is definitely broken
 * (a common word or the username) or after they try to submit.
 */
function rules(username: string, password: string, confirm: string | null, checked: boolean): Rule[] {
  const low = password.toLowerCase();
  const word = common.find((w) => low.includes(w));
  const name = username.length >= 4 && low.includes(username.toLowerCase());
  const long = [...password].length >= 12;
  const match = password.length > 0 && password === confirm;
  return [
    {
      met: long,
      failed: checked && !long,
      label: "At least 12 characters",
      fix: "Use at least 12 characters.",
    },
    word
      ? { met: false, failed: true, label: `Not a common word like “${word}”`, fix: `Remove “${word}”. It's too easy to guess.` }
      : name
        ? { met: false, failed: true, label: "Not your username", fix: "Remove your username from the password." }
        : {
            met: password.length > 0,
            failed: checked && password.length === 0,
            label: "Not a common word or your username",
            fix: "Enter a password.",
          },
    ...(confirm === null
      ? []
      : [{ met: match, failed: checked && !match, label: "Both entries match", fix: "Enter the same password twice." }]),
  ];
}

/** The fix for the first broken rule, for the error message. */
const firstFix = (list: Rule[]) => list.find((r) => !r.met)?.fix;

function Rules({ list }: { list: Rule[] }) {
  return (
    <ul className="rules" id="password-rules">
      {list.map((r) => (
        <li key={r.fix} className={r.met ? "met" : r.failed ? "failed" : ""}>
          {r.met ? (
            <Check size={14} aria-hidden="true" />
          ) : r.failed ? (
            <X size={14} aria-hidden="true" />
          ) : (
            <Circle size={8} aria-hidden="true" />
          )}
          <span>
            {r.label}
            <span className="visually-hidden">
              {r.met ? " (met)" : r.failed ? " (not met)" : " (not met yet)"}
            </span>
          </span>
        </li>
      ))}
    </ul>
  );
}

function Frame({
  title,
  intro,
  children,
}: {
  title: string;
  intro: ReactNode;
  children: ReactNode;
}) {
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (!document.activeElement || document.activeElement === document.body)
      heading.current?.focus({ preventScroll: true });
  }, [title]);
  return (
    <div className="sign-in">
      <div className="pagehead">
        <div>
          <h1 ref={heading} tabIndex={-1}>
            {title}
          </h1>
          <p>{intro}</p>
        </div>
      </div>
      {children}
    </div>
  );
}

function useCountdown(): [number, (s: number) => void] {
  const [wait, setWait] = useState(0);
  useEffect(() => {
    if (wait <= 0) return;
    const t = window.setTimeout(() => setWait((w) => w - 1), 1000);
    return () => window.clearTimeout(t);
  }, [wait]);
  return [wait, setWait];
}

function PasswordForm({
  notice,
  returnTo,
  onDone,
}: {
  notice: SignInNotice;
  returnTo?: string;
  onDone: () => void;
}) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [alert, setAlert] = useState<Alert>(
    notice === "expired"
      ? {
          kind: "notice",
          title: "Your session ended.",
          detail: "Sign in to continue where you left off.",
        }
      : notice === "signedout"
        ? { kind: "notice", title: "Signed out." }
        : null,
  );
  const [wait, setWait] = useCountdown();
  const passwordInput = useRef<HTMLInputElement>(null);
  const usernameInput = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (wait === 0 && alert?.kind === "error" && alert.title.startsWith("Too many"))
      setAlert(null);
  }, [wait]);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!username.trim()) return usernameInput.current?.focus();
    if (!password) return passwordInput.current?.focus();
    setBusy(true);
    try {
      await post("/auth/password", { username: username.trim(), password });
      onDone();
      return;
    } catch (err) {
      const f = failure(err);
      setPassword("");
      if (f.status === 429) {
        setWait(f.retry);
        setAlert({ kind: "error", title: "Too many attempts." });
      } else if (f.status === 401) {
        setAlert({ kind: "error", title: "Username or password is incorrect." });
      } else if (f.status === 403 || f.status === 400) {
        setAlert({ kind: "error", title: f.message || "Sign-in was refused." });
      } else setAlert(unavailable());
      passwordInput.current?.focus();
    } finally {
      setBusy(false);
    }
  };
  return (
    <Frame title="Sign in" intro="Use your Cluster Desk account.">
      <AlertBox
        alert={
          wait > 0
            ? { kind: "error", title: "Too many attempts.", detail: `Try again in ${wait} s.` }
            : alert
        }
        onRetry={() => {
          setAlert(null);
          usernameInput.current?.focus();
        }}
      />
      {notice === "expired" && returnTo && (
        <p className="return-to">
          <CornerDownRight size={14} aria-hidden="true" />
          Returns to {returnTo}
        </p>
      )}
      <form className="panel" onSubmit={submit} noValidate>
        <label className="field" htmlFor="sign-in-username">
          Username
          <input
            ref={usernameInput}
            id="sign-in-username"
            name="username"
            autoComplete="username"
            autoCapitalize="none"
            spellCheck={false}
            required
            autoFocus
            value={username}
            onChange={(e) => setUsername(e.target.value)}
          />
        </label>
        <Secret
          id="sign-in-password"
          label="Password"
          autoComplete="current-password"
          value={password}
          onChange={setPassword}
          inputRef={passwordInput}
        />
        <button className="primary submit" type="submit" disabled={busy || wait > 0}>
          {busy ? "Signing in…" : "Sign in"}
        </button>
      </form>
      <p className="after">
        Lost the administrator password? Set <code>managed.resetAdmin</code> and
        restart the release.
      </p>
    </Frame>
  );
}

/** Setup closed before anyone created the administrator. */
function TimedOut() {
  return (
    <div className="sign-in welcome">
      <svg className="welcome-mark" width="48" height="55" viewBox="0 0 28 32" aria-hidden="true">
        <path fill="#5ad6ef" d="M14 0 27 7.5 14 15 1 7.5z" />
        <path fill="#26abc7" d="M1 11l11.5 6.5V31L1 24.5z" />
        <path fill="#0e819d" d="m15.5 17.5 11.5-6.5v13.5L15.5 31z" />
      </svg>
      <WelcomeHeading>Setup timed out</WelcomeHeading>
      <p className="lead">
        For safety, account setup closes 30 minutes after Cluster Desk starts.
        Restart the computer it runs on, then open this page again.
      </p>
      <button className="primary submit" type="button" onClick={() => location.reload()}>
        I've restarted it
      </button>
      <details className="restart-only">
        <summary>Restart only Cluster Desk</summary>
        <SetupCommand command={restartCommand} />
      </details>
    </div>
  );
}

function WelcomeHeading({ children }: { children: ReactNode }) {
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (!document.activeElement || document.activeElement === document.body)
      heading.current?.focus({ preventScroll: true });
  }, []);
  return (
    <h1 ref={heading} tabIndex={-1}>
      {children}
    </h1>
  );
}

/** First run: one screen that creates the administrator account. */
function Welcome({
  access,
  onCreated,
}: {
  access: SetupAccess;
  onCreated: (r: SetupResult) => void;
}) {
  const [code, setCode] = useState(welcomeCode);
  const [askCode, setAskCode] = useState(access === "code" && !welcomeCode);
  const [expired, setExpired] = useState(access === "expired" && !welcomeCode);
  const [username, setUsername] = useState("admin");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [checked, setChecked] = useState(false);
  const [alert, setAlert] = useState<Alert>(null);
  const [wait, setWait] = useCountdown();
  const codeInput = useRef<HTMLInputElement>(null);
  const passwordInput = useRef<HTMLInputElement>(null);
  const [focusCode, setFocusCode] = useState(false);
  const list = rules(username, password, null, checked);
  useEffect(() => {
    if (focusCode) codeInput.current?.focus();
    setFocusCode(false);
  }, [focusCode]);
  const validName = /^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$/.test(username.trim());
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setChecked(true);
    if (askCode && !codeFrom(code)) return codeInput.current?.focus();
    if (!validName) {
      setAlert({ kind: "error", title: "Use lowercase letters, digits and hyphens for the username." });
      return;
    }
    if (!list.every((r) => r.met)) {
      setAlert({ kind: "error", title: "Choose a stronger password.", detail: firstFix(list) });
      return passwordInput.current?.focus();
    }
    setBusy(true);
    try {
      const r = await post<SetupResult>("/auth/setup", {
        token: codeFrom(code),
        username: username.trim(),
        password,
      });
      welcomeCode = "";
      if (r) onCreated(r);
    } catch (err) {
      const f = failure(err);
      if (f.status === 429) {
        setWait(f.retry);
        setAlert({ kind: "error", title: "Too many attempts.", detail: `Try again in ${f.retry} s.` });
      } else if (f.status === 403 && !askCode && !codeFrom(code)) {
        setExpired(true);
      } else if (f.status === 403) {
        welcomeCode = "";
        setCode("");
        setAskCode(true);
        setAlert({
          kind: "error",
          title: askCode ? "That code didn't work." : "This link has expired or was already used.",
          detail: "Run the command below for a new one.",
        });
        setFocusCode(true);
      } else if (f.status === 409 || f.status === 422 || f.status === 400)
        setAlert({ kind: "error", title: f.message || "Setup was refused." });
      else setAlert(unavailable());
    } finally {
      setBusy(false);
    }
  };
  if (expired) return <TimedOut />;
  return (
    <div className="sign-in welcome">
      <svg className="welcome-mark" width="48" height="55" viewBox="0 0 28 32" aria-hidden="true">
        <path fill="#5ad6ef" d="M14 0 27 7.5 14 15 1 7.5z" />
        <path fill="#26abc7" d="M1 11l11.5 6.5V31L1 24.5z" />
        <path fill="#0e819d" d="m15.5 17.5 11.5-6.5v13.5L15.5 31z" />
      </svg>
      <WelcomeHeading>Welcome to Cluster Desk</WelcomeHeading>
      <p className="lead">Create the administrator account for {location.hostname}.</p>
      <AlertBox alert={alert} onRetry={() => setAlert(null)} />
      <form className="welcome-form" onSubmit={submit} noValidate>
        {askCode && (
          <label className="field" htmlFor="setup-code">
            Setup code
            <span className="token-help">
              Run this in the cluster to get a one-time code:
            </span>
            <SetupCommand />
            <input
              ref={codeInput}
              id="setup-code"
              className="mono"
              autoComplete="one-time-code"
              spellCheck={false}
              required
              placeholder="cd-setup-XXXX-XXXX-XXXX-XXXX"
              value={code}
              aria-invalid={(checked && !codeFrom(code)) || undefined}
              onChange={(e) => setCode(e.target.value)}
            />
          </label>
        )}
        <label className="field" htmlFor="setup-username">
          Username
          <input
            id="setup-username"
            autoComplete="username"
            autoCapitalize="none"
            spellCheck={false}
            required
            value={username}
            aria-invalid={(checked && !validName) || undefined}
            onChange={(e) => setUsername(e.target.value.toLowerCase())}
          />
        </label>
        <Secret
          id="setup-password"
          label="Password"
          autoComplete="new-password"
          value={password}
          onChange={setPassword}
          invalid={checked && !list.every((r) => r.met)}
          describedBy="password-rules"
          inputRef={passwordInput}
        />
        <Rules list={list} />
        <button className="primary submit" type="submit" disabled={busy || wait > 0}>
          {busy ? "Creating account…" : "Create account"}
        </button>
      </form>
    </div>
  );
}

function SetupForm({
  reset,
  onCreated,
}: {
  reset?: string;
  onCreated: (r: SetupResult) => void;
}) {
  const [token, setToken] = useState(welcomeCode);
  const [username, setUsername] = useState(reset || "admin");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);
  const [checked, setChecked] = useState(false);
  const [alert, setAlert] = useState<Alert>(null);
  const [wait, setWait] = useCountdown();
  const tokenInput = useRef<HTMLInputElement>(null);
  const list = rules(username, password, confirm, checked);
  const validName = /^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$/.test(username.trim());
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setChecked(true);
    if (!codeFrom(token)) return tokenInput.current?.focus();
    if (!validName || !list.every((r) => r.met)) {
      setAlert({ kind: "error", title: "Check the highlighted fields." });
      return;
    }
    setBusy(true);
    try {
      const r = await post<SetupResult>("/auth/setup", {
        token: codeFrom(token),
        username: username.trim(),
        password,
      });
      welcomeCode = "";
      if (r) onCreated(r);
    } catch (err) {
      const f = failure(err);
      if (f.status === 429) {
        setWait(f.retry);
        setAlert({ kind: "error", title: "Too many attempts.", detail: `Try again in ${f.retry} s.` });
      } else if (f.status === 403 || f.status === 409 || f.status === 422 || f.status === 400)
        setAlert({ kind: "error", title: f.message || "Setup was refused." });
      else setAlert(unavailable());
      if (f.status === 403) tokenInput.current?.focus();
    } finally {
      setBusy(false);
    }
  };
  return (
    <Frame
      title={reset ? "Reset the administrator password" : "Create the administrator"}
      intro={
        reset ? (
          <>
            Set a new password for <strong>{reset}</strong>. Its other sessions end.
          </>
        ) : (
          "No accounts exist yet. This account administers Cluster Desk and hands accounts to everyone else."
        )
      }
    >
      <AlertBox alert={alert} onRetry={() => setAlert(null)} />
      <form className="panel" onSubmit={submit} noValidate>
        <label className="field" htmlFor="setup-token">
          Setup code
          <span className="token-help">
            Run this in the cluster for a one-time link. It expires after 30
            minutes. Adjust the namespace and Deployment for your release.
          </span>
          <SetupCommand />
          <input
            ref={tokenInput}
            id="setup-token"
            className="mono"
            autoComplete="off"
            spellCheck={false}
            required
            autoFocus
            placeholder="cd-setup-XXXX-XXXX-XXXX-XXXX"
            value={token}
            aria-invalid={(checked && !codeFrom(token)) || undefined}
            onChange={(e) => setToken(e.target.value)}
          />
        </label>
        <label className="field" htmlFor="setup-username">
          Username
          <input
            id="setup-username"
            autoComplete="username"
            autoCapitalize="none"
            spellCheck={false}
            required
            readOnly={!!reset}
            value={username}
            aria-invalid={(checked && !validName) || undefined}
            aria-describedby="setup-username-help"
            onChange={(e) => setUsername(e.target.value.toLowerCase())}
          />
          <small id="setup-username-help">
            {reset
              ? "The reset applies only to this account."
              : "Lowercase letters, digits and hyphens. Used in activity history and cannot be changed."}
          </small>
        </label>
        <Secret
          id="setup-password"
          label="Password"
          autoComplete="new-password"
          value={password}
          onChange={setPassword}
          invalid={checked && !list[0].met}
          describedBy="password-rules"
        />
        <Secret
          id="setup-confirm"
          label="Confirm password"
          autoComplete="new-password"
          value={confirm}
          onChange={setConfirm}
          invalid={checked && !list[2].met}
        />
        <Rules list={list} />
        <button className="primary submit" type="submit" disabled={busy || wait > 0}>
          {busy
            ? reset
              ? "Saving password…"
              : "Creating administrator…"
            : reset
              ? "Save password"
              : "Create administrator"}
        </button>
        <p className="scope-note">
          Cluster Desk roles never exceed the Kubernetes permissions of the
          release service account.
        </p>
      </form>
    </Frame>
  );
}

function ChangeForm({
  username,
  onDone,
  onSignOut,
}: {
  username: string;
  onDone: () => void;
  onSignOut: () => void;
}) {
  const [current, setCurrent] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);
  const [checked, setChecked] = useState(false);
  const [alert, setAlert] = useState<Alert>(null);
  const currentInput = useRef<HTMLInputElement>(null);
  const list = rules(username, password, confirm, checked);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setChecked(true);
    if (!current) return currentInput.current?.focus();
    if (!list.every((r) => r.met)) {
      setAlert({ kind: "error", title: "Check the highlighted fields." });
      return;
    }
    setBusy(true);
    try {
      await post("/auth/password/change", { current, next: password });
      onDone();
    } catch (err) {
      const f = failure(err);
      if (f.status === 403 || f.status === 422 || f.status === 429) {
        setAlert({ kind: "error", title: f.message || "Password change was refused." });
        if (f.status === 403) {
          setCurrent("");
          currentInput.current?.focus();
        }
      } else if (f.status === 401) onSignOut();
      else setAlert(unavailable());
    } finally {
      setBusy(false);
    }
  };
  return (
    <Frame
      title="Choose a new password"
      intro={
        <>
          An administrator set a temporary password for <strong>{username}</strong>.
          Replace it to continue.
        </>
      }
    >
      <AlertBox alert={alert} onRetry={() => setAlert(null)} />
      <form className="panel" onSubmit={submit} noValidate>
        <input type="text" autoComplete="username" value={username} readOnly hidden />
        <Secret
          id="change-current"
          label="Temporary password"
          autoComplete="current-password"
          value={current}
          onChange={setCurrent}
          inputRef={currentInput}
          invalid={checked && !current}
        />
        <Secret
          id="change-password"
          label="New password"
          autoComplete="new-password"
          value={password}
          onChange={setPassword}
          invalid={checked && !list[0].met}
          describedBy="password-rules"
        />
        <Secret
          id="change-confirm"
          label="Confirm new password"
          autoComplete="new-password"
          value={confirm}
          onChange={setConfirm}
          invalid={checked && !list[2].met}
        />
        <Rules list={list} />
        <button className="primary submit" type="submit" disabled={busy}>
          {busy ? "Updating password…" : "Update password"}
        </button>
        <p className="scope-note">
          Other sessions for this account end when the password changes.
        </p>
      </form>
      <p className="after">
        <button
          type="button"
          className="text"
          onClick={async () => {
            await post("/auth/logout").catch(() => undefined);
            onSignOut();
          }}
        >
          Sign out instead
        </button>
      </p>
    </Frame>
  );
}

/** Imported accounts' temporary passwords, shown once after setup. */
export function Handover({
  accounts,
  onDone,
}: {
  accounts: TemporaryPassword[];
  onDone: () => void;
}) {
  const [copied, setCopied] = useState("");
  return (
    <Frame
      title="Hand over temporary passwords"
      intro="These passwords are shown once. Each person replaces theirs at first sign-in."
    >
      <div className="panel handover">
        <ul>
          {accounts.map((a) => (
            <li key={a.username}>
              <span className="who">
                <strong>{a.username}</strong>
                <span className="badge">{a.role}</span>
              </span>
              <span className="command">
                <code>{a.password}</code>
                <button
                  type="button"
                  aria-label={"Copy temporary password for " + a.username}
                  onClick={() =>
                    navigator.clipboard?.writeText(a.password).then(
                      () => setCopied(a.username),
                      () => setCopied(""),
                    )
                  }
                >
                  <Copy size={14} aria-hidden="true" />
                  {copied === a.username ? "Copied" : "Copy"}
                </button>
              </span>
            </li>
          ))}
        </ul>
        <button className="primary submit" type="button" onClick={onDone}>
          Continue to Cluster Desk
        </button>
      </div>
    </Frame>
  );
}

export function SignIn({
  identity,
  notice,
  returnTo,
  onDone,
  onSetup,
  onSignOut,
}: {
  identity: Identity;
  notice: SignInNotice;
  returnTo?: string;
  onDone: () => void;
  onSetup: (accounts: TemporaryPassword[]) => void;
  onSignOut: () => void;
}) {
  const created = (r: SetupResult) =>
    r.temporaryPasswords.length ? onSetup(r.temporaryPasswords) : onDone();
  if (identity.setupRequired)
    return identity.resetUsername ? (
      <SetupForm reset={identity.resetUsername} onCreated={created} />
    ) : (
      <Welcome access={identity.setupAccess} onCreated={created} />
    );
  if (identity.mustChangePassword && identity.username)
    return (
      <ChangeForm username={identity.username} onDone={onDone} onSignOut={onSignOut} />
    );
  return <PasswordForm notice={notice} returnTo={returnTo} onDone={onDone} />;
}

/** The top bar before sign-in shows only the public host. */
export function SignInBar() {
  return (
    <header className="topbar sign-in-bar">
      <span className="sign-in-brand">
        <svg width="22" height="25" viewBox="0 0 28 32" aria-hidden="true">
          <path fill="#5ad6ef" d="M14 0 27 7.5 14 15 1 7.5z" />
          <path fill="#26abc7" d="M1 11l11.5 6.5V31L1 24.5z" />
          <path fill="#0e819d" d="m15.5 17.5 11.5-6.5v13.5L15.5 31z" />
        </svg>
        Cluster Desk
      </span>
      <span className="sign-in-host">
        <LockKeyhole size={14} aria-hidden="true" />
        <span>{location.host}</span>
      </span>
    </header>
  );
}
