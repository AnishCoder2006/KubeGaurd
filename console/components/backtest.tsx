import { ArrowRight } from "lucide-react";
import { clock } from "@/lib/format";
import type { Backtest, Decision } from "@/lib/types";
import { Pill } from "./ui";

// What a draft rule would have changed: one row per from -> to, with the latest examples.

export const decisionTone: Record<Decision, "allow" | "held" | "deny"> = { allow: "allow", approve: "held", deny: "deny" };
const word: Record<Decision, string> = { allow: "allowed", approve: "held for a human", deny: "refused" };

export function BacktestView({ bt, scanned }: { bt: Backtest; scanned?: number }) {
  const changes = bt.changes ?? [];
  return (
    <div data-testid="backtest">
      <p className="text-[14px] leading-relaxed text-ink-2">
        Replayed <strong className="font-medium text-ink">{bt.calls}</strong> past call{bt.calls === 1 ? "" : "s"}
        {scanned !== undefined ? ` from the last ${scanned} audit entries` : ""}: the rule matches{" "}
        <strong className="font-medium text-ink">{bt.matched}</strong> and changes the decision of{" "}
        <strong className="font-medium text-ink" data-testid="changed">
          {bt.changed}
        </strong>
        .
      </p>
      {changes.length > 0 && (
        <ul className="mt-3 space-y-2">
          {changes.map((c) => (
            <li key={c.from + c.to} className="rounded-md border border-line bg-panel-2 px-4 py-3">
              <div className="flex flex-wrap items-center gap-2 text-[14px]">
                <span className="tabular font-medium text-ink">{c.count}</span>
                <span className="text-muted">call{c.count === 1 ? "" : "s"}</span>
                <Pill tone={decisionTone[c.from]}>{word[c.from]}</Pill>
                <ArrowRight className="h-3.5 w-3.5 text-faint" aria-hidden />
                <Pill tone={decisionTone[c.to]}>{word[c.to]}</Pill>
              </div>
              <ul className="mt-2 space-y-1 font-mono text-[12px] text-muted">
                {c.samples.map((s) => (
                  <li key={s.hash} className="truncate">
                    {clock(s.time)} · {s.agent} · {s.tool} · {s.target}
                  </li>
                ))}
              </ul>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

// The rule as it goes into policies/base.yaml (the condition single-quoted for YAML).
export function ruleYaml(r: { name: string; when: string; decision: string }) {
  return `  - name: ${r.name}\n    when: '${r.when.replaceAll("'", "''")}'\n    decision: ${r.decision}`;
}
