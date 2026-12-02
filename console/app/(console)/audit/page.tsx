import Link from "next/link";
import { redirect } from "next/navigation";
import { CircleCheck, CircleX, Search, ShieldCheck } from "lucide-react";
import { EntryBrowser } from "@/components/entries";
import { LinkButton, Notice, PageHeader } from "@/components/ui";
import { attempt } from "@/lib/attempt";
import { config } from "@/lib/config";
import { gateway } from "@/lib/gateway";
import { getSession } from "@/lib/session";
import { Rise } from "@/components/motion";
import { Select } from "@/components/select";
import type { AuditEntry, VerifyResult } from "@/lib/types";

export const metadata = { title: "Audit log" };

type Search = { q?: string; agent?: string; decision?: string; outcome?: string; limit?: string; verify?: string };

const outcomes = [
  ["forwarded", "Forwarded"],
  ["denied", "Denied"],
  ["approval-required", "Held for approval"],
  ["approval-pending", "Still waiting"],
  ["approved", "Human approved"],
  ["rejected-by-approver", "Human denied"],
  ["upstream-error", "Failed upstream"],
  ["output-filtered", "Output redacted"],
  ["session-tainted", "Session tainted"],
  ["tool-quarantined", "Tool quarantined"],
  ["tool-approved", "Tool trusted"],
];

const field = "h-10 rounded-sm border border-line bg-panel-2 px-3 text-[14px] text-ink outline-none placeholder:text-faint focus:border-accent";

export default async function AuditPage({ searchParams }: { searchParams: Promise<Search> }) {
  const session = await getSession();
  if (!session) redirect("/login");
  const sp = await searchParams;
  const limit = ["100", "500", "1000"].includes(sp.limit ?? "") ? sp.limit! : "200";

  const [[entries, error], [verify]] = await Promise.all([
    attempt(gateway.audit(session.key, { q: sp.q, agent: sp.agent, decision: sp.decision, outcome: sp.outcome, limit }), [] as AuditEntry[]),
    attempt(sp.verify ? gateway.verify(session.key) : Promise.resolve(null), null as VerifyResult | null),
  ]);
  const keep = new URLSearchParams(Object.entries(sp).filter(([k, v]) => k !== "verify" && v) as [string, string][]);
  keep.set("verify", "1");
  const filtered = Boolean(sp.q || sp.agent || sp.decision || sp.outcome);

  return (
    <>
      <PageHeader
        eyebrow="Tamper-evident record"
        title="Audit log"
        description="Every decision, human approval and refusal, written before the gateway acts. Each entry holds the hash of the one before it, so changing or deleting any entry breaks the chain from there on. Raw arguments are never stored, only what a call does."
        action={
          <LinkButton href={`/audit?${keep}`}>
            <ShieldCheck className="h-4 w-4" aria-hidden /> Verify the chain
          </LinkButton>
        }
      />

      {verify && (
        <Rise offset={6}>
        <div
          data-testid="verify-result"
          className={`mb-6 flex items-center gap-4 rounded-lg border p-5 ${verify.ok ? "border-allow/30 bg-allow/[0.07]" : "border-deny/30 bg-deny/[0.07]"}`}
        >
          {verify.ok ? (
            <CircleCheck className="h-7 w-7 shrink-0 text-allow" aria-hidden strokeWidth={1.75} />
          ) : (
            <CircleX className="h-7 w-7 shrink-0 text-deny" aria-hidden strokeWidth={1.75} />
          )}
          <div>
            <div className="text-[16px] font-medium text-ink">
              {verify.ok ? `Chain intact: all ${verify.lines.toLocaleString()} entries verified` : "Chain broken"}
            </div>
            <div className="text-[14px] text-muted">
              {verify.ok ? "Every hash matches its entry and links to the one before it: nothing was changed or removed." : verify.error}
            </div>
          </div>
        </div>
        </Rise>
      )}
      {error && <Notice>Could not reach the gateway: {error}</Notice>}

      <section className="rounded-lg border border-line bg-panel">
        <form className="flex flex-wrap items-center gap-3 border-b border-line px-5 py-4" action="/audit">
          <label className="relative min-w-64 flex-1">
            <span className="sr-only">Search</span>
            <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-faint" aria-hidden />
            <input name="q" defaultValue={sp.q} placeholder="Tool, rule, namespace, approval or session ID" className={`${field} w-full pl-9`} />
          </label>
          <label>
            <span className="sr-only">Agent</span>
            <input name="agent" defaultValue={sp.agent} placeholder="Agent" className={`${field} w-40`} />
          </label>
          <Select
            name="decision"
            label="Decision"
            defaultValue={sp.decision ?? ""}
            className="w-44"
            options={[
              { value: "", label: "Any decision" },
              { value: "allow", label: "Allow" },
              { value: "deny", label: "Deny" },
              { value: "approve", label: "Approve" },
            ]}
          />
          <Select
            name="outcome"
            label="Outcome"
            defaultValue={sp.outcome ?? ""}
            className="w-52"
            options={[{ value: "", label: "Any outcome" }, ...outcomes.map(([v, l]) => ({ value: v, label: l }))]}
          />
          <Select
            name="limit"
            label="Rows"
            defaultValue={limit}
            className="w-32"
            options={["100", "200", "500", "1000"].map((l) => ({ value: l, label: `${l} rows` }))}
          />
          <button className="press h-10 rounded-sm bg-ink px-5 text-[14px] font-medium text-ground hover:bg-ink-2">Search</button>
          {filtered && (
            <Link href="/audit" className="draw text-[14px] text-muted hover:text-ink">
              Clear
            </Link>
          )}
        </form>
        <div className="flex items-center justify-between px-5 py-2.5 text-[13px] text-muted">
          <span>{filtered ? "Matching entries" : "All entries"}, newest first</span>
          <span className="tabular">{entries.length} shown</span>
        </div>
        <EntryBrowser entries={entries} grafanaUrl={config.grafanaUrl} empty={filtered ? "No entry matches" : undefined} />
      </section>
    </>
  );
}
