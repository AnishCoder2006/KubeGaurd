"use client";

import { useActionState } from "react";
import { FlaskConical } from "lucide-react";
import { BacktestView, ruleYaml } from "@/components/backtest";
import { Select } from "@/components/select";
import { Button } from "@/components/ui";
import type { Decision } from "@/lib/types";
import { runBacktest, type BacktestState } from "./actions";
import { CopyButton } from "./copy-button";

const field =
  "w-full rounded-sm border border-line-strong bg-panel-2 px-3 text-[14px] text-ink outline-none transition-colors duration-150 placeholder:text-faint focus:border-accent";

// Write a rule, replay it against past calls, read what it would have changed.
export function Playground({ initial }: { initial: { name: string; when: string; decision: Decision } }) {
  const [state, action, pending] = useActionState<BacktestState, FormData>(runBacktest, {});
  const draft = state.draft ?? initial;
  return (
    <form action={action} className="space-y-4" data-testid="playground">
      <div className="grid gap-3 sm:grid-cols-[1fr_11rem]">
        <label className="block">
          <span className="mb-1.5 block text-[13px] font-medium text-muted">Rule name</span>
          <input name="name" defaultValue={draft.name} placeholder="deny-configmap-writes-in-prod" className={`${field} h-10 font-mono`} />
        </label>
        <div>
          <span className="mb-1.5 block text-[13px] font-medium text-muted">Decision</span>
          <Select
            name="decision"
            label="Decision"
            defaultValue={draft.decision}
            options={[
              { value: "deny", label: "Deny" },
              { value: "approve", label: "Ask a human" },
              { value: "allow", label: "Allow" },
            ]}
          />
        </div>
      </div>
      <label className="block">
        <span className="mb-1.5 block text-[13px] font-medium text-muted">
          Condition (CEL; <code className="font-mono">req</code> has tool, verb, kind, namespace, name, subresource, flags;{" "}
          <code className="font-mono">session</code> has agent, role, tainted)
        </span>
        <textarea
          name="when"
          defaultValue={draft.when}
          rows={3}
          spellCheck={false}
          placeholder={'req.kind == "ConfigMap" && req.namespace == "prod-demo" && req.verb != "get"'}
          className={`${field} py-2.5 font-mono leading-relaxed`}
        />
      </label>
      <div className="flex flex-wrap items-center gap-3">
        <Button type="submit" variant="primary" disabled={pending}>
          <FlaskConical className="h-4 w-4" aria-hidden /> {pending ? "Replaying" : "Replay against past calls"}
        </Button>
        <span className="text-[13px] text-muted">Nothing is enforced: the gateway only replays the audit log.</span>
      </div>
      {state.error && (
        <p role="alert" className="rounded-md border border-deny/30 bg-deny/[0.07] px-4 py-3 font-mono text-[13px] text-deny-ink">
          {state.error}
        </p>
      )}
      {state.backtest && (
        <div className="space-y-3 border-t border-line pt-4">
          <BacktestView bt={state.backtest} scanned={state.scanned} />
          <div className="flex items-center gap-3">
            <CopyButton text={ruleYaml(draft)} />
            <span className="text-[13px] text-muted">Add it to policies/base.yaml through a pull request.</span>
          </div>
        </div>
      )}
    </form>
  );
}
