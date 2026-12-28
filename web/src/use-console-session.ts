import { useVisibleRefresh } from "./use-visible-refresh";
import type { SignInNotice } from "./sign-in";
import type { Identity, TemporaryPassword } from "./api/generated";
import { useState, useEffect, useRef } from "react";
import { useData } from "./use-data";

// Preference identity is stable through a role change. Permission-scoped reads
// must be discarded immediately when the effective grants change.
export function useConsoleSession(revision: number) {
  const [sessionRevision, checkSession] = useState(0);
  useVisibleRefresh(60_000, () => checkSession(v => v + 1), true);
  useEffect(() => {
    const check = () => checkSession(v => v + 1);
    window.addEventListener("clusterdesk-session-expired", check);
    return () => window.removeEventListener("clusterdesk-session-expired", check);
  }, []);
  const session = useData<Identity>(
    "/api/v1/session",
    revision + sessionRevision,
    undefined,
    12_000,
  );
  // Built-in accounts sign in inside the shell. Remember how a session ended.
  const [ended, setEnded] = useState<SignInNotice>(() => {
    try {
      return sessionStorage.getItem("cd-signed-out") ? "signedout" : null;
    } catch {
      return null;
    }
  });
  const [handover, setHandover] = useState<TemporaryPassword[]>([]);
  const [arrive, setArrive] = useState(false);
  const signedIn = useRef(false);
  useEffect(() => {
    const now = session.data?.authenticated;
    if (now === true) {
      try {
        sessionStorage.removeItem("cd-signed-out");
      } catch {}
      signedIn.current = true;
    } else if (now === false && signedIn.current) {
      signedIn.current = false;
      if (session.data?.authMethod === "password") setEnded("expired");
    }
  }, [session.data?.authenticated]);
  const enabled =
    !!session.data &&
    session.data.authenticated !== false &&
    handover.length === 0;
  useEffect(() => {
    if (!arrive || !enabled) return;
    const t = window.setTimeout(() => setArrive(false), 1000);
    return () => window.clearTimeout(t);
  }, [arrive, enabled]);
  const clusterID = session.data?.installationId || session.data?.clusterName || location.hostname;
  const actor = enabled
    ? JSON.stringify([
        session.data?.mode,
        session.data?.profileID,
        session.data?.username,
      ])
    : "";
  const sessionKey = JSON.stringify([clusterID, actor]);
  const readScope = JSON.stringify([
    sessionKey,
    session.data?.role,
    session.data?.writable,
    session.data?.allNamespaceAdmin,
    session.data?.writeNamespaces?.slice().sort(),
    session.data?.dnsReader,
    session.data?.dnsAdmin,
    session.data?.storageClusterAdmin,
    session.data?.nodeMaintenance,
    session.data?.fluxReconcile,
    session.data?.backgroundPower,
    session.data?.uploadConfigured,
    session.data?.applicationCatalog,
    session.data?.applicationAdmin,
    session.data?.consoleUpdates,
    session.data?.preferences,
    session.data?.mustChangePassword,
  ]);
  function finishHandover() {
    setHandover([]);
    setArrive(true);
  }
  const signIn = {
    onSetup(accounts: TemporaryPassword[]) {
      setEnded(null);
      setHandover(accounts);
      checkSession(v => v + 1);
    },
    onDone() {
      setEnded(null);
      setArrive(true);
      checkSession(v => v + 1);
    },
    onSignOut() {
      setEnded("signedout");
      checkSession(v => v + 1);
    },
  };
  return {
    session, sessionRevision, enabled, arrive, handover, ended, signIn, finishHandover,
    sessionKey, readScope, clusterID, actor,
  };
}
