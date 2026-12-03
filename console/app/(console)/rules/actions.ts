"use server";

import { redirect } from "next/navigation";
import { GatewayError, gateway } from "@/lib/gateway";
import { getSession } from "@/lib/session";
import type { Backtest, Decision, RuleInfo } from "@/lib/types";

export type BacktestState = { draft?: RuleInfo; error?: string; scanned?: number; backtest?: Backtest };

// Replays a draft rule against past calls through the gateway. Nothing is enforced or saved.
export async function runBacktest(_prev: BacktestState, form: FormData): Promise<BacktestState> {
  const session = await getSession();
  if (!session) redirect("/login");
  const draft: RuleInfo = {
    name: String(form.get("name") ?? "").trim(),
    when: String(form.get("when") ?? "").trim(),
    decision: String(form.get("decision") ?? "deny") as Decision,
  };
  if (!draft.name || !draft.when) return { draft, error: "Give the rule a name and a condition." };
  try {
    const res = await gateway.backtest(session.key, draft);
    return { draft, scanned: res.scanned, backtest: res.backtest };
  } catch (e) {
    if (e instanceof GatewayError) {
      try {
        return { draft, error: (JSON.parse(e.message) as { error: string }).error };
      } catch {
        return { draft, error: e.message };
      }
    }
    return { draft, error: "The backtest failed." };
  }
}
