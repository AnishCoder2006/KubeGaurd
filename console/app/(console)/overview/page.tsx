import Link from "next/link";
import { redirect } from "next/navigation";
import { DecisionChart } from "@/components/decision-chart";
import { EntryBrowser } from "@/components/entries";
import { LiveRefresh } from "@/components/live";
import { Num, Rise, Segmented } from "@/components/motion";
import { Bar, Notice, PageHeader, Panel } from "@/components/ui";
import { attempt } from "@/lib/attempt";
import { config } from "@/lib/config";
import { pct, ruleMeaning } from "@/lib/format";
import { gateway } from "@/lib/gateway";
import { getSession } from "@/lib/session";

export const metadata = { title: "Overview" };

// window -> buckets: one bar a minute for an hour, every 30 minutes for a day, every 4 hours for a week
const WINDOWS = { "1h": { buckets: 60, label: "Last hour", short: "1h" }, "24h": { buckets: 48, label: "Last 24 hours", short: "24h" }, "168h": { buckets: 42, label: "Last 7 days", short: "7d" } } as const;
type Win = keyof typeof WINDOWS;

function Headline({ label, value, of, tone, hint }: { label: string; value: number; of?: number; tone?: string; hint?: string }) {
  const share = of ? Math.round((value / of) * 100) : null;
  return (
    <div className="lift h-full rounded-lg border border-line bg-panel p-5">
      <div className="text-[13px] font-medium text-muted">{label}</div>
      <Num value={value} className="tabular mt-3 block text-[40px] font-medium leading-none tracking-[-0.03em] text-ink" />
      {of !== undefined ? (
        <div className="mt-4">
          <Bar value={share ?? 0} tone={tone} />
          <div className="mt-2 text-[13px] text-muted">{pct(value, of)} of tool calls</div>
        </div>
      ) : (
        <div className="mt-4 h-1" />
      )}
      {hint && <div className="mt-2 text-[13px] text-muted">{hint}</div>}
    </div>
  );
}

function Row({ label, value, href, tone = "text-ink", note }: { label: string; value: number | string; href?: string; tone?: string; note?: string }) {
  const body = (
    <div className="flex items-baseline justify-between gap-4 py-3">
      <div>
        <div className="text-[14px] text-ink">{label}</div>
        {note && <div className="text-[13px] text-muted">{note}</div>}
      </div>
      <div className={`tabular text-[20px] font-medium ${tone}`}>{typeof value === "number" ? <Num value={value} /> : value}</div>
    </div>
  );
  return href ? (
    <Link href={href} className="block rounded-sm transition-colors duration-150 hover:bg-sunk/50">
      {body}
    </Link>
  ) : (
    body
  );
}

export default async function OverviewPage({ searchParams }: { searchParams: Promise<{ window?: string }> }) {
  const session = await getSession();
  if (!session) redirect("/login");
  const { window: w } = await searchParams;
  const win: Win = w && w in WINDOWS ? (w as Win) : "1h";

  const [[summary, error], [recent]] = await Promise.all([
    attempt(gateway.summary(session.key, win, WINDOWS[win].buckets), null),
    attempt(gateway.audit(session.key, { limit: "8" }), []),
  ]);
  const maxRule = Math.max(1, ...(summary?.deny_rules ?? []).map((r) => r.count));

  return (
    <>
      <PageHeader
        eyebrow={WINDOWS[win].label}
        title="Gateway overview"
        description="Every tool call an agent makes passes through the gateway. These numbers come from its hash-chained audit log."
        action={
          <>
            <Segmented
              label="Time window"
              value={win}
              options={(Object.keys(WINDOWS) as Win[]).map((x) => ({ value: x, label: WINDOWS[x].short, href: `/overview?window=${x}` }))}
            />
            <LiveRefresh />
          </>
        }
      />

      {error && <Notice>Could not reach the gateway: {error}</Notice>}
      {summary && summary.pending_now > 0 && (
        <Notice
          tone="held"
          action={
            <Link href="/approvals" className="press shrink-0 rounded-sm bg-ink px-3 py-1.5 text-[13px] font-medium text-ground">
              Review
            </Link>
          }
        >
          <strong className="font-semibold">{summary.pending_now}</strong> call{summary.pending_now === 1 ? " is" : "s are"} waiting for
          a human decision. Each expires 10 minutes after it was asked.
        </Notice>
      )}
      {summary && summary.quarantined_now > 0 && (
        <Notice
          tone="deny"
          action={
            <Link href="/tools" className="press shrink-0 rounded-sm bg-ink px-3 py-1.5 text-[13px] font-medium text-ground">
              Review
            </Link>
          }
        >
          <strong className="font-semibold">{summary.quarantined_now}</strong> tool{summary.quarantined_now === 1 ? "" : "s"} changed since
          {summary.quarantined_now === 1 ? " it was" : " they were"} reviewed and {summary.quarantined_now === 1 ? "is" : "are"} quarantined.
        </Notice>
      )}

      {summary && (
        <>
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4" data-testid="stats">
            <Rise delay={40}>
              <Headline label="Tool calls" value={summary.calls} hint={summary.calls ? "Answered by the gateway, every one audited" : "None yet in this window"} />
            </Rise>
            <Rise delay={90}>
              <Headline label="Allowed" value={summary.allowed} of={summary.calls} tone="fill-allow" />
            </Rise>
            <Rise delay={140}>
              <Headline label="Held for a human" value={summary.held} of={summary.calls} tone="fill-held" />
            </Rise>
            <Rise delay={190}>
              <Headline label="Denied" value={summary.denied} of={summary.calls} tone="fill-deny" />
            </Rise>
          </div>

          <Panel className="mt-6" title="Decisions over time" description={`${WINDOWS[win].label}, by what the gateway did with each tool call`}>
            <DecisionChart series={summary.series} />
          </Panel>

          <div className="mt-6 grid gap-6 lg:grid-cols-5">
            <Panel className="lg:col-span-3" title="Why calls were refused" description="Refusals by the rule or check that stopped them">
              {summary.deny_rules.length === 0 ? (
                <p className="py-6 text-center text-[14px] text-muted">Nothing was refused in this window.</p>
              ) : (
                <ul className="space-y-4">
                  {summary.deny_rules.map((r) => (
                    <li key={r.rule}>
                      <div className="flex items-baseline justify-between gap-4">
                        <span className="font-mono text-[13px] text-ink">{r.rule}</span>
                        <span className="tabular text-[14px] font-medium text-ink">{r.count}</span>
                      </div>
                      <div className="mt-1.5">
                        <Bar value={(r.count / maxRule) * 100} tone="fill-deny" />
                      </div>
                      {ruleMeaning(r.rule) && <p className="mt-1.5 text-[13px] text-muted">{ruleMeaning(r.rule)}</p>}
                    </li>
                  ))}
                </ul>
              )}
            </Panel>
            <Panel className="lg:col-span-2" title="Safety checks" description="What the gateway caught beyond allow and deny">
              <div className="-my-3 divide-y divide-line">
                <Row
                  label="Tools pinned"
                  value={summary.quarantined_now ? `${summary.quarantined_now} changed` : `${summary.tools_pinned} match`}
                  tone={summary.quarantined_now ? "text-deny-ink" : "text-allow-ink"}
                  note="Definitions checked on every call"
                  href="/tools"
                />
                <Row label="Ran after approval" value={summary.run_after_approval} note="Approved by a human, run once" />
                <Row label="Human decisions" value={`${summary.human_approved} / ${summary.human_denied}`} note="Approved / denied" href="/approvals" />
                <Row label="Tainted sessions" value={summary.tainted_sessions} tone={summary.tainted_sessions ? "text-taint-ink" : "text-ink"} note="Read logs or events; every write then needs a human" />
                <Row label="Outputs redacted" value={summary.redacted} note="Secrets masked before the agent saw them" />
                <Row label="Failed upstream" value={summary.upstream_errors} note="Let through, then refused by the cluster" />
              </div>
            </Panel>
          </div>
        </>
      )}

      <Panel
        className="mt-6"
        title="Latest decisions"
        flush
        action={
          <Link href="/activity" className="draw text-[13px] font-medium text-run-ink">
            Open live activity
          </Link>
        }
      >
        <EntryBrowser entries={recent} grafanaUrl={config.grafanaUrl} />
      </Panel>
    </>
  );
}
