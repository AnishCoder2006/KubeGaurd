"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { AnimatePresence, motion } from "motion/react";
import { ArrowRight, ExternalLink, Link2, X } from "lucide-react";
import { clock, dateTime, flags, outcomeLabel, ruleMeaning, short, target, targets, traceUrl } from "@/lib/format";
import type { AuditEntry } from "@/lib/types";
import { Empty, Flag, KeyValue, OutcomePill, Th } from "./ui";

// The audit entries table (overview, live feed, audit search) and the details drawer it opens.

export function EntryTable({ entries, grafanaUrl, fresh, onSelect, empty }: {
  entries: AuditEntry[];
  grafanaUrl: string;
  fresh?: Set<string>; // hashes of rows that just arrived (flash)
  onSelect?: (e: AuditEntry) => void;
  empty?: string;
}) {
  if (entries.length === 0)
    return <Empty title={empty ?? "No decisions yet"}>Tool calls through the gateway show up here as they happen.</Empty>;
  return (
    <div className="overflow-x-auto">
      <table className="w-full min-w-[900px] border-collapse text-[14px]" data-testid="entries">
        <thead>
          <tr className="border-b border-line">
            <Th className="w-24">Time</Th>
            <Th className="w-44">Result</Th>
            <Th>Call</Th>
            <Th>Target</Th>
            <Th>Rule</Th>
            <Th className="w-28">Trace</Th>
          </tr>
        </thead>
        <tbody className="rows-in">
          {entries.map((e) => {
            const trace = traceUrl(grafanaUrl, e.trace_id);
            const fl = flags(e.requests);
            return (
              <motion.tr
                key={e.hash}
                // A row that just arrived on the live stream drops in; rows already there don't move.
                initial={fresh?.has(e.hash) ? { opacity: 0, y: -10 } : false}
                animate={{ opacity: 1, y: 0 }}
                transition={{ type: "spring", stiffness: 380, damping: 32 }}
                data-outcome={e.outcome}
                data-rule={e.rule}
                onClick={onSelect ? () => onSelect(e) : undefined}
                className={`border-b border-line align-top last:border-0 ${onSelect ? "row-hover cursor-pointer hover:bg-sunk/45" : ""} ${
                  fresh?.has(e.hash) ? "arrive" : ""
                }`}
              >
                <td className="whitespace-nowrap py-3 pl-5 pr-4 font-mono text-[13px] text-muted" title={dateTime(e.time)}>
                  {onSelect ? (
                    <button
                      type="button"
                      onClick={(ev) => {
                        ev.stopPropagation();
                        onSelect(e);
                      }}
                      className="draw"
                      aria-label={`Details of the ${e.tool} call at ${clock(e.time)}`}
                    >
                      {clock(e.time)}
                    </button>
                  ) : (
                    clock(e.time)
                  )}
                </td>
                <td className="py-3 pr-4">
                  <OutcomePill entry={e} />
                  {e.redactions ? <div className="mt-1 text-[13px] text-muted">{e.redactions} secret{e.redactions === 1 ? "" : "s"} masked</div> : null}
                </td>
                <td className="py-3 pr-4">
                  <div className="font-mono text-[13px] text-ink">{e.tool}</div>
                  <div className="text-[13px] text-muted">{e.agent || (e.approver ? `approver ${e.approver}` : "")}</div>
                </td>
                <td className="max-w-[17rem] py-3 pr-4">
                  <div className="truncate font-mono text-[13px] text-ink-2" title={targets(e.requests)}>
                    {targets(e.requests) || <span className="text-faint">-</span>}
                  </div>
                  {fl.length > 0 && (
                    <div className="mt-1.5 flex flex-wrap gap-1">
                      {fl.map((f) => (
                        <Flag key={f}>{f}</Flag>
                      ))}
                    </div>
                  )}
                </td>
                <td className="py-3 pr-4 font-mono text-[13px] text-ink-2" title={ruleMeaning(e.rule)}>
                  {e.approval_id ? (
                    <Link onClick={(ev) => ev.stopPropagation()} className="draw whitespace-nowrap text-run-ink" href={`/approvals/${e.approval_id}`}>
                      {e.rule.split("+")[0]}
                    </Link>
                  ) : (
                    <span className="whitespace-nowrap">{e.rule.split("+")[0]}</span>
                  )}
                  {e.rule.includes("+") && (
                    <div className="font-sans text-[13px] text-muted">{e.rule.split("+").slice(1).join(", ").replaceAll("-", " ")}</div>
                  )}
                </td>
                <td className="whitespace-nowrap py-3 pr-5 text-[13px]">
                  {trace ? (
                    <a
                      href={trace}
                      target="_blank"
                      rel="noreferrer"
                      onClick={(ev) => ev.stopPropagation()}
                      className="draw inline-flex items-center gap-1 font-mono text-run-ink"
                    >
                      {short(e.trace_id)}
                      <ExternalLink className="h-3 w-3" aria-hidden />
                    </a>
                  ) : (
                    <span className="text-faint">-</span>
                  )}
                </td>
              </motion.tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

// The table with a details drawer.
export function EntryBrowser(props: { entries: AuditEntry[]; grafanaUrl: string; fresh?: Set<string>; empty?: string }) {
  const [selected, setSelected] = useState<AuditEntry | null>(null);
  return (
    <>
      <EntryTable {...props} onSelect={setSelected} />
      <AnimatePresence>
        {selected && <EntryDrawer key="drawer" entry={selected} grafanaUrl={props.grafanaUrl} onClose={() => setSelected(null)} />}
      </AnimatePresence>
    </>
  );
}

function sentence(e: AuditEntry): string {
  const who = e.agent || (e.approver ? `Approver ${e.approver}` : "The gateway");
  switch (e.outcome) {
    case "forwarded":
      return e.decision === "allow" ? `${who} called ${e.tool}; the gateway allowed it and passed it on.` : `${who} retried ${e.tool} after a human approved it; it ran once.`;
    case "denied":
      return `${who} called ${e.tool}; the gateway refused it.`;
    case "approval-required":
      return `${who} called ${e.tool}; the gateway held it for a human. It was not run.`;
    case "approval-pending":
      return `${who} retried ${e.tool} while it was still waiting for a human.`;
    case "approved":
      return `${e.approver} approved ${e.agent}'s ${e.tool} call.`;
    case "rejected-by-approver":
      return `${e.approver} denied ${e.agent}'s ${e.tool} call.`;
    case "session-tainted":
      return `${who} read untrusted output with ${e.tool}; every later change in this session needs a human.`;
    case "output-filtered":
      return `The result of ${e.tool} had secrets masked${e.truncated ? " and was cut at the size limit" : ""} before ${who} saw it.`;
    case "upstream-error":
      return `The gateway let ${e.tool} through, but the MCP server or the cluster failed it.`;
    case "tool-quarantined":
      return `The definition of ${e.tool} changed since it was reviewed, so it was quarantined.`;
    case "tool-approved":
      return `${e.approver} trusted a new definition of ${e.tool}.`;
    default:
      return `${who}: ${e.tool}, ${e.outcome}.`;
  }
}

function EntryDrawer({ entry: e, grafanaUrl, onClose }: { entry: AuditEntry; grafanaUrl: string; onClose: () => void }) {
  const trace = traceUrl(grafanaUrl, e.trace_id);
  const meaning = ruleMeaning(e.rule);
  const { label } = outcomeLabel(e);
  useEffect(() => {
    const k = (ev: KeyboardEvent) => ev.key === "Escape" && onClose();
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [onClose]);
  // In a portal on <body>, so no animated ancestor can become the drawer's containing block.
  return createPortal(
    <div className="fixed inset-0 z-40 flex justify-end" role="dialog" aria-modal="true" aria-label={`${label}: ${e.tool}`}>
      <motion.button
        aria-label="Close details"
        className="absolute inset-0 bg-ink/25"
        onClick={onClose}
        initial={{ opacity: 0 }}
        animate={{ opacity: 1 }}
        exit={{ opacity: 0 }}
        transition={{ duration: 0.2 }}
      />
      <motion.aside
        // A sheet from the right edge: a damped spring in, a quick ease out.
        initial={{ x: "100%" }}
        animate={{ x: 0, transition: { type: "spring", stiffness: 340, damping: 36 } }}
        exit={{ x: "100%", transition: { duration: 0.2, ease: [0.4, 0, 1, 1] } }}
        className="relative flex h-full w-full max-w-[540px] flex-col overflow-y-auto border-l border-line bg-panel-2 shadow-[0_0_48px_-12px_rgb(0_0_0/0.35)]"
      >
        <header className="sticky top-0 flex items-start justify-between gap-4 border-b border-line bg-panel-2 px-6 py-5">
          <div>
            <OutcomePill entry={e} />
            <h2 className="mt-3 font-mono text-[17px] font-medium text-ink">{e.tool}</h2>
            <p className="mt-1 text-[13px] text-muted">{dateTime(e.time)}</p>
          </div>
          <button onClick={onClose} aria-label="Close" className="press flex h-9 w-9 items-center justify-center rounded-sm border border-line hover:bg-sunk">
            <X className="h-4 w-4" aria-hidden />
          </button>
        </header>

        <div className="space-y-7 px-6 py-6">
          <section>
            <p className="text-[16px] leading-relaxed text-ink">{sentence(e)}</p>
            {meaning && (
              <p className="mt-3 rounded-md border border-line bg-panel px-4 py-3 text-[14px] leading-relaxed text-ink-2">
                <span className="font-mono text-[13px] text-muted">{e.rule}</span>
                <br />
                {meaning}
              </p>
            )}
          </section>

          {(e.requests?.length ?? 0) > 0 && (
            <section>
              <h3 className="mb-2 text-[13px] font-medium text-muted">What the call does</h3>
              <ul className="space-y-2">
                {e.requests!.map((r, i) => (
                  <li key={i} className="rounded-md border border-line bg-panel px-4 py-3">
                    <div className="font-mono text-[13px] text-ink">{target(r)}</div>
                    {r.apiVersion && <div className="mt-0.5 font-mono text-[12px] text-muted">{r.apiVersion}</div>}
                    {(r.flags?.length ?? 0) > 0 && (
                      <div className="mt-2 flex flex-wrap gap-1">
                        {r.flags!.map((f) => (
                          <Flag key={f}>{f}</Flag>
                        ))}
                      </div>
                    )}
                  </li>
                ))}
              </ul>
            </section>
          )}

          <section>
            <h3 className="mb-1 text-[13px] font-medium text-muted">Details</h3>
            <KeyValue
              items={[
                ["Agent", e.agent || "-"],
                ...(e.approver ? ([["Approver", e.approver]] as [string, React.ReactNode][]) : []),
                ["Decision", `${e.decision} (${e.outcome})`],
                ["Session", <span key="s" className="font-mono text-[13px]">{e.session || "-"}</span>],
                ...(e.approval_id
                  ? ([
                      [
                        "Approval",
                        <Link key="a" href={`/approvals/${e.approval_id}`} className="draw font-mono text-[13px] text-run-ink">
                          {e.approval_id}
                        </Link>,
                      ],
                    ] as [string, React.ReactNode][])
                  : []),
                ["Policy", <span key="p" className="font-mono text-[13px]">{e.policy_version}</span>],
                ...(e.fingerprint ? ([["Tool fingerprint", <span key="f" className="break-all font-mono text-[12px]">{e.fingerprint}</span>]] as [string, React.ReactNode][]) : []),
                ...(e.redactions ? ([["Redacted", `${e.redactions} value${e.redactions === 1 ? "" : "s"}${e.truncated ? ", output cut" : ""}`]] as [string, React.ReactNode][]) : []),
              ]}
            />
            {trace && (
              <a href={trace} target="_blank" rel="noreferrer" className="press mt-4 inline-flex h-10 items-center gap-2 rounded-sm border border-line-strong bg-panel px-4 text-[14px] font-medium text-ink hover:bg-sunk">
                Open trace in Grafana <ExternalLink className="h-3.5 w-3.5" aria-hidden />
              </a>
            )}
          </section>

          <section>
            <h3 className="mb-2 flex items-center gap-2 text-[13px] font-medium text-muted">
              <Link2 className="h-3.5 w-3.5" aria-hidden /> Place in the hash chain
            </h3>
            <div className="flex items-center gap-2 font-mono text-[12px]">
              <span className="min-w-0 flex-1 truncate rounded-sm border border-line bg-panel px-2 py-1.5 text-muted" title={e.prev || "first entry"}>
                {e.prev ? e.prev.slice(0, 20) + "…" : "first entry"}
              </span>
              <ArrowRight className="h-3.5 w-3.5 shrink-0 text-faint" aria-hidden />
              <span className="min-w-0 flex-1 truncate rounded-sm border border-line-strong bg-panel px-2 py-1.5 text-ink" title={e.hash}>
                {e.hash.slice(0, 20)}…
              </span>
            </div>
            <p className="mt-2 text-[13px] text-muted">
              This entry&apos;s hash covers its contents and the previous hash: changing or removing any earlier entry breaks every hash after it.
            </p>
          </section>

          <details className="group">
            <summary className="cursor-pointer text-[13px] font-medium text-muted hover:text-ink">Raw audit entry</summary>
            <pre className="mt-2 overflow-x-auto rounded-md border border-line bg-panel p-3 font-mono text-[12px] leading-relaxed text-ink-2">
              {JSON.stringify(e, null, 2)}
            </pre>
          </details>
        </div>
      </motion.aside>
    </div>,
    document.body,
  );
}
