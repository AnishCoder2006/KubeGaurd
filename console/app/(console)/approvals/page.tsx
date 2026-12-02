import Link from "next/link";
import { redirect } from "next/navigation";
import { ArrowRight } from "lucide-react";
import { Countdown } from "@/components/countdown";
import { LiveRefresh } from "@/components/live";
import { Num, Rise, StaggerList } from "@/components/motion";
import { Empty, Flag, Notice, PageHeader, Panel, Pill, Th } from "@/components/ui";
import { attempt } from "@/lib/attempt";
import { stateHelp, stateTone } from "@/lib/approval-state";
import { dateTime, flags, ruleMeaning, targets } from "@/lib/format";
import { gateway } from "@/lib/gateway";
import { getSession } from "@/lib/session";
import type { ApprovalRequest } from "@/lib/types";

export const metadata = { title: "Approvals" };

function PendingCard({ r }: { r: ApprovalRequest }) {
  const fl = flags(r.requests);
  return (
    <Link href={`/approvals/${r.id}`} data-testid="pending-card" className="lift flex h-full flex-col rounded-lg border border-line bg-panel p-5">
      <div className="flex items-start justify-between gap-4">
        <Pill tone="held">Waiting for you</Pill>
        <Countdown from={r.created_at} until={r.expires_at} bar />
      </div>
      <div className="mt-4 text-[13px] text-muted">{r.agent} wants to run</div>
      <div className="mt-0.5 font-mono text-[16px] font-medium text-ink">{r.tool}</div>
      <div className="mt-2 font-mono text-[13px] text-ink-2">{targets(r.requests)}</div>
      {fl.length > 0 && (
        <div className="mt-2 flex flex-wrap gap-1">
          {fl.map((f) => (
            <Flag key={f}>{f}</Flag>
          ))}
        </div>
      )}
      <p className="mt-4 flex-1 text-[14px] leading-relaxed text-muted">{ruleMeaning(r.rule) ?? r.rule}</p>
      <div className="mt-5 flex items-center justify-between border-t border-line pt-4">
        <span className="text-[13px] text-muted">Asked {dateTime(r.created_at)}</span>
        <span className="inline-flex items-center gap-1.5 text-[14px] font-medium text-run-ink">
          Review <ArrowRight className="h-4 w-4" aria-hidden />
        </span>
      </div>
    </Link>
  );
}

export default async function ApprovalsPage() {
  const session = await getSession();
  if (!session) redirect("/login");
  const [[pending, error], [history]] = await Promise.all([
    attempt(gateway.approvals(session.key, "pending"), [] as ApprovalRequest[]),
    attempt(gateway.approvals(session.key, "all", 50), [] as ApprovalRequest[]),
  ]);
  return (
    <>
      <PageHeader
        eyebrow="Human in the loop"
        title="Approvals"
        description="Calls a policy rule sends to a human. Nothing runs until you approve; the agent then retries the identical call, once, within 10 minutes. If the target changes in between, the approval goes stale."
        action={<LiveRefresh outcomes={["approval-required", "approval-pending", "approved", "rejected-by-approver", "forwarded", "denied"]} />}
      />
      {error && <Notice>Could not reach the gateway: {error}</Notice>}

      <h2 className="mb-3 text-[15px] font-semibold text-ink">
        Waiting for a decision <Num value={pending.length} className="tabular ml-1 text-muted" />
      </h2>
      {pending.length ? (
        <div data-testid="pending">
          <StaggerList className="grid gap-4 md:grid-cols-2 xl:grid-cols-3" items={pending.map((r) => ({ id: r.id, node: <PendingCard r={r} /> }))} />
        </div>
      ) : (
        <Rise>
          <div className="rounded-lg border border-dashed border-line-strong">
            <Empty title="Nothing is waiting">When a rule holds a call, it shows up here with what it would change.</Empty>
          </div>
        </Rise>
      )}

      <Panel className="mt-10" title="Recent requests" description="The last 50, newest first" flush>
        {history.length ? (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[900px] border-collapse text-[14px]" data-testid="history">
              <thead>
                <tr className="border-b border-line">
                  <Th>Request</Th>
                  <Th>State</Th>
                  <Th>Call</Th>
                  <Th>Target</Th>
                  <Th>Rule</Th>
                  <Th>Decided by</Th>
                </tr>
              </thead>
              <tbody>
                {history.map((r) => (
                  <tr key={r.id} className="border-b border-line align-top last:border-0">
                    <td className="py-3 pl-5 pr-4">
                      <Link href={`/approvals/${r.id}`} className="draw font-mono text-[13px] text-run-ink">
                        {r.id.slice(0, 12)}
                      </Link>
                      <div className="text-[13px] text-muted">{dateTime(r.created_at)}</div>
                    </td>
                    <td className="py-3 pr-4">
                      <Pill tone={stateTone[r.state]} title={stateHelp[r.state]}>
                        {r.state}
                      </Pill>
                    </td>
                    <td className="py-3 pr-4">
                      <div className="font-mono text-[13px] text-ink">{r.tool}</div>
                      <div className="text-[13px] text-muted">{r.agent}</div>
                    </td>
                    <td className="max-w-xs py-3 pr-4 font-mono text-[13px] text-ink-2">{targets(r.requests)}</td>
                    <td className="py-3 pr-4 font-mono text-[13px] text-ink-2">{r.rule}</td>
                    <td className="py-3 pr-5 text-[13px] text-muted">
                      {r.approver ? (
                        <>
                          <span className="text-ink">{r.approver}</span>
                          <div>{dateTime(r.decided_at)}</div>
                        </>
                      ) : (
                        "-"
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <Empty title="No approval requests yet" />
        )}
      </Panel>
    </>
  );
}
