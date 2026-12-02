"use client";

import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { ShimmeringText } from "@animate-ui/react/primitives/texts/shimmering";
import type { AuditEntry } from "@/lib/types";

export type StreamState = "connecting" | "live" | "reconnecting";

// Subscribes to the gateway's audit stream through the console's own /api/events (same origin,
// session cookie; the browser never talks to the gateway). EventSource reconnects by itself.
export function useAuditStream(onEntry: (e: AuditEntry) => void): StreamState {
  const [state, setState] = useState<StreamState>("connecting");
  const handler = useRef(onEntry);
  useEffect(() => {
    handler.current = onEntry;
  }, [onEntry]);
  useEffect(() => {
    const es = new EventSource("/api/events");
    es.onopen = () => setState("live");
    es.onerror = () => setState("reconnecting");
    es.addEventListener("audit", (ev) => {
      try {
        handler.current(JSON.parse((ev as MessageEvent<string>).data) as AuditEntry);
      } catch {
        // ignore a malformed event
      }
    });
    return () => es.close();
  }, []);
  return state;
}

export function StreamBadge({ state }: { state: StreamState }) {
  const live = state === "live";
  return (
    <span
      data-testid="stream-state"
      data-state={state}
      className="inline-flex h-8 items-center gap-2 rounded-sm border border-line bg-panel px-3 text-[13px] font-medium text-ink"
    >
      <span aria-hidden className={`h-2 w-2 rounded-full ${live ? "pulse-dot bg-allow" : "bg-held"}`} />
      {live ? (
        "Live"
      ) : (
        <ShimmeringText
          text={state === "connecting" ? "Connecting" : "Reconnecting"}
          duration={1.4}
          color="var(--color-muted)"
          shimmeringColor="var(--color-ink)"
        />
      )}
    </span>
  );
}

// Re-renders the current server page when a matching audit entry arrives (debounced), so counts and
// lists stay current without a manual reload.
export function LiveRefresh({ outcomes }: { outcomes?: string[] }) {
  const router = useRouter();
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const state = useAuditStream((e) => {
    if (outcomes && !outcomes.includes(e.outcome)) return;
    clearTimeout(timer.current);
    timer.current = setTimeout(() => router.refresh(), 400);
  });
  useEffect(() => () => clearTimeout(timer.current), []);
  return <StreamBadge state={state} />;
}
