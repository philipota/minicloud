export function startPolling(task: () => void | Promise<void>, intervalMs = 30_000): () => void {
  let running = false;
  const tick = () => {
    if (typeof document !== "undefined" && document.visibilityState !== "visible") return;
    if (running) return;
    running = true;
    Promise.resolve(task())
      .catch(() => {})
      .finally(() => {
        running = false;
      });
  };
  const timer = window.setInterval(tick, intervalMs);
  const onVisibility = () => {
    if (document.visibilityState === "visible") tick();
  };
  document.addEventListener("visibilitychange", onVisibility);
  return () => {
    window.clearInterval(timer);
    document.removeEventListener("visibilitychange", onVisibility);
  };
}
