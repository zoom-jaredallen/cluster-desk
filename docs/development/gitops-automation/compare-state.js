// Offline study. Only a new observation may update the Deployment or its endpoints.
globalThis.imageStudy = (() => {
  const images = ["1.7", "1.8", "1.9"];
  const start = () => ({
    stage: "edit", head: "8fa31be", base: "8fa31be", source: "1.7", target: "1.8",
    pr: 0, previous: null, refreshed: false,
    live: { image: "1.7", applied: "8fa31be", ready: 3, endpoints: 3 },
  });
  const revision = (n) => ((0x9cd15ae + n * 0x51a7) % 0x10000000).toString(16).padStart(7, "0");
  function update(s, action) {
    const { stage, previous, live } = s;
    const restore = previous && { ...previous, head: s.head };
    const change = (stage, fields = {}) => ({ ...s, stage, ...fields });
    if (action === "reset") return start();
    if (stage === "inspect" && action === "edit")
      return change("edit", { base: s.head, target: live.image === "1.8" ? "1.9" : "1.8" });
    if (["edit", "review", "stale"].includes(stage) && action === "cancel")
      return restore || change("inspect", { refreshed: false, base: s.head });
    if (stage === "edit") {
      if (images.includes(action) && action !== live.image) return change("edit", { target: action });
      if (action === "review") return change("review", { refreshed: false });
    }
    if (stage === "review") {
      if (action === "back") return restore || change("edit");
      if (action === "move") return change("stale", {
        head: s.head === "7ac26d9" ? "ad76c09" : "7ac26d9",
      });
      if (action === "create" && s.head === s.base)
        return change("draft", { pr: s.pr ? s.pr + 1 : 42, prior: s.source, refreshed: false });
    }
    if (stage === "stale" && action === "refresh")
      return change(previous ? "review" : "edit", { refreshed: true, base: s.head });
    if (stage === "draft" && action === "checks") return change("checks");
    if (stage === "checks" && action === "merge")
      return change("merged", { source: s.target, head: revision(s.pr - 42) });
    if (stage === "merged" && action === "flux")
      return change("applied", { live: { image: s.source, applied: s.head, ready: null, endpoints: null } });
    if (stage === "applied" && action === "fail")
      return change("failed", { live: { ...live, ready: 1 } });
    if (["applied","failed"].includes(stage) && action === "ready")
      return change("ready", { live: { ...live, ready: 3 } });
    if (stage === "ready" && action === "endpoints")
      return change("done", { live: { ...live, endpoints: 3 } });
    if (stage === "failed" && action === "revert" && !previous)
      return change("review", { previous: s, base: s.head, target: s.prior, refreshed: false });
    if (stage === "done" && action === "finish")
      return change("inspect", { base: s.head, previous: null });
    return s;
  }
  return { start, update, images };
})();
