import { redirect } from "next/navigation";
import { TriangleAlert } from "lucide-react";
import { BacktestView, decisionTone, ruleYaml } from "@/components/backtest";
import { Empty, Notice, PageHeader, Panel, Pill, Th } from "@/components/ui";
import { attempt } from "@/lib/attempt";
import { dateTime } from "@/lib/format";
import { gateway } from "@/lib/gateway";
import { getSession } from "@/lib/session";
import type { Decision, PolicyView, Suggestion, Suggestions } from "@/lib/types";
import { CopyButton } from "./copy-button";
import { Playground } from "./playground";

export const metadata = { title: "Rules" };

const kindLabel: Record<Suggestion["kind"], string> = {
  "human-refusals": "Approvers keep refusing it",
  "cluster-refusals": "The cluster keeps refusing it",
  "routine-approvals": "Approvers always approve it",
};
const decisionWord: Record<Decision, string> = { allow: "allow", approve: "ask a human", deny: "deny" };

function SuggestionCard({ s }: { s: Suggestion }) {
  return (
    <article className="rounded-lg border border-line bg-panel p-6" data-testid="suggestion">
      <div className="flex flex-wrap items-center gap-2">
        <Pill tone={s.loosens ? "held" : "accent"} dot={false}>
          {s.loosens ? "Loosens the policy" : "Tightens the policy"}
        </Pill>
        <span className="text-[13px] text-muted">
          {kindLabel[s.kind]} · {s.evidence} times · {s.agents.join(", ")}
        </span>
      </div>
      <h3 className="mt-3 text-[18px] font-medium tracking-[-0.015em] text-ink">{s.title}</h3>
      <p className="mt-1.5 max-w-[60rem] text-[14px] leading-relaxed text-ink-2">{s.why}</p>
      {s.loosens && (
        <p className="mt-3 flex items-start gap-2 text-[13px] leading-relaxed text-held-ink">
          <TriangleAlert className="mt-0.5 h-4 w-4 shrink-0" aria-hidden />
          This lets calls through without a human. Prefer narrowing the rule that holds them; never adopt it for calls held
          because a session read logs or events.
        </p>
      )}
      <pre className="mt-4 overflow-x-auto rounded-md border border-line bg-panel-2 px-4 py-3 font-mono text-[13px] leading-relaxed text-ink">
        {ruleYaml(s.rule)}
      </pre>
      <div className="mt-4">
        <BacktestView bt={s.backtest} />
      </div>
      <div className="mt-4 flex flex-wrap items-center gap-3 border-t border-line pt-4">
        <CopyButton text={ruleYaml(s.rule)} />
        <span className="text-[13px] text-muted">
          Latest evidence {s.examples[0] ? dateTime(s.examples[0].time) : "-"}. Adopt it through a pull request to policies/base.yaml.
        </span>
      </div>
    </article>
  );
}

export default async function RulesPage({ searchParams }: { searchParams: Promise<{ name?: string; when?: string; decision?: string }> }) {
  const session = await getSession();
  if (!session) redirect("/login");
  const sp = await searchParams;
  const [[policy, error], [suggested]] = await Promise.all([
    attempt(gateway.policy(session.key), null as PolicyView | null),
    attempt(gateway.suggestions(session.key), { scanned: 0, suggestions: [] } as Suggestions),
  ]);
  const initial = {
    name: sp.name ?? "",
    when: sp.when ?? "",
    decision: (["allow", "approve", "deny"].includes(sp.decision ?? "") ? sp.decision : "deny") as Decision,
  };

  return (
    <>
      <PageHeader
        eyebrow="Policy from experience"
        title="Rules"
        description="Draft rules found in the audit log, a playground to replay any rule against past calls, and the policy as it is enforced. Drafts are never applied here: a rule changes only through a reviewed pull request to policies/base.yaml."
      />
      {error && <Notice>Could not reach the gateway: {error}</Notice>}

      <section className="mb-10" aria-labelledby="suggested-h">
        <h2 id="suggested-h" className="mb-1 text-[17px] font-semibold text-ink">
          Suggested from the audit log
        </h2>
        <p className="mb-4 text-[14px] text-muted">
          From the last {suggested.scanned.toLocaleString("en")} entries: calls approvers always refuse, calls the cluster refuses
          after the gateway let them through, and held calls approvers always approve. Each draft shows what it would have changed.
        </p>
        {suggested.suggestions.length ? (
          <div className="space-y-4" data-testid="suggestions">
            {suggested.suggestions.map((s) => (
              <SuggestionCard key={s.id} s={s} />
            ))}
          </div>
        ) : (
          <div className="rounded-lg border border-dashed border-line-strong" data-testid="no-suggestions">
            <Empty title="No patterns yet">A pattern needs at least two matching calls in the audit log before it is suggested.</Empty>
          </div>
        )}
      </section>

      <Panel className="mb-10" title="Try a rule" description="Write a condition, choose what it decides, and see which past calls it would have changed.">
        <div id="playground">
          <Playground initial={initial} />
        </div>
      </Panel>

      <Panel
        title="Policy in force"
        description={policy ? `Version ${policy.version}. Checked in order; the first rule that matches decides. Nothing matches: ${decisionWord[policy.default]}.` : undefined}
        flush
      >
        {policy ? (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[800px] border-collapse text-[14px]" data-testid="policy">
              <thead>
                <tr className="border-b border-line">
                  <Th className="w-12">#</Th>
                  <Th>Rule</Th>
                  <Th className="w-36">Decides</Th>
                  <Th>When</Th>
                </tr>
              </thead>
              <tbody className="rows-in">
                {policy.rules.map((r, i) => (
                  <tr key={r.name} className="border-b border-line align-top last:border-0">
                    <td className="tabular py-3 pl-5 pr-4 font-mono text-[13px] text-faint">{i + 1}</td>
                    <td className="py-3 pr-4 font-mono text-[13px] text-ink">{r.name}</td>
                    <td className="py-3 pr-4">
                      <Pill tone={decisionTone[r.decision]}>{decisionWord[r.decision]}</Pill>
                    </td>
                    <td className="py-3 pr-5 font-mono text-[12.5px] leading-relaxed text-ink-2">{r.when}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <Empty title="Policy unavailable" />
        )}
      </Panel>
    </>
  );
}
