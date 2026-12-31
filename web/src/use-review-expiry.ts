import { useEffect, useState } from "react";

// Review deadlines are Unix seconds. Check again on submission in case the
// browser suspended timers while this tab was in the background.
export function reviewExpired(expires: number | undefined) {
  return !expires || !Number.isFinite(expires) || Date.now() >= expires * 1000;
}

export function useReviewExpired(expires: number | undefined) {
  return useReviewDeadline(expires === undefined ? NaN : expires * 1000).expired;
}

// Undefined means no active review deadline. A malformed timestamp must
// fail closed. Synchronous checks handle submits after suspended timers.
export function useReviewDeadline(deadline: number | undefined) {
  const [elapsed, setElapsed] = useState<number>();
  const expired = deadline !== undefined &&
    (deadline === elapsed || !Number.isFinite(deadline) || Date.now() >= deadline);
  function expiredNow() {
    if (deadline === undefined) return false;
    if (!expired && Date.now() < deadline) return false;
    setElapsed(deadline);
    return true;
  }
  useEffect(() => {
    if (deadline === undefined || !Number.isFinite(deadline)) return;
    const timestamp = deadline;
    let timer: number;
    function check() {
      window.clearTimeout(timer);
      if (Date.now() >= timestamp) setElapsed(timestamp);
      else timer = window.setTimeout(check, Math.min(timestamp - Date.now(), 2 ** 31 - 1));
    }
    check();
    document.addEventListener("visibilitychange", check);
    window.addEventListener("focus", check);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", check);
      window.removeEventListener("focus", check);
    };
  }, [deadline]);
  return { expired, expiredNow };
}
