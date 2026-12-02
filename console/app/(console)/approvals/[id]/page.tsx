import Link from "next/link";
import { notFound, redirect } from "next/navigation";
import { ChevronLeft } from "lucide-react";
import { Countdown } from "@/components/countdown";
import { LiveRefresh } from "@/components/live";
import { Diff, Flag, KeyValue, PageHeader, Panel, Pill } from "@/components/ui";
import { stateHelp, stateTone } from "@/lib/approval-state";
import { attempt } from "@/lib/attempt";
import { dateTime, outcomeLabel, ruleMeaning, target, type Tone } from "@/lib/format";
import { gateway } from "@/lib/gateway";
import { getSession } from "@/lib/session";
import type { AuditEntry } from "@/lib/types";
import { Decision } from "./decision";

export const metadata = { title: "Approval request" };

const stepText: Record<string, string> = {
  "approval-required": "Held for a human; not run",
  "approval-pending": "The agent retried while it was still waiting",
  approved: "Approved",
  "rejected-by-approver": "Denied",
  forwarded: "Ran once, using the approval",
  denied: "Retry refused",
  "decision-not-applied": "Decision not applied",
};
const dotFor: Record<Tone, string> = {
  allow: "bg-allow", run: "bg-run", held: "bg-held", deny: "bg-deny", taint: "bg-taint", fail: "bg-fail", neutral: "bg-faint", accent: "bg-accent",
};

export default async function ApprovalPage({ params }: { params: Promise<{ id: string }> }) {
  const session = await getSession();
  if (!session) redirect("/login");
  const { id } = await params;
  const r = await gateway.approval(session.key, id);
  if (!r) notFound();
  const [entries] = await attempt(gateway.audit(session.key, { q: id, limit: "50" }), [] as AuditEntry[]);
  const timeline = entries.filter((e) => e.approval_id === id).reverse();

  const expired = r.state === "pending" && r.expired;
  const open = r.state === "pending" && !r.expired;
  const state = expired ? "expired" : r.state;
  const isDiff = /^(---|\+\+\+|@@)/m.test(r.detail);
  const first = r.requests?.[0];

  return (
    <>
      <Link href="/approvals" className="draw mb-6 inline-flex items-center gap-1 text-[14px] text-muted hover:text-ink">
        <ChevronLeft className="h-4 w-4" aria-hidden /> Approvals
      </Link>
      <PageHeader
        eyebrow={`Approval request ${r.id.slice(0, 12)}`}
        title={
          <>
            {r.agent} wants to {first ? <span className="font-mono text-[26px]">{target(first)}</span> : <>run {r.tool}</>}
          </>
        }
        action={
          <>
            <Pill tone={stateTone[state]} title={stateHelp[state]}>
              {state}
            </Pill>
            <LiveRefresh outcomes={["approved", "rejected-by-approver", "forwarded", "denied", "approval-pending"]} />
          </>
        }
      />

      <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,380px)_minmax(0,1fr)]">
        <div className="space-y-6 lg:sticky lg:top-6">
          <Panel title="Why it was held">
            <p className="font-mono text-[13px] text-muted">{r.rule}</p>
            <p className="mt-2 text-[15px] leading-relaxed text-ink">{ruleMeaning(r.rule) ?? "A policy rule sends this call to a human."}</p>
            {(r.Flags?.length ?? 0) > 0 && (
              <div className="mt-3 flex flex-wrap gap-1">
                {r.Flags!.map((f) => (
                  <Flag key={f}>{f}</Flag>
                ))}
              </div>
            )}
          </Panel>

          {open && (
            <Panel title="Your decision">
              <div className="mb-4 flex items-center justify-between">
                <span className="text-[14px] text-muted">Expires in</span>
                <Countdown from={r.created_at} until={r.expires_at} />
              </div>
              <Decision id={r.id} />
              <p className="mt-4 text-[13px] leading-relaxed text-muted">
                Approving lets this exact call run once: the same tool, arguments, agent, policy version and target version. Anything
                different needs a new approval.
              </p>
            </Panel>
          )}

          <Panel title="Request">
            <div className="-my-2.5">
              <KeyValue
                items={[
                  ["Agent", r.agent],
                  ["Tool", <span key="t" className="font-mono text-[13px]">{r.tool}</span>],
                  [
                    "Targets",
                    <ul key="g" className="space-y-1">
                      {(r.requests ?? []).map((q, i) => (
                        <li key={i} className="font-mono text-[13px]">
                          {target(q)}
                        </li>
                      ))}
                    </ul>,
                  ],
                  ["Asked", dateTime(r.created_at)],
                  [open ? "Expires" : "Expired", dateTime(r.expires_at)],
                  ...(r.approver ? ([["Decided by", `${r.approver}, ${dateTime(r.decided_at)}`]] as [string, React.ReactNode][]) : []),
                  ...(r.used_at && !r.used_at.startsWith("0001-") ? ([["Ran", dateTime(r.used_at)]] as [string, React.ReactNode][]) : []),
                  ["Policy", <span key="p" className="font-mono text-[13px]">{r.policy_version}</span>],
                  ["Target version", <span key="v" className="break-all font-mono text-[12px]">{r.resource_version || "new object"}</span>],
                ]}
              />
            </div>
          </Panel>
        </div>

        <div className="space-y-6">
          <Panel
            title={isDiff ? "What would change" : "Details"}
            description={isDiff ? "A server-side dry run as the agent's service account, against the live object" : undefined}
          >
            {isDiff ? (
              <Diff text={r.detail} />
            ) : (
              <pre className="whitespace-pre-wrap rounded-md border border-line bg-panel-2 p-4 font-mono text-[13px] text-ink-2">
                {r.detail || "No further details."}
              </pre>
            )}
          </Panel>

          <Panel title="History" description="From the audit log">
            {timeline.length === 0 ? (
              <p className="text-[14px] text-muted">No audit entries for this request yet.</p>
            ) : (
              <ol className="relative space-y-5 border-l border-line pl-6" data-testid="timeline">
                {timeline.map((e, i) => {
                  const { tone } = outcomeLabel(e);
                  return (
                    <li key={e.hash} className="arrive-step relative" data-step={Math.min(i, 9)}>
                      <span aria-hidden className={`absolute -left-7.25 top-1.5 h-2.5 w-2.5 rounded-full ring-4 ring-panel ${dotFor[tone]}`} />
                      <div className="text-[14px] font-medium text-ink">
                        {stepText[e.outcome] ?? e.outcome}
                        {e.approver && e.outcome !== "forwarded" ? ` by ${e.approver}` : ""}
                      </div>
                      <div className="text-[13px] text-muted">
                        {dateTime(e.time)}
                        {e.agent ? ` · ${e.agent}` : ""}
                      </div>
                    </li>
                  );
                })}
              </ol>
            )}
          </Panel>
        </div>
      </div>
    </>
  );
}
