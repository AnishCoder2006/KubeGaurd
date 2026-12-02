"use client";

import { useSyncExternalStore } from "react";

// One shared one-second clock for every countdown on the page; the server has no clock (null), so
// server-rendered HTML never disagrees with the browser's first render.
let now = Date.now();
const listeners = new Set<() => void>();
let timer: ReturnType<typeof setInterval> | undefined;
function subscribe(fn: () => void) {
  listeners.add(fn);
  if (!timer) {
    now = Date.now();
    timer = setInterval(() => {
      now = Date.now();
      listeners.forEach((l) => l());
    }, 1000);
  }
  return () => {
    listeners.delete(fn);
    if (listeners.size === 0) {
      clearInterval(timer);
      timer = undefined;
    }
  };
}
function useNow(): number | null {
  return useSyncExternalStore(subscribe, () => now, () => null);
}

// Time left before an approval request expires, with an optional bar of the 10-minute window.
export function Countdown({ from, until, bar = false }: { from?: string; until: string; bar?: boolean }) {
  const end = new Date(until).getTime();
  const start = from ? new Date(from).getTime() : end - 600_000;
  const now = useNow();
  if (now === null) return <span className="tabular font-mono text-[13px] text-muted">--:--</span>; // server render: no clock
  const left = Math.max(0, Math.floor((end - now) / 1000));
  const share = Math.max(0, Math.min(100, ((end - now) / (end - start)) * 100));
  const urgent = left < 120;
  const text =
    left === 0 ? "Expired" : `${Math.floor(left / 60)}:${String(left % 60).padStart(2, "0")} left`;
  return (
    <span className="inline-flex min-w-28 flex-col gap-1.5">
      <span className={`tabular font-mono text-[13px] ${left === 0 ? "text-muted" : urgent ? "text-deny-ink" : "text-held-ink"}`} title={until}>
        {text}
      </span>
      {bar && (
        <svg viewBox="0 0 100 4" preserveAspectRatio="none" className="block h-1 w-full" aria-hidden>
          <rect width="100" height="4" rx="2" className="fill-ink/[0.08]" />
          <rect width={share} height="4" rx="2" className={urgent ? "fill-deny" : "fill-held"} />
        </svg>
      )}
    </span>
  );
}
