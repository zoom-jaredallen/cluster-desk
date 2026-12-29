import { useEffect, useEffectEvent } from "react";

// Stop timers while the view is hidden or disconnected. Resume with a
// single immediate read, even when focus and visibility arrive together.
export function useVisibleRefresh(ms: number, refresh: () => void, focus = false, onResume = refresh) {
  const run = useEffectEvent((resume: boolean) => (resume ? onResume : refresh)());
  useEffect(() => {
    if (!ms) return;
    let timer: number | undefined;
    let last = -Infinity;
    function tick(resume = false) {
      if (document.hidden || !navigator.onLine || performance.now() - last < 250) return;
      last = performance.now();
      run(resume);
    }
    function schedule() {
      window.clearInterval(timer);
      if (document.hidden || !navigator.onLine) return;
      timer = window.setInterval(tick, ms);
    }
    function offline() {
      // An interrupted read cannot satisfy the next online refresh.
      last = -Infinity;
      schedule();
    }
    function resume() {
      schedule();
      tick(true);
    }
    schedule();
    document.addEventListener("visibilitychange", resume);
    window.addEventListener("online", resume);
    window.addEventListener("offline", offline);
    if (focus) window.addEventListener("focus", resume);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", resume);
      window.removeEventListener("online", resume);
      window.removeEventListener("offline", offline);
      window.removeEventListener("focus", resume);
    };
  }, [ms, focus]);
}
