import { useEffect, useState } from "react";

// Review deadlines are Unix seconds. Check again on submission in case the
// browser suspended timers while this tab was in the background.
export function reviewExpired(expires: number | undefined) {
  return !expires || !Number.isFinite(expires) || Date.now() >= expires * 1000;
}

export function useReviewExpired(expires: number | undefined) {
  const [elapsed, setElapsed] = useState<number>();
  useEffect(() => {
    if (!expires || !Number.isFinite(expires)) return;
    const deadline = expires * 1000;
    let timer: number;
    function check() {
      window.clearTimeout(timer);
      if (reviewExpired(expires)) setElapsed(expires);
      else timer = window.setTimeout(check, Math.min(deadline - Date.now(), 2 ** 31 - 1));
    }
    check();
    document.addEventListener("visibilitychange", check);
    window.addEventListener("focus", check);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", check);
      window.removeEventListener("focus", check);
    };
  }, [expires]);
  return elapsed === expires || reviewExpired(expires);
}
