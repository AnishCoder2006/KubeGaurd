"use client";

import { useEffect, useState } from "react";
import { Check, Pause, Play } from "lucide-react";

const STEPS = 4; // three lines and the final chip
const HOLD = 1800;
const GAP = 700;

function quiet() {
  return (
    typeof matchMedia === "function" &&
    (matchMedia("(prefers-reduced-motion: reduce)").matches || matchMedia("(max-width: 639px)").matches)
  );
}

// The hero's result card: shown finished, held, then its steps arrive one by one and it holds
// again. Restarts when the pointer enters; a pause button stops it; phones and reduced motion keep
// the finished card.
export function ResultCard() {
  const [shown, setShown] = useState(STEPS);
  const [paused, setPaused] = useState(false);
  const [round, setRound] = useState({ n: 0, now: false }); // a new round restarts the loop

  useEffect(() => {
    if (paused || quiet()) return;
    let alive = true;
    const timers: ReturnType<typeof setTimeout>[] = [];
    const tick = (n: number) => {
      if (!alive) return;
      setShown(n);
      timers.push(setTimeout(() => tick(n < STEPS ? n + 1 : 0), n < STEPS ? GAP : HOLD));
    };
    timers.push(setTimeout(() => tick(0), round.now ? 0 : HOLD));
    return () => {
      alive = false;
      timers.forEach(clearTimeout);
    };
  }, [paused, round]);

  const toggle = () => {
    if (!paused) setShown(STEPS);
    setPaused(!paused);
  };

  return (
    <div className="absolute bottom-8 left-8 z-10 hidden w-[300px] lg:block" onPointerEnter={() => setRound((r) => ({ n: r.n + 1, now: true }))}>
      <div
        className="lp-card rounded-lg border border-line bg-panel-2 p-4 shadow-[0_18px_40px_-18px_rgb(0_0_0/0.45)]"
        data-shown={shown}
        aria-hidden="true"
      >
        <div className="flex items-center justify-between gap-3">
          <span className="font-mono text-[13px] font-medium text-ink">Request 3f9c21</span>
          <span className="lp-step rounded-sm bg-allow/15 px-2 py-0.5 text-[12px] font-medium text-allow-ink" data-at="4">
            Ran once
          </span>
        </div>
        <ul className="mt-3 space-y-2 text-[13px] leading-snug text-ink-2">
          <li className="lp-step flex gap-2" data-at="1">
            <span className="mt-px flex h-4 w-4 shrink-0 items-center justify-center rounded-full bg-held text-[11px] font-semibold text-ink">!</span>
            <span>
              <b className="font-medium text-ink">Held:</b> the session read pod logs first
            </span>
          </li>
          <li className="lp-step flex gap-2" data-at="2">
            <Check className="mt-px h-4 w-4 shrink-0 text-allow-ink" aria-hidden />
            <span>
              <b className="font-medium text-ink">Approved</b> in the console after 1 m 40 s
            </span>
          </li>
          <li className="lp-step flex gap-2" data-at="3">
            <Check className="mt-px h-4 w-4 shrink-0 text-allow-ink" aria-hidden />
            <span>
              <b className="font-medium text-ink">Retried once,</b> written to the audit log
            </span>
          </li>
        </ul>
      </div>
      <PauseButton paused={paused} onToggle={toggle} label="the card" className="absolute -bottom-3 -right-3" />
    </div>
  );
}

export function PauseButton({ paused, onToggle, label, dark = false, className = "" }: {
  paused: boolean;
  onToggle: () => void;
  label: string;
  dark?: boolean;
  className?: string;
}) {
  const tone = dark ? "border-white/20 bg-inv-2 text-inv-ink hover:bg-white/10" : "border-line-strong bg-panel-2 text-ink hover:bg-sunk";
  return (
    <button
      type="button"
      onClick={onToggle}
      aria-label={paused ? `Play ${label}` : `Pause ${label}`}
      aria-pressed={paused}
      className={`press flex h-11 w-11 items-center justify-center rounded-full border ${tone} ${className}`}
    >
      {paused ? <Play className="h-4 w-4" aria-hidden /> : <Pause className="h-4 w-4" aria-hidden />}
    </button>
  );
}

// The diagram's pulses run until paused.
export function PulseControl({ children }: { children: React.ReactNode }) {
  const [paused, setPaused] = useState(false);
  return (
    <div className={paused ? "lp-paused" : ""}>
      {children}
      <div className="mt-6 hidden justify-end xl:flex">
        <PauseButton paused={paused} onToggle={() => setPaused((p) => !p)} label="the diagram" dark />
      </div>
    </div>
  );
}

// Loads the page's dealt moment (taste-skill kit in public/assets/moments) once React has hydrated,
// so the moment's changes to the section never meet React's own markup check. A script added by a
// trusted script is allowed by the CSP's 'strict-dynamic'.
export function MomentLoader() {
  useEffect(() => {
    if (document.querySelector("script[data-moments]")) return;
    const s = document.createElement("script");
    s.type = "module";
    s.src = "/assets/moments/moments.js";
    s.dataset.moments = "";
    document.body.append(s);
  }, []);
  return null;
}
