import { redirect } from "next/navigation";
import { ShieldCheck } from "lucide-react";
import { LiveRefresh } from "@/components/live";
import { Diff, Notice, PageHeader, Panel, Pill } from "@/components/ui";
import { attempt } from "@/lib/attempt";
import { gateway } from "@/lib/gateway";
import { getSession } from "@/lib/session";
import type { Summary, ToolView } from "@/lib/types";
import { TrustButton } from "./trust-button";

export const metadata = { title: "Tool pins" };

const steps = [
  ["Fingerprint", "Each tool's whole definition (name, description, input schema) is turned into canonical JSON (RFC 8785) and hashed with SHA-256."],
  ["Check on every call", "Before a call goes through, the gateway lists the MCP server's tools again and compares every fingerprint with the reviewed pins."],
  ["Quarantine on change", "A changed or unknown tool is refused until an approver reads the change and trusts that exact definition. A rug pull is stopped on its next call."],
];

export default async function ToolsPage() {
  const session = await getSession();
  if (!session) redirect("/login");
  const [[tools, error], [summary]] = await Promise.all([
    attempt(gateway.tools(session.key), [] as ToolView[]),
    attempt(gateway.summary(session.key, "1h", 1), null as Summary | null),
  ]);
  const pinned = summary?.tools_pinned ?? 0;

  return (
    <>
      <PageHeader
        eyebrow="Supply-chain protection"
        title="Tool pins"
        description="An MCP server can change what a tool says it does after you reviewed it: a rug pull. The gateway pins every tool definition and refuses one that changed."
        action={<LiveRefresh outcomes={["tool-quarantined", "tool-approved"]} />}
      />
      {error && <Notice>Could not reach the gateway: {error}</Notice>}

      {!error && tools.length === 0 && (
        <section className="mb-8 flex items-start gap-4 rounded-lg border border-allow/30 bg-allow/[0.07] p-6" data-testid="no-quarantine">
          <ShieldCheck className="mt-0.5 h-6 w-6 shrink-0 text-allow" aria-hidden strokeWidth={1.75} />
          <div>
            <h2 className="text-[17px] font-medium text-ink">
              {pinned ? `All ${pinned} tools match their reviewed definitions` : "No tool is quarantined"}
            </h2>
            <p className="mt-1 text-[14px] text-muted">Checked again on every call. Nothing is waiting for review.</p>
          </div>
        </section>
      )}

      <div className="space-y-6">
        {tools.map((t) => (
          <Panel
            key={t.name + t.fingerprint}
            title={
              <span className="flex flex-wrap items-center gap-3">
                <span className="font-mono text-[16px]">{t.name}</span>
                <Pill tone="deny">{t.reason === "new" ? "Not in the pins" : "Definition changed"}</Pill>
              </span>
            }
            description={<span className="font-mono">fingerprint {t.fingerprint.slice(0, 24)}…</span>}
          >
            <p className="mb-4 max-w-[70ch] text-[14px] leading-relaxed text-ink-2">
              Read the change before trusting it. A description is text the agent reads as instructions, so a changed description can tell it
              to do something else entirely.
            </p>
            <Diff text={t.diff} />
            <div className="mt-5 flex flex-wrap items-center justify-between gap-4 border-t border-line pt-5">
              <p className="max-w-[60ch] text-[13px] text-muted">
                Trusting it lasts until the gateway restarts. To keep it for good, regenerate the pins (make pins) and commit them.
              </p>
              <TrustButton name={t.name} fingerprint={t.fingerprint} />
            </div>
          </Panel>
        ))}
      </div>

      <h2 className="mb-3 mt-10 text-[15px] font-semibold text-ink">How pinning works</h2>
      <ol className="grid gap-4 md:grid-cols-3">
        {steps.map(([title, text], i) => (
          <li key={title} className="rounded-lg border border-line bg-panel p-5">
            <div className="tabular font-mono text-[13px] text-muted">0{i + 1}</div>
            <div className="mt-2 text-[15px] font-medium text-ink">{title}</div>
            <p className="mt-1.5 text-[14px] leading-relaxed text-muted">{text}</p>
          </li>
        ))}
      </ol>
    </>
  );
}
