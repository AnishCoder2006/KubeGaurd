"use client";

import { useCallback, useMemo, useState } from "react";
import { Pause, Play, Search } from "lucide-react";
import type { AuditEntry } from "@/lib/types";
import { outcomeLabel, targets } from "@/lib/format";
import { EntryBrowser } from "./entries";
import { StreamBadge, useAuditStream } from "./live";
import { Num, Segmented } from "./motion";

const KEEP = 500;

const filters = {
  all: { label: "All", match: () => true },
  allowed: { label: "Allowed", match: (e: AuditEntry) => e.outcome === "forwarded" },
  held: { label: "Held", match: (e: AuditEntry) => e.outcome === "approval-required" || e.outcome === "approval-pending" },
  denied: {
    label: "Denied",
    match: (e: AuditEntry) => e.outcome === "denied" || e.outcome === "rejected-by-approver" || e.outcome === "tool-quarantined",
  },
  human: {
    label: "Human",
    match: (e: AuditEntry) => e.outcome === "approved" || e.outcome === "rejected-by-approver" || e.outcome === "tool-approved",
  },
  safety: {
    label: "Taint and redaction",
    match: (e: AuditEntry) => e.outcome === "session-tainted" || e.outcome === "output-filtered",
  },
} as const;
type Filter = keyof typeof filters;

export function LiveActivity({ initial, grafanaUrl }: { initial: AuditEntry[]; grafanaUrl: string }) {
  const [entries, setEntries] = useState<AuditEntry[]>(initial);
  const [fresh, setFresh] = useState<Set<string>>(new Set());
  const [filter, setFilter] = useState<Filter>("all");
  const [text, setText] = useState("");
  const [paused, setPaused] = useState(false);
  const [buffered, setBuffered] = useState<AuditEntry[]>([]);

  const onEntry = useCallback(
    (e: AuditEntry) => {
      if (paused) {
        setBuffered((b) => [e, ...b]);
        return;
      }
      setEntries((list) => (list.some((x) => x.hash === e.hash) ? list : [e, ...list].slice(0, KEEP)));
      setFresh((s) => new Set(s).add(e.hash));
    },
    [paused],
  );
  const state = useAuditStream(onEntry);

  const resume = () => {
    setEntries((list) => [...buffered, ...list].slice(0, KEEP));
    setFresh(new Set(buffered.map((e) => e.hash)));
    setBuffered([]);
    setPaused(false);
  };

  const shown = useMemo(() => {
    const q = text.trim().toLowerCase();
    return entries.filter(filters[filter].match).filter((e) => {
      if (!q) return true;
      const hay = [e.agent, e.tool, e.rule, e.approver, e.session, targets(e.requests), outcomeLabel(e).label].join(" ").toLowerCase();
      return hay.includes(q);
    });
  }, [entries, filter, text]);

  return (
    <section className="rounded-lg border border-line bg-panel">
      <div className="flex flex-wrap items-center gap-3 border-b border-line px-5 py-3">
        <StreamBadge state={state} />
        <Segmented
          label="Filter by result"
          value={filter}
          onChange={setFilter}
          options={(Object.keys(filters) as Filter[]).map((f) => ({ value: f, label: filters[f].label }))}
        />
        <label className="relative">
          <span className="sr-only">Filter text</span>
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-faint" aria-hidden />
          <input
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder="Agent, tool, rule, namespace"
            className="h-8 w-64 rounded-sm border border-line bg-panel-2 pl-8 pr-3 text-[13px] text-ink outline-none placeholder:text-faint focus:border-accent"
          />
        </label>
        <button
          onClick={() => (paused ? resume() : setPaused(true))}
          className="press inline-flex h-8 items-center gap-2 rounded-sm border border-line-strong bg-panel-2 px-3 text-[13px] font-medium text-ink hover:bg-sunk"
        >
          {paused ? <Play className="h-3.5 w-3.5" aria-hidden /> : <Pause className="h-3.5 w-3.5" aria-hidden />}
          {paused ? `Resume${buffered.length ? ` (${buffered.length} new)` : ""}` : "Pause"}
        </button>
        <span className="tabular ml-auto text-[13px] text-muted">
          <Num value={shown.length} /> of <Num value={entries.length} />
        </span>
      </div>
      <EntryBrowser entries={shown} grafanaUrl={grafanaUrl} fresh={fresh} empty={entries.length ? "Nothing matches the filter" : undefined} />
    </section>
  );
}
