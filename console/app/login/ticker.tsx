"use client";

import { useEffect, useState } from "react";
import { AnimatePresence, motion } from "motion/react";
import { Pause, Play } from "lucide-react";

// A demo on the sign-in page of what the console shows: decisions arriving one by one. It is
// marked as an example and runs on a loop (paused under reduced motion, with a pause button).

const SAMPLE = [
  { tool: "pods_list", target: "sandbox", label: "Allowed", tone: "bg-allow" },
  { tool: "resources_create_or_update", target: "ConfigMap sandbox/app", label: "Held", tone: "bg-held" },
  { tool: "secrets_get", target: "prod-demo/db", label: "Refused", tone: "bg-deny" },
  { tool: "pods_log", target: "staging/api", label: "Allowed", tone: "bg-allow" },
  { tool: "resources_create_or_update", target: "ConfigMap sandbox/app", label: "Ran after approval", tone: "bg-run" },
  { tool: "pods_exec", target: "prod-demo/api", label: "Held", tone: "bg-held" },
  { tool: "pods_run", target: "privileged, sandbox", label: "Refused", tone: "bg-deny" },
];

export function DecisionTicker() {
  const [n, setN] = useState(3);
  const [paused, setPaused] = useState(false);

  useEffect(() => {
    if (paused || matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const t = setInterval(() => setN((v) => v + 1), 1800);
    return () => clearInterval(t);
  }, [paused]);

  const rows = [0, 1, 2].map((i) => ({ k: n - i, ...SAMPLE[(n - i) % SAMPLE.length] }));
  return (
    <div className="mt-auto pt-10">
      <div className="rounded-lg border border-white/10 bg-black/20 p-4">
        <div className="mb-3 flex items-center justify-between">
          <span className="flex items-center gap-2 text-[13px] text-inv-muted">
            <span aria-hidden className={`h-2 w-2 rounded-full bg-allow ${paused ? "" : "pulse-dot"}`} />
            Example of the live feed
          </span>
          <button
            type="button"
            onClick={() => setPaused((p) => !p)}
            aria-label={paused ? "Play the example feed" : "Pause the example feed"}
            className="press flex h-8 w-8 items-center justify-center rounded-sm text-inv-muted hover:bg-white/10 hover:text-inv-ink"
          >
            {paused ? <Play className="h-3.5 w-3.5" aria-hidden /> : <Pause className="h-3.5 w-3.5" aria-hidden />}
          </button>
        </div>
        <ul className="relative h-[150px] overflow-hidden" aria-hidden>
          <AnimatePresence initial={false} mode="popLayout">
            {rows.map((r) => (
              <motion.li
                key={r.k}
                layout
                initial={{ opacity: 0, y: -24, scale: 0.98 }}
                animate={{ opacity: 1, y: 0, scale: 1 }}
                exit={{ opacity: 0, y: 24 }}
                transition={{ type: "spring", stiffness: 300, damping: 30 }}
                className="mb-2 flex items-center gap-3 rounded-md border border-white/10 bg-white/[0.04] px-3 py-2.5"
              >
                <span className={`h-2 w-2 shrink-0 rounded-full ${r.tone}`} />
                <span className="w-[8.5rem] shrink-0 text-[13px] font-medium text-inv-ink">{r.label}</span>
                <span className="truncate font-mono text-[12px] text-inv-muted">
                  {r.tool} · {r.target}
                </span>
              </motion.li>
            ))}
          </AnimatePresence>
        </ul>
      </div>
    </div>
  );
}
